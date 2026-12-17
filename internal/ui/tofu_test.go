package ui_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
	"github.com/mr-karan/writ/internal/ui"
)

// The canaries are the values testdata/tofu/stack/*.tfvars give the
// stack's sensitive variable.
const (
	canaryFirst  = "ui-canary-first-3f9a1c"
	canarySecond = "ui-canary-second-7b2e4d"
)

// tofuRecording is what tofu wrote for one plan of testdata/tofu/stack,
// and for its apply.
type tofuRecording struct {
	plan, apply string
	// text, when set, is `tofu show -no-color` of the saved plan.
	text string
	// failed is set when the recorded apply failed.
	failed bool
}

var (
	// second forgets, imports, replaces with replace_paths, creates in a
	// module, changes outputs, and finds drift.
	second = tofuRecording{plan: "second-plan.json", apply: "second-apply.jsonl"}
	// third creates a file that cannot be written, so its apply fails.
	third = tofuRecording{plan: "third-plan.json", apply: "third-apply.jsonl", failed: true}
)

// recordedTofu stands in for OpenTofu at writ serve's boundary: it answers
// each plan and apply with the output tofu 1.13.9 wrote for the recording
// it is set to. writ serve masks that output as it masks tofu's.
type recordedTofu struct {
	t   *testing.T
	mu  sync.Mutex
	rec tofuRecording
	// gate, when set, holds each plan until it is closed.
	gate chan struct{}
	// hold, when set, holds each apply until it is closed, once who
	// follows the apply has its plan and the first half of its events.
	hold chan struct{}
	// egress, when set, stands for what each plan's run does through its
	// own network, and install for what its provider install does.
	egress  func(tofu.Stack)
	install func(*tofu.Net)
}

func (r *recordedTofu) set(rec tofuRecording) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec = rec
}

func (r *recordedTofu) read(name string) []byte {
	b, err := os.ReadFile(filepath.Join("testdata", "tofu", name))
	if err != nil {
		r.t.Error(err)
	}
	return b
}

func (r *recordedTofu) Fill(_ context.Context, lock []byte, n *tofu.Net, _ []string) ([]byte, error) {
	r.mu.Lock()
	install := r.install
	r.mu.Unlock()
	if install != nil && n != nil {
		install(n)
	}
	return lock, nil
}

func (r *recordedTofu) Plan(ctx context.Context, s tofu.Stack) (tofu.Plan, error) {
	r.mu.Lock()
	gate, egress := r.gate, r.egress
	r.mu.Unlock()
	if egress != nil {
		egress(s)
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return tofu.Plan{}, ctx.Err()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p := tofu.Plan{File: []byte("saved " + r.rec.plan), JSON: r.read(r.rec.plan)}
	if r.rec.text != "" {
		p.Text = r.read(r.rec.text)
	}
	return p, nil
}

func (r *recordedTofu) Apply(ctx context.Context, s tofu.Stack, _ []byte) (tofu.Applied, error) {
	r.mu.Lock()
	rec, hold := r.rec, r.hold
	r.mu.Unlock()
	log := r.read(rec.apply)
	out := tofu.Applied{Plan: r.read(rec.plan), Log: log}
	if s.Progress != nil {
		// OpenTofu shows the saved plan, then writes its events as it
		// applies, in pieces that end where they end.
		s.Progress.Plan(out.Plan)
		half := len(log) / 2
		_, _ = s.Progress.Write(log[:half])
		if hold != nil {
			select {
			case <-hold:
			case <-ctx.Done():
			}
		}
		_, _ = s.Progress.Write(log[half:])
	}
	if rec.failed {
		return out, &tofu.StepError{Step: "apply", Code: 1, Stdout: log}
	}
	out.ShowErr = errNoState
	return out, nil
}

// errNoState is why a recording shows no state: the pages read none, and
// the recordings hold only plans and applies.
var errNoState = errors.New("the recording holds no state")

func (r *recordedTofu) Show(context.Context, tofu.Stack, []byte) (tofu.State, error) {
	return tofu.State{}, errNoState
}

func (r *recordedTofu) Pull(context.Context, tofu.Stack) (tofu.State, error) {
	return tofu.State{}, errNoState
}

// tofuStack is a Git repository with the OpenTofu stack app on the http
// backend.
func tofuStack(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"app/main.tf": "terraform {\n  backend \"http\" {}\n}\n\nresource \"random_pet\" \"kept\" {}\n",
		"app/.terraform.lock.hcl": "provider \"registry.opentofu.org/hashicorp/random\" {\n  version = \"3.9.1\"\n  hashes  = [\"h1:abc=\"]\n}\n\n" +
			"provider \"registry.opentofu.org/hashicorp/local\" {\n  version = \"2.9.1\"\n  hashes  = [\"h1:def=\"]\n}\n",
	}
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"commit", "-q", "-m", "first"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Customer A", "GIT_AUTHOR_EMAIL=user@example.com", "GIT_COMMITTER_NAME=Customer A",
			"GIT_COMMITTER_EMAIL=user@example.com", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	top, _ := filepath.EvalSymlinks(dir)
	return top
}

