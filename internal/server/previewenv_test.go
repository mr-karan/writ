package server_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

const (
	nomadToken = "canary-nomad-token-3f9a"
	noRefresh  = "No refresh: env prod sets merge_request_plans with provider_env = {} and refresh = false"
	emptyBlock = "merge_request_plans {\n    provider_env = {}\n    refresh = false\n  }"
)

// previewVars declares the variables of previewEnvFixture's provider_env
// in app: extra, a string with no default; note, of no type; region, a
// string with a default; and replicas, a number. TF_VAR_undeclared names
// no variable.
const previewVars = `variable "extra" {
  type = string
}

variable "note" {}

variable "region" {
  type    = string
  default = "eu-west-1"
}

variable "replicas" {
  type = number
}
`

// withheld is what a withheld preview of app gets of previewEnvFixture's
// provider_env: "" for the variables with no default that take a string.
var withheld = []string{"TF_VAR_extra=", "TF_VAR_note="}

// previewFiles is tofuFiles with previewVars in app.
func previewFiles() map[string]forgetest.File {
	files := tofuFiles()
	files["infra/app/vars.tf"] = forgetest.File{Content: previewVars}
	return files
}

// withFiles is previewFiles with more added.
func withFiles(more map[string]string) map[string]forgetest.File {
	files := previewFiles()
	for name, text := range more {
		files[name] = forgetest.File{Content: text}
	}
	return files
}

// canaryPlan is the stand-in's plan with the values of TF_VAR_extra and
// NOMAD_TOKEN in an output no mark covers and in a warning, so a mask
// that did not learn them would keep them.
func canaryPlan() (tofu.Plan, error) {
	js := strings.Replace(tofuPlanJSON, `"after":"`+tofuEnvSecret+`"`, `"after":"`+tofuEnvSecret+` `+nomadToken+`"`, 1)
	return tofu.Plan{File: []byte("saved"), JSON: []byte(js),
		Log: []byte(`{"type":"diagnostic","diagnostic":{"severity":"warning","summary":"Deprecated","detail":"uses ` + tofuEnvSecret + ` and ` + nomadToken + `"}}` + "\n")}, nil
}

// withholdPreviews restricts merge request plans in env prod to no
// provider_env and no refresh.
func withholdPreviews(o *server.Options) {
	e := o.Config.Envs["prod"]
	e.MergeRequestPlans = &server.MergeRequestPlans{ProviderEnv: map[string]string{}, Refresh: false}
	o.Config.Envs["prod"] = e
}

// previewEnvFixture is tofuFixture whose env prod's provider_env has
// NOMAD_TOKEN and more TF_VAR_ variables beside TF_VAR_extra, and the
// line setting, when not "", in its env block. Main holds previewFiles.
func previewEnvFixture(t *testing.T, runner *fakeTofu, setting string) *fixture {
	t.Helper()
	dir := t.TempDir()
	file := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	more := fmt.Sprintf("NOMAD_TOKEN = %q, TF_VAR_note = %q, TF_VAR_region = %q, TF_VAR_replicas = %q, TF_VAR_undeclared = %q, ",
		file("nomad_token", nomadToken), file("note", "a note"), file("region", "ap-south-1"), file("replicas", "3"), file("undeclared", "x"))
	forge := withForge(t, "")
	f := tofuFixtureEdit(t, runner, `provider_uids = "61000-61063"`+"\n", func(text string) string {
		text = strings.Replace(text, "provider_env = { ", "provider_env = { "+more, 1)
		if setting != "" {
			text = strings.Replace(text, "  provider_env = {", "  "+setting+"\n  provider_env = {", 1)
		}
		return forge(text)
	})
	f.gitlab.Commit(4242, "main", previewFiles())
	if r := f.do("POST", "/v1/repos", admin(f), repoRequest(nil)); r.status != http.StatusCreated {
		t.Fatalf("add: %d %s", r.status, r.body)
	}
	return f
}

// checkRun holds the one plan of runner to the provider_env of a
// withheld preview, or to the env's full provider_env and a refresh.
func checkRun(t *testing.T, runner *fakeTofu, withheldRun bool) {
	t.Helper()
	runner.mu.Lock()
	stacks := slices.Clone(runner.stacks)
	runner.mu.Unlock()
	if len(stacks) != 1 {
		t.Fatalf("%d runs, want 1", len(stacks))
	}
	s := stacks[0]
	if withheldRun {
		if !slices.Equal(s.Creds, withheld) || !s.NoRefresh {
			t.Fatalf("the preview's credentials %q and no-refresh %v; want %q and -refresh=false", s.Creds, s.NoRefresh, withheld)
		}
	} else if envValue(s.Creds, "TF_VAR_extra") != tofuEnvSecret || envValue(s.Creds, "NOMAD_TOKEN") != nomadToken || envValue(s.Creds, "TF_VAR_replicas") != "3" || s.NoRefresh {
		t.Fatalf("the plan's credentials %q and no-refresh %v; want the env's provider_env and a refresh", s.Creds, s.NoRefresh)
	}
	for _, kv := range s.Env {
		if strings.HasPrefix(kv, "NOMAD_TOKEN=") || strings.HasPrefix(kv, "TF_VAR_") {
			t.Fatalf("the run's environment holds %s, which only its credentials may", kv)
		}
	}
}

