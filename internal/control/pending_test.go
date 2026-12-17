package control_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

// PendingApplies lists, for each stack@env, the newest plan of its
// repository's default branch while it waits for a person: planning,
// ready, or applying. A preview never waits, and a newest plan that ended
// another way leaves its stack@env out, even when an older plan is ready.
// A plan of a commit Writ read before the ready plan's commit is not
// newer, and nor is a plan of the ready plan's own commit that failed or
// was refused with no plan id. A plan that policy refused has an id and
// is newer, as it is to an apply.
func TestPendingApplies(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		repo := control.Repo{Name: "infra", Kind: control.GitLab, ProjectID: "42", DefaultBranch: "main", Origin: control.FromAPI, AddedAt: t0}
		if err := s.AddRepo(ctx, repo, control.Commit{Repo: "infra", SHA: strings.Repeat("a", 40), ReadAt: t0}, control.Entry{Kind: "repo-added", Decision: control.Allowed, At: t0}, nil); err != nil {
			t.Fatal(err)
		}
		const main, branch = "refs/heads/main", "refs/heads/feat"
		// Writ read commit c, then commit d.
		c1, c2 := strings.Repeat("c", 40), strings.Repeat("d", 40)
		for i, sha := range []string{c1, c2} {
			if err := s.PutCommit(ctx, control.Commit{Repo: "infra", SHA: sha, ReadAt: t0.Add(time.Duration(i+1) * time.Second)}); err != nil {
				t.Fatal(err)
			}
		}
		at := t0
		commit := c1
		// denied gives a refused plan an id, as a policy's deny does.
		denied := false
		// plan makes a plan of stack@env from ref at commit that ends
		// status, or stays planning when status is planning, and returns
		// its key.
		plan := func(env, stack, ref string, status control.PlanStatus) string {
			t.Helper()
			l.n++
			at = at.Add(time.Minute)
			p := newPlan(fmt.Sprintf("REF%022d", l.n), l.cfg, env, stack, at)
			p.Source = control.PlanSource{Repo: "infra", Ref: ref, Commit: commit, RefCheck: control.OnRef}
			if err := s.CreatePlan(ctx, p, control.TokenUse{}, l.entry("plan")); err != nil {
				t.Fatal(err)
			}
			if status == control.Planning {
				return p.Ref
			}
			res := control.PlanResult{Status: status, MadeAt: at, Tofu: &control.TofuPlan{}}
			if status != control.Failed && (status != control.RefusedPlan || denied) {
				res.ID, res.Changes = fmt.Sprintf("%032x", l.n), 1
			}
			if status == control.Ready {
				res.ExpiresAt, res.Saved = at.Add(time.Hour), []byte("saved")
			}
			if err := s.FinishPlan(ctx, p.Ref, res, l.entry("plan")); err != nil {
				t.Fatal(err)
			}
			return cmpOr(res.ID, p.Ref)
		}
		waits := plan("prod", "app", main, control.Ready)
		plan("prod", "app", branch, control.Preview)
		plan("prod", "dns", branch, control.Preview)
		network := plan("prod", "network", main, control.Ready)
		plan("prod", "network", main, control.Failed)
		plan("prod", "network", main, control.RefusedPlan)
		plan("prod", "queue", main, control.Ready)
		denied = true
		plan("prod", "queue", main, control.RefusedPlan)
		denied = false
		// A ready plan of commit d, then a late plan of commit c.
		commit = c2
		vpc := plan("prod", "vpc", main, control.Ready)
		commit = c1
		plan("prod", "vpc", main, control.NoChanges)
		// A ready plan of commit c, then a failed plan of commit d.
		plan("prod", "edge", main, control.Ready)
		commit = c2
		plan("prod", "edge", main, control.Failed)
		commit = c1
		plan("prod", "cache", main, control.Ready)
		plan("prod", "cache", main, control.NoChanges)
		planning := plan("prod", "web", main, control.Planning)
		staging := plan("staging", "app", main, control.Ready)
		db := plan("staging", "db", main, control.Ready)

		keys := func(plans []control.Plan) []string {
			var out []string
			for _, p := range plans {
				out = append(out, p.Env+" "+p.Stack+" "+string(p.Status)+" "+cmpOr(p.ID, p.Ref))
			}
			return out
		}
		check := func(name, env, stack string, keep func(env, stack string) bool, now time.Time, want ...string) {
			t.Helper()
			got, err := s.PendingApplies(ctx, env, stack, keep, now)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(keys(got), want) {
				t.Errorf("%s: %q, want %q", name, keys(got), want)
			}
		}
		check("every stack", "", "", nil, at,
			"prod app ready "+waits, "prod network ready "+network, "prod vpc ready "+vpc, "prod web planning "+planning, "staging app ready "+staging, "staging db ready "+db)
		check("prod", "prod", "", nil, at, "prod app ready "+waits, "prod network ready "+network, "prod vpc ready "+vpc, "prod web planning "+planning)
		check("app@staging", "staging", "app", nil, at, "staging app ready "+staging)
		check("readable", "", "", func(env, stack string) bool { return stack == "app" }, at, "prod app ready "+waits, "staging app ready "+staging)
		check("after the plans expire", "", "", nil, at.Add(2*time.Hour), "prod web planning "+planning)
	})
}