// tofuUI is a dev control plane with its control UI, the repository
// demo that holds the OpenTofu stack app, and a browser signed in as the
// dev user.
type tofuUI struct {
	t      *testing.T
	srv    *server.Server
	store  *control.Store
	cfg    *server.Config
	base   string
	tofu   *recordedTofu
	commit string
	c      *http.Client
	// traffic is what c exchanged with the UI.
	traffic *traffic
}

func newTofuUI(t *testing.T, edits ...func(*server.Config)) *tofuUI {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	store, err := control.Open(ctx, control.Options{Location: filepath.Join(data, "control.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	ts := httptest.NewUnstartedServer(nil)
	url := "http://" + ts.Listener.Addr().String()
	cfg := server.DevConfig(server.DevOptions{URL: url, Listen: ts.Listener.Addr().String(), Database: filepath.Join(data, "control.db"), Data: data})
	for _, e := range edits {
		e(cfg)
	}
	rec := &recordedTofu{t: t}
	srv, err := server.New(ctx, server.Options{Config: cfg, Store: store, Tofu: rec, DevToken: strings.Repeat("d", 40), DevUser: "tester", Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	u, err := ui.New(ui.Options{Server: srv})
	if err != nil {
		t.Fatal(err)
	}
	tr := watch(t, u)
	u.Mount()
	ts.Config.Handler = srv.Handler()
	ts.Start()
	t.Cleanup(ts.Close)
	dir := tofuStack(t)
	x := &tofuUI{t: t, srv: srv, store: store, cfg: cfg, base: url, tofu: rec, commit: gitHead(t, dir), traffic: tr}
	if status, body := x.post("/v1/repos", map[string]any{"format": "writ.repo-request/v0", "name": "demo", "forge": "dir", "project": dir}); status != http.StatusCreated {
		t.Fatalf("add the repository: %d %s", status, body)
	}
	jar, _ := cookiejar.New(nil)
	x.c = &http.Client{Jar: jar, Transport: tr.transport(url, http.DefaultTransport)}
	if status, at, body := visit(t, x.c, "GET", srv.DevLink().URL, nil); status != http.StatusOK {
		t.Fatalf("sign in: %d %s %s", status, at, body)
	}
	return x
}

func (x *tofuUI) post(path string, body map[string]any) (int, []byte) {
	x.t.Helper()
	b, _ := json.Marshal(body)
	return x.srv.Post(httptest.NewRequest("POST", "/", nil), devSession(x.t, x.srv), path, b)
}

// wait gets path with ?wait= until its document's status at key is no
// longer pending.
func (x *tofuUI) wait(path, key, pending string, into any) {
	x.t.Helper()
	for deadline := time.Now().Add(time.Minute); ; {
		status, body := x.srv.Call(httptest.NewRequest("GET", "/", nil), devSession(x.t, x.srv), path+"?wait=30s")
		var head map[string]json.RawMessage
		var obj struct{ Status string }
		if status != http.StatusOK || json.Unmarshal(body, &head) != nil || json.Unmarshal(head[key], &obj) != nil || json.Unmarshal(body, into) != nil {
			x.t.Fatalf("GET %s: %d %.500s", path, status, body)
		}
		if obj.Status != pending {
			return
		}
		if time.Now().After(deadline) {
			x.t.Fatalf("GET %s: still %s", path, pending)
		}
	}
}

// plan plans app at the commit with rec as tofu's output, and returns
// the plan once it ends approved.
func (x *tofuUI) plan(rec tofuRecording) server.RemotePlan {
	x.t.Helper()
	p := x.planEnded(rec, server.DevEnv)
	if p.Plan.Status != "ready" || p.Plan.ID == "" {
		x.t.Fatalf("plan %+v: %s", p.Plan, p.Document)
	}
	return p
}

// planEnded plans app in env at the commit with rec as tofu's output,
// and returns the plan once it ends, failed or not.
func (x *tofuUI) planEnded(rec tofuRecording, env string) server.RemotePlan {
	x.t.Helper()
	var p server.RemotePlan
	x.wait("/v1/plans/"+x.planStarted(rec, env), "plan", "planning", &p)
	return p
}

// planStarted asks for a plan of app in env as planEnded does, and
// returns its ref without waiting for it.
func (x *tofuUI) planStarted(rec tofuRecording, env string) string {
	x.t.Helper()
	x.tofu.set(rec)
	status, body := x.post("/v1/plans", map[string]any{"format": "writ.plan-request/v1", "env": env, "stacks": []string{"app"}, "source": map[string]any{"repo": "demo", "ref": "refs/heads/main", "commit": x.commit}})
	if status != http.StatusAccepted {
		x.t.Fatalf("plan: %d %s", status, body)
	}
	var created server.RemotePlan
	if err := json.Unmarshal(body, &created); err != nil {
		x.t.Fatal(err)
	}
	return created.Plan.Ref
}

// noSecretSet writes version 1 of app's state in env with no secret set,
// as writ serve wrote states before it kept them.
func (x *tofuUI) noSecretSet(env string) {
	x.t.Helper()
	if _, err := controltest.Raw(x.t, x.cfg.Database).ExecContext(context.Background(), `INSERT INTO tfstate_versions (env, stack, version, serial, lineage, sha256, run_id, created_at, sealed)
		VALUES (?, 'app', 1, 4, 'lineage-1', 'sha', 'old-run', ?, ?)`, env, time.Now().UnixMilli(), []byte("sealed")); err != nil {
		x.t.Fatal(err)
	}
}

// apply applies plan id and returns the run once it ends.
func (x *tofuUI) apply(id string) server.RemoteRun {
	x.t.Helper()
	status, body := x.post("/v1/runs", map[string]any{"format": "writ.run-request/v1", "plan": id})
	if status != http.StatusAccepted {
		x.t.Fatalf("apply: %d %s", status, body)
	}
	var started server.RemoteRun
	if err := json.Unmarshal(body, &started); err != nil {
		x.t.Fatal(err)
	}
	var run server.RemoteRun
	x.wait("/v1/runs/"+started.Run.ID, "run", "applying", &run)
	return run
}

// driftCheck indexes app as one managed pet, and runs one drift check of
// it with rec as tofu's output: a second control plane on the same
// database, whose drift checks look at its start, plans app in each env
// at the head of demo's default branch. It returns once those checks
// ended.
func (x *tofuUI) driftCheck(rec tofuRecording) {
	x.t.Helper()
	ctx := context.Background()
	if _, err := x.store.ReplaceIndex(ctx, control.IndexWrite{Env: server.DevEnv, Stack: "app", Backend: control.BackendHTTP, Version: 1, At: time.Now(),
		Rows: []control.IndexRow{{Address: "random_pet.kept", Type: "random_pet", Provider: "registry.opentofu.org/hashicorp/random", ID: "kept-pet"}}}); err != nil {
		x.t.Fatal(err)
	}
	x.tofu.set(rec)
	cfg := *x.cfg
	cfg.DriftEvery = time.Hour
	srv, err := server.New(ctx, server.Options{Config: &cfg, Store: x.store, Tofu: x.tofu, DevToken: strings.Repeat("e", 40), DevUser: "checker", Version: "test"})
	if err != nil {
		x.t.Fatal(err)
	}
	defer srv.Close()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		st, _, err := x.store.DriftStacks(ctx, "", "app", 10, func(string, string) bool { return true })
		if err != nil {
			x.t.Fatal(err)
		}
		if len(st) > 0 && !slices.ContainsFunc(st, func(s control.DriftStack) bool { return s.Last == nil || s.Checking }) {
			return
		}
		if time.Now().After(deadline) {
			x.t.Fatalf("no drift check of app ended: %+v", st)
		}
	}
}

// page gets a page of the control UI, runs checkWords on it, and returns
// its body and its parsed document.
func (x *tofuUI) page(path string, names ...string) (string, *html.Node) {
	x.t.Helper()
	req, _ := http.NewRequest("GET", x.base+path, nil)
	served := x.traffic.page(req)
	resp, err := x.c.Do(req)
	if err != nil {
		x.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	body := string(b)
	if resp.StatusCode != http.StatusOK || resp.Request.URL.Path != strings.SplitN(path, "?", 2)[0] {
		x.t.Fatalf("GET %s: %d at %s\n%s", path, resp.StatusCode, resp.Request.URL.Path, body)
	}
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		x.t.Fatal(err)
	}
	checkWords(x.t, path, doc, served(), names, nil)
	return body, doc
}

// byID returns the element with id, or fails.
func byID(t *testing.T, doc *html.Node, id string) *html.Node {
	t.Helper()
	var found *html.Node
	each(doc, func(n *html.Node) {
		if v, ok := attr(n, "id"); ok && v == id {
			found = n
		}
	})
	if found == nil {
		t.Fatalf("the page has no element %q", id)
	}
	return found
}

// words is the visible text of n with its white space folded, and a
// space after each cell, item, and paragraph, as a reader hears them.
func words(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "td", "th", "dt", "dd", "li", "p", "caption", "h1", "h2", "h3", "h4", "summary":
				b.WriteByte(' ')
			}
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// An OpenTofu plan's page shows, from the masked document, each resource
// change by module and address with its actions, reason, replace_paths,
// import marker, and before and after values, the drift apart, and the
// outputs that change.
func TestTofuPlanReview(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	p := x.plan(second)
	_, doc := x.page("/ui/plans/" + p.Plan.ID)
	body := words(doc)
	for _, want := range []string{
		"Changes 5 + 2 to add ~ 0 to change - 0 to destroy -/+ 1 to replace 1 to forget 1 to import 1 unchanged",
		"Changed outside OpenTofu 1",
		"Outputs 2",
		"May apply dev",
		"OpenTofu 1.13.9",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q:\n%s", want, body)
		}
	}

	// The changes run by module, the root module first, then by address.
	root, inner := words(byID(t, doc, "h-module-0")), words(byID(t, doc, "h-module-1"))
	if root != "Root module 4" || inner != "Module module.inner 1" {
		t.Errorf("the module headings: %q, %q", root, inner)
	}
	var order []string
	each(doc, func(n *html.Node) {
		if v, ok := attr(n, "class"); ok && v == "change" {
			id, _ := attr(n, "id")
			order = append(order, id+" "+strings.Fields(words(n))[1])
		}
	})
	if got := strings.Join(order, ", "); got != "change-1 local_file.note, change-2 random_id.imported, change-3 random_pet.gone, change-4 random_pet.rotated, change-5 module.inner.random_pet.p, drift-1 local_file.note" {
		t.Errorf("the changes in order: %s", got)
	}

	for _, tc := range []struct {
		name, id string
		want     []string
	}{
		{"a replace with replace_paths", "change-4", []string{
			"-/+ random_pet.rotated replace sensitive value changes",
			"delete, then create · the provider cannot update it in place replace_because_cannot_update",
			`keepers {"secret":"(sensitive)"} {"secret":"(sensitive)"} forces replace sensitive value changes`,
			`id "`, "(known after apply)",
		}},
		{"a forget", "change-3", []string{
			"~ random_pet.gone forget delete",
			"the code no longer declares it delete_because_no_resource_config",
			"OpenTofu removes this object from the state and leaves the object itself in place.",
			"What OpenTofu stops managing",
		}},
		{"an import", "change-2", []string{
			"<- random_id.imported import create",
			"Imports p-9hUg.",
			"6 attributes stay the same",
			`b64_url "p-9hUg"`, "byte_length 4",
		}},
		{"a create in a module", "change-5", []string{"+ module.inner.random_pet.p create", `length 3`, "1 attribute known after apply", "id (known after apply)"}},
		{"drift", "drift-1", []string{
			"- local_file.note delete",
			"What changed",
			"content (sensitive)", `filename "./note.txt"`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := words(byID(t, doc, tc.id))
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("%s lacks %q:\n%s", tc.id, want, got)
				}
			}
		})
	}
	// A value the mask hid is marked as masked, apart from the values
	// around it.
	masked := 0
	each(byID(t, doc, "change-1"), func(n *html.Node) {
		if v, _ := attr(n, "class"); v == "val masked" {
			masked++
			if text(n) != "(sensitive)" {
				t.Errorf("a value marked masked reads %q", text(n))
			}
		}
	})
	if masked != 1 {
		t.Errorf("local_file.note marks %d values as masked, want its content", masked)
	}
	// A create lists the values it sets, and folds apart those known only
	// after apply.
	note := byID(t, doc, "change-1")
	for _, table := range everyOf(note, isTag("table")) {
		if words(first(table, isTag("caption"))) == "What changes" && strings.Contains(words(table), "known after apply") {
			t.Errorf("the values local_file.note sets list one known after apply:\n%s", words(table))
		}
	}
	if got := words(note); !strings.Contains(got, "7 attributes known after apply") {
		t.Errorf("local_file.note does not fold its values known after apply:\n%s", got)
	}
	outputs := words(up(byID(t, doc, "h-outputs"), isTag("section")))
	for _, want := range []string{`rotated ~ update "`, "(known after apply)", "secret ~ update (sensitive) (sensitive) sensitive value changes"} {
		if !strings.Contains(outputs, want) {
			t.Errorf("the outputs lack %q:\n%s", want, outputs)
		}
	}
}

// The dev control plane's access page lists its one team, the team its
// grant names.
func TestDevAccess(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	_, doc := x.page("/ui/access")
	if got := words(up(byID(t, doc, "h-teams"), isTag("section"))); !strings.Contains(got, "Teams 1") || !strings.Contains(got, "dev dev no claim: only the one user of writ serve --dev is in it") {
		t.Errorf("the teams of the dev control plane:\n%s", got)
	}
}

// The filters narrow an OpenTofu plan's changes by action and by risk.
func TestTofuPlanFilters(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	p := x.plan(second)
	for query, want := range map[string]string{
		"?action=forget": "random_pet.gone",
		"?risk=create":   "local_file.note random_id.imported module.inner.random_pet.p",
		"?risk=replace":  "random_pet.rotated",
	} {
		_, doc := x.page("/ui/plans/" + p.Plan.ID + query)
		var addrs []string
		each(doc, func(n *html.Node) {
			if v, ok := attr(n, "class"); ok && v == "change" {
				if id, _ := attr(n, "id"); strings.HasPrefix(id, "change-") {
					addrs = append(addrs, strings.Fields(words(n))[1])
				}
			}
		})
		if got := strings.Join(addrs, " "); got != want {
			t.Errorf("%s shows %s, want %s", query, got, want)
		}
	}
}

// A run that applied an OpenTofu plan shows its status, its plan, each
// resource's events, and its timing. A failed one shows the masked
// diagnostics. The run lists show both runs with their stack@env.
func TestTofuRunPages(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	p := x.plan(second)
	ok := x.apply(p.Plan.ID)
	if ok.Run.Status != "applied" {
		t.Fatalf("run %+v: %s", ok.Run, ok.Text)
	}
	_, doc := x.page("/ui/runs/" + ok.Run.ID)
	body := words(doc)
	for _, want := range []string{
		"Run " + ok.Run.ID[:8] + " applied",
		"app in dev · plan " + p.Plan.ID[:8] + " · applied by tester",
		"Plan " + p.Plan.ID,
		"Applied by tester",
		"Resources 4 + 3 added ~ 0 changed - 1 destroyed 1 imported",
		"random_pet.rotated delete complete 0 s",
		"local_file.note create complete 0 s",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the applied run's page lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Diagnostics") || strings.Contains(body, "an OpenTofu stack") {
		t.Errorf("the applied run's page shows a failure or a stack row:\n%s", body)
	}

	p3 := x.plan(third)
	failed := x.apply(p3.Plan.ID)
	if failed.Run.Status != "failed" {
		t.Fatalf("run %+v: %s", failed.Run, failed.Text)
	}
	_, doc = x.page("/ui/runs/" + failed.Run.ID)
	body = words(doc)
	for _, want := range []string{
		"Run " + failed.Run.ID[:8] + " failed",
		"0 done, 1 failed, 0 not started",
		"Retry Plans the default branch from the current state.",
		"Diagnostics 2",
		"error tofu-error tofu apply exited with code 1",
		"error tofu-error main.tf:23:32: Create local file error",
		"Resources 1",
		"local_file.broken create errored 0 s",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the failed run's page lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "is a directory") {
		t.Errorf("the failed run's page shows a diagnostic's detail:\n%s", body)
	}
	// The failed pill and the diagnostics card say the run failed; no
	// banner repeats it.
	if got := words(first(doc, isTag("h1"))); !strings.Contains(got, "failed") || first(first(doc, isTag("h1")), classed("status-failed")) == nil {
		t.Errorf("the failed run's title has no failed pill: %s", got)
	}
	if sec := first(doc, labelledBy("h-diagnostics")); sec == nil || !hasClass(sec, "card") || first(sec, classed("diags")) == nil {
		t.Errorf("the failed run's page has no diagnostics card")
	}
	if first(doc, classed("note-error")) != nil || strings.Contains(body, "The apply failed") {
		t.Errorf("the failed run's page repeats the failure in a banner:\n%s", body)
	}

	// /ui/runs filters by partial stack name so it keeps the Stack column;
	// a stack page's Runs tab lists one stack and leaves the Stack column out.
	for _, c := range []struct {
		path, stack string
	}{
		{"/ui/runs", " app"},
		{"/ui/runs?env=dev&stack=app", " app"},
		{"/ui/stack?stack=app&env=dev&view=runs", ""},
	} {
		_, doc := x.page(c.path)
		body := words(doc)
		for _, want := range []string{"failed " + failed.Run.ID[:8] + c.stack + " " + p3.Plan.ID[:8] + " tester", "applied " + ok.Run.ID[:8] + c.stack + " " + p.Plan.ID[:8] + " tester"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q:\n%s", c.path, want, body)
			}
		}
	}
	_, doc = x.page("/ui/plans?env=dev")
	if body := words(doc); !strings.Contains(body, p3.Plan.ID[:8]+" app") {
		t.Errorf("the plans list of dev lacks the OpenTofu plan with its stack:\n%s", body)
	}
}

