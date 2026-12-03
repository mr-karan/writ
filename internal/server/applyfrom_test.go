package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

// mrApplies lets the jobs of a merge request pipeline apply prod, so a
// test can apply a plan by id from the job that made it.
func mrApplies(text string) string {
	return strings.Replace(text, "grant {", `grant {
  teams = ["infra_mr"]
  stacks = ["*"]
  envs = ["prod"]
  can = ["apply"]
  risks = ["create"]
}

grant {`, 1)
}

// applyFromFixture is a control plane with repository infra whose plans
// need no approval and whose merge request jobs may apply, with more
// config text, such as apply_from, and its stand-in for OpenTofu, whose
// plan set replaces.
func applyFromFixture(t *testing.T, more string, setup ...func(*server.Options)) (*fixture, func(func() (tofu.Plan, error))) {
	t.Helper()
	var mu sync.Mutex
	plan := createOnly
	runner := &fakeTofu{plan: func() (tofu.Plan, error) {
		mu.Lock()
		defer mu.Unlock()
		return plan()
	}}
	forge := withForge(t, more)
	f := tofuFixtureEdit(t, runner, uidLines(t), func(text string) string { return mrApplies(forge(text)) }, setup...)
	f.addInfra()
	return f, func(p func() (tofu.Plan, error)) {
		mu.Lock()
		defer mu.Unlock()
		plan = p
	}
}

// Under apply_from = "default-branch" a plan applies only when it is a
// plan of the repository's default branch whose sources are still those
// of the branch's head, whether it is named by id or after a merge.
// Without the setting a branch's plan applies by id as before.
func TestApplyFromDefaultBranch(t *testing.T) {
	const setting = `apply_from = "default-branch"`
	pet := func(name string) map[string]forgetest.File {
		return changed(fmt.Sprintf("resource \"random_pet\" %q {}\n", name))
	}
	apply := func(f *fixture, id, pipeline string) response {
		return f.do("POST", "/v1/runs", f.token(map[string]any{"pipeline_id": pipeline}), runRequest(map[string]any{"plan": id}))
	}
	for _, c := range []struct {
		name    string
		setting string
		// branch is where the plan's commit is; then, when set, moves
		// main on with its files before the apply.
		branch string
		files  map[string]forgetest.File
		then   map[string]forgetest.File
		status int
		class  string
		want   string
	}{
		{"a branch's plan under the setting", setting, "feat/y", pet("a"), nil, http.StatusConflict, "state",
			"is of branch feat/y; repository infra applies only plans of its default branch, main: merge the change, then apply the plan of the merged commit"},
		{"a branch's plan without the setting", "", "feat/y", pet("a"), nil, http.StatusAccepted, "", ""},
		{"the plan of main's head", setting, "main", pet("b"), nil, http.StatusAccepted, "", ""},
		{"the plan of main after main moved", setting, "main", pet("c"), pet("d"), http.StatusConflict, "state", "and main is now at"},
		{"the plan of main after a commit that leaves the stack alone", setting, "main", pet("e"), func() map[string]forgetest.File {
			files := pet("e")
			files["README.md"] = forgetest.File{Content: "a new readme\n"}
			return files
		}(), http.StatusAccepted, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, _ := applyFromFixture(t, c.setting)
			p := f.mrPlan(f.gitlab.Commit(4242, c.branch, c.files), c.branch, "network", "20")
			if p.Plan.Status != "approved" {
				t.Fatalf("plan %+v", p.Plan)
			}
			if c.then != nil {
				f.gitlab.Commit(4242, "main", c.then)
			}
			r := apply(f, p.Plan.ID, "20")
			if r.status != c.status || r.class() != c.class || !strings.Contains(string(r.body), c.want) {
				t.Fatalf("apply: %d %s", r.status, r.body)
			}
			if r.status == http.StatusAccepted {
				if run := f.waitRun(f.token(nil), r.doc["run"].(map[string]any)["id"].(string)); run.Run.Status != "applied" {
					t.Fatalf("run %+v", run.Run)
				}
				return
			}
			// The plan page says why, and offers no apply.
			got := f.waitPlan(f.token(nil), p.Plan.ID)
			if got.Plan.Status != "approved" || !strings.Contains(got.Plan.ApplyBlocked, c.want) {
				t.Fatalf("the plan says it may apply: %+v", got.Plan)
			}
			if n := len(f.tofu.appliedSoFar()); n != 0 {
				t.Fatalf("OpenTofu applied %d times", n)
			}
		})
	}
}