// DefaultBranchPlans reads a stack@env's newest default-branch plan and
// the source digest of its newest one that applied or found no changes,
// and never a preview's. A failed attempt to plan the same commit again
// leaves the ready plan the newest.
func TestDefaultBranchPlans(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		repo := control.Repo{Name: "infra", Kind: control.GitLab, ProjectID: "42", DefaultBranch: "main", Origin: control.FromAPI, AddedAt: t0}
		if err := s.AddRepo(ctx, repo, control.Commit{Repo: "infra", SHA: strings.Repeat("a", 40), ReadAt: t0}, control.Entry{Kind: "repo-added", Decision: control.Allowed, At: t0}, nil); err != nil {
			t.Fatal(err)
		}
		at := t0
		plan := func(stack, ref, digest string, status control.PlanStatus) {
			t.Helper()
			l.n++
			at = at.Add(time.Minute)
			p := newPlan(fmt.Sprintf("REF%022d", l.n), l.cfg, "prod", stack, at)
			p.Source = control.PlanSource{Repo: "infra", Ref: ref, Commit: strings.Repeat("c", 40), RefCheck: control.OnRef}
			p.SourceDigest = digest
			if err := s.CreatePlan(ctx, p, control.TokenUse{}, l.entry("plan")); err != nil {
				t.Fatal(err)
			}
			res := control.PlanResult{ID: fmt.Sprintf("%032x", l.n), Status: status, MadeAt: at, SourceDigest: digest, Tofu: &control.TofuPlan{}}
			if status == control.Failed {
				res.ID = ""
			}
			if status == control.Ready {
				res.ExpiresAt, res.Saved, res.Changes = at.Add(time.Hour), []byte("saved"), 1
			}
			if err := s.FinishPlan(ctx, p.Ref, res, l.entry("plan")); err != nil {
				t.Fatal(err)
			}
		}
		plan("app", "refs/heads/main", "d1", control.NoChanges)
		plan("app", "refs/heads/main", "d2", control.Ready)
		plan("app", "refs/heads/feat", "d3", control.Preview)
		plan("app", "refs/heads/feat", "d4", control.NoChanges)
		plan("network", "refs/heads/main", "d5", control.Ready)
		plan("network", "refs/heads/main", "d5", control.Failed)
		for _, tc := range []struct{ stack, newest, settled string }{
			{"app", "ready d2", "d1"},
			{"network", "ready d5", ""},
			{"dns", "", ""},
		} {
			got, err := s.DefaultBranchPlans(ctx, "prod", tc.stack, at)
			if err != nil {
				t.Fatal(err)
			}
			newest := ""
			if got.Newest != nil {
				newest = string(got.Newest.Status) + " " + got.Newest.SourceDigest
			}
			if newest != tc.newest || got.Settled != tc.settled {
				t.Errorf("%s: newest %q settled %q, want %q and %q", tc.stack, newest, got.Settled, tc.newest, tc.settled)
			}
		}
	})
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// TestPlanMergeOldAndNewRows verifies that PlanMerge round-trips author
// fields on new rows and reads old JSON rows saved before author fields
// existed with no migration.
func TestPlanMergeOldAndNewRows(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		repo := control.Repo{Name: "infra", Kind: control.GitLab, ProjectID: "42", DefaultBranch: "main", Origin: control.FromAPI, AddedAt: t0}
		if err := s.AddRepo(ctx, repo, control.Commit{Repo: "infra", SHA: strings.Repeat("a", 40), ReadAt: t0}, control.Entry{Kind: "repo-added", Decision: control.Allowed, At: t0}, nil); err != nil {
			t.Fatal(err)
		}
		at := t0.Add(time.Minute)
		makeReady := func(ref, id, stack string, merge control.PlanMerge) {
			t.Helper()
			p := newPlan(ref, l.cfg, "prod", stack, at)
			p.Source = control.PlanSource{Repo: "infra", Ref: "refs/heads/main", Commit: strings.Repeat("c", 40), RefCheck: control.OnRef}
			p.Merge = merge
			if err := s.CreatePlan(ctx, p, control.TokenUse{}, l.entry("plan")); err != nil {
				t.Fatal(err)
			}
			res := control.PlanResult{ID: id, Status: control.Ready, MadeAt: at, ExpiresAt: at.Add(time.Hour), Changes: 1, Saved: []byte("saved"), Tofu: &control.TofuPlan{}, Merge: merge}
			if err := s.FinishPlan(ctx, ref, res, l.entry("plan")); err != nil {
				t.Fatal(err)
			}
		}

		wantNew := control.PlanMerge{
			Number: 42, Title: "Update network", URL: "https://gitlab.example/acme/infra/-/merge_requests/42",
			Display: "Carol", UserID: "2002", AuthorDisplay: "Alice", AuthorUserID: "1001", ForgeURL: "https://gitlab.example",
		}
		makeReady("REFNEW00000000000000000001", strings.Repeat("1", 32), "network", wantNew)
		makeReady("REFOLD00000000000000000002", strings.Repeat("2", 32), "database", control.PlanMerge{})

		// Write an old merge_info JSON payload (no author_display or author_user_id)
		// directly into plans and default_plan_targets.
		const oldJSON = `{"number":7,"title":"Old MR","url":"https://gitlab.example/acme/infra/-/merge_requests/7","display":"Carol","user_id":"2002","forge_url":"https://gitlab.example"}`
		raw := controltest.Raw(t, loc)
		if _, err := raw.ExecContext(ctx, "UPDATE plans SET merge_info = ? WHERE ref = ?", oldJSON, "REFOLD00000000000000000002"); err != nil {
			t.Fatal(err)
		}
		if _, err := raw.ExecContext(ctx, `INSERT INTO default_plan_targets (repo, stack, source_commit, source_digest, merge_info, changed_at)
			VALUES (?, ?, ?, ?, ?, ?)`, "infra", "database", strings.Repeat("c", 40), "old-digest", oldJSON, at.UnixMilli()); err != nil {
			t.Fatal(err)
		}

		got, err := s.PendingApplies(ctx, "prod", "", nil, at)
		if err != nil || len(got) != 2 {
			t.Fatalf("PendingApplies = %d, %v", len(got), err)
		}
		byStack := map[string]control.PlanMerge{}
		for _, p := range got {
			byStack[p.Stack] = p.Merge
		}
		if byStack["network"] != wantNew {
			t.Errorf("new row merge = %+v, want %+v", byStack["network"], wantNew)
		}
		wantOld := control.PlanMerge{
			Number: 7, Title: "Old MR", URL: "https://gitlab.example/acme/infra/-/merge_requests/7",
			Display: "Carol", UserID: "2002", ForgeURL: "https://gitlab.example",
		}
		if byStack["database"] != wantOld {
			t.Errorf("old row merge = %+v, want %+v", byStack["database"], wantOld)
		}
		targetMerge, found, err := s.DefaultPlanMerge(ctx, "infra", "database", strings.Repeat("c", 40), "old-digest")
		if err != nil || !found || targetMerge != wantOld {
			t.Errorf("DefaultPlanMerge old row = %+v, found=%v, err=%v; want %+v", targetMerge, found, err, wantOld)
		}
	})
}