// The overview lists each OpenTofu stack with its drift, and an OpenTofu
// stack's page shows its drift check, each changed resource with what
// found it, its action, and the attributes that change, and its
// resources from the state index.
func TestTofuDriftPages(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	x.driftCheck(second)
	_, doc := x.page("/ui/")
	if got := words(byID(t, doc, "tofu-stacks")); !strings.Contains(got, "app dev http 1 drifted 1 outside, 5 in code") {
		t.Errorf("the overview's OpenTofu stacks: %s", got)
	}
	body, doc := x.page("/ui/stack?stack=app&env=dev&view=drift")
	facts := words(byID(t, doc, "drift-facts"))
	for _, want := range []string{"Status drifted", "Commit " + x.commit[:8] + " of demo", ", never applied", "Drifted since"} {
		if !strings.Contains(facts, want) {
			t.Errorf("the stack's drift lacks %q: %s", want, facts)
		}
	}
	if got := words(first(doc, labelledBy("h-drift"))); !strings.Contains(got, "Changes 6 1 changed outside OpenTofu, 5 that the code would change") {
		t.Errorf("the stack's drift head: %s", got)
	}
	changes := words(byID(t, doc, "drift-changes"))
	for _, want := range []string{
		"local_file.note changed outside OpenTofu - delete",
		"local_file.note in the code + create",
		"random_id.imported in the code <- import",
		"random_pet.gone in the code ~ forget",
		"random_pet.rotated in the code -/+ replace id, keepers",
		"module.inner.random_pet.p in the code + create",
	} {
		if !strings.Contains(changes, want) {
			t.Errorf("the stack's drift changes lack %q: %s", want, changes)
		}
	}
	if strings.Contains(changes, "none") {
		t.Errorf("a change with no attributes says none: %s", changes)
	}
	if got := words(byID(t, doc, "main")); !strings.Contains(got, "Drift 6") {
		t.Errorf("the drift tab does not count the changes: %s", got)
	}
	_, doc = x.page("/ui/stack?stack=app&env=dev")
	if got := words(byID(t, doc, "index-rows")); !strings.Contains(got, "random_pet.kept Pet kept-pet Address random_pet.kept Provider hashicorp/random ID kept-pet") {
		t.Errorf("the stack's resources: %s", got)
	}
	if first(doc, func(n *html.Node) bool { id, _ := attr(n, "id"); return id == "drift-facts" }) != nil {
		t.Error("the resources view repeats the drift facts")
	}
	if strings.Contains(body, "writ serve has no state for") {
		t.Errorf("the OpenTofu stack's page reads Writ state:\n%s", body)
	}
	_, _, js := visit(t, x.c, "GET", x.base+"/ui/stack?stack=app&env=dev&as=json", nil)
	if !strings.Contains(js, `"format":"writ.state-index/v0"`) {
		t.Errorf("the stack page's main document is not its state index: %s", js)
	}
}