// checkPlan holds the plan's text, its document's no_refresh, and the
// mask: neither provider_env value the stand-in printed is served.
func checkPlan(t *testing.T, f *fixture, p server.RemotePlan, tok string, withheldRun bool, why string) {
	t.Helper()
	if got := strings.Contains(p.Text, noRefresh); got != withheldRun {
		t.Errorf("the plan's text says it ran without refresh: %v, want %v\n%s", got, withheldRun, p.Text)
	}
	if why != "" && !strings.Contains(p.Text, why) {
		t.Errorf("the plan's text lacks %q:\n%s", why, p.Text)
	}
	got := f.do("GET", "/v1/plans/"+p.Plan.Ref, tok, nil)
	var doc struct {
		Plan map[string]any `json:"plan"`
	}
	if got.status != http.StatusOK || json.Unmarshal(got.body, &doc) != nil {
		t.Fatalf("GET the plan: %d %s", got.status, got.body)
	}
	if v, _ := doc.Plan["no_refresh"].(bool); v != withheldRun {
		t.Errorf("the plan's no_refresh is %v, want %v", doc.Plan["no_refresh"], withheldRun)
	}
	if !strings.Contains(string(got.body), "(sensitive)") {
		t.Fatalf("the served plan has no masked value:\n%s", got.body)
	}
	for _, secret := range []string{tofuEnvSecret, nomadToken} {
		if strings.Contains(string(got.body), secret) || strings.Contains(p.Text, secret) {
			t.Errorf("the plan holds %s, which its mask must know even when the run had none of it:\n%s", secret, got.body)
		}
	}
}

// An env with preview_provider_env = false gives a merge request job's
// plan of a branch, which can only end as a preview, none of its
// provider_env: "" for each TF_VAR_ variable the stack needs as a string,
// and nothing else. tofu plans it with -refresh=false. Its mask still
// knows the values, and the plan says it ran so. A plan of the default
// branch's head gets them and refreshes, and an env that leaves the
// setting out, or sets it true, gives both plans them. The job takes the
// merge gate, or skips it.
func TestPreviewProviderEnv(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, setting, branch string
		skipGate              bool
		status                string
		withheld              bool
	}{
		{"withheld preview", emptyBlock, "add-cert", false, "preview", true},
		{"withheld preview that skips the merge gate", emptyBlock, "add-cert", true, "preview", true},
		{"withheld env, default branch", emptyBlock, "main", false, "ready", false},
		{"legacy preview_provider_env = false", "preview_provider_env = false", "add-cert", false, "preview", true},
		{"unset, preview", "", "add-cert", false, "preview", false},
		{"unset, default branch", "", "main", false, "ready", false},
		{"legacy true, preview", "preview_provider_env = true", "add-cert", false, "preview", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeTofu{plan: canaryPlan}
			f := previewEnvFixture(t, runner, tc.setting)
			var p server.RemotePlan
			var tok string
			if tc.skipGate {
				sha := f.gitlab.Commit(4242, tc.branch, withFiles(map[string]string{"infra/app/branch.tf": "# the merge request's change\n"}))
				tok = f.token(map[string]any{"sha": sha, "ref_path": "refs/heads/" + tc.branch})
				r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
					delete(m, "bundle")
					m["source"], m["stacks"], m["skip_merge_gate"] = map[string]any{}, []string{"app"}, true
				}))
				if r.status != http.StatusAccepted {
					t.Fatalf("plan: %d %s", r.status, r.body)
				}
				p = f.waitPlan(tok, r.doc["plan"].(map[string]any)["ref"].(string))
			} else {
				p, tok = f.planCommit(previewFiles(), tc.branch)
			}
			if p.Plan.Status != tc.status {
				t.Fatalf("plan of %s: %s, want %s\n%s", tc.branch, p.Plan.Status, tc.status, p.Text)
			}
			checkRun(t, runner, tc.withheld)
			checkPlan(t, f, p, tok, tc.withheld, "")
		})
	}
}

