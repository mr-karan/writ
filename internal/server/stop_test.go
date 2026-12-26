package server_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/server"
)

// serving is a fixture's server under ServeOn. The fixture's requests
// reach it on ln, not on the httptest server.
type serving struct {
	t      *testing.T
	ln     net.Listener
	stop   context.CancelFunc
	served chan error
}

func serveOn(t *testing.T, f *fixture) *serving {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.http.URL = "http://" + ln.Addr().String()
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	s := &serving{t: t, ln: ln, stop: stop, served: make(chan error, 1)}
	go func() { s.served <- f.srv.ServeOn(ctx, ln, nil) }()
	return s
}

// wait returns what ServeOn returned.
func (s *serving) wait() error {
	s.t.Helper()
	select {
	case err := <-s.served:
		return err
	case <-time.After(30 * time.Second):
		s.t.Fatal("writ serve still ran after its apply ended")
		return nil
	}
}

// slowApply stands for an apply with a change in progress: it takes the
// state's lock, and once it is interrupted it goes on until finish, and
// then writes the state it reached.
type slowApply struct {
	t *testing.T
	// applying gets the apply's call of the state backend once it holds
	// the lock, and interrupted closes when its context ends.
	applying    chan stateCall
	interrupted chan struct{}
	finish      func()
}

// applySlowly makes each apply of runner a slowApply. It is called after
// the fixture is made, whose cleanup waits for the apply, so a test that
// fails lets the apply finish first.
func applySlowly(t *testing.T, runner *fakeTofu) *slowApply {
	gate := make(chan struct{})
	a := &slowApply{t: t, applying: make(chan stateCall, 1), interrupted: make(chan struct{}), finish: sync.OnceFunc(func() { close(gate) })}
	t.Cleanup(a.finish)
	runner.mu.Lock()
	defer runner.mu.Unlock()
	runner.apply = func(ctx context.Context, c stateCall) ([]byte, error) {
		if status := runner.call(c, "LOCK", "/lock", `{"ID":"lock-1"}`); status != http.StatusOK {
			return nil, fmt.Errorf("lock: %d", status)
		}
		a.applying <- c
		<-ctx.Done()
		close(a.interrupted)
		<-gate
		if status := runner.call(c, "POST", "?ID=lock-1", `{"version":4,"serial":1,"lineage":"lineage-1","resources":[]}`); status != http.StatusOK {
			return nil, fmt.Errorf("write the state: %d", status)
		}
		if status := runner.call(c, "UNLOCK", "/lock", `{"ID":"lock-1"}`); status != http.StatusOK {
			return nil, fmt.Errorf("unlock: %d", status)
		}
		return nil, context.Cause(ctx)
	}
	return a
}

func (a *slowApply) waitApplying() stateCall {
	a.t.Helper()
	select {
	case c := <-a.applying:
		return c
	case <-time.After(30 * time.Second):
		a.t.Fatal("the apply never took the state's lock")
		return stateCall{}
	}
}

func (a *slowApply) waitInterrupted() {
	a.t.Helper()
	select {
	case <-a.interrupted:
	case <-time.After(30 * time.Second):
		a.t.Fatal("the apply was not interrupted")
	}
}