// After a merge under apply_from = "default-branch", --merged applies the
// plan of the default branch whose sources match, never the merge
// request's plan of the same sources.
func TestApplyFromMerged(t *testing.T) {
	f, _ := applyFromFixture(t, `apply_from = "default-branch"`)
	files := changed("resource \"random_pet\" \"m\" {}\n")
	mr := f.mrPlan(f.gitlab.Commit(4242, "feat/y", files), "feat/y", "network", "30")
	merged := f.gitlab.Commit(4242, "main", files)
	job := f.token(map[string]any{"sha": merged, "ref": "main", "ref_path": "refs/heads/main", "pipeline_id": "31", "user_access_level": "maintainer"})
	if r := f.do("POST", "/v1/runs", job, mergedRequest("network")); r.status != http.StatusConflict || r.class() != "saved-plan" ||
		!strings.Contains(string(r.body), "no plan of network@prod from main, the default branch, matches") {
		t.Fatalf("an apply after the merge with only the merge request's plan: %d %s", r.status, r.body)
	}
	main := f.mrPlan(merged, "main", "network", "31")
	if main.Plan.ID == mr.Plan.ID {
		t.Fatalf("main's plan is the merge request's")
	}
	r := f.do("POST", "/v1/runs", job, mergedRequest("network"))
	if r.status != http.StatusAccepted {
		t.Fatalf("an apply after the merge: %d %s", r.status, r.body)
	}
	if run := f.waitRun(job, r.doc["run"].(map[string]any)["id"].(string)); run.Run.Plan != main.Plan.ID || run.Run.Status != "applied" {
		t.Fatalf("run %+v, want plan %s", run.Run, main.Plan.ID)
	}
}

// A plan of files a client sent, as writ plan --remote sends under --dev,
// is refused under apply_from = "default-branch".
func TestApplyFromRefusesSpeculative(t *testing.T) {
	f, tok := devServer(t, &fakeTofu{plan: createOnly}, func(c *server.Config) { c.ApplyFrom = server.ApplyFromDefaultBranch })
	id := keptSpeculative(t, f)
	r := f.do("POST", "/v1/runs", tok, runRequest(map[string]any{"plan": id}))
	if r.status != http.StatusConflict || r.class() != "state" || !strings.Contains(string(r.body), "is of files a client sent") {
		t.Fatalf("a speculative plan's apply: %d %s", r.status, r.body)
	}
}

// Under apply_from = "default-branch" a branch's plan made after the
// merge leaves the default branch's plan applicable, and a newer plan of
// the default branch still makes it stale. Without the setting any newer
// plan of the stack@env does.
func TestApplyFromStaleness(t *testing.T) {
	const setting = `apply_from = "default-branch"`
	merged := changed("resource \"random_pet\" \"s\" {}\n")
	for _, c := range []struct {
		name    string
		setting string
		// later is the branch a newer plan of network is made on, with
		// files.
		later  string
		files  map[string]forgetest.File
		status int
		want   string
	}{
		{"a branch's push after the merge", setting, "feat/z", changed("resource \"random_pet\" \"z\" {}\n"), http.StatusAccepted, ""},
		{"a newer plan of main", setting, "main", func() map[string]forgetest.File {
			files := changed("resource \"random_pet\" \"s\" {}\n")
			files["README.md"] = forgetest.File{Content: "a new readme\n"}
			return files
		}(), http.StatusConflict, "is stale"},
		{"a branch's push without the setting", "", "feat/z", changed("resource \"random_pet\" \"z\" {}\n"), http.StatusConflict, "is stale"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, _ := applyFromFixture(t, c.setting)
			// A plan of main comes from no merge request, and the branch's
			// from another one, so no plan supersedes another by its
			// merge request.
			plan := func(sha, branch, pipeline string, mr int) server.RemotePlan {
				t.Helper()
				tok := f.token(map[string]any{"sha": sha, "pipeline_id": pipeline, "ref": branch, "ref_path": "refs/heads/" + branch})
				r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) { m["hints"] = map[string]any{"merge_request": mr} }))
				if r.status != http.StatusAccepted {
					t.Fatalf("plan: %d %s", r.status, r.body)
				}
				return f.waitPlan(tok, r.doc["plan"].(map[string]any)["ref"].(string))
			}
			main := plan(f.gitlab.Commit(4242, "main", merged), "main", "50", 0)
			mr := 43
			if c.later == "main" {
				mr = 0
			}
			later := plan(f.gitlab.Commit(4242, c.later, c.files), c.later, "51", mr)
			if later.Plan.ID == main.Plan.ID {
				t.Fatal("the later plan is the merged commit's")
			}
			page := f.waitPlan(f.token(nil), main.Plan.ID)
			if stale := page.Plan.NewerPlan != ""; stale != (c.status != http.StatusAccepted) || page.Plan.SupersededBy != "" {
				t.Fatalf("newer_plan %q, superseded_by %q", page.Plan.NewerPlan, page.Plan.SupersededBy)
			}
			r := f.do("POST", "/v1/runs", f.token(map[string]any{"pipeline_id": "50"}), runRequest(map[string]any{"plan": main.Plan.ID}))
			if r.status != c.status || !strings.Contains(string(r.body), c.want) {
				t.Fatalf("apply: %d %s", r.status, r.body)
			}
			if r.status == http.StatusAccepted {
				if run := f.waitRun(f.token(nil), r.doc["run"].(map[string]any)["id"].(string)); run.Run.Status != "applied" || run.Run.Plan != main.Plan.ID {
					t.Fatalf("run %+v", run.Run)
				}
			}
		})
	}
}
