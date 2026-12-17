package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

// mrApplies gives the apply grant to the merge request team used by
// the test sessions.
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

// applyFromFixture has a repository whose plans need no approval.
// It returns a function that replaces the stand-in's OpenTofu plan.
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

// A saved default-branch plan can apply while its stack sources match
// the branch's current head.
func TestApplyFromDefaultBranch(t *testing.T) {
	t.Parallel()

	pet := func(name string) map[string]forgetest.File {
		return changed(fmt.Sprintf("resource \"random_pet\" %q {}\n", name))
	}

	for _, c := range []struct {
		name string
		// branch is where the plan's commit is; then, when set, moves
		// main on with its files before the apply.
		branch string
		files  map[string]forgetest.File
		then   map[string]forgetest.File
		status int
		class  string
		want   string
	}{
		{"a branch's plan", "feat/y", pet("a"), nil, http.StatusConflict, "state",
			"is of branch feat/y and repository infra applies only plans of its default branch, main. Merge the change, then apply the default-branch plan."},
		{"the plan of main's head", "main", pet("b"), nil, http.StatusAccepted, "", ""},
		{"the plan of main after main moved", "main", pet("c"), pet("d"), http.StatusConflict, "state", "and main is now at"},
		{"the plan of main after a commit that leaves the stack alone", "main", pet("e"), func() map[string]forgetest.File {
			files := pet("e")
			files["README.md"] = forgetest.File{Content: "a new readme\n"}
			return files
		}(), http.StatusAccepted, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, _ := applyFromFixture(t, "")
			p := f.mrPlan(f.gitlab.Commit(4242, c.branch, c.files), c.branch, "network", "20")
			want := server.PlanReady
			if c.branch != "main" {
				want = server.PlanPreview
			}
			if p.Plan.Status != want {
				t.Fatalf("plan %+v", p.Plan)
			}
			if c.then != nil {
				f.gitlab.Commit(4242, "main", c.then)
			}
			r := f.do("POST", "/v1/runs", f.person("2002", "infra_mr"), runRequest(map[string]any{"plan": p.Plan.ID}))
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
			got := f.waitPlan(f.person("2002", "infra_mr"), p.Plan.ID)
			if got.Plan.Status != want || !strings.Contains(got.Plan.ApplyBlocked, c.want) || decodeApplyVerdict(t, r.body).Reason != got.Plan.ApplyVerdict.Reason {
				t.Fatalf("the plan says it may apply: %+v", got.Plan)
			}
			if n := len(f.tofu.appliedSoFar()); n != 0 {
				t.Fatalf("OpenTofu applied %d times", n)
			}
		})
	}
}

func TestApplySourceChangedGuidance(t *testing.T) {
	t.Parallel()
	f, setPlan := applyFromFixture(t, "")
	files := changed("resource \"random_pet\" \"old\" {}\n")
	p := f.mrPlan(f.gitlab.Commit(4242, "main", files), "main", "network", "101").Plan
	head := f.gitlab.Commit(4242, "main", changed("resource \"random_pet\" \"new\" {}\n"))
	person := f.person("2002", "infra_mr")

	check := func(want string) {
		t.Helper()
		r := f.do("POST", "/v1/runs", person, runRequest(map[string]any{"plan": p.ID}))
		v := decodeApplyVerdict(t, r.body)
		if r.status != http.StatusConflict || v.Reason != server.ApplySourceChanged || !strings.Contains(v.Fix, want) {
			t.Fatalf("apply: %d %s, want guidance %q", r.status, r.body, want)
		}
	}
	check("Run writ plan --remote --default-branch --repo infra --stack network --env prod.")

	finish := make(chan struct{})
	defer close(finish)
	setPlan(func() (tofu.Plan, error) {
		<-finish
		return createOnly()
	})
	token := f.token(map[string]any{"sha": head, "pipeline_id": "102", "ref": "main", "ref_path": "refs/heads/main"})
	r := f.do("POST", "/v1/plans", token, planRequest(func(m map[string]any) { m["stacks"] = []string{"network"} }))
	var started server.RemotePlan
	if err := json.Unmarshal(r.body, &started); err != nil || r.status != http.StatusAccepted || started.Plan == nil {
		t.Fatalf("plan the new head: %d %s", r.status, r.body)
	}
	check("Writ is planning the new head. Run writ plan --remote --default-branch --repo infra --stack network --env prod to get the plan ID.")
}

