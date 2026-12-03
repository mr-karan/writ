package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

const gitlabWriteToken = "glpat-SERVERTEST-write-0123456789"

// mainPipeline makes bob's job one of main's pipeline, which mainJob
// plans in, so it may apply main's plans by id.
var mainPipeline = map[string]any{"pipeline_id": "1849290"}

// writeBackFixture is a control plane with repository infra at the
// GitLab stand-in, which main's pipelines may plan and the reviewers
// apply, and no approval rule. write sets the forge's write_token_file.
func writeBackFixture(t *testing.T, runner *fakeTofu, write bool, setup ...func(*server.Options)) *fixture {
	t.Helper()
	tokFile := writeSecretFile(t, "gitlab_write", gitlabWriteToken+"\n")
	forge := withForge(t, `team "infra_main" {
  issuer = "gitlab"
  match = { project_id = ["4242"], ref_path = ["refs/heads/main"], ref_protected = ["true"] }
}

grant {
  teams = ["infra_main"]
  stacks = ["*"]
  envs = ["prod"]
  can = ["read", "plan"]
}
`)
	f := tofuFixtureEdit(t, runner, `provider_uids = "61000-61063"`+"\n", func(text string) string {
		text = forge(text)
		if write {
			text = strings.Replace(text, "  read_token_file = ", fmt.Sprintf("  write_token_file = %q\n  read_token_file = ", tokFile), 1)
		}
		return withReviewers(text) + peopleUI(t)
	}, setup...)
	f.gitlab.SetWriteToken(gitlabWriteToken)
	f.gitlab.Commit(4242, "main", tofuFiles())
	if r := f.do("POST", "/v1/repos", admin(f), repoRequest(nil)); r.status != http.StatusCreated {
		t.Fatalf("add repo: %d %s", r.status, r.body)
	}
	return f
}

// commitNote commits tofuFiles with a change named by note to branch.
func (f *fixture) commitNote(branch, note string) string {
	files := tofuFiles()
	files["infra/app/extra.tf"] = forgetest.File{Content: "# " + note + "\n"}
	return f.gitlab.Commit(4242, branch, files)
}

// planAt plans app at commit sha of branch: as merge request mr's
// pipeline, or as main's when branch is main.
func (f *fixture) planAt(sha, branch string, mr int) server.RemotePlan {
	f.t.Helper()
	tok := f.token(map[string]any{"sha": sha, "ref": branch, "ref_path": "refs/heads/" + branch})
	hints := map[string]any{"merge_request": mr}
	if branch == "main" {
		tok, hints = mainJob(f, sha), map[string]any{}
	}
	r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
		m["source"], m["stacks"], m["hints"] = map[string]any{}, []string{"app"}, hints
	}))
	if r.status != http.StatusAccepted {
		f.t.Fatalf("plan: %d %s", r.status, r.body)
	}
	return f.waitPlan(tok, r.doc["plan"].(map[string]any)["ref"].(string))
}

// mrPlanOf commits a change named by note to branch and plans app there
// as merge request mr's pipeline.
func (f *fixture) mrPlanOf(branch, note string, mr int) (server.RemotePlan, string) {
	f.t.Helper()
	sha := f.commitNote(branch, note)
	return f.planAt(sha, branch, mr), sha
}