// A person's plan of an older commit of the default branch, which the
// branch's ref check passes, gets the env's provider_env only when its
// stack sources are those at the branch's head: a commit whose code main
// reverted since runs as a withheld preview, and never applies.
func TestPreviewProviderEnvOlderCommit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		older, head map[string]string
		status      string
		withheld    bool
		why         string
	}{
		{"sources reverted since", map[string]string{"infra/app/read.tf": "# reads the token\n"}, nil, "preview", true,
			"and stack app's sources at this commit differ from the default branch's head"},
		{"sources as at the head", map[string]string{"README.md": "one\n"}, map[string]string{"README.md": "two\n"}, "ready", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeTofu{plan: canaryPlan}
			f := previewEnvFixture(t, runner, emptyBlock)
			older := f.gitlab.Commit(4242, "main", withFiles(tc.older))
			f.gitlab.Commit(4242, "main", withFiles(tc.head))
			person := f.person("3003", "infra_mr")
			r := f.do("POST", "/v1/plans", person, planRequest(func(m map[string]any) {
				delete(m, "bundle")
				delete(m, "hints")
				m["source"], m["stacks"] = map[string]any{"repo": "infra", "commit": older, "ref": "refs/heads/main"}, []string{"app"}
			}))
			if r.status != http.StatusAccepted {
				t.Fatalf("plan: %d %s", r.status, r.body)
			}
			p := f.waitPlan(person, r.doc["plan"].(map[string]any)["ref"].(string))
			if p.Plan.Status != tc.status || p.Plan.Source.Ref != "refs/heads/main" || p.Plan.Source.Commit != older {
				t.Fatalf("plan of %s on main: %s of %+v, want %s\n%s", older, p.Plan.Status, p.Plan.Source, tc.status, p.Text)
			}
			checkRun(t, runner, tc.withheld)
			checkPlan(t, f, p, person, tc.withheld, tc.why)
			if tc.withheld {
				if rr := f.do("POST", "/v1/runs", f.person("2002", "infra_mr"), runRequest(runPlanID(p.Plan.ID))); rr.status == http.StatusAccepted {
					t.Fatalf("an apply of the withheld preview began: %s", rr.body)
				}
			}
		})
	}
}

// A GitHub Actions job's plan of a pull request is a withheld preview, and
// a push to the default branch keeps the env's provider_env.
func TestPreviewProviderEnvGitHub(t *testing.T) {
	t.Parallel()
	ghe := oidctest.New(t)
	issuer := ghe.ServeAt("/_services/token")
	gh := forgetest.GitHubHandler(githubToken)
	gh.URL = ghe.URL
	ghe.Mount("/api/v3/", gh)
	dir := t.TempDir()
	ca, tokenFile := filepath.Join(dir, "ghe.pem"), filepath.Join(dir, "github_read")
	if err := os.WriteFile(ca, ghe.CAPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenFile, []byte(githubToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := planFixture(t, withForge(t, fmt.Sprintf(`
issuer "ghe" {
  kind = "github-actions"
  identity = "ghe"
  url = %q
  ca_file = %q
}

forge "ghe" {
  kind = "github"
  url = %q
  read_token_file = %q
  ca_file = %q
}

team "web_ci" {
  issuer = "ghe"
  match = { repository_owner_id = ["65"] }
}

grant {
  teams = ["web_ci"]
  stacks = ["web/*"]
  envs = ["prod"]
  can = ["read", "plan"]
}
`, issuer, ca, ghe.URL, tokenFile, ca)), withholdPreviews)
	gh.AddProject(777001, "acme/web", "main")
	files := infraFiles()
	files["infra/network/vars.tf"] = forgetest.File{Content: "variable \"extra\" {\n  type = string\n}\n"}
	head := gh.Commit(777001, "main", files)
	add := repoRequest(func(m map[string]any) {
		m["name"], m["forge"], m["project"], m["prefix"] = "web", "ghe", "acme/web", "web/"
	})
	if r := f.do("POST", "/v1/repos", admin(f), add); r.status != http.StatusCreated {
		t.Fatalf("add: %d %s", r.status, r.body)
	}
	pull := maps.Clone(files)
	pull["infra/network/main.tf"] = forgetest.File{Content: files["infra/network/main.tf"].Content + "resource \"random_pet\" \"pet2\" {}\n"}
	merge := gh.Commit(777001, "refs/pull/42/merge", pull)
	gh.AddPull(777001, 42, 777001)
	for _, tc := range []struct {
		name, sha, ref, event string
		withheld              bool
	}{
		{"a pull request", merge, "refs/pull/42/merge", "pull_request", true},
		{"a push to main", head, "refs/heads/main", "push", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := oidctest.GitHubJob(issuer, audience, time.Now())
			c["repository_id"], c["repository"], c["sha"], c["ref"], c["event_name"] = "777001", "acme/web", tc.sha, tc.ref, tc.event
			tok := oidctest.Sign(ghe.Keys()[0], c)
			n := len(f.tofu.stacks)
			r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
				m["stacks"], m["source"] = []string{"web/network"}, map[string]any{}
			}))
			if r.status != http.StatusAccepted {
				t.Fatalf("plan: %d %s", r.status, r.body)
			}
			p := f.waitPlan(tok, r.doc["plan"].(map[string]any)["ref"].(string))
			f.tofu.mu.Lock()
			s := f.tofu.stacks[n]
			f.tofu.mu.Unlock()
			if tc.withheld {
				if p.Plan.Status != "preview" || !slices.Equal(s.Creds, []string{"TF_VAR_extra="}) || !s.NoRefresh || !strings.Contains(p.Text, noRefresh) {
					t.Fatalf("plan %s with credentials %q and no-refresh %v, want a withheld preview\n%s", p.Plan.Status, s.Creds, s.NoRefresh, p.Text)
				}
			} else if envValue(s.Creds, "TF_VAR_extra") != tofuEnvSecret || s.NoRefresh || strings.Contains(p.Text, noRefresh) {
				t.Fatalf("plan %s with credentials %q and no-refresh %v, want the env's provider_env\n%s", p.Plan.Status, s.Creds, s.NoRefresh, p.Text)
			}
		})
	}
}

