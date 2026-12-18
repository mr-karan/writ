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

// writeBackFixture is a control plane with repository infra at the
// GitLab stand-in, which main's pipelines may plan and the reviewers
// apply. write sets the forge's write_token_file.
func writeBackFixture(t *testing.T, runner *fakeTofu, write bool, extra string, setup ...func(*server.Options)) *fixture {
	t.Helper()
	return writeBackFixtureLabels(t, runner, write, false, extra, setup...)
}

// writeBackFixtureLabels is writeBackFixture, with merge_request_labels
// on the forge when labels is set.
func writeBackFixtureLabels(t *testing.T, runner *fakeTofu, write, labels bool, extra string, setup ...func(*server.Options)) *fixture {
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
		if labels {
			text = strings.Replace(text, "  read_token_file = ", "  merge_request_labels = true\n  read_token_file = ", 1)
		}
		return withReviewers(text) + peopleUI(t) + extra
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

// waitNote waits for a bot note on merge request mr that contains each
// of want and returns its body.
func (f *fixture) waitNote(t *testing.T, mr int64, want ...string) string {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		notes := f.gitlab.Notes(4242, mr)
		for _, note := range notes {
			if note.Author == forgetest.BotID &&
				!slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(note.Body, w) }) {
				return note.Body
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
// differ. Writ posts one note per reviewed commit, updates a post-merge
// note as applies finish, and sets a commit status for each apply.
func TestWriteBack(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	f := writeBackFixture(t, runner, true, "")
	ui := f.cfg.URL + "/ui/"
	ctx := "writ/apply: app@prod"
	var firstBody, mrSHA, mainSHA, mainID string
	const mergedNote = "<!-- writ:merged -->"

	steps := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"the first plan adds the comment", func(t *testing.T) {
			p, sha := f.mrPlanOf("add-cert", "first push", 42)
			if n := strings.Count(p.Text, "\nWarning: "); n != 1 {
				t.Fatalf("the plan's text has %d warnings, want 1:\n%s", n, p.Text)
			}
			firstBody = f.waitNote(t, 42, "<!-- writ:plans:"+sha+" -->", "#### `app` in `prod`: Preview only. Merge on the Git host, then apply the default-branch plan.\n",
				"**Destroys 1 of 1 resources.**\n\n- replace `module.cert.random_id.i` because of `byte_length`\n",
				"[Plan]("+ui+"plans/"+p.Plan.ID+") of `"+sha[:8]+"`",
				"1 to add, 0 to change, 1 to replace, 0 to destroy, 0 to import. 1 OpenTofu warning.",
				"- create `random_pet.p`\n")
		}},
		{"a second push adds a separate note", func(t *testing.T) {
			var p server.RemotePlan
			p, mrSHA = f.mrPlanOf("add-cert", "second push", 42)
			marker := "<!-- writ:plans:" + mrSHA + " -->"
			f.waitNote(t, 42, marker, "[Plan]("+ui+"plans/"+p.Plan.ID+") of `"+mrSHA[:8]+"`")
			notes := f.gitlab.Notes(4242, 42)
			if len(notes) != 2 || !slices.ContainsFunc(notes, func(n forgetest.Note) bool { return n.Body == firstBody }) {
				t.Fatalf("want a new note and the unchanged first note, got %+v", notes)
			}
			if st := f.gitlab.Statuses(); len(st) != 0 {
				t.Errorf("a plan set commit statuses %+v", st)
			}
		}},
		{"the merge's plan is ready to apply", func(t *testing.T) {
			mainSHA = f.commitNote("main", "second push")
			f.gitlab.Merge(4242, 42, mainSHA, mrSHA)
			mainID = f.planAt(mainSHA, "main", 0).Plan.ID
			f.waitNote(t, 42, mergedNote, "**Merged.**\n\n- `app` in `prod`: Ready to apply. Open the [merged plan]("+ui+"plans/"+mainID+") and choose **Apply this plan**. Same resource addresses and actions as the reviewed plan.\n")
		}},
		{"the apply says who applied it", func(t *testing.T) {
			run := f.tofuRun(f.reviewer(), map[string]any{"plan": mainID})
			if run.Run.Status != "applied" {
				t.Fatalf("run %+v", run.Run)
			}
			f.waitNote(t, 42, mergedNote, "- `app` in `prod`: applied by `bob` at ", "([run]("+ui+"runs/"+run.Run.ID+"))")
			f.waitStatuses(t, mainSHA, []forgetest.Status{
				{State: "pending", Context: ctx, Description: "Applying", TargetURL: ui + "runs/" + run.Run.ID},
				{State: "success", Context: ctx, Description: "Applied", TargetURL: ui + "runs/" + run.Run.ID},
			})
		}},
		{"a failed apply says so", func(t *testing.T) {
			_, head := f.mrPlanOf("add-db", "third", 43)
			f.waitNote(t, 43, "<!-- writ:plans:"+head+" -->", "#### `app` in `prod`: Preview only")
			runner.mu.Lock()
			runner.plan = importPlan(1)
			runner.apply = func(context.Context, stateCall) ([]byte, error) {
				return nil, &tofu.StepError{Step: "apply", Code: 1, Stdout: []byte(`{"type":"diagnostic","diagnostic":{"severity":"error","summary":"boom"}}` + "\n")}
			}
			runner.mu.Unlock()
			sha := f.commitNote("main", "third")
			f.gitlab.Merge(4242, 43, sha, head)
			p := f.planAt(sha, "main", 0)
			f.waitNote(t, 43, mergedNote, "Ready to apply. Open the [merged plan]("+ui+"plans/"+p.Plan.ID+") and choose **Apply this plan**. Differs: create 0 (was 1), replace 0 (was 1), import 1 (was 0).\n")
			run := f.tofuRun(f.reviewer(), map[string]any{"plan": p.Plan.ID})
			if run.Run.Status != "failed" {
				t.Fatalf("run %+v", run.Run)
			}
			f.waitNote(t, 43, mergedNote, "- `app` in `prod`: apply failed by `bob` at ",
				". Open the [run]("+ui+"runs/"+run.Run.ID+"). For a transient failure, choose **Retry** to create a new plan.\n")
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
	notes := f.gitlab.Notes(4242, 42)
	if len(notes) != 3 {
		t.Errorf("merge request 42 has %d notes, want 3", len(notes))
	}
	// The default branch planner planned main again when each apply
	// ended. Its plan does not hide the apply in the merged note.
	if !slices.ContainsFunc(notes, func(n forgetest.Note) bool {
		return strings.HasPrefix(n.Body, mergedNote) && strings.Contains(n.Body, "- `app` in `prod`: applied by `bob` at ")
	}) {
		t.Errorf("merge request 42's merged note no longer says the apply: %+v", notes)
	}
}

func TestMergeRequestPlanPointsToItsMerge(t *testing.T) {
	t.Parallel()
	f := writeBackFixture(t, &fakeTofu{}, true, "")
	review, head := f.mrPlanOf("topic", "reviewed", 42)
	merged := f.commitNote("main", "reviewed")
	f.gitlab.Merge(4242, 42, merged, head)
	main := f.planAt(merged, "main", 0)
	f.waitNote(t, 42, "<!-- writ:merged -->", main.Plan.ID)

	// The merge gate would hold another merge request's plan of app until
	// main's plan applies, so its job skips the gate.
	tok := f.token(map[string]any{"sha": f.commitNote("other", "unrelated"), "ref": "other", "ref_path": "refs/heads/other"})
	posted := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
		m["source"], m["stacks"], m["hints"], m["skip_merge_gate"] = map[string]any{}, []string{"app"}, map[string]any{"merge_request": 43}, true
	}))
	if posted.status != http.StatusAccepted {
		t.Fatalf("plan: %d %s", posted.status, posted.body)
	}
	other := f.waitPlan(tok, posted.doc["plan"].(map[string]any)["ref"].(string))
	f.waitNote(t, 43, other.Plan.ID)

	r := f.do("GET", "/v1/plans/"+review.Plan.ID, f.token(nil), nil)
	var page struct {
		Plan struct {
			NewerPlan    string `json:"newer_plan"`
			MergedPlan   string `json:"merged_plan"`
			ApplyBlocked string `json:"apply_blocked"`
		} `json:"plan"`
	}
	if r.status != http.StatusOK || json.Unmarshal(r.body, &page) != nil {
		t.Fatalf("read review plan: %d %s", r.status, r.body)
	}
	if page.Plan.NewerPlan != "" || page.Plan.MergedPlan != main.Plan.ID || page.Plan.ApplyBlocked == "" {
		t.Fatalf("review plan guidance = %+v, want merged plan %s and apply blocked", page.Plan, main.Plan.ID)
	}
}

