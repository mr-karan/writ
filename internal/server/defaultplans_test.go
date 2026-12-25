package server_test

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

const defaultPlanConfig = `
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
	t.Parallel()
	var advance atomic.Int64
	f, setPlan := applyFromFixture(t, defaultPlanConfig+`plan_ttl = "10m"`, func(o *server.Options) {
		o.Now = func() time.Time { return time.Now().Add(time.Duration(advance.Load())) }
	})
	files := changed("resource \"random_pet\" \"extra\" {}\n")
	branch := f.gitlab.Commit(4242, "topic", files)
	f.mrPlan(branch, "topic", "network", "101")
	head := f.gitlab.Commit(4242, "main", files)
	f.gitlab.Merge(4242, 42, head, branch)
	p := waitWritPlan(t, f, "", server.PlanReady)
	if p.StartedBy != server.StartedByWrit || p.Author.Display != "Writ" || p.Source.Commit != head || p.Source.Ref != "refs/heads/main" {
		t.Fatalf("plan = %+v", p)
	}
	var origin map[string]int64
	if err := json.Unmarshal(p.Origin, &origin); err != nil || origin["merged_request"] != 42 || len(origin) != 1 {
		t.Fatalf("automatic plan origin = %s, %v", p.Origin, err)
	}
	stored, err := f.store.Plan(context.Background(), p.ID, time.Now())
	if err != nil || stored.Merge.Number != 42 || stored.Merge.UserID != "2002" || stored.Merge.AuthorUserID != "1001" || stored.Merge.AuthorDisplay != "Alice" {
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

	// Nothing wakes the planner when a plan expires: its next tick does.
	advance.Store(int64(11 * time.Minute))
	q := waitWritPlan(t, f, p.ID, server.PlanReady)
	if q.Source.Commit != next || q.NewerPlan != "" {
		t.Fatalf("replacement after expiry = %+v", q)
	}
	stored, err = f.store.Plan(context.Background(), q.ID, time.Now())
	if err != nil || stored.Merge.Number != 42 {
		t.Fatalf("replacement merge = %+v, %v", stored.Merge, err)
	}

	ci := f.mrPlan(next, "main", "network", "104")
	if ci.Plan.ID != q.ID || ci.Plan.Ref != q.Ref {
		t.Fatalf("CI did not reuse Writ's plan %s: %+v", q.ID, ci.Plan)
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

// The planner plans the branch's head at the Git host, never an older
// head the poll read before a merge. Here the poll, once a minute, read
// commit before while main is at merged: the planner asks the poll to read
// main and plans merged, with no plan of before.
func TestAutomaticDefaultBranchPlanWaitsForPoll(t *testing.T) {
	t.Parallel()
	f, _ := applyFromFixture(t, "")
	ctx := t.Context()
	branch := f.gitlab.Commit(4242, "topic", changed("resource \"random_pet\" \"extra\" {}\n"))
	f.mrPlan(branch, "topic", "network", "101")

	before := f.gitlab.Commit(4242, "main", changed("resource \"random_pet\" \"before\" {}\n"))
	merged := f.gitlab.Commit(4242, "main", changed("resource \"random_pet\" \"merged\" {}\n"))
	now := time.Now()
	changes := &control.DefaultPlanChanges{Changed: []control.DefaultPlanTarget{{Stack: "network", Commit: before, Digest: "before"}}}
	if err := f.store.RecordHeadWithPlans(ctx, control.Commit{Repo: "infra", SHA: before, ReadAt: now}, now, nil, changes); err != nil {
		t.Fatal(err)
	}

	f.srv.WakeDefaultPlans()
	if p := waitWritPlan(t, f, "", server.PlanReady); p.Source.Commit != merged {
		t.Fatalf("Writ planned %s, want main's head %s", p.Source.Commit, merged)
	}
	list, _, err := f.store.Plans(ctx, control.PlanFilter{StartedBy: control.StartedByWrit, Limit: 10}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.Source.Commit == before {
			t.Errorf("Writ planned the stale head %s: plan %s", before, p.Ref)
		}
	}
}

func TestAutomaticDefaultBranchPlanSkipsMissingForge(t *testing.T) {
	t.Parallel()
	f := tofuFixtureEdit(t, &fakeTofu{plan: createOnly}, uidLines(t), func(text string) string {
		return strings.Replace(withForge(t, defaultPlanConfig)(text), "limits {\n", "limits {\n  plans_per_principal = 1\n", 1)
	})
	f.addInfra()
	files := changed("resource \"random_pet\" \"extra\" {}\n")
	branch := f.gitlab.Commit(4242, "topic", files)
	f.mrPlan(branch, "topic", "network", "101")

	ctx := t.Context()
	now := time.Now().Add(-time.Hour)
	const oldHead = "1111111111111111111111111111111111111111"
	const newHead = "2222222222222222222222222222222222222222"
	stale := control.Repo{Name: "stale", Forge: "gone", Kind: control.GitLab, ForgeURL: "https://gone.example", Project: "old/infra",
		ProjectID: "999", DefaultBranch: "main", Origin: control.FromAPI, AddedBy: "admin", AddedAt: now}
	if err := f.store.AddRepo(ctx, stale, control.Commit{Repo: stale.Name, SHA: oldHead, ReadAt: now},
		control.Entry{At: now, Kind: "repo-added", Decision: control.Allowed}, nil); err != nil {
		t.Fatal(err)
	}
	changes := &control.DefaultPlanChanges{Changed: []control.DefaultPlanTarget{{Stack: "network", Commit: newHead, Digest: "d"}}}
	if err := f.store.RecordHeadWithPlans(ctx, control.Commit{Repo: stale.Name, SHA: newHead, ReadAt: now}, now, nil, changes); err != nil {
		t.Fatal(err)
	}

	head := f.gitlab.Commit(4242, "main", files)
	token := f.token(nil)
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		r := f.do("GET", "/v1/plans?stack=network&started_by=writ", token, nil)
		var doc server.RemotePlans
		if err := json.Unmarshal(r.body, &doc); err != nil || r.status != http.StatusOK {
			t.Fatalf("list Writ plans: %d %s", r.status, r.body)
		}
		for _, p := range doc.Plans {
			if p.Source.Commit == head && p.Source.Repo == "infra" {
				return
			}
		}
	}
	t.Fatalf("Writ did not plan infra's new head %s", head)
}

func TestAutomaticDefaultBranchPlanReplacesUnreadableHead(t *testing.T) {
	t.Parallel()
	f, _ := applyFromFixture(t, defaultPlanConfig)
	ctx := t.Context()
	now := time.Now()

	files := changed("resource \"random_pet\" \"extra\" {}\n")
	branch := f.gitlab.Commit(4242, "topic", files)
	f.mrPlan(branch, "topic", "network", "101")
	// A merge request that changes database plans it, so it lives in prod.
	db := maps.Clone(files)
	db["infra/database/main.tf"] = forgetest.File{Content: db["infra/database/main.tf"].Content + "# a change\n"}
	f.mrPlan(f.gitlab.Commit(4242, "topic-db", db), "topic-db", "database", "102")

	const unavailable = "1111111111111111111111111111111111111111"
	previous := control.Commit{Repo: "infra", SHA: unavailable, ReadAt: now,
		Tree: []control.TreeEntry{{Path: "infra/database/.terraform.lock.hcl", Blob: unavailable}}}
	changes := &control.DefaultPlanChanges{Changed: []control.DefaultPlanTarget{{Stack: "database", Commit: unavailable, Digest: "old"}}}
	if err := f.store.RecordHeadWithPlans(ctx, previous, now, nil, changes); err != nil {
		t.Fatal(err)
	}

	delete(files, "infra/database/.terraform.lock.hcl")
	delete(files, "infra/database/main.tf")
	delete(files, "infra/database/schema.sql")
	head := f.gitlab.Commit(4242, "main", files)
	if p := waitWritPlan(t, f, "", server.PlanReady); p.Source.Commit != head {
		t.Fatalf("Writ planned %s, want %s", p.Source.Commit, head)
	}
	if _, found, err := f.store.DefaultPlanMerge(ctx, "infra", "database", unavailable, "old"); err != nil || found {
		t.Fatalf("removed stack target still present: found %t, err %v", found, err)
	}
}

// The default branch planner plans a stack only in the environments where
// it lives: where writ serve holds its state or a plan of it succeeded.
// A served environment the stack has never been planned or applied in is
// never planned, and a refused plan is not retried at the same head.
func TestAutomaticDefaultBranchPlanScope(t *testing.T) {
	t.Parallel()
	f, setPlan := applyFromFixture(t, defaultPlanConfig+`
