package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/server"
)

const defaultPlanConfig = `
apply_from = "default-branch"
plan_default_branch = true
poll_every = "1s"
`

func waitWritPlan(t *testing.T, f *fixture, after, status string) server.PlanInfo {
	t.Helper()
	var found server.PlanInfo
	until(t, "Writ's "+status+" plan", func() bool {
		r := f.do("GET", "/v1/plans?stack=network&started_by=writ", f.token(nil), nil)
		var doc server.RemotePlans
		if err := json.Unmarshal(r.body, &doc); err != nil || r.status != http.StatusOK {
			t.Fatalf("list Writ plans: %d %s", r.status, r.body)
		}
		for _, p := range doc.Plans {
			if p.ID != "" && p.ID != after && p.Status == status {
				found = p
				return true
			}
		}
		return false
	})
	return found
}

func postAsPerson(f *fixture, path string, body []byte, user string) response {
	sess := &server.Session{ID: "review-session", Display: "reviewer", Person: "gitlab/user/" + user,
		Issuer: "gitlab", Subject: user, Teams: []string{"reviewers"}, EndsAt: time.Now().Add(time.Hour)}
	status, out := f.srv.Post(httptest.NewRequest("POST", "/ui/", nil), sess, path, body)
	r := response{status: status, body: out}
	_ = json.Unmarshal(out, &r.doc)
	return r
}

func TestAutomaticDefaultBranchPlan(t *testing.T) {
	f, setPlan := applyFromFixture(t, defaultPlanConfig+`plan_ttl = "2s"`)
	files := changed("resource \"random_pet\" \"extra\" {}\n")
	branch := f.gitlab.Commit(4242, "topic", files)
	head := f.gitlab.Commit(4242, "main", files)
	f.gitlab.Merge(4242, 42, head, branch)
	p := waitWritPlan(t, f, "", server.PlanApproved)
	if p.StartedBy != server.StartedByWrit || p.Author.Display != "Writ" || p.Source.Commit != head || p.Source.Ref != "refs/heads/main" {
		t.Fatalf("plan = %+v", p)
	}
	var origin map[string]int64
	if err := json.Unmarshal(p.Origin, &origin); err != nil || origin["merged_request"] != 42 || len(origin) != 1 {
		t.Fatalf("automatic plan origin = %s, %v", p.Origin, err)
	}
	stored, err := f.store.Plan(context.Background(), p.ID, time.Now())
	if err != nil || stored.Merge.Number != 42 || stored.Merge.UserID != "2002" {
		t.Fatalf("saved merge = %+v, %v", stored.Merge, err)
	}

	files["README.md"] = forgetest.File{Content: "documentation\n"}
	next := f.gitlab.Commit(4242, "main", files)
	until(t, "poll of an unrelated commit", func() bool {
		r, err := f.store.Repo(context.Background(), "infra")
		return err == nil && r.Head == next
	})
	list, _, err := f.store.Plans(context.Background(), control.PlanFilter{StartedBy: control.StartedByWrit, Limit: 10}, time.Now())
	if err != nil || len(list) != 1 || list[0].ID != p.ID {
		t.Fatalf("after the unrelated commit: %d Writ plans, %v", len(list), err)
	}

	q := waitWritPlan(t, f, p.ID, server.PlanApproved)
	if q.Source.Commit != next || q.NewerPlan != "" {
		t.Fatalf("replacement after expiry = %+v", q)
	}
	stored, err = f.store.Plan(context.Background(), q.ID, time.Now())
	if err != nil || stored.Merge.Number != 42 {
		t.Fatalf("replacement merge = %+v, %v", stored.Merge, err)
	}

	ci := f.mrPlan(next, "main", "network", "104")
	old := f.waitPlan(f.token(nil), q.ID)
	if old.Plan.NewerPlan != ci.Plan.ID {
		t.Fatalf("the newer CI plan %s did not supersede plan %s: %+v", ci.Plan.ID, q.ID, old.Plan)
	}
	setPlan(tofuPlanJSONOf("["+petNoOp+"]", outputSame, "[]"))
	body, _ := io.ReadAll(runRequest(map[string]any{"plan": ci.Plan.ID}))
	r := postAsPerson(f, "/v1/runs", body, "2002")
	if r.status != http.StatusAccepted {
		t.Fatalf("apply: %d %s", r.status, r.body)
	}
	run := f.waitRun(f.token(nil), r.doc["run"].(map[string]any)["id"].(string))
	if run.Run.Status != server.RunApplied {
		t.Fatalf("run = %+v; %s", run.Run, run.Text)
	}
	waitWritPlan(t, f, ci.Plan.ID, server.PlanNoChanges)
}

func TestAutomaticDefaultBranchPlanApproval(t *testing.T) {
	f := tofuFixtureEdit(t, &fakeTofu{plan: createOnly}, uidLines(t), withApprovals(t, func(text string) string {
		return text + defaultPlanConfig
	}))
	f.addInfra()
	files := changed("resource \"random_pet\" \"merger\" {}\n")
	branch := f.gitlab.Commit(4242, "topic", files)
	head := f.gitlab.Commit(4242, "main", files)
	f.gitlab.Merge(4242, 42, head, branch)
	p := waitWritPlan(t, f, "", server.PlanPending)
	path := "/v1/plans/" + p.ID + "/approvals"
	if r := postAsPerson(f, path, nil, "2002"); r.status != http.StatusForbidden || !strings.Contains(string(r.body), "merged the change") {
		t.Fatalf("the merger's approval: %d %s", r.status, r.body)
	}
	if r := postAsPerson(f, path, nil, "3003"); r.status != http.StatusOK {
		t.Fatalf("a teammate's approval: %d %s", r.status, r.body)
	}
	got := f.waitPlan(f.token(nil), p.ID)
	if got.Plan.Status != server.PlanApproved || len(got.Plan.Approvals.ApprovedBy) != 1 {
		t.Fatalf("plan after approval = %+v", got.Plan)
	}
	body, _ := io.ReadAll(runRequest(map[string]any{"plan": p.ID}))
	r := postAsPerson(f, "/v1/runs", body, "2002")
	if r.status != http.StatusAccepted {
		t.Fatalf("apply Writ's saved plan: %d %s", r.status, r.body)
	}
	run := f.waitRun(f.token(nil), r.doc["run"].(map[string]any)["id"].(string))
	if run.Run.Status != server.RunApplied || run.Run.Plan != p.ID {
		t.Fatalf("run = %+v; %s", run.Run, run.Text)
	}
}

func TestPlanDefaultBranchConfig(t *testing.T) {
	for _, tc := range []struct {
		name, top, repo string
		enabled         bool
		override        *bool
	}{
		{name: "defaults"},
		{name: "top-level enabled", top: "plan_default_branch = true", enabled: true},
		{name: "repository disables", top: "plan_default_branch = true", repo: "plan_default_branch = false", enabled: true, override: new(bool)},
		{name: "restriction overrides server", repo: "plan_default_branch = true", override: func() *bool { b := true; return &b }()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, withForge(t, tc.top+`
repo {
  name = "infra"
  forge = "gitlab"
  project = "example/infra"
  `+tc.repo+`
}
`))
			override := f.cfg.Repos[0].PlanDefaultBranch
			if f.cfg.PlanDefaultBranch != tc.enabled || (override == nil) != (tc.override == nil) ||
				override != nil && *override != *tc.override {
				t.Fatalf("plan_default_branch: top-level = %t, repo = %v", f.cfg.PlanDefaultBranch, override)
			}
		})
	}
}