// A stack's Runs view lists its runs without a Stack column: each row is
// of the stack of the page.
func TestTofuStackRuns(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	p := x.plan(second)
	ok := x.apply(p.Plan.ID)
	if ok.Run.Status != "applied" {
		t.Fatalf("run %+v: %s", ok.Run, ok.Text)
	}
	_, doc := x.page("/ui/stack?stack=app&env=dev&view=runs")
	if got := words(first(doc, isTag("tbody"))); !strings.HasPrefix(got, "applied "+ok.Run.ID[:8]+" "+p.Plan.ID[:8]+" tester") {
		t.Errorf("the stack's runs: %s", got)
	}
	if got := words(first(doc, isTag("thead"))); got != "Status Run Plan Applied by Started Took" {
		t.Errorf("the stack's runs table has the columns %s", got)
	}
}

// A stack with a state that writ serve has not indexed, such as one with
// no secret set, is on the overview, and the page it links answers with
// the stack's drift record and says the index is not built yet. No link
// of the overview answers 404.
func TestTofuStackWithoutIndex(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	x.noSecretSet(server.DevEnv)
	path := "/ui/stack?env=" + server.DevEnv + "&stack=app"
	_, home := x.page("/ui/")
	if got := words(byID(t, home, "tofu-stacks")); !strings.Contains(got, "app "+server.DevEnv+" http 0") {
		t.Fatalf("the overview's stacks: %s", got)
	}
	var links []string
	each(home, func(n *html.Node) {
		if h, _ := attr(n, "href"); n.Data == "a" && strings.HasPrefix(h, "/ui/") && !slices.Contains(links, h) {
			links = append(links, h)
		}
	})
	if !slices.Contains(links, path) {
		t.Fatalf("the overview links no %s: %q", path, links)
	}
	for _, link := range links {
		if status, at, _ := visit(t, x.c, "GET", x.base+link, nil); status != http.StatusOK {
			t.Errorf("the overview links %s, which answers %d at %s", link, status, at)
		}
	}
	_, doc := x.page(path)
	if got := classTexts(byID(t, doc, "main"), "stamp-none"); !slices.Equal(got, []string{"not checked"}) {
		t.Errorf("the stack header has pills %q", got)
	}
	t.Run("state without an index", func(t *testing.T) {
		if got := words(byID(t, doc, "no-index")); got != ui.Nones["unindexed"] {
			t.Errorf("the stack's resources: %s", got)
		}
	})
	t.Run("indexed state without resources", func(t *testing.T) {
		ok, err := x.store.ReplaceIndex(context.Background(), control.IndexWrite{
			Env: server.DevEnv, Stack: "app", Backend: control.BackendHTTP, Version: 1, At: time.Now(),
		})
		if err != nil || !ok {
			t.Fatalf("write the empty state index: %v, %v", ok, err)
		}
		_, doc := x.page(path)
		if got := folded(first(byID(t, doc, "main"), classed("empty"))); got != ui.Nones["no-resource"] {
			t.Errorf("the stack's resources: %q, want %q", got, ui.Nones["no-resource"])
		}
	})
	if _, drift := x.page(path + "&view=drift"); !strings.Contains(words(byID(t, drift, "main")), ui.Nones["unchecked"]) {
		t.Errorf("the stack's drift: %s", words(byID(t, drift, "main")))
	}
}