// When writ serve stops during an apply, OpenTofu is interrupted, and the
// state backend answers on the listener until the apply has written the
// state it reached. Meanwhile reads answer, sessions can end, and new work
// is refused with an audit row, in the format of its route.
func TestServeStopKeepsAppliedState(t *testing.T) {
	t.Parallel()
	f := tofuApplyFixture(t, &fakeTofu{})
	apply := applySlowly(t, f.tofu)
	const page = "<!doctype html>"
	form := func(http.ResponseWriter, *http.Request) {
		t.Error("the control UI took a form while writ serve stops")
	}
	signOut := func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "{}") }
	// As the control UI's table does, it has the subtree, whose answer to
	// a failure is every page's.
	f.srv.MountUI([]server.UIRoute{{Pattern: "POST /ui/plans/{id}/apply", Handler: form}, {Pattern: "POST /ui/logout", Handler: signOut}, {Pattern: "/ui/", Handler: form}}, func(w http.ResponseWriter, _ *http.Request, status int, d server.Diagnostic) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, page+d.Message)
	})
	id := readyTofuPlan(t, f, "one")
	s := serveOn(t, f)
	f.tofu.base = f.http.URL
	r := f.apply(f.reviewer(), runPlanID(id))
	if r.status != http.StatusAccepted {
		t.Fatalf("apply: %d %s", r.status, r.body)
	}
	c := apply.waitApplying()
	s.stop()
	apply.waitInterrupted()

	if r := f.do("GET", "/healthz", "", nil); r.status != http.StatusOK {
		t.Errorf("GET /healthz while the apply ends: %d %s", r.status, r.body)
	}
	for _, tc := range []struct{ method, path, route, body string }{
		{"POST", "/v1/runs", "/v1/runs", `{"format":"` + server.FormatRemoteRun + `","ok":false,`},
		{"POST", "/v1/plans", "/v1/plans", `{"format":"` + server.FormatRemotePlan + `","ok":false,`},
		{"POST", "/ui/plans/" + id + "/apply", "/ui/plans/{id}/apply", page},
	} {
		// Not with f.do, which takes only JSON.
		req, err := http.NewRequest(tc.method, f.http.URL+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusServiceUnavailable || !strings.HasPrefix(string(body), tc.body) || !strings.Contains(string(body), "writ serve is stopping") {
			t.Errorf("%s %s while the apply ends: %d %s, want 503 and %s", tc.method, tc.path, resp.StatusCode, body, tc.body)
		}
		if resp.Header.Get(server.VersionHeader) != "test" || resp.Header.Get("Retry-After") == "" {
			t.Errorf("%s %s while the apply ends has the headers %v", tc.method, tc.path, resp.Header)
		}
		rows := f.audit(controltest.AuditFilter{Request: resp.Header.Get("X-Request-Id")})
		if len(rows) != 1 || rows[0].Route != tc.route || rows[0].Status != http.StatusServiceUnavailable || rows[0].Decision != control.Refused || !strings.Contains(rows[0].Reason, "stopping") {
			t.Errorf("the audit rows of %s %s: %+v", tc.method, tc.path, rows)
		}
	}
	own, leaked := f.reviewer(), f.reviewer()
	for _, tc := range []struct{ path, token, ends string }{
		{"/v1/auth/session", own, own},
		{"/v1/sessions/" + strings.TrimPrefix(leaked, server.SessionPrefix), admin(f), leaked},
	} {
		if r := f.do("DELETE", tc.path, tc.token, nil); r.status != http.StatusOK {
			t.Errorf("DELETE %s while the apply ends: %d %s", tc.path, r.status, r.body)
		}
		if r := f.do("GET", "/v1/whoami", tc.ends, nil); r.status != http.StatusUnauthorized {
			t.Errorf("the session that DELETE %s ended still answers: %d", tc.path, r.status)
		}
	}
	if r := f.do("POST", "/ui/logout", "", nil); r.status != http.StatusOK {
		t.Errorf("POST /ui/logout while the apply ends: %d %s", r.status, r.body)
	}
	apply.finish()
	if err := s.wait(); err != nil {
		t.Fatalf("writ serve stopped with %v", err)
	}

	run, err := f.store.GetRun(context.Background(), runOf(r))
	want := "writ serve stopped during the apply: OpenTofu was interrupted and started no more changes; plan again"
	if err != nil || run.Status != control.RunFailed || !strings.Contains(run.Text, want) {
		t.Errorf("the interrupted run: %s, %v\n%s", run.Status, err, run.Text)
	}
	if v, err := f.store.LatestStateHead(context.Background(), "prod", "app"); err != nil || v.Version != 1 || v.RunID != run.ID {
		t.Errorf("the state after the stop: %+v, %v; want version 1 of the interrupted run", v, err)
	}
	hash := sha256.Sum256([]byte(c.token))
	if _, err := f.store.StateTokenByHash(context.Background(), hash[:], time.Now()); !errors.Is(err, control.ErrNotFound) {
		t.Errorf("the run's state token after the stop: %v, want it ended", err)
	}
	if resp, err := http.Get(f.http.URL + "/healthz"); err == nil {
		resp.Body.Close()
		t.Error("writ serve still answers after it stopped")
	}
}

