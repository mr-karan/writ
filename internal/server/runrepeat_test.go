package server_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
)

// readyMainPlan plans a change on the default branch and returns the
// plan's id.
func readyMainPlan(f *fixture, pipeline, extra string) string {
	f.t.Helper()
	files := changed(extra)
	p := f.mrPlan(f.gitlab.Commit(4242, "main", files), "main", "network", pipeline)
	return p.Plan.ID
}

func (f *fixture) apply(tok string, body map[string]any) response {
	f.t.Helper()
	return f.do("POST", "/v1/runs", tok, runRequest(body))
}

func runOf(r response) string {
	run, _ := r.doc["run"].(map[string]any)
	id, _ := run["id"].(string)
	return id
}

func runPlanID(id string) map[string]any {
	return map[string]any{"plan": id}
}

// A request for a plan that has a run answers 202 with that run and
// starts none. It says so when another person started the run, and shows
// the run only to a principal who may read the stack. Requests for one
// plan at the same time start one run.
func TestRunRepeat(t *testing.T) {
	t.Parallel()
	f := planFixture(t, withMainJobs(t))
	gate := holdApplies(f.tofu)
	defer close(gate)
	f.addInfra()
	id := readyMainPlan(f, "400", "resource \"random_pet\" \"pet2\" {}\n")
	carol := f.person("3003", "infra_main")
	first := f.apply(carol, runPlanID(id))
	if first.status != http.StatusAccepted {
		t.Fatalf("apply: %d %s", first.status, first.body)
	}
	again := f.apply(carol, runPlanID(id))
	if again.status != http.StatusAccepted || runOf(again) != runOf(first) || strings.Contains(string(again.body), "warning") {
		t.Fatalf("the same request again: %d %s", again.status, again.body)
	}
	if loc := again.header.Get("Location"); loc != "/v1/runs/"+runOf(first) {
		t.Fatalf("Location %q", loc)
	}
	other := f.apply(f.person("1001", "infra_main"), runPlanID(id))
	if other.status != http.StatusAccepted || runOf(other) != runOf(first) || !strings.Contains(string(other.body), "carol started run "+runOf(first)) {
		t.Fatalf("another person: %d %s", other.status, other.body)
	}
	stranger := f.apply(f.person("2002"), runPlanID(id))
	if stranger.status != http.StatusForbidden || stranger.class() != "denied" || strings.Contains(string(stranger.body), runOf(first)) {
		t.Fatalf("a person who may not read the stack: %d %s", stranger.status, stranger.body)
	}
	repeats := 0
	for _, e := range f.audit(controltest.AuditFilter{Decision: control.Allowed}) {
		if e.Route == "/v1/runs" && e.Run == runOf(first) && strings.Contains(e.Reason, "no run started") {
			repeats++
		}
	}
	if repeats != 2 {
		t.Fatalf("%d audit rows of a repeat, want 2", repeats)
	}
	// The run reaches OpenTofu, where the gate holds it, in its own time.
	for deadline := time.Now().Add(time.Minute); len(f.tofu.appliedSoFar()) == 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(f.tofu.appliedSoFar()); n != 1 {
		t.Fatalf("%d applies", n)
	}

	dr := &fakeTofu{}
	dgate := holdApplies(dr)
	defer close(dgate)
	d, devTok := devServer(t, dr)
	id = d.devPlan(devTok).Plan.ID
	var wg sync.WaitGroup
	runs := make([]string, 2)
	for i := range runs {
		wg.Go(func() {
			res := d.apply(devTok, runPlanID(id))
			if res.status != http.StatusAccepted {
				t.Errorf("request %d: %d %s", i, res.status, res.body)
			}
			runs[i] = runOf(res)
		})
	}
	wg.Wait()
	if runs[0] == "" || runs[0] != runs[1] || len(dr.appliedSoFar()) > 1 {
		t.Fatalf("two requests for one plan started %v", runs)
	}
}

// A commit of a run's start that returns an error is settled by reading
// the run: a durable run applies, and a rolled back one answers 503, gives
// back the apply slot, and the same request sent again starts the run.
func TestApplyCommitError(t *testing.T) {
	t.Parallel()
	lost := errors.New("the commit's answer was lost")
	durable := func(commit func() error) error {
		if err := commit(); err != nil {
			return err
		}
		return lost
	}
	rolledBack := func(func() error) error { return lost }
	for _, c := range []struct {
		name   string
		step   func(func() error) error
		status int
	}{
		{"durable", durable, http.StatusAccepted},
		{"rolled back", rolledBack, http.StatusServiceUnavailable},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, tok := devServer(t, &fakeTofu{})
			f.srv.HoldCommit(c.step)
			id := f.devPlan(tok).Plan.ID
			res := f.apply(tok, runPlanID(id))
			if res.status != c.status {
				t.Fatalf("answer %d %s; want %d", res.status, res.body, c.status)
			}
			if c.status == http.StatusServiceUnavailable {
				if !strings.Contains(string(res.body), "no run started") || f.srv.Applies() != 0 {
					t.Fatalf("a rolled back start: %s, %d apply slots held", res.body, f.srv.Applies())
				}
				f.srv.HoldCommit(nil)
				if res = f.apply(tok, runPlanID(id)); res.status != http.StatusAccepted {
					t.Fatalf("the same request again: %d %s", res.status, res.body)
				}
			}
			if got := f.waitRun(tok, runOf(res)); got.Run.Status != "applied" {
				t.Fatalf("run %s is %s: %s", runOf(res), got.Run.Status, got.Text)
			}
			if n := len(f.tofu.appliedSoFar()); n != 1 {
				t.Fatalf("%d applies", n)
			}
		})
	}
}

// A run's start that an earlier process's transaction commits after a new
// process started on the same database is failed by the new process's
// sweep. The start-up scan alone cannot see it, since it commits later.
func TestRestartWithAnUnresolvedCommit(t *testing.T) {
	t.Parallel()
	if controltest.Default().Name != "postgres" {
		t.Skip("SQLite's write lock makes a new process wait for the commit, and its start fails the run")
	}
	f := planFixture(t, withMainJobs(t))
	f.addInfra()
	id := readyMainPlan(f, "400", "resource \"random_pet\" \"pet2\" {}\n")
	held, release, dead := make(chan struct{}), make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(dead) })
	f.srv.HoldCommit(func(commit func() error) error {
		close(held)
		<-release
		err := commit()
		// The first process stops after its commit: it does no work.
		<-dead
		return err
	})
	go func() {
		c := http.Client{Timeout: 2 * time.Second}
		req, _ := http.NewRequest("POST", f.http.URL+"/v1/runs", runRequest(runPlanID(id)))
		req.Header.Set("Authorization", "Bearer "+f.person("3003", "infra_main"))
		if resp, err := c.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	<-held
	again, err := server.New(context.Background(), server.Options{Config: f.cfg, Store: f.store, Tofu: &fakeTofu{}, Reap: func(uint32) error { return nil }, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	close(release)
	var run control.Run
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if run, err = f.store.PlanRun(context.Background(), id); err == nil {
			break
		}
	}
	if err != nil || run.Status != control.RunApplying {
		t.Fatalf("the late run before the sweep: %+v, %v", run, err)
	}
	again.Sweep()
	run, err = f.store.GetRun(context.Background(), run.ID)
	if err != nil || run.Status != control.RunFailed || !strings.Contains(run.Text, "stopped during this run") {
		t.Fatalf("after the new process's sweep: %+v, %v", run, err)
	}
}
