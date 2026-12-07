package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
	"github.com/mr-karan/writ/internal/server"
)

// withMainJobs adds a CI apply grant to exercise CI apply refusals.
func withMainJobs(t *testing.T, more ...func(string) string) func(string) string {
	forge := withForge(t, "")
	return func(text string) string {
		text = forge(text)
		text += `team "infra_main" {
  issuer = "gitlab"
  match = { project_id = ["4242"], ref_path = ["refs/heads/main"], ref_protected = ["true"] }
}
`
		text = strings.Replace(text, "grant {", `grant {
  teams = ["infra_main"]
  stacks = ["*"]
  envs = ["prod"]
  can = ["read", "apply"]
  risks = ["create"]
}

grant {`, 1)
		for _, m := range more {
			text = m(text)
		}
		return text
	}
}

// bob is a maintainer whose job can read merge request plans.
func bob(f *fixture, edits ...map[string]any) string {
	claims := map[string]any{"user_id": "2002", "user_login": "bob", "user_access_level": "maintainer"}
	for _, e := range edits {
		for k, v := range e {
			claims[k] = v
		}
	}
	return f.token(claims)
}

// mainJob is the apply job of the pipeline on main after a merge.
func mainJob(f *fixture, sha string) string {
	return f.token(map[string]any{"sha": sha, "ref": "main", "ref_path": "refs/heads/main", "ref_protected": "true",
		"pipeline_source": "push", "pipeline_id": "1849290", "job_id": "9922150"})
}

func runRequest(m map[string]any) *bytes.Reader {
	m["format"] = "writ.run-request/v1"
	b, _ := json.Marshal(m)
	return bytes.NewReader(b)
}

// waitRun waits for a run to end.
func (f *fixture) waitRun(tok, id string) server.RemoteRun {
	f.t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		r := f.do("GET", "/v1/runs/"+id+"?wait=10s", tok, nil)
		var run server.RemoteRun
		if err := json.Unmarshal(r.body, &run); err != nil || run.Run == nil {
			f.t.Fatalf("runs %s: %d %s", id, r.status, r.body)
		}
		if run.Run.Status != "applying" {
			return run
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("runs %s still applying: %s", id, r.body)
		}
	}
}

// mrPlan plans stack at a merge request's commit on branch, from the job
// of pipeline, and returns the plan.
func (f *fixture) mrPlan(sha, branch, stack, pipeline string) server.RemotePlan {
	f.t.Helper()
	tok := f.token(map[string]any{"sha": sha, "pipeline_id": pipeline, "ref": branch, "ref_path": "refs/heads/" + branch})
	r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) { m["stacks"] = []string{stack} }))
	if r.status != http.StatusAccepted {
		f.t.Fatalf("plan: %d %s", r.status, r.body)
	}
	return f.waitPlan(tok, r.doc["plan"].(map[string]any)["ref"].(string))
}

func (f *fixture) addInfra() {
	f.t.Helper()
	f.gitlab.AddProject(4242, "acme/infra", "main")
	f.gitlab.Commit(4242, "main", infraFiles())
	if r := f.do("POST", "/v1/repos", admin(f), repoRequest(nil)); r.status != http.StatusCreated {
		f.t.Fatalf("add: %d %s", r.status, r.body)
	}
}

// changed is infraFiles with one more resource in network.
func changed(extra string) map[string]forgetest.File {
	files := infraFiles()
	files["infra/network/main.tf"] = forgetest.File{Content: files["infra/network/main.tf"].Content + extra}
	return files
}

// tickClock is a server clock a test moves by hand.
type tickClock struct{ at atomic.Int64 }

// now moves the clock a millisecond each time it is read, as a real
// clock would between two requests.
func (c *tickClock) now() time.Time             { return time.Unix(0, c.at.Add(int64(time.Millisecond))) }
func (c *tickClock) add(d time.Duration)        { c.at.Add(int64(d)) }
func newClock(t time.Time) *tickClock           { c := &tickClock{}; c.at.Store(t.UnixNano()); return c }
func (c *tickClock) set() func(*server.Options) { return func(o *server.Options) { o.Now = c.now } }

// devServer starts a dev control plane.
// of writ serve --dev sets, for the paths only a person takes. r stands in
// for OpenTofu, and repository infra is acme/infra on the forge.
func devServer(t *testing.T, r *fakeTofu, edits ...func(*server.Config)) (*fixture, string) {
	return devServerWithOptions(t, r, nil, edits...)
}