// waitNote waits for merge request mr to have exactly one note, Writ's,
// that holds each of want, and returns its body.
func (f *fixture) waitNote(t *testing.T, mr int64, want ...string) string {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		notes := f.gitlab.Notes(4242, mr)
		if len(notes) == 1 && notes[0].Author == forgetest.BotID {
			ok := true
			for _, w := range want {
				ok = ok && strings.Contains(notes[0].Body, w)
			}
			if ok {
				return notes[0].Body
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("merge request %d's notes never held %q: %+v", mr, want, notes)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitStatuses waits for the statuses sent for sha to be want, in order.
func (f *fixture) waitStatuses(t *testing.T, sha string, want []forgetest.Status) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		var got []forgetest.Status
		for _, st := range f.gitlab.Statuses() {
			if st.SHA == sha {
				st.SHA = ""
				got = append(got, st)
			}
		}
		if slices.Equal(got, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("statuses of %s\n got %+v\nwant %+v", sha[:8], got, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestWriteBack follows one merge request from its first plan to an
// applied merge, and a second to a failed apply of a merge whose changes
// differ: Writ keeps one comment on each, edits it as plans and runs end,
// and sets a commit status for each apply only.
func TestWriteBack(t *testing.T) {
	runner := &fakeTofu{}
	f := writeBackFixture(t, runner, true)
	ui := f.cfg.URL + "/ui/"
	ctx := "writ/apply: app@prod"
	var mrID, mrSHA, mainSHA, mainID string

	steps := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"the first plan adds the comment", func(t *testing.T) {
			p, sha := f.mrPlanOf("add-cert", "first push", 42)
			if n := strings.Count(p.Text, "\nWarning: "); n != 1 {
				t.Fatalf("the plan's text has %d warnings, want 1:\n%s", n, p.Text)
			}
			body := f.waitNote(t, 42, "#### `app` in `prod`: approved: merge when ready, then apply the default branch's plan\n",
				"**Destroys 1 of 1 resources.**\n\n- replace `module.cert.random_id.i` because of `byte_length`\n",
				"[Plan]("+ui+"plans/"+p.Plan.ID+") of `"+sha[:8]+"`",
				"1 to add, 0 to change, 1 to replace, 0 to destroy, 0 to import. 1 OpenTofu warning.",
				"- create `random_pet.p`\n")
			if !strings.HasPrefix(body, "<!-- writ:plans -->\n") {
				t.Errorf("the comment does not start with its marker:\n%s", body)
			}
		}},
		{"a second push edits the comment", func(t *testing.T) {
			var p server.RemotePlan
			p, mrSHA = f.mrPlanOf("add-cert", "second push", 42)
			mrID = p.Plan.ID
			body := f.waitNote(t, 42, "of `"+mrSHA[:8]+"`", "_1 stale plan is hidden: a newer plan of its stack replaced it._")
			if strings.Count(body, "#### ") != 1 || !strings.Contains(body, mrID) {
				t.Errorf("the comment shows the stale plan:\n%s", body)
			}
			if st := f.gitlab.Statuses(); len(st) != 0 {
				t.Errorf("a plan set commit statuses %+v", st)
			}
		}},
		{"the merge's plan is ready to apply", func(t *testing.T) {
			mainSHA = f.commitNote("main", "second push")
			f.gitlab.Merge(4242, 42, mainSHA, mrSHA)
			mainID = f.planAt(mainSHA, "main", 0).Plan.ID
			f.waitNote(t, 42, "**Merged.**\n\n- `app` in `prod`: ready to apply: press Apply on the [plan]("+ui+"plans/"+mainID+"). Same changes as the plan you reviewed.\n",
				"#### `app` in `prod`: superseded: a newer plan replaced this one: [plan]("+ui+"plans/"+mainID+")\n")
		}},
		{"the apply says who applied it", func(t *testing.T) {
			run := f.tofuRun(bob(f, mainPipeline), map[string]any{"plan": mainID})
			if run.Run.Status != "applied" {
				t.Fatalf("run %+v", run.Run)
			}
			f.waitNote(t, 42, "- `app` in `prod`: applied by `gitlab acme/infra #1849290 (bob)` at ", "([run]("+ui+"runs/"+run.Run.ID+"))")
			f.waitStatuses(t, mainSHA, []forgetest.Status{
				{State: "pending", Context: ctx, Description: "Applying", TargetURL: ui + "runs/" + run.Run.ID},
				{State: "success", Context: ctx, Description: "Applied", TargetURL: ui + "runs/" + run.Run.ID},
			})
		}},
		{"a failed apply says so", func(t *testing.T) {
			_, head := f.mrPlanOf("add-db", "third", 43)
			f.waitNote(t, 43, "#### `app` in `prod`: approved")
			runner.mu.Lock()
			runner.plan = importPlan(1)
			runner.apply = func(context.Context, stateCall) ([]byte, error) {
				return nil, &tofu.StepError{Step: "apply", Code: 1, Stdout: []byte(`{"type":"diagnostic","diagnostic":{"severity":"error","summary":"boom"}}` + "\n")}
			}
			runner.mu.Unlock()
			sha := f.commitNote("main", "third")
			f.gitlab.Merge(4242, 43, sha, head)
			p := f.planAt(sha, "main", 0)
			f.waitNote(t, 43, "ready to apply: press Apply on the [plan]("+ui+"plans/"+p.Plan.ID+"). Differs: create 0 (was 1), replace 0 (was 1), import 1 (was 0).\n")
			run := f.tofuRun(bob(f, mainPipeline), map[string]any{"plan": p.Plan.ID})
			if run.Run.Status != "failed" {
				t.Fatalf("run %+v", run.Run)
			}
			f.waitNote(t, 43, "- `app` in `prod`: apply failed by `gitlab acme/infra #1849290 (bob)` at ",
				": open the [run]("+ui+"runs/"+run.Run.ID+"). Fix it in a new merge request, or re-run the default branch's writ-plan job to retry.\n")
			f.waitStatuses(t, sha, []forgetest.Status{
				{State: "pending", Context: ctx, Description: "Applying", TargetURL: ui + "runs/" + run.Run.ID},
				{State: "failed", Context: ctx, Description: "Apply failed", TargetURL: ui + "runs/" + run.Run.ID},
			})
		}},
	}
	for _, s := range steps {
		if !t.Run(s.name, s.run) {
			t.FailNow()
		}
	}
	if n := f.gitlab.Notes(4242, 42); len(n) != 1 {
		t.Errorf("merge request 42 has %d notes, want 1", len(n))
	}
}

// TestWriteBackFailures holds a plan to its own end when the forge fails
// every write, and the failure to the Settings page's forge.
func TestWriteBackFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		// tries is how many times each write is sent: a 502 may pass
		// when tried again, and a 403 never does.
		tries int
		err   string
	}{
		{"a forge that fails", http.StatusBadGateway, 3, "the forge answered 502; the forge failed"},
		{"a token that may not write", http.StatusForbidden, 1, "the forge answered 403; the token needs the api scope and at least the Developer role"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := writeBackFixture(t, &fakeTofu{}, true, func(o *server.Options) {
				o.WriteBackBackoff = []time.Duration{time.Millisecond, 2 * time.Millisecond}
			})
			f.gitlab.FailWrites(1000, tc.status)
			f.gitlab.Calls()
			start := time.Now()
			p, _ := f.mrPlanOf("broken", "broken forge", 42)
			if p.Plan.Status != "approved" || time.Since(start) > 5*time.Second {
				t.Fatalf("plan is %s after %v", p.Plan.Status, time.Since(start))
			}
			var fi server.ForgeInfo
			deadline := time.Now().Add(30 * time.Second)
			for {
				var doc server.ConfigDoc
				r := f.do("GET", "/v1/config", admin(f), nil)
				if err := json.Unmarshal(r.body, &doc); err != nil || len(doc.Forges) != 1 || doc.Forges[0].WriteBack == nil {
					t.Fatalf("GET /v1/config: %d %s", r.status, r.body)
				}
				fi = doc.Forges[0]
				if fi.WriteBack.Failed >= 1 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the failures were not recorded: %+v", fi.WriteBack)
				}
				time.Sleep(10 * time.Millisecond)
			}
			if wb := fi.WriteBack; wb.Delivered != 0 || !strings.Contains(wb.Error, tc.err) || wb.LastErrorAt == "" || strings.Contains(wb.Error, gitlabWriteToken) {
				t.Errorf("write_back %+v", wb)
			}
			// One comment, sent tries times. A plan sets no status.
			writes := 0
			for _, c := range f.gitlab.Calls() {
				if strings.HasPrefix(c, "POST ") || strings.HasPrefix(c, "PUT ") {
					writes++
				}
			}
			if writes != tc.tries {
				t.Errorf("%d writes, want %d", writes, tc.tries)
			}
		})
	}
}

