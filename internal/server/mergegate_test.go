package server_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

// The merge gate answers a merge request's job by how its commit's app
// compares with main's head and with main's plans of app: unchanged, a
// plan, or a 409 while main's plan waits for its apply or is being made.
func TestMergeGate(t *testing.T) {
	t.Parallel()
	runner := &fakeTofu{}
	f := writeBackFixture(t, runner, true, "")
	setPlan := func(p func() (tofu.Plan, error)) {
		runner.mu.Lock()
		runner.plan = p
		runner.mu.Unlock()
	}
	type answer struct {
		status int
		header http.Header
		doc    server.RemotePlan
	}
	// post asks to plan app at sha of branch as merge request 42's job.
	post := func(sha, branch string, skip bool) answer {
		t.Helper()
		tok := f.token(map[string]any{"sha": sha, "ref": branch, "ref_path": "refs/heads/" + branch})
		r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
			m["source"], m["stacks"], m["hints"] = map[string]any{}, []string{"app"}, map[string]any{"merge_request": 42}
			if skip {
				m["skip_merge_gate"] = true
			}
		}))
		var a answer
		a.status, a.header = r.status, r.header
		if err := json.Unmarshal(r.body, &a.doc); err != nil {
			t.Fatalf("plan: %d %s", r.status, r.body)
		}
		if r.status == http.StatusAccepted {
			a.doc = f.waitPlan(tok, a.doc.Plan.Ref)
		}
		return a
	}
	gate := func(t *testing.T, a answer, status int, outcome, says string) {
		t.Helper()
		if a.status != status || a.doc.MergeGate == nil || a.doc.MergeGate.Outcome != outcome || a.doc.Plan != nil ||
			says != "" && (len(a.doc.Diagnostics) != 1 || a.doc.Diagnostics[0].Message != says) {
			b, _ := json.Marshal(a.doc)
			t.Fatalf("got %d %s, want %d and the gate %s saying %q", a.status, b, status, outcome, says)
		}
		retry := outcome == server.GatePlanning || outcome == server.GateApplying
		if got := a.header.Get(server.RetryHeader) == server.RetryMergeGate && a.header.Get("Retry-After") == "20"; got != retry {
			t.Errorf("the answer is marked to ask again: %v, want %v: %v", got, retry, a.header)
		}
	}
	planned := func(t *testing.T, a answer) {
		t.Helper()
		if a.status != http.StatusAccepted || a.doc.Plan == nil || a.doc.Plan.Status != server.PlanPreview {
			b, _ := json.Marshal(a.doc)
			t.Fatalf("got %d %s, want a preview", a.status, b)
		}
	}
	summaries := func() []string {
		var out []string
		rows, _, err := f.store.AuditRows(t.Context(), control.AuditFilter{Op: "plan", Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range rows {
			if strings.HasPrefix(e.Summary, "merge gate: ") {
				out = append(out, e.Summary)
			}
		}
		return out
	}

	head := f.gitlab.Commit(4242, "main", tofuFiles())
	t.Run("a merge request that leaves app as main has it plans nothing", func(t *testing.T) {
		files := tofuFiles()
		files["README.md"] = forgetest.File{Content: "# infra\n"}
		a := post(f.gitlab.Commit(4242, "readme", files), "readme", false)
		gate(t, a, http.StatusOK, server.GateUnchanged, "")
		if g := a.doc.MergeGate; g.Head != head || g.Env != "prod" || g.Stack != "app" || !a.doc.OK {
			t.Errorf("the gate's answer: %+v", g)
		}
		if got := summaries(); !slices.Equal(got, []string{"merge gate: the merge request leaves the stack unchanged"}) {
			t.Errorf("the audit rows' summaries: %q", got)
		}
	})
	t.Run("with no plan of main, a change plans", func(t *testing.T) {
		planned(t, post(f.commitNote("first", "first"), "first", false))
	})

	// main's plan of its first commit finds no changes: app as it is
	// there is applied.
	setPlan(tofuPlanJSONOf("["+petNoOp+"]", outputSame, "[]"))
	if p := f.planAt(head, "main", 0); p.Plan.Status != server.PlanNoChanges {
		t.Fatalf("main's first plan: %+v", p.Plan)
	}
	setPlan(nil)
	merged := f.commitNote("main", "merged")
	mainPlan := f.planAt(merged, "main", 0)
	if mainPlan.Plan.Status != server.PlanReady {
		t.Fatalf("main's plan of the merge: %+v", mainPlan.Plan)
	}
	t.Run("while main's plan waits, a change is refused", func(t *testing.T) {
		a := post(f.commitNote("second", "second"), "second", false)
		gate(t, a, http.StatusConflict, server.GateClosed, "app@prod has merged changes that are not applied. Apply plan "+mainPlan.Plan.ID[:8]+
			" first ("+f.cfg.URL+"/ui/plans/"+mainPlan.Plan.ID+"), then retry this job.")
		if g := a.doc.MergeGate; g.Plan != mainPlan.Plan.ID || g.URL != f.cfg.URL+"/ui/plans/"+mainPlan.Plan.ID || g.Head != merged {
			t.Errorf("the gate's answer: %+v", g)
		}
	})
	t.Run("a merge request of what is applied plans", func(t *testing.T) {
		planned(t, post(f.gitlab.Commit(4242, "revert", tofuFiles()), "revert", false))
	})
	t.Run("a job that skips the gate plans, and says so", func(t *testing.T) {
		a := post(f.commitNote("anyway", "anyway"), "anyway", true)
		planned(t, a)
		if !strings.Contains(string(a.doc.Plan.Origin), `"merge_gate":"skipped"`) {
			t.Errorf("the plan's origin: %s", a.doc.Plan.Origin)
		}
		if got := summaries(); !slices.Contains(got, "merge gate: skipped with --skip-merge-gate") {
			t.Errorf("the audit rows' summaries: %q", got)
		}
		f.waitNote(t, 42, "Planned with `--skip-merge-gate`: the plan may include changes merged to the default branch that are not applied yet.")
	})

	// main moves on, and Writ has not planned its head. A tick of the
	// planner may start that plan at any time, so it is held.
	held := make(chan struct{})
	runner.mu.Lock()
	runner.gate = held
	runner.mu.Unlock()
	f.commitNote("main", "merged again")
	t.Run("before Writ plans main's head, a change waits", func(t *testing.T) {
		defer func() {
			runner.mu.Lock()
			runner.gate = nil
			runner.mu.Unlock()
			close(held)
		}()
		gate(t, post(f.commitNote("third", "third"), "third", false), http.StatusConflict, server.GatePlanning,
			"app@prod has merged changes that are not applied. Writ is planning the default branch: apply that plan first, then retry this job.")
	})
	t.Run("while main's plan is refused, a fix plans", func(t *testing.T) {
		setPlan(func() (tofu.Plan, error) { return tofu.Plan{}, &tofu.StepError{Step: "plan", Code: 1} })
		mainHead := f.commitNote("main", "broken")
		if p := f.planAt(mainHead, "main", 0); p.Plan.Status != server.PlanRefused {
			t.Fatalf("main's plan: %+v", p.Plan)
		}
		setPlan(nil)
		planned(t, post(f.commitNote("fix", "fix"), "fix", false))
	})
	t.Run("while main's plan is made, a change waits", func(t *testing.T) {
		release := make(chan struct{})
		setPlan(func() (tofu.Plan, error) { <-release; return createOnly() })
		defer close(release)
		mainHead := f.commitNote("main", "slow")
		r := f.do("POST", "/v1/plans", mainJob(f, mainHead), planRequest(func(m map[string]any) {
			m["source"], m["stacks"] = map[string]any{}, []string{"app"}
		}))
		if r.status != http.StatusAccepted {
			t.Fatalf("main's plan: %d %s", r.status, r.body)
		}
		a := post(f.commitNote("fourth", "fourth"), "fourth", false)
		gate(t, a, http.StatusConflict, server.GatePlanning, "")
		if ref := r.doc["plan"].(map[string]any)["ref"].(string); a.doc.MergeGate.Plan != ref {
			t.Errorf("the gate names plan %q, want main's %s", a.doc.MergeGate.Plan, ref)
		}
	})
}