func devServerWithOptions(t *testing.T, r *fakeTofu, setup func(*server.Options), edits ...func(*server.Config)) (*fixture, string) {
	t.Helper()
	ctx := context.Background()
	is := oidctest.New(t)
	gl := forgetest.Handler(gitlabToken)
	gl.URL = is.URL
	is.Mount("/api/v4/", gl)
	data := t.TempDir()
	ca, tokenFile := filepath.Join(data, "issuer.pem"), filepath.Join(data, "gitlab_read")
	if err := os.WriteFile(ca, is.CAPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenFile, []byte(gitlabToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := control.Open(ctx, control.Options{Location: filepath.Join(data, "control.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	cfg := server.DevConfig(server.DevOptions{URL: "http://127.0.0.1:1", Listen: "127.0.0.1:1", Database: filepath.Join(data, "control.db"), Data: data})
	cfg.Forges = []server.Forge{{Name: "gitlab", Kind: control.GitLab, URL: is.URL, ReadTokenFile: tokenFile, CAFile: ca}}
	for _, edit := range edits {
		edit(cfg)
	}
	if r.plan == nil {
		r.plan = createOnly
	}
	token := strings.Repeat("d", 40)
	opts := server.Options{Config: cfg, Store: store, Tofu: r, DevToken: token, DevUser: "karan", Version: "test"}
	if setup != nil {
		setup(&opts)
	}
	srv, err := server.New(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { h.Close(); srv.Close() })
	r.base = h.URL
	f := &fixture{t: t, is: is, gitlab: gl, http: h, srv: srv, store: store, tofu: r, cfg: cfg}
	gl.AddProject(4242, "acme/infra", "main")
	gl.Commit(4242, "main", infraFiles())
	if res := f.do("POST", "/v1/repos", token, repoRequest(nil)); res.status != http.StatusCreated {
		t.Fatalf("add: %d %s", res.status, res.body)
	}
	return f, token
}

// devPlan plans network at the head of main on a dev control plane, and
// returns the plan once it ends.
func (f *fixture) devPlan(tok string) server.RemotePlan {
	f.t.Helper()
	f.gitlab.Commit(4242, "main", infraFiles())
	p := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
		m["env"] = ""
		m["source"] = map[string]any{"repo": "infra", "default_branch": true}
	}))
	if p.status != http.StatusAccepted {
		f.t.Fatalf("plan: %d %s", p.status, p.body)
	}
	return f.waitPlan(tok, p.doc["plan"].(map[string]any)["ref"].(string))
}

// keptSpeculative stores a pending speculative plan of network@prod by
// alice, of files a client sent, as writ serve kept one before it planned
// only commits, and returns its id.
func keptSpeculative(t *testing.T, f *fixture) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	cfgID, err := f.store.RecordConfig(ctx, f.cfg.Text, f.cfg.URL, "test", &f.cfg.Policy, now)
	if err != nil {
		t.Fatal(err)
	}
	e := control.Entry{At: now, Kind: "test", Decision: control.Allowed, ConfigID: cfgID}
	pl := control.Plan{Ref: "SPECULATIVE", Env: "prod", Stack: "network", ConfigID: cfgID, RequestedAt: now, SourceDigest: "digest",
		Author: control.Principal{Issuer: "gitlab", Person: "gitlab/user/1001", Display: "alice", Detail: json.RawMessage(`{"kind":"person"}`)},
		Origin: json.RawMessage(`{}`)}
	if err := f.store.CreatePlan(ctx, pl, control.TokenUse{}, e); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("5", 32)
	res := control.PlanResult{ID: id, Status: control.Ready, MadeAt: now, ExpiresAt: now.Add(time.Hour), Risks: []string{"create"}, Changes: 1, Saved: []byte("saved")}
	if err := f.store.FinishPlan(ctx, pl.Ref, res, e); err != nil {
		t.Fatal(err)
	}
	return id
}

// A control plane that stops during an apply fails the run at its next
// start, and supersedes the plans that waited on the stack@env.
func TestRestartFailsApplying(t *testing.T) {
	gate := make(chan struct{})
	defer close(gate)
	f := planFixture(t, withMainJobs(t))
	f.tofu.apply = func(context.Context, stateCall) ([]byte, error) { <-gate; return nil, nil }
	f.addInfra()
	files := changed("resource \"random_pet\" \"pet2\" {}\n")
	sha := f.gitlab.Commit(4242, "main", files)
	p := f.mrPlan(sha, "main", "network", "400")
	res := f.do("POST", "/v1/runs", f.person("3003", "infra_main"), runRequest(runPlanID(p.Plan.ID)))
	if res.status != http.StatusAccepted {
		t.Fatalf("apply: %d %s", res.status, res.body)
	}
	runID := res.doc["run"].(map[string]any)["id"].(string)
	// A second process starts on the same database while the first one's
	// run is held: the first one counts as stopped.
	again, err := server.New(context.Background(), server.Options{Config: f.cfg, Store: f.store, Tofu: &fakeTofu{}, Reap: func(uint32) error { return nil }, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	run, err := f.store.GetRun(context.Background(), runID)
	if err != nil || run.Status != control.RunFailed || !strings.Contains(run.Text, "stopped during this run") {
		t.Fatalf("after a restart: %+v, %v", run, err)
	}
	if got, _ := f.store.Plan(context.Background(), p.Plan.ID, time.Now()); got.Status != control.Failed {
		t.Fatalf("the plan is %s", got.Status)
	}
}

// Malformed and hostile requests to the new routes are refused with the
// route's own document, and change nothing.
func TestApplyRoutesRefuseBadInput(t *testing.T) {
	f, tok := devServer(t, &fakeTofu{})
	id := f.devPlan(tok).Plan.ID
	big := append(append([]byte(`{"format":"`), bytes.Repeat([]byte("a"), 17<<20)...), `"}`...)
	for _, tc := range []struct {
		name, method, path string
		body               []byte
		status             int
		format, want       string
	}{
		{"an unknown field", "POST", "/v1/runs", []byte(`{"format":"writ.run-request/v1","plan":"` + id + `","force":true}`), 400, "writ.remote-run/v0", "unknown field"},
		{"another format", "POST", "/v1/runs", []byte(`{"format":"writ.run-request/v0","plan":"` + id + `"}`), 400, "writ.remote-run/v0", "not writ.run-request/v1"},
		{"removed merged field", "POST", "/v1/runs", []byte(`{"format":"writ.run-request/v1","plan":"` + id + `","merged":{}}`), 400, "writ.remote-run/v0", `field \"merged\" was removed. Remove it and set plan`},
		{"removed env field", "POST", "/v1/runs", []byte(`{"format":"writ.run-request/v1","env":"dev"}`), 400, "writ.remote-run/v0", `field \"env\" was removed. Remove it and set plan`},
		{"removed stacks field", "POST", "/v1/runs", []byte(`{"format":"writ.run-request/v1","stacks":["app"]}`), 400, "writ.remote-run/v0", `field \"stacks\" was removed. Remove it and set plan`},
		{"neither", "POST", "/v1/runs", []byte(`{"format":"writ.run-request/v1"}`), 400, "writ.remote-run/v0", "a run needs plan"},
		{"a path in the plan id", "POST", "/v1/runs", []byte(`{"format":"writ.run-request/v1","plan":"../../etc/passwd"}`), 404, "writ.remote-run/v0", "not a plan id"},
		{"an unknown plan", "POST", "/v1/runs", []byte(`{"format":"writ.run-request/v1","plan":"` + strings.Repeat("0", 32) + `"}`), 404, "writ.remote-run/v0", "no plan"},
		{"an override too long", "POST", "/v1/runs", []byte(`{"format":"writ.run-request/v1","plan":"` + id + `","override":"` + strings.Repeat("x", 501) + `"}`), 400, "writ.remote-run/v0", "10 to 500"},
		{"a body over the limit", "POST", "/v1/runs", big, 413, "writ.remote-run/v0", "over"},
		{"a run id that is not one", "GET", "/v1/runs/..%2Fplans", nil, 404, "writ.remote-run/v0", "not a run id"},
		{"an unknown run", "GET", "/v1/runs/" + strings.Repeat("A", 26), nil, 404, "writ.remote-run/v0", "no run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body *bytes.Reader
			if tc.body != nil {
				body = bytes.NewReader(tc.body)
			} else {
				body = bytes.NewReader(nil)
			}
			r := f.do(tc.method, tc.path, tok, body)
			if r.status != tc.status || r.doc["format"] != tc.format || r.doc["ok"] != false || !strings.Contains(string(r.body), tc.want) {
				t.Fatalf("got %d %s", r.status, r.body)
			}
		})
	}
	if got := f.waitPlan(tok, id); got.Plan.Status != "ready" || got.Plan.Run != "" {
		t.Fatalf("a refused request changed the plan: %+v", got.Plan)
	}
}

func TestCIJobCannotApply(t *testing.T) {
	f := planFixture(t, withMainJobs(t))
	f.addInfra()
	head := f.gitlab.Commit(4242, "main", changed("resource \"random_pet\" \"preview\" {}\n"))
	plan := f.mrPlan(head, "main", "network", "100")
	job := mainJob(f, head)
	for _, body := range []*bytes.Reader{
		runRequest(map[string]any{"plan": plan.Plan.ID}),
		runRequest(map[string]any{"merged": map[string]any{}}),
	} {
		r := f.do("POST", "/v1/runs", job, body)
		verdict := decodeApplyVerdict(t, r.body)
		if r.status != http.StatusForbidden || verdict.Reason != server.ApplyPersonRequired ||
			!strings.Contains(verdict.Fix, "Remove the CI apply job.") || !strings.Contains(verdict.Fix, "writ apply --remote PLAN_ID") {
			t.Fatalf("CI apply: %d %s", r.status, r.body)
		}
	}
	if len(f.tofu.appliedSoFar()) != 0 {
		t.Fatal("the CI job reached OpenTofu apply")
	}
}