// TestWriteBackNoToken holds a forge with no write_token_file to no call
// that writes, and no read of what only a write needs.
func TestWriteBackNoToken(t *testing.T) {
	f := writeBackFixture(t, &fakeTofu{}, false)
	f.gitlab.Calls()
	f.mrPlanOf("quiet", "no token", 42)
	sha := f.commitNote("main", "no token")
	f.gitlab.Merge(4242, 42, sha, sha)
	f.planAt(sha, "main", 0)
	time.Sleep(200 * time.Millisecond)
	for _, c := range f.gitlab.Calls() {
		if !strings.HasPrefix(c, "GET ") || strings.Contains(c, "/notes") || strings.Contains(c, "/merge_requests") || strings.HasSuffix(c, "/user") {
			t.Errorf("a call with no write token: %s", c)
		}
	}
	if len(f.gitlab.Statuses()) != 0 || len(f.gitlab.Notes(4242, 42)) != 0 {
		t.Errorf("statuses %+v, notes %+v", f.gitlab.Statuses(), f.gitlab.Notes(4242, 42))
	}
	var doc server.ConfigDoc
	r := f.do("GET", "/v1/config", admin(f), nil)
	if err := json.Unmarshal(r.body, &doc); err != nil || len(doc.Forges) != 1 || doc.Forges[0].WriteBack != nil {
		t.Errorf("GET /v1/config: %d %s", r.status, r.body)
	}
}