// TestWriteBackFailures holds a plan to its own end when the forge fails
// every write, and the failure to the Settings page's forge.
func TestWriteBackFailures(t *testing.T) {
	// Not parallel: it holds Writ to a short time, and shares the CPU with
	// no other test of the package.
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
			f := writeBackFixture(t, &fakeTofu{}, true, "", func(o *server.Options) {
				o.WriteBackBackoff = []time.Duration{time.Millisecond, 2 * time.Millisecond}
			})
			f.gitlab.FailWrites(1000, tc.status)
			f.gitlab.Calls()
			start := time.Now()
			p, _ := f.mrPlanOf("broken", "broken forge", 42)
			if p.Plan.Status != "preview" || time.Since(start) > 5*time.Second {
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
// that writes, and no calls to read comments.
func TestWriteBackNoToken(t *testing.T) {
	t.Parallel()
	f := writeBackFixture(t, &fakeTofu{}, false, "")
	f.gitlab.Calls()
	f.mrPlanOf("quiet", "no token", 42)
	sha := f.commitNote("main", "no token")
	f.gitlab.Merge(4242, 42, sha, sha)
	f.planAt(sha, "main", 0)
	time.Sleep(200 * time.Millisecond)
	for _, c := range f.gitlab.Calls() {
		if !strings.HasPrefix(c, "GET ") || strings.Contains(c, "/notes") || strings.HasSuffix(c, "/user") {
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
// comment on the pull request, with labels that Writ creates in the
// repository first, and the plan of the merge commit on main as ready to
// apply.
func TestWriteBackGitHub(t *testing.T) {
	t.Parallel()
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
  merge_request_labels = true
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
			return slices.ContainsFunc(gh.Notes(777001, 42), func(n forgetest.Note) bool {
				return n.Author == forgetest.BotID && strings.Contains(n.Body, want)
			})
		}
	}

	gh.LabelRequest(777001, 42, "writ-merge-anyway", "writ: plan-failed")
	p := plan(merge, "refs/pull/42/merge", "pull_request")
	wait("the pull request's comment", note("/ui/plans/"+p.Plan.ID+") of `"+merge[:8]+"`"))
	wantLabels := []string{"writ-merge-anyway", "writ: changes"}
	wait("the pull request's labels", func() bool { return slices.Equal(gh.RequestLabels(777001, 42), wantLabels) })
	if want := (forgetest.Label{Name: "writ: changes", Color: "1d76db", Description: "Writ: a plan creates, updates, or replaces a resource"}); !slices.Contains(gh.Labels(777001), want) {
		t.Errorf("repository labels %+v lack %+v", gh.Labels(777001), want)
	}
	main := gh.Commit(777001, "main", files)
	gh.Merge(777001, 42, main, head)
	m := plan(main, "refs/heads/main", "push")
	wait("the merged plan", note("**Merged.**\n\n- `web/network` in `prod`: Ready to apply. Open the [merged plan]("+f.cfg.URL+"/ui/plans/"+m.Plan.ID+") and choose **Apply this plan**. Same resource addresses and actions as the reviewed plan.\n"))
	if st := gh.Statuses(); len(st) != 0 {
		t.Errorf("a plan set commit statuses %+v", st)
	}
}

// importPlan is a plan of n imports of random_pet.q and nothing else.
func importPlan(n int) func() (tofu.Plan, error) {
	var changes []string
	for i := range n {
		changes = append(changes, fmt.Sprintf(`{"address":"random_pet.q[%d]","mode":"managed","type":"random_pet","name":"q","index":%d,"provider_name":"registry.opentofu.org/hashicorp/random",
   "change":{"actions":["no-op"],"before":{"id":"pet-%d","length":2},"after":{"id":"pet-%d","length":2},"after_unknown":{},"before_sensitive":{},"after_sensitive":{},"importing":{"id":"pet-%d"}}}`, i, i, i, i, i))
	}
	return func() (tofu.Plan, error) {
		return tofu.Plan{File: []byte("saved imports"), JSON: []byte(`{"format_version":"1.2","terraform_version":"1.13.9","resource_changes":[` + strings.Join(changes, ",") + `]}`)}, nil
	}
}

// A merge request's plan that OpenTofu refused, or that failed, says why
// in its comment: the first error, and, for a preview that ran without
// the env's provider_env, the warning that says so.
func TestWriteBackFailedPlan(t *testing.T) {
	t.Parallel()
	refused := func() (tofu.Plan, error) {
		return tofu.Plan{}, &tofu.StepError{Step: "plan", Code: 1, Stdout: []byte(
			`{"type":"diagnostic","diagnostic":{"severity":"error","summary":"Missing required argument","range":{"filename":"providers.tf","start":{"line":2,"column":20}}}}` + "\n")}
	}
	const head = "#### `app` in `prod`: OpenTofu couldn't complete this plan.\n\n"
	const missing = " Error `providers.tf:2:20: Missing required argument`.\n\n"
	const warning = "Warning: env prod sets merge&#95;request&#95;plans with provider&#95;env = {} and refresh = false, so this plan ran with -refresh=false and without the environment's provider&#95;env. " +
		"It may have failed because a data source needs those credentials. The default branch's plan has them.\n\n"
	for _, tc := range []struct {
		name     string
		plan     func() (tofu.Plan, error)
		setup    []func(*server.Options)
		want     []string
		withheld bool
	}{
		{"refused, with provider_env withheld", refused, []func(*server.Options){withholdPreviews}, []string{head, missing, warning}, true},
		{"refused", refused, nil, []string{head, missing}, false},
		{"failed", func() (tofu.Plan, error) { return tofu.Plan{}, fmt.Errorf("the runner lost its slot") }, nil,
			[]string{"#### `app` in `prod`: This plan failed.\n\n", " Error `the runner lost its slot`.\n"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeTofu{plan: tc.plan}
			f := writeBackFixture(t, runner, true, "", tc.setup...)
			p, sha := f.mrPlanOf("add-provider", "needs a token", 42)
			link := "[Plan](" + f.cfg.URL + "/ui/plans/" + p.Plan.Ref + ") of `" + sha[:8] + "`:"
			note := f.waitNote(t, 42, append(tc.want, link)...)
			if got := strings.Contains(note, "merge&#95;request&#95;plans"); got != tc.withheld {
				t.Errorf("the note names merge_request_plans: %v, want %v\n%s", got, tc.withheld, note)
			}
		})
	}
}