// A state version with no secret set, as one written before writ serve
// kept them, makes a plan of its stack fail and its drift check find
// drift unknown. The plan and stack pages show the command to adopt it.
func TestTofuAdoptHint(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	x.noSecretSet(server.DevEnv)
	want := "writ state adopt app --env " + server.DevEnv + " --version 1 --reason \"record existing state\""
	p := x.planEnded(second, server.DevEnv)
	if p.Plan.Status != "failed" {
		t.Fatalf("the plan of a state with no secret set: %+v\n%s", p.Plan, p.Text)
	}
	_, list := x.page("/ui/plans?env=" + server.DevEnv)
	if got := classTexts(byID(t, list, "main"), "c-wide"); !slices.Equal(got, []string{""}) {
		t.Errorf("Changes for the plan that failed before producing a plan: %q, want a blank cell", got)
	}
	_, doc := x.page("/ui/plans/" + p.Plan.Ref)
	if got := words(byID(t, doc, "adopt")); !strings.Contains(got, "Secrets without a sensitive mark can appear in later plans.") || !strings.HasSuffix(got, want) {
		t.Errorf("the plan's page: %s", got)
	}
	// The note words the failure, so the diagnostic beside it is one
	// short line; the plan's document keeps the whole message.
	const why = "a person with adopt on app@" + server.DevEnv + " can seal a set for it"
	if !strings.Contains(string(p.Document), why) {
		t.Errorf("the plan's document lacks %q: %s", why, p.Document)
	}
	if got := words(up(byID(t, doc, "h-diags"), isTag("section"))); strings.Contains(got, why) || strings.Contains(got, "keeps no detail") || !strings.Contains(got, "No secret set for the state this plan read") {
		t.Errorf("the plan's diagnostics repeat the note: %s", got)
	}

	x.driftCheck(second)
	_, doc = x.page("/ui/stack?stack=app&env=" + server.DevEnv + "&view=drift")
	if got := words(byID(t, doc, "drift-facts")); !strings.Contains(got, "Status failed") {
		t.Errorf("the stack's drift: %s", got)
	}
	if got := words(byID(t, doc, "adopt")); !strings.HasSuffix(got, want) {
		t.Errorf("the stack's page: %s", got)
	}
}