// TestWriteBackGitHub posts a pull request's plan back to GitHub as a
// comment on the pull request, and the plan of the
// merge commit on main as ready to apply.
func TestWriteBackGitHub(t *testing.T) {
	const writeTok = "github_pat_SERVERTEST_write_0123456789"
	ghe := oidctest.New(t)
	issuer := ghe.ServeAt("/_services/token")
	gh := forgetest.GitHubHandler(githubToken)
	gh.URL = ghe.URL
	ghe.Mount("/api/v3/", gh)
	gh.SetWriteToken(writeTok)
	ca := writeSecretFile(t, "ghe.pem", string(ghe.CAPEM()))
	forge := withForge(t, fmt.Sprintf(`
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
  write_token_file = %q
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
`, issuer, ca, ghe.URL, writeSecretFile(t, "github_read", githubToken), writeSecretFile(t, "github_write", writeTok), ca))
	f := planFixture(t, func(text string) string { return forge(text) + peopleUI(t) })
	gh.AddProject(777001, "acme/web", "main")
	files := infraFiles()
	gh.Commit(777001, "main", files)
	add := repoRequest(func(m map[string]any) {
		m["name"], m["forge"], m["project"], m["prefix"] = "web", "ghe", "acme/web", "web/"
	})
	if r := f.do("POST", "/v1/repos", admin(f), add); r.status != http.StatusCreated {
		t.Fatalf("add: %d %s", r.status, r.body)
	}
	files["infra/network/main.tf"] = forgetest.File{Content: files["infra/network/main.tf"].Content + "resource \"random_pet\" \"pet2\" {}\n"}
	head := gh.Commit(777001, "add-subnet-d", files)
	merge := gh.Commit(777001, "refs/pull/42/merge", files)
	gh.AddPull(777001, 42, 777001)
	plan := func(sha, ref, event string) server.RemotePlan {
		t.Helper()
		c := oidctest.GitHubJob(issuer, audience, time.Now())
		c["repository_id"], c["repository"], c["sha"], c["ref"], c["event_name"] = "777001", "acme/web", sha, ref, event
		tok := oidctest.Sign(ghe.Keys()[0], c)
		r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
			m["stacks"], m["source"], m["hints"] = []string{"web/network"}, map[string]any{}, map[string]any{}
		}))
		if r.status != http.StatusAccepted {
			t.Fatalf("plan: %d %s", r.status, r.body)
		}
		return f.waitPlan(tok, r.doc["plan"].(map[string]any)["ref"].(string))
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("%s never happened: notes %+v, statuses %+v", what, gh.Notes(777001, 42), gh.Statuses())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	note := func(want string) func() bool {
		return func() bool {
			n := gh.Notes(777001, 42)
			return len(n) == 1 && n[0].Author == forgetest.BotID && strings.Contains(n[0].Body, want)
		}
	}

	p := plan(merge, "refs/pull/42/merge", "pull_request")
	wait("the pull request's comment", note("#### `web/network` in `prod`: approved: merge when ready, then apply the default branch's plan\n\n[Plan]("+f.cfg.URL+"/ui/plans/"+p.Plan.ID+") of `"+merge[:8]+"`"))
	main := gh.Commit(777001, "main", files)
	gh.Merge(777001, 42, main, head)
	m := plan(main, "refs/heads/main", "push")
	wait("the merged plan", note("**Merged.**\n\n- `web/network` in `prod`: ready to apply: press Apply on the [plan]("+f.cfg.URL+"/ui/plans/"+m.Plan.ID+"). Same changes as the plan you reviewed.\n"))
	if st := gh.Statuses(); len(st) != 0 {
		t.Errorf("a plan set commit statuses %+v", st)
	}
}