// A withheld preview that OpenTofu refuses says why it may have failed and
// names the setting: an import block reads its object, and a data source
// may need the env's provider_env.
func TestPreviewProviderEnvRefused(t *testing.T) {
	t.Parallel()
	const importBlock = "import {\n  to = random_pet.p\n  id = \"keen-mole\"\n}\n"
	step := &tofu.StepError{Step: "plan", Code: 1, Stdout: []byte(`{"type":"diagnostic","diagnostic":{"severity":"error","summary":"Unauthorized"}}` + "\n")}
	for _, tc := range []struct {
		name    string
		imports bool
		want    string
	}{
		{"an import block", true, "warning: env prod sets merge_request_plans with provider_env = {} and refresh = false, so this plan ran without the environment's provider_env. " +
			"It may have failed because an import block reads the object it imports, which needs those credentials. The default branch's plan has them and imports the object once the change merges.\n"},
		{"no import block", false, "warning: env prod sets merge_request_plans with provider_env = {} and refresh = false, so this plan ran with -refresh=false and without the environment's provider_env. " +
			"It may have failed because a data source needs those credentials. The default branch's plan has them.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeTofu{plan: func() (tofu.Plan, error) { return tofu.Plan{}, step }}
			f := previewEnvFixture(t, runner, emptyBlock)
			files := previewFiles()
			if tc.imports {
				files["infra/app/imports.tf"] = forgetest.File{Content: importBlock}
			}
			p, _ := f.planCommit(files, "import-pet")
			if p.Plan.Status != "refused" {
				t.Fatalf("plan %s:\n%s", p.Plan.Status, p.Text)
			}
			if !strings.Contains(p.Text, "error: Unauthorized\n") || !strings.Contains(p.Text, tc.want) {
				t.Fatalf("the refused plan's text lacks OpenTofu's error or %q:\n%s", tc.want, p.Text)
			}
			if !strings.Contains(string(p.Document), "merge_request_plans with provider_env = {} and refresh = false") {
				t.Fatalf("the refused plan's document lacks the setting:\n%s", p.Document)
			}
		})
	}
	t.Run("default branch", func(t *testing.T) {
		runner := &fakeTofu{plan: func() (tofu.Plan, error) { return tofu.Plan{}, step }}
		f := previewEnvFixture(t, runner, emptyBlock)
		files := previewFiles()
		files["infra/app/imports.tf"] = forgetest.File{Content: importBlock}
		p, _ := f.planCommit(files, "main")
		if p.Plan.Status != "refused" || strings.Contains(p.Text, "merge_request_plans") {
			t.Fatalf("a refused plan of the default branch, which had the env's provider_env, names the setting:\n%s", p.Text)
		}
	})
}