func TestApplySourceChangedGuidanceWithUI(t *testing.T) {
	t.Parallel()
	f, setPlan := applyFromFixture(t, "", func(o *server.Options) { o.Config.UI = true })
	p := f.mrPlan(f.gitlab.Commit(4242, "main", changed("resource \"random_pet\" \"old\" {}\n")), "main", "network", "101").Plan
	head := f.gitlab.Commit(4242, "main", changed("resource \"random_pet\" \"new\" {}\n"))
	person := f.person("2002", "infra_mr")
	check := func(key, fix string) {
		t.Helper()
		r := f.do("POST", "/v1/runs", person, runRequest(map[string]any{"plan": p.ID}))
		v := decodeApplyVerdict(t, r.body)
		if r.status != http.StatusConflict || v.Reason != server.ApplySourceChanged ||
			v.FixPlan != key || v.Fix != fix {
			t.Fatalf("apply: %d %s, want plan %s and fix %q", r.status, r.body, key, fix)
		}
	}
	const planCommand = "writ plan --remote --default-branch --repo infra --stack network --env prod"
	check(p.ID, "Run "+planCommand+".")

	finish := make(chan struct{})
	defer close(finish)
	setPlan(func() (tofu.Plan, error) {
		<-finish
		return createOnly()
	})
	token := f.token(map[string]any{"sha": head, "pipeline_id": "102", "ref": "main", "ref_path": "refs/heads/main"})
	r := f.do("POST", "/v1/plans", token, planRequest(func(m map[string]any) { m["stacks"] = []string{"network"} }))
	var started server.RemotePlan
	if err := json.Unmarshal(r.body, &started); err != nil || r.status != http.StatusAccepted || started.Plan == nil {
		t.Fatalf("plan the new head: %d %s", r.status, r.body)
	}
	check(started.Plan.Ref, "Writ is planning the new head. Run "+planCommand+" to get the plan ID.")
}

func TestApplyFromRefusesSpeculative(t *testing.T) {
	t.Parallel()
	f, tok := devServer(t, &fakeTofu{plan: createOnly})
	id := keptSpeculative(t, f)
	r := f.do("POST", "/v1/runs", tok, runRequest(map[string]any{"plan": id}))
	if r.status != http.StatusConflict || r.class() != "state" || !strings.Contains(string(r.body), "is of files a client sent") {
		t.Fatalf("a speculative plan's apply: %d %s", r.status, r.body)
	}
}