env "staging" {
  key = "staging.key"
}
`)
	files := changed("resource \"random_pet\" \"scoped\" {}\n")
	branch := f.gitlab.Commit(4242, "topic", files)
	if p := f.mrPlan(branch, "topic", "network", "101"); p.Plan.Env != "prod" || p.Plan.Status == server.PlanRefused {
		t.Fatalf("the merge request's plan = %+v", p.Plan)
	}
	setPlan(func() (tofu.Plan, error) { return tofu.Plan{}, &tofu.StepError{Step: "plan", Code: 1} })
	head := f.gitlab.Commit(4242, "main", files)
	f.gitlab.Merge(4242, 42, head, branch)

	ctx := context.Background()
	var writ []control.Plan
	until(t, "Writ's refused plan", func() bool {
		var err error
		writ, _, err = f.store.Plans(ctx, control.PlanFilter{StartedBy: control.StartedByWrit, Limit: 10}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return len(writ) > 0 && writ[0].Status == control.RefusedPlan
	})
	if len(writ) != 1 || writ[0].Env != "prod" {
		t.Fatalf("Writ's plans: %+v", writ)
	}
	if repeated, err := f.store.RepeatedDefaultPlanFailure(ctx, writ[0].Ref); err != nil || repeated {
		t.Fatalf("the first refusal counts as a repeat: %v, %v", repeated, err)
	}
	later := time.Now().Add(time.Hour)
	due, err := f.store.DefaultPlansDue(ctx, []string{"infra"}, []string{"prod", "staging"}, later, later, 10)
	if err != nil || len(due) != 0 {
		t.Fatalf("an hour after the refusal, due = %+v, %v", due, err)
	}
}