// While writ serve waits for an apply to end, it reads no new head and
// starts no plan of its own: the stop would kill the plan, which is then
// stored as failed.
func TestServeStopStartsNoPlans(t *testing.T) {
	t.Parallel()
	f, _ := applyFromFixture(t, defaultPlanConfig)
	apply := applySlowly(t, f.tofu)
	// A plan of database makes it live in prod, so the planner plans it.
	files := changed("resource \"random_pet\" \"extra\" {}\n")
	files["infra/database/main.tf"] = forgetest.File{Content: files["infra/database/main.tf"].Content + "# a change\n"}
	f.mrPlan(f.gitlab.Commit(4242, "topic", files), "topic", "database", "101")
	id := readyMainPlan(f, "102", "resource \"random_pet\" \"extra\" {}\n")
	s := serveOn(t, f)
	if r := f.apply(f.reviewer(), runPlanID(id)); r.status != http.StatusAccepted {
		t.Fatalf("apply: %d %s", r.status, r.body)
	}
	apply.waitApplying()
	s.stop()
	apply.waitInterrupted()

	moved := maps.Clone(files)
	moved["infra/database/main.tf"] = forgetest.File{Content: files["infra/database/main.tf"].Content + "# merged\n"}
	head := f.gitlab.Commit(4242, "main", moved)
	// The poll reads the head every second, and wakes the planner.
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		plans, _, err := f.store.Plans(context.Background(), control.PlanFilter{Limit: 100}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range plans {
			if p.Source.Commit == head {
				t.Fatalf("writ serve planned %s@%s while it stops", p.Stack, p.Env)
			}
		}
	}
	if r, err := f.store.Repo(context.Background(), "infra"); err != nil || r.Head == head {
		t.Errorf("writ serve read the new head while it stops: %v", err)
	}
	apply.finish()
	if err := s.wait(); err != nil {
		t.Fatalf("writ serve stopped with %v", err)
	}
}

// A run that begins as writ serve stops applies nothing, and says that the
// stop ended it.
func TestServeStopBeforeApplyStarts(t *testing.T) {
	t.Parallel()
	f := tofuApplyFixture(t, &fakeTofu{})
	id := readyTofuPlan(t, f, "one")
	s := serveOn(t, f)
	f.srv.HoldCommit(func(commit func() error) error {
		s.stop()
		// The listener closes after the applies are interrupted.
		for range 1000 {
			c, err := net.Dial("tcp", s.ln.Addr().String())
			if err != nil {
				return commit()
			}
			c.Close()
			time.Sleep(10 * time.Millisecond)
		}
		return errors.New("the listener stayed open")
	})
	r := f.apply(f.reviewer(), runPlanID(id))
	if r.status != http.StatusAccepted {
		t.Fatalf("apply: %d %s", r.status, r.body)
	}
	if err := s.wait(); err != nil {
		t.Fatalf("writ serve stopped with %v", err)
	}
	run, err := f.store.GetRun(context.Background(), runOf(r))
	if err != nil || run.Status != control.RunFailed || !strings.HasPrefix(run.Text, "writ: writ serve stopped: ") || !strings.Contains(string(run.Document), `"class":"usage"`) {
		t.Errorf("the run: %s, %v\n%s\n%s", run.Status, err, run.Text, run.Document)
	}
	if n := len(f.tofu.appliedSoFar()); n != 0 {
		t.Errorf("OpenTofu applied %d times", n)
	}
}

// When its listener fails, writ serve still waits for the running applies,
// and its log names them.
func TestServeListenerFailsDuringApply(t *testing.T) {
	t.Parallel()
	var log syncBuffer
	f := tofuApplyFixtureEdit(t, &fakeTofu{}, func(text string) string { return text }, func(o *server.Options) {
		o.Log = slog.New(slog.NewTextHandler(&log, nil))
	})
	apply := applySlowly(t, f.tofu)
	id := readyTofuPlan(t, f, "one")
	s := serveOn(t, f)
	r := f.apply(f.reviewer(), runPlanID(id))
	if r.status != http.StatusAccepted {
		t.Fatalf("apply: %d %s", r.status, r.body)
	}
	apply.waitApplying()
	s.ln.Close()
	apply.waitInterrupted()
	until(t, "the log to name the run", func() bool {
		return strings.Contains(log.String(), "waits for the interrupted applies") && strings.Contains(log.String(), "runs=["+runOf(r)+"]")
	})
	apply.finish()
	if err := s.wait(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("writ serve stopped with %v, want the listener's error", err)
	}
}