// GET /v1/config shows each env's merge_request_plans setting without file paths.
func TestConfigPreviewProviderEnv(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, setting, want string }{
		{"default", "", `{"name":"prod"}`},
		{"empty no refresh", emptyBlock, `{"name":"prod","merge_request_plans":{"provider_env":[],"refresh":false}}`},
		{"read-only token", readSetting(t), `{"name":"prod","merge_request_plans":{"provider_env":["NOMAD_TOKEN","TF_VAR_region"],"refresh":true}}`},
		{"subset no refresh", valuesCase(t).setting, `{"name":"prod","merge_request_plans":{"provider_env":["TF_VAR_note"],"refresh":false}}`},
		{"legacy false", "preview_provider_env = false", `{"name":"prod","merge_request_plans":{"provider_env":[],"refresh":false}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := previewEnvFixture(t, &fakeTofu{}, tc.setting)
			r := f.do("GET", "/v1/config", admin(f), nil)
			var doc server.ConfigDoc
			if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil {
				t.Fatalf("GET /v1/config: %d %s", r.status, r.body)
			}
			if !strings.Contains(string(r.body), tc.want) || strings.Contains(string(r.body), "nomad_read") {
				t.Fatalf("GET /v1/config of an env with %q:\n%s\nwant %s", tc.setting, r.body, tc.want)
			}
		})
	}
}

// personPlan plans app at commit of main as carol, as a person may name
// an older commit of the default branch.
func personPlan(t *testing.T, f *fixture, commit string) server.RemotePlan {
	t.Helper()
	person := f.person("3003", "infra_mr")
	r := f.do("POST", "/v1/plans", person, planRequest(func(m map[string]any) {
		delete(m, "bundle")
		delete(m, "hints")
		m["source"], m["stacks"] = map[string]any{"repo": "infra", "commit": commit, "ref": "refs/heads/main"}, []string{"app"}
	}))
	if r.status != http.StatusAccepted {
		t.Fatalf("plan: %d %s", r.status, r.body)
	}
	return f.waitPlan(person, r.doc["plan"].(map[string]any)["ref"].(string))
}

// A plan of the default branch whose head Writ can't read, or whose
// stack sources it can't read at the head, is a withheld preview that
// says so.
func TestPreviewProviderEnvUnreadHead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// fail is what the reads that fail hold: the head's branch, or,
		// when "", the head's commit.
		fail string
		why  string
	}{
		{"the head", "/repository/branches/main", "and Writ could not read the default branch's head"},
		{"the stack at the head", "", "and Writ could not read stack app at the default branch's head"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeTofu{plan: canaryPlan}
			f := previewEnvFixture(t, runner, emptyBlock)
			older := f.gitlab.Commit(4242, "main", withFiles(map[string]string{"README.md": "one\n"}))
			head := f.gitlab.Commit(4242, "main", withFiles(map[string]string{"README.md": "two\n"}))
			fail := cmpOr(tc.fail, head)
			f.gitlab.FailReads(fail, http.StatusForbidden)
			p := personPlan(t, f, older)
			f.gitlab.FailReads("", 0)
			if p.Plan.Status != "preview" {
				t.Fatalf("plan %s, want preview\n%s", p.Plan.Status, p.Text)
			}
			checkRun(t, runner, true)
			checkPlan(t, f, p, f.person("3003", "infra_mr"), true, tc.why)
		})
	}
}

// cmpOr is the first of a and b that is not "".
func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// A drift check in an env that keeps provider_env from previews keeps
// the env's provider_env and refreshes.
func TestPreviewProviderEnvDrift(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	f := driftFixtureSetup(t, controltest.Default(), runner, nil, withholdPreviews)
	runner.mu.Lock()
	runner.plan = driftPlan(false)
	runner.mu.Unlock()
	n := runner.plans()
	f.srv.LookForDrift(time.Hour)
	if got := runner.planned(n); !slices.Equal(got, []string{"app"}) {
		t.Fatalf("the look planned %v, want app", got)
	}
	runner.mu.Lock()
	s := runner.stacks[n]
	runner.mu.Unlock()
	if envValue(s.Creds, "TF_VAR_extra") != tofuEnvSecret || s.NoRefresh {
		t.Fatalf("the drift check's credentials %q and no-refresh %v; want the env's provider_env and a refresh", s.Creds, s.NoRefresh)
	}
}

// A withheld preview of an older commit of the default branch is no
// default-branch plan, however it ends: it sends no plan-failed alert,
// takes no merge request as the merge it stands for, adds nothing to the
// note of the merge request that made the commit, and leaves the head's
// ready plan the one that waits to apply, with no newer plan.
func TestPreviewProviderEnvOlderCommitIsNoDefaultPlan(t *testing.T) {
	t.Parallel()
	refused := func() (tofu.Plan, error) {
		return tofu.Plan{}, &tofu.StepError{Step: "plan", Code: 1, Stdout: []byte(`{"type":"diagnostic","diagnostic":{"severity":"error","summary":"Unauthorized"}}` + "\n")}
	}
	for _, tc := range []struct {
		name   string
		plan   func() (tofu.Plan, error)
		status string
	}{
		{"refused", refused, "refused"},
		{"with changes", nil, "preview"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := newHookSink(t)
			alerts := fmt.Sprintf(`
notify "alerts" {
  kind     = "webhook"
  url_file = %q
  events   = ["plan-failed"]
}
`, writeSecretFile(t, "url", sink.srv.URL))
			runner := &fakeTofu{}
			f := writeBackFixture(t, runner, true, alerts, withholdPreviews)
			older := f.gitlab.Commit(4242, "main", withFiles(map[string]string{"infra/app/read.tf": "# reads the token\n"}))
			head := f.gitlab.Commit(4242, "main", tofuFiles())
			ready := personPlan(t, f, head)
			if ready.Plan.Status != "ready" {
				t.Fatalf("the head's plan: %s\n%s", ready.Plan.Status, ready.Text)
			}
			f.gitlab.Merge(4242, 7, older, older)
			runner.mu.Lock()
			runner.plan = tc.plan
			runner.mu.Unlock()
			p := personPlan(t, f, older)
			if p.Plan.Status != tc.status || !strings.Contains(p.Text, "env prod sets merge_request_plans with provider_env = {} and refresh = false") {
				t.Fatalf("the older commit's plan: %s, want a withheld %s\n%s", p.Plan.Status, tc.status, p.Text)
			}
			if p.Plan.Merge != nil {
				t.Fatalf("the older commit's plan stands for merge request %+v", p.Plan.Merge)
			}
			sink.quiet()
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) {
				if notes := f.gitlab.Notes(4242, 7); len(notes) != 0 {
					t.Fatalf("a note on merge request 7, which made the older commit: %+v", notes)
				}
				time.Sleep(50 * time.Millisecond)
			}
			tok := f.token(nil)
			var pending server.RemotePlans
			if r := f.do("GET", "/v1/plans?pending=true", tok, nil); r.status != http.StatusOK || json.Unmarshal(r.body, &pending) != nil {
				t.Fatalf("GET /v1/plans?pending=true: %d %s", r.status, r.body)
			}
			if len(pending.Plans) != 1 || pending.Plans[0].ID != ready.Plan.ID {
				t.Fatalf("the plans waiting to apply are %+v, want the head's %s", pending.Plans, ready.Plan.ID)
			}
			if got := f.waitPlan(tok, ready.Plan.ID); got.Plan.NewerPlan != "" || got.Plan.Status != "ready" {
				t.Fatalf("the head's plan is %s with newer plan %q, want ready with none", got.Plan.Status, got.Plan.NewerPlan)
			}
		})
	}
}

const (
	nomadReadToken = "canary-nomad-read-token-7c21"
	previewRegion  = "eu-central-1"
)

// readSetting is a merge_request_plans block for previewEnvFixture: a
// read-only NOMAD_TOKEN, and a region of its own.
func readSetting(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	token, region := filepath.Join(dir, "nomad_read"), filepath.Join(dir, "region_read")
	if err := os.WriteFile(token, []byte(nomadReadToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(region, []byte(previewRegion+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("merge_request_plans {\n    provider_env = { NOMAD_TOKEN = %q, TF_VAR_region = %q }\n  }", token, region)
}

// legacyReadSetting is the deprecated preview_provider_env map form of readSetting.
func legacyReadSetting(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	token, region := filepath.Join(dir, "nomad_read"), filepath.Join(dir, "region_read")
	if err := os.WriteFile(token, []byte(nomadReadToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(region, []byte(previewRegion+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("preview_provider_env = { NOMAD_TOKEN = %q, TF_VAR_region = %q }", token, region)
}

// readPreview is what a preview of app gets with readSetting: the map's
// values, and what a withheld preview gets of the names the map leaves out.
var readPreview = []string{"NOMAD_TOKEN=" + nomadReadToken, "TF_VAR_region=" + previewRegion, "TF_VAR_extra=", "TF_VAR_note="}

// mapCase is a merge_request_plans block in previewEnvFixture's env prod:
// its setting, what a preview of app gets, whether it plans with
// -refresh=false, the line its text ends with, and the value of the map
// that a canary plan prints.
type mapCase struct {
	setting   string
	creds     []string
	noRefresh bool
	note      string
	canary    string
}

// plan is canaryPlan with the canary of mc in its output too, so a mask
// that did not learn it would keep it.
func (mc mapCase) plan() (tofu.Plan, error) {
	p, _ := canaryPlan()
	p.JSON = []byte(strings.Replace(string(p.JSON), nomadToken, nomadToken+" "+mc.canary, 1))
	return p, nil
}

// readCase is a read-only token that refreshes, as for a provider with a
// read-only role.
func readCase(t *testing.T) mapCase {
	return mapCase{readSetting(t), readPreview, false,
		"Merge request credentials: env prod sets merge_request_plans, so this plan ran with merge_request_plans.provider_env instead of the environment's provider_env.", nomadReadToken}
}

// legacyReadCase is readCase written with the deprecated preview_provider_env map.
func legacyReadCase(t *testing.T) mapCase {
	c := readCase(t)
	c.setting = legacyReadSetting(t)
	return c
}

// previewNoteValue is the value valuesCase maps TF_VAR_note to.
const previewNoteValue = "canary-preview-note-5d0e"

// valuesCase is a map of a variable that is no credential, and
// refresh = false, as for a provider with no read-only token: the
// merge request plan gets TF_VAR_note's value, "" for TF_VAR_extra,
// which the map leaves out, and no NOMAD_TOKEN.
func valuesCase(t *testing.T) mapCase {
	t.Helper()
	note := filepath.Join(t.TempDir(), "note")
	if err := os.WriteFile(note, []byte(previewNoteValue+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return mapCase{fmt.Sprintf("merge_request_plans {\n    provider_env = { TF_VAR_note = %q }\n    refresh = false\n  }", note), []string{"TF_VAR_note=" + previewNoteValue, "TF_VAR_extra="}, true,
		"No refresh: env prod sets merge_request_plans with refresh = false, so this plan ran with -refresh=false and with merge_request_plans.provider_env instead of the environment's provider_env. It compares the code with the stored state and shows no drift.",
		previewNoteValue}
}

// legacyValuesCase is valuesCase written with the deprecated preview_provider_env + preview_refresh.
func legacyValuesCase(t *testing.T) mapCase {
	t.Helper()
	note := filepath.Join(t.TempDir(), "note")
	if err := os.WriteFile(note, []byte(previewNoteValue+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := valuesCase(t)
	c.setting = fmt.Sprintf("preview_provider_env = { TF_VAR_note = %q }\n  preview_refresh = false", note)
	return c
}

// checkMapPlan holds a plan of an env with the map of mc: a preview ran
// with the map's values, refreshed or not as mc says, says so in its
// text, no_refresh, and preview_provider_env, and a plan of the default
// branch's head ran with the env's provider_env and a refresh. Neither
// the read-only token nor a provider_env value is served.
func checkMapPlan(t *testing.T, f *fixture, runner *fakeTofu, mc mapCase, p server.RemotePlan, tok string, preview bool, why string) {
	t.Helper()
	runner.mu.Lock()
	stacks := slices.Clone(runner.stacks)
	runner.mu.Unlock()
	if len(stacks) != 1 {
		t.Fatalf("%d runs, want 1", len(stacks))
	}
	s := stacks[0]
	if s.NoRefresh != (preview && mc.noRefresh) {
		t.Fatalf("the plan ran with -refresh=false: %v, want %v", s.NoRefresh, preview && mc.noRefresh)
	}
	if preview && !slices.Equal(s.Creds, mc.creds) {
		t.Fatalf("the preview's credentials %q, want %q", s.Creds, mc.creds)
	}
	if !preview && (envValue(s.Creds, "NOMAD_TOKEN") != nomadToken || envValue(s.Creds, "TF_VAR_extra") != tofuEnvSecret || envValue(s.Creds, "TF_VAR_region") != "ap-south-1") {
		t.Fatalf("the plan's credentials %q, want the env's provider_env", s.Creds)
	}
	note := mc.note
	if why != "" {
		setting, ran, _ := strings.Cut(note, ", so ")
		note = setting + ", and " + why + ", so " + ran
	}
	if got := strings.Contains(p.Text, note); got != preview || strings.Contains(p.Text, noRefresh) {
		t.Errorf("the plan's text has %q: %v, want %v\n%s", note, got, preview, p.Text)
	}
	got := f.do("GET", "/v1/plans/"+p.Plan.Ref, tok, nil)
	var doc struct {
		Plan map[string]any `json:"plan"`
	}
	if got.status != http.StatusOK || json.Unmarshal(got.body, &doc) != nil {
		t.Fatalf("GET the plan: %d %s", got.status, got.body)
	}
	mapped, _ := doc.Plan["preview_provider_env"].(bool)
	noRefresh, _ := doc.Plan["no_refresh"].(bool)
	if mapped != preview || noRefresh != (preview && mc.noRefresh) {
		t.Errorf("the plan's preview_provider_env is %v and no_refresh %v, want %v and %v", doc.Plan["preview_provider_env"], doc.Plan["no_refresh"], preview, preview && mc.noRefresh)
	}
	for _, secret := range []string{tofuEnvSecret, nomadToken, mc.canary} {
		if strings.Contains(string(got.body), secret) || strings.Contains(p.Text, secret) {
			t.Errorf("the plan holds %s, which its mask must know:\n%s", secret, got.body)
		}
	}
}

// An env whose preview_provider_env is a map gives a merge request's
// plan the map's values in place of its provider_env, and an empty
// value for each TF_VAR_ variable the map leaves out that the stack needs
// as a string. tofu refreshes unless preview_refresh = false. A plan of
// the default branch's head gets the env's provider_env and refreshes.
// The masks of both know every value.
func TestPreviewProviderEnvMap(t *testing.T) {
	t.Parallel()
	for _, mc := range []struct {
		name string
		mc   func(*testing.T) mapCase
	}{
		{"read-only token", readCase},
		{"legacy read-only token", legacyReadCase},
		{"values and no refresh", valuesCase},
		{"legacy values and no refresh", legacyValuesCase},
	} {
		for _, tc := range []struct {
			name, branch, status string
			preview              bool
		}{
			{"preview", "add-cert", "preview", true},
			{"default branch", "main", "ready", false},
		} {
			t.Run(mc.name+", "+tc.name, func(t *testing.T) {
				c := mc.mc(t)
				runner := &fakeTofu{plan: c.plan}
				f := previewEnvFixture(t, runner, c.setting)
				p, tok := f.planCommit(previewFiles(), tc.branch)
				if p.Plan.Status != tc.status {
					t.Fatalf("plan of %s: %s, want %s\n%s", tc.branch, p.Plan.Status, tc.status, p.Text)
				}
				checkMapPlan(t, f, runner, c, p, tok, tc.preview, "")
			})
		}
	}
}

// A plan of an older commit of the default branch, in an env whose
// preview_provider_env is a map, is a preview with the map's values
// when main reverted its code since, and never applies.
func TestPreviewProviderEnvMapOlderCommit(t *testing.T) {
	t.Parallel()
	for name, mc := range map[string]func(*testing.T) mapCase{"read-only token": readCase, "values and no refresh": valuesCase} {
		t.Run(name, func(t *testing.T) {
			c := mc(t)
			runner := &fakeTofu{plan: c.plan}
			f := previewEnvFixture(t, runner, c.setting)
			older := f.gitlab.Commit(4242, "main", withFiles(map[string]string{"infra/app/read.tf": "# reads the token\n"}))
			f.gitlab.Commit(4242, "main", previewFiles())
			p := personPlan(t, f, older)
			if p.Plan.Status != "preview" {
				t.Fatalf("plan of %s on main: %s, want preview\n%s", older, p.Plan.Status, p.Text)
			}
			checkMapPlan(t, f, runner, c, p, f.person("3003", "infra_mr"), true, "stack app's sources at this commit differ from the default branch's head")
			if rr := f.do("POST", "/v1/runs", f.person("2002", "infra_mr"), runRequest(runPlanID(p.Plan.ID))); rr.status == http.StatusAccepted {
				t.Fatalf("an apply of the preview began: %s", rr.body)
			}
		})
	}
}

// A preview that ran with a preview_provider_env map, and that OpenTofu
// refuses, says why it may have failed: the map's credentials may lack a
// permission, or, with no refresh, a data source or an import block may
// need a credential the map leaves out.
func TestPreviewProviderEnvMapRefused(t *testing.T) {
	t.Parallel()
	step := &tofu.StepError{Step: "plan", Code: 1, Stdout: []byte(`{"type":"diagnostic","diagnostic":{"severity":"error","summary":"Forbidden"}}` + "\n")}
	for _, tc := range []struct {
		name string
		mc   func(*testing.T) mapCase
		want string
	}{
		{"read-only token", readCase, "warning: env prod sets merge_request_plans, so this plan ran with merge_request_plans.provider_env instead of the environment's provider_env. " +
			"It may have failed because those credentials lack a permission the plan needs. The default branch's plan has provider_env.\n"},
		{"values and no refresh", valuesCase, "warning: env prod sets merge_request_plans with refresh = false, so this plan ran with -refresh=false and with merge_request_plans.provider_env instead of the environment's provider_env. " +
			"It may have failed because a data source or an import block needs a credential that merge_request_plans leaves out. The default branch's plan has provider_env.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeTofu{plan: func() (tofu.Plan, error) { return tofu.Plan{}, step }}
			f := previewEnvFixture(t, runner, tc.mc(t).setting)
			p, _ := f.planCommit(previewFiles(), "add-cert")
			if p.Plan.Status != "refused" || !strings.Contains(p.Text, "error: Forbidden\n") || !strings.Contains(p.Text, tc.want) || strings.Contains(p.Text, "provider_env = {}") {
				t.Fatalf("plan %s, want refused with %q:\n%s", p.Plan.Status, tc.want, p.Text)
			}
		})
	}
}

// previewMap sets merge_request_plans.provider_env in env prod to a map of
// TF_VAR_extra to file.
func previewMap(file string) func(*server.Options) {
	return func(o *server.Options) {
		e := o.Config.Envs["prod"]
		e.MergeRequestPlans = &server.MergeRequestPlans{ProviderEnv: map[string]string{"TF_VAR_extra": file}, Refresh: true}
		o.Config.Envs["prod"] = e
	}
}

// A drift check in an env whose preview_provider_env is a map keeps the
// env's provider_env and refreshes.
func TestPreviewProviderEnvMapDrift(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "extra_read")
	if err := os.WriteFile(file, []byte("read-only"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeTofu{}
	f := driftFixtureSetup(t, controltest.Default(), runner, nil, previewMap(file))
	runner.mu.Lock()
	runner.plan = driftPlan(false)
	runner.mu.Unlock()
	n := runner.plans()
	f.srv.LookForDrift(time.Hour)
	if got := runner.planned(n); !slices.Equal(got, []string{"app"}) {
		t.Fatalf("the look planned %v, want app", got)
	}
	runner.mu.Lock()
	s := runner.stacks[n]
	runner.mu.Unlock()
	if envValue(s.Creds, "TF_VAR_extra") != tofuEnvSecret || s.NoRefresh {
		t.Fatalf("the drift check's credentials %q and no-refresh %v; want the env's provider_env and a refresh", s.Creds, s.NoRefresh)
	}
}