// A newer default-branch plan makes an earlier one stale.
func TestApplyFromStaleness(t *testing.T) {
	t.Parallel()

	merged := changed("resource \"random_pet\" \"s\" {}\n")
	for _, c := range []struct {
		name string
		// later is the branch a newer plan of network is made on, with
		// files.
		later  string
		files  map[string]forgetest.File
		status int
		want   string
	}{
		{"a branch's push after the merge", "feat/z", changed("resource \"random_pet\" \"z\" {}\n"), http.StatusAccepted, ""},
		{"a newer plan of main", "main", func() map[string]forgetest.File {
			return changed("resource \"random_pet\" \"new_main\" {}\n")
		}(), http.StatusConflict, "A newer plan replaced this one"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, _ := applyFromFixture(t, "")
			// A plan of main comes from no merge request, and the branch's
			// from another one, so no plan supersedes another by its
			// merge request. The branch's job skips the merge gate, which
			// would hold it until main's plan applies.
			plan := func(sha, branch, pipeline string, mr int) server.RemotePlan {
				t.Helper()
				tok := f.token(map[string]any{"sha": sha, "pipeline_id": pipeline, "ref": branch, "ref_path": "refs/heads/" + branch})
				r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
					m["hints"] = map[string]any{"merge_request": mr}
					m["skip_merge_gate"] = branch != "main"
				}))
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
			// A list of plans names the same newer plan as each plan's own
			// document, so a list tells a stale plan from one that can apply.
			var list server.RemotePlans
			if r := f.do("GET", "/v1/plans?env=prod&stack=network", f.token(nil), nil); r.status != http.StatusOK || json.Unmarshal(r.body, &list) != nil || len(list.Plans) < 2 {
				t.Fatalf("the plans of network@prod: %d %s", r.status, r.body)
			}
			for _, p := range list.Plans {
				if own := f.waitPlan(f.token(nil), p.ID).Plan.NewerPlan; p.NewerPlan != own {
					t.Errorf("the list's plan %s names newer plan %q, and its own document %q", p.ID, p.NewerPlan, own)
				}
			}
			// hide_stale leaves out the plan a newer plan replaced and keeps
			// every other.
			var kept server.RemotePlans
			if r := f.do("GET", "/v1/plans?env=prod&stack=network&hide_stale=true", f.token(nil), nil); r.status != http.StatusOK || json.Unmarshal(r.body, &kept) != nil {
				t.Fatalf("the plans of network@prod without the stale: %d %s", r.status, r.body)
			}
			wantKept := len(list.Plans)
			if page.Plan.NewerPlan != "" {
				wantKept--
			}
			if len(kept.Plans) != wantKept || slices.ContainsFunc(kept.Plans, func(p server.PlanInfo) bool { return p.ID == main.Plan.ID }) != (page.Plan.NewerPlan == "") {
				t.Errorf("hide_stale lists %d of %d plans, and main's plan %s, newer plan %q, is listed in them", len(kept.Plans), len(list.Plans), main.Plan.ID, page.Plan.NewerPlan)
			}
			r := f.do("POST", "/v1/runs", f.person("2002", "infra_mr"), runRequest(map[string]any{"plan": main.Plan.ID}))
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

// The request must ask Writ to read the default branch for the plan to
// apply. The commit ID alone does not establish the source branch.
func TestApplyFromAPersonsPlans(t *testing.T) {
	t.Parallel()
	f, _ := applyFromFixture(t, "")
	sess := &server.Session{ID: "S1", Display: "carol", Person: "gitlab/user/3003", Issuer: "sso", Subject: "3003", Teams: []string{"infra_mr"}, EndsAt: time.Now().Add(time.Hour)}
	post := func(path string, body *bytes.Reader) (int, []byte) {
		b, _ := io.ReadAll(body)
		return f.srv.Post(httptest.NewRequest("POST", "/ui/", nil), sess, path, b)
	}
	plan := func(source map[string]any, want string) *server.PlanInfo {
		t.Helper()
		status, out := post("/v1/plans", planRequest(func(m map[string]any) {
			m["source"] = source
			delete(m, "hints")
		}))
		var started server.RemotePlan
		if err := json.Unmarshal(out, &started); status != http.StatusAccepted || err != nil || started.Plan == nil {
			t.Fatalf("carol's plan of %v: %d %s", source, status, out)
		}
		p := f.waitPlan(f.token(nil), started.Plan.Ref)
		if p.Plan.Status != want {
			t.Fatalf("carol's plan of %v is %s, want %s: %s", source, p.Plan.Status, want, p.Text)
		}
		return p.Plan
	}

	head := f.gitlab.Commit(4242, "main", changed("resource \"random_pet\" \"one\" {}\n"))
	named := plan(map[string]any{"repo": "infra", "commit": head}, server.PlanPreview)
	if named.Source.Ref != "" || named.Source.Commit != head {
		t.Fatalf("the plan of a commit carol named is of %+v", named.Source)
	}
	status, out := post("/v1/runs", runRequest(map[string]any{"plan": named.ID}))
	if want := "is of a commit with no branch and repository infra applies only plans of its default branch, main"; status != http.StatusConflict || !strings.Contains(string(out), want) {
		t.Fatalf("an apply of the plan of a commit carol named: %d %s, want 409 with %q", status, out, want)
	}

	// The default branch moves on, which no poll has read.
	next := f.gitlab.Commit(4242, "main", changed("resource \"random_pet\" \"two\" {}\n"))
	branch := plan(map[string]any{"repo": "infra", "default_branch": true}, server.PlanReady)
	if want := (server.PlanSourceInfo{Kind: "commit", Repo: "infra", Ref: "refs/heads/main", Commit: next, RefCheck: "on-ref"}); branch.Source != want {
		t.Fatalf("carol's plan of the default branch is of %+v, want %+v", branch.Source, want)
	}
	status, out = post("/v1/runs", runRequest(map[string]any{"plan": branch.ID}))
	var started server.RemoteRun
	if err := json.Unmarshal(out, &started); status != http.StatusAccepted || err != nil || started.Run == nil {
		t.Fatalf("an apply of carol's plan of the default branch: %d %s", status, out)
	}
	if run := f.waitRun(f.token(nil), started.Run.ID); run.Run.Status != "applied" || run.Run.Plan != branch.ID || run.Run.Actor.Display != "carol" {
		t.Fatalf("run %+v: %s", run.Run, run.Text)
	}
}

func TestApplyFromFastForward(t *testing.T) {
	t.Parallel()
	f, _ := applyFromFixture(t, "")
	sha := f.gitlab.Commit(4242, "topic", changed("resource \"random_pet\" \"preview\" {}\n"))
	preview := f.mrPlan(sha, "topic", "network", "100").Plan

	f.gitlab.PointBranch(4242, "main", sha)
	person := f.person("2002", "infra_mr")
	r := f.do("POST", "/v1/plans", person, planRequest(func(m map[string]any) {
		m["source"] = map[string]any{"repo": "infra", "default_branch": true}
		delete(m, "hints")
	}))
	if r.status != http.StatusAccepted {
		t.Fatalf("plan the default branch: %d %s", r.status, r.body)
	}
	main := f.waitPlan(person, r.doc["plan"].(map[string]any)["ref"].(string)).Plan
	if main.ID == preview.ID || main.Source.Commit != preview.Source.Commit || main.Source.Ref != "refs/heads/main" {
		t.Fatalf("default-branch plan %s of %+v, preview %s of %+v", main.ID, main.Source, preview.ID, preview.Source)
	}

	if r := f.do("POST", "/v1/runs", person, runRequest(runPlanID(preview.ID))); r.status != http.StatusConflict ||
		decodeApplyVerdict(t, r.body).Reason != server.ApplyNotDefaultBranch {
		t.Fatalf("apply the preview after a fast-forward: %d %s", r.status, r.body)
	}
	if run := f.tofuRun(person, runPlanID(main.ID)); run.Run.Status != server.RunApplied {
		t.Fatalf("apply the default-branch plan: %s", run.Run.Status)
	}
}