// A run's page shows its log while the run applies: the events OpenTofu
// wrote so far, masked, in a block its script follows through
// /ui/runs/{run}/log, which a browser with no script reloads instead.
// Once the run ends the page keeps the whole log and follows nothing.
func TestTofuRunLogFollows(t *testing.T) {
	t.Parallel()
	x := newTofuUI(t)
	p := x.plan(second)
	hold := make(chan struct{})
	defer func() {
		select {
		case <-hold:
		default:
			close(hold)
		}
	}()
	x.tofu.mu.Lock()
	x.tofu.hold = hold
	x.tofu.mu.Unlock()
	status, body := x.post("/v1/runs", map[string]any{"format": "writ.run-request/v1", "plan": p.Plan.ID})
	var started server.RemoteRun
	if err := json.Unmarshal(body, &started); status != http.StatusAccepted || err != nil || started.Run == nil {
		t.Fatalf("apply: %d %s", status, body)
	}
	id := started.Run.ID
	readLog := func(query string) server.RunLog {
		t.Helper()
		status, _, body := visit(t, x.c, "GET", x.base+"/ui/runs/"+id+"/log"+query, nil)
		var log server.RunLog
		if err := json.Unmarshal([]byte(body), &log); status != http.StatusOK || err != nil || log.Run != id {
			t.Fatalf("the log of run %s%s: %d %s", id, query, status, body)
		}
		return log
	}
	// The route holds its answer until OpenTofu wrote a line.
	live := readLog("")
	if live.Status != "applying" || len(live.Lines) == 0 || live.Next != len(live.Lines) {
		t.Fatalf("the log of the run that applies: %+v", live)
	}
	page, doc := x.page("/ui/runs/" + id)
	pre := first(doc, func(n *html.Node) bool { got, _ := attr(n, "id"); return got == "run-log" })
	if pre == nil {
		t.Fatalf("the page of the run that applies shows no log:\n%s", words(doc))
	}
	if log := up(pre, isTag("details")); log == nil || !hasAttr(log, "open") {
		t.Error("the run's log must start open")
	}
	_, overview := x.page("/ui/")
	section := first(overview, labelledBy("h-applying"))
	row := first(section, classed("row"))
	if row == nil {
		t.Fatal("the overview is missing the applying run")
	}
	href, _ := attr(row, "href")
	at := first(row, isTag("time"))
	if at == nil {
		t.Fatal("the applying row has no start time")
	}
	date, _ := attr(at, "datetime")
	if href != "/ui/runs/"+id || date != started.Run.StartedAt || date == "" {
		t.Errorf("applying row links to %q and dates from %q, want run %s started at %s", href, date, id, started.Run.StartedAt)
	}
	if follow, _ := attr(pre, "data-follow"); follow != "/ui/runs/"+id+"/log" {
		t.Errorf("the log follows %q", follow)
	}
	// The page can pick up more lines than the earlier log request.
	pageLines := strings.Split(strings.TrimSpace(text(pre)), "\n")
	if len(pageLines) < len(live.Lines) || !slices.Equal(pageLines[:len(live.Lines)], live.Lines) {
		t.Errorf("the page's log: %q, want it to begin with %q", pageLines, live.Lines)
	}
	if next, _ := attr(pre, "data-next"); next != strconv.Itoa(len(pageLines)) {
		t.Errorf("the log follows from line %q, want %d", next, len(pageLines))
	}
	for _, want := range []string{`<noscript><meta http-equiv="refresh" content="5"></noscript>`, "follows the run", "as OpenTofu writes it"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page of the run that applies lacks %q", want)
		}
	}
	if strings.Contains(page, "reloads every") {
		t.Error("the page of a run its script follows says it reloads")
	}

	close(hold)
	var run server.RemoteRun
	x.wait("/v1/runs/"+id, "run", "applying", &run)
	kept := readLog("")
	if kept.Status != "applied" || len(kept.Lines) <= len(pageLines) || !slices.Equal(kept.Lines[:len(pageLines)], pageLines) {
		t.Fatalf("the log the run keeps: %+v, want it to begin with %q", kept, pageLines)
	}
	if rest := readLog("?after=" + strconv.Itoa(len(pageLines))); !slices.Equal(rest.Lines, kept.Lines[len(pageLines):]) {
		t.Errorf("the log past line %d: %q, want %q", len(pageLines), rest.Lines, kept.Lines[len(pageLines):])
	}
	page, doc = x.page("/ui/runs/" + id)
	pre = first(doc, func(n *html.Node) bool { got, _ := attr(n, "id"); return got == "run-log" })
	if pre == nil || hasAttr(pre, "data-follow") {
		t.Fatalf("the page of the run that ended follows its log, or shows none:\n%s", words(doc))
	}
	if got := strings.Split(strings.TrimSpace(text(pre)), "\n"); !slices.Equal(got, kept.Lines) {
		t.Errorf("the ended run's log: %q, want %q", got, kept.Lines)
	}
	if strings.Contains(page, "http-equiv") {
		t.Error("the page of a run that ended reloads")
	}
	for _, c := range []string{canaryFirst, canarySecond} {
		if strings.Contains(strings.Join(kept.Lines, "\n"), c) {
			t.Errorf("the run's log holds %s", c)
		}
	}
}
