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

// refPlan makes an approved plan of an OpenTofu stack of stack@prod from
// ref of repository infra, as tofuPlan makes one of main, and returns it.
func (l *lifecycle) refPlan(stack, ref string, at time.Time) control.Plan {
	l.t.Helper()
	return l.commitPlan(stack, ref, strings.Repeat("c", 40), at)
}

// commitPlan is refPlan of commit.
func (l *lifecycle) commitPlan(stack, ref, commit string, at time.Time) control.Plan {
	l.t.Helper()
	return l.madePlan(stack, ref, commit, at, nil)
}

// noRefreshPlan is commitPlan of a preview that ran with -refresh=false
// and none of the env's provider_env, as preview_provider_env = false
// makes one.
func (l *lifecycle) noRefreshPlan(stack, ref, commit string, at time.Time) control.Plan {
	l.t.Helper()
	return l.madePlan(stack, ref, commit, at, func(r *control.PlanResult) { r.NoRefresh = true })
}

// previewEnvPlan is commitPlan of a preview that ran with the env's
// preview_provider_env in place of provider_env, as a map makes one.
func (l *lifecycle) previewEnvPlan(stack, ref, commit string, at time.Time) control.Plan {
	l.t.Helper()
	return l.madePlan(stack, ref, commit, at, func(r *control.PlanResult) { r.PreviewEnv = true })
}

// madePlan is commitPlan, or, when withhold is not nil, a preview it
// marks.
func (l *lifecycle) madePlan(stack, ref, commit string, at time.Time, withhold func(*control.PlanResult)) control.Plan {
	l.t.Helper()
	ctx := context.Background()
	l.n++
	p := newPlan(fmt.Sprintf("REF%022d", l.n), l.cfg, "prod", stack, at)
	p.Source = control.PlanSource{Repo: "infra", Ref: ref, Commit: commit}
	if err := l.s.CreatePlan(ctx, p, control.TokenUse{}, l.entry("plan")); err != nil {
		l.t.Fatal(err)
	}
	res := control.PlanResult{ID: fmt.Sprintf("%032x", l.n), Status: control.Ready, MadeAt: at, ExpiresAt: at.Add(24 * time.Hour), Risks: []string{"create"}, Changes: 1,
		Saved: []byte("sealed saved plan"), Tofu: &control.TofuPlan{}}
	if withhold != nil {
		res.Status, res.Saved = control.Preview, nil
		withhold(&res)
	}
	if err := l.s.FinishPlan(ctx, p.Ref, res, l.entry("plan")); err != nil {
		l.t.Fatal(err)
	}
	got, err := l.s.Plan(ctx, res.ID, at)
	if err != nil {
		l.t.Fatal(err)
	}
	return got
}

// NewerPlans answers for a list of plans what NewerPlan answers for each,
// whichever ref each plan counts newer plans of: the newest plan of the
// plan's own stack@env made after it, none for the newest plan of a
// stack, and none for a request with no plan of its own.
func TestNewerPlansAgree(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		const main, branch = "refs/heads/main", "refs/heads/feat/z"
		var plans []control.Plan
		for i, c := range []struct{ stack, ref string }{
			{"app", main}, {"app", branch}, {"network", main}, {"app", main}, {"network", branch}, {"dns", branch}, {"app", branch},
		} {
			plans = append(plans, l.refPlan(c.stack, c.ref, t0.Add(time.Duration(i)*time.Minute)))
		}
		planning := newPlan("REFPLANNING", l.cfg, "prod", "app", t0.Add(time.Hour))
		if err := s.CreatePlan(ctx, planning, control.TokenUse{}, l.entry("plan")); err != nil {
			t.Fatal(err)
		}
		request, err := s.Plan(ctx, planning.Ref, t0)
		if err != nil {
			t.Fatal(err)
		}
		plans = append(plans, request)

		// A ref-scoped lookup counts only newer plans of that ref.
		refs := map[string]string{}
		for _, p := range plans {
			if p.Source.Ref == main {
				refs[p.Ref] = main
			}
		}
		for name, refs := range map[string]map[string]string{"any source": nil, "main by main alone": refs} {
			got, err := s.NewerPlans(ctx, plans, refs)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range plans {
				want, err := s.NewerPlan(ctx, p, refs[p.Ref])
				if err != nil {
					t.Fatal(err)
				}
				if got[p.Ref] != want {
					t.Errorf("%s: NewerPlans says %q is newer than %s of %s, and NewerPlan says %q", name, got[p.Ref], p.Ref, p.Stack, want)
				}
			}
		}

		hideStaleAgrees(t, s, t0.Add(time.Hour))

		// A plan the newest plan of its merge request superseded is stale
		// though no newer plan of its stack@env is: NewerPlans says none.
		if _, err := controltest.Raw(t, loc).ExecContext(ctx, "UPDATE plans SET superseded_by = ? WHERE id = ?", plans[3].ID, plans[2].ID); err != nil {
			t.Fatal(err)
		}
		if got, err := s.NewerPlans(ctx, plans[2:3], map[string]string{plans[2].Ref: main}); err != nil || got[plans[2].Ref] != "" {
			t.Fatalf("the plan newer than the superseded plan: %v, %v; want none", got, err)
		}
		hideStaleAgrees(t, s, t0.Add(time.Hour))

		id := func(i int) string { return plans[i].ID }
		got, err := s.NewerPlans(ctx, plans, refs)
		if err != nil {
			t.Fatal(err)
		}
		// app's plans are 0 (main), 1 (branch), 3 (main), and 6 (branch).
		// The branch's newest plan replaces no plan of main, and network's
		// plan of main, 2, has only a branch's plan after it.
		for older, newer := range map[int]string{0: id(3), 1: id(6), 2: "", 3: "", 4: "", 5: "", 6: "", 7: ""} {
			if got[plans[older].Ref] != newer {
				t.Errorf("the plan newer than plan %d of %s is %q, want %q", older, plans[older].Stack, got[plans[older].Ref], newer)
			}
		}
		if none, err := s.NewerPlans(ctx, nil, nil); err != nil || len(none) != 0 {
			t.Errorf("NewerPlans of no plan: %v, %v", none, err)
		}

		// A preview of main that ran without provider_env, with no
		// refresh or with preview_provider_env's values, replaces no plan
		// of main, so the head plan before it stays applicable and
		// hide_stale keeps it.
		for i, stack := range []string{"vpc", "dns-zone"} {
			head := l.refPlan(stack, main, t0.Add(10*time.Minute))
			made := l.noRefreshPlan
			if i == 1 {
				made = l.previewEnvPlan
			}
			preview := made(stack, main, strings.Repeat("c", 40), t0.Add(11*time.Minute))
			if !preview.Withheld() || preview.NoRefresh == preview.PreviewEnv || preview.ID == "" {
				t.Fatalf("the preview of %s: no_refresh %v, preview_env %v, id %q", stack, preview.NoRefresh, preview.PreviewEnv, preview.ID)
			}
			if got, err := s.NewerPlans(ctx, []control.Plan{head}, map[string]string{head.Ref: main}); err != nil || got[head.Ref] != "" {
				t.Fatalf("the plan newer than main's head plan of %s: %v, %v; want none", stack, got, err)
			}
			hideStaleAgrees(t, s, t0.Add(time.Hour))
		}
	})
}

// A plan of main's newer commit stays applicable when a plan of an older
// commit of main is requested after it, as the default branch planner did
// from a head the poll had yet to move past a merge: Writ read the older
// commit first. A later plan of the same commit, or of a commit Writ read
// later, still replaces it.
func TestNewerPlanOfOlderCommit(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		const main = "refs/heads/main"
		before, merge, after := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("d", 40)
		infra := control.Repo{Name: "infra", Forge: "gitlab", Kind: control.GitLab, ForgeURL: "https://gitlab.example.com", Project: "acme/infra",
			ProjectID: "4242", DefaultBranch: "main", WebURL: "https://gitlab.example.com/acme/infra", Origin: control.FromAPI, AddedBy: "admin", AddedAt: t0}
		if err := s.AddRepo(ctx, infra, control.Commit{SHA: before, ReadAt: t0}, l.entry("admin"), nil); err != nil {
			t.Fatal(err)
		}
		for i, sha := range []string{merge, after} {
			if err := s.PutCommit(ctx, control.Commit{Repo: "infra", SHA: sha, ReadAt: t0.Add(time.Duration(i+1) * time.Minute)}); err != nil {
				t.Fatal(err)
			}
		}

		at := t0.Add(3 * time.Minute)
		var plans []control.Plan
		for i, c := range []struct{ stack, commit string }{
			{"network", merge}, {"network", before},
			{"dns", merge}, {"dns", before}, {"dns", after},
			{"app", merge}, {"app", merge},
		} {
			plans = append(plans, l.commitPlan(c.stack, main, c.commit, at.Add(time.Duration(i)*time.Second)))
		}
		refs := map[string]string{}
		for _, p := range plans {
			refs[p.Ref] = main
		}
		got, err := s.NewerPlans(ctx, plans, refs)
		if err != nil {
			t.Fatal(err)
		}
		id := func(i int) string { return plans[i].ID }
		for older, newer := range map[int]string{0: "", 1: "", 2: id(4), 3: id(4), 4: "", 5: id(6), 6: ""} {
			one, err := s.NewerPlan(ctx, plans[older], main)
			if err != nil {
				t.Fatal(err)
			}
			if one != newer || got[plans[older].Ref] != newer {
				t.Errorf("the plan newer than plan %d of %s at %s is %q (NewerPlans %q), want %q",
					older, plans[older].Stack, plans[older].Source.Commit[:7], one, got[plans[older].Ref], newer)
			}
		}
		hideStaleAgrees(t, s, at.Add(time.Hour))

		// Without a ref, any later plan of the stack@env counts.
		if newer, err := s.NewerPlan(ctx, plans[0], ""); err != nil || newer != id(1) {
			t.Errorf("the plan newer than plan 0 from any source is %q, %v; want %q", newer, err, id(1))
		}

		run, err := s.BeginApply(ctx, control.ApplyRequest{RunID: "RUN1", PlanID: id(0), Actor: applier, Via: "control UI",
			Now: at.Add(time.Minute), Audit: l.entry("apply"), StaleRef: main})
		if err != nil || run.Stack != "network" {
			t.Fatalf("apply the plan of %s after a plan of %s: %+v, %v", merge[:7], before[:7], run, err)
		}
	})
}

// hideStaleAgrees holds a list of plans with HideStale to the rule of
// server.PlanStale: it lists every plan but the ready ones that have a
// newer plan by NewerPlans, or that a newer plan of their merge request
// superseded, in the order of the list with none, whole, through the Keep
// path, with a status, and a page at a time.
func hideStaleAgrees(t *testing.T, s *control.Store, now time.Time) {
	t.Helper()
	ctx := context.Background()
	list := func(f control.PlanFilter) (refs []string, next string) {
		t.Helper()
		plans, next, err := s.Plans(ctx, f, now)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range plans {
			refs = append(refs, p.Ref)
		}
		return refs, next
	}
	all, _, err := s.Plans(ctx, control.PlanFilter{Limit: 1000}, now)
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{}
	var live []control.Plan
	for _, p := range all {
		if p.Status.Live() {
			live = append(live, p)
			sources[p.Ref] = p.Source.Ref
		}
	}
	newer, err := s.NewerPlans(ctx, live, sources)
	if err != nil {
		t.Fatal(err)
	}
	var want, wantReady []string
	for _, p := range all {
		if p.Status.Live() && (newer[p.Ref] != "" || p.SupersededBy != "" && p.SupersededBy != p.ID) {
			continue
		}
		want = append(want, p.Ref)
		if p.Status == control.Ready {
			wantReady = append(wantReady, p.Ref)
		}
	}
	if len(want) == len(all) || len(want) == 0 {
		t.Fatalf("the plans fit no test: %d of %d are not stale", len(want), len(all))
	}
	keepAll := func(env, stack string) bool { return true }
	for name, c := range map[string]struct {
		f    control.PlanFilter
		want []string
	}{
		"all":    {control.PlanFilter{Limit: 1000, HideStale: true}, want},
		"kept":   {control.PlanFilter{Limit: 1000, HideStale: true, Keep: keepAll}, want},
		"status": {control.PlanFilter{Limit: 1000, HideStale: true, Status: string(control.Ready)}, wantReady},
	} {
		if got, _ := list(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s: with HideStale the list is %v, want %v", name, got, c.want)
		}
	}
	for name, keep := range map[string]func(string, string) bool{"": nil, "kept": keepAll} {
		var paged []string
		f := control.PlanFilter{Limit: 2, HideStale: true, Keep: keep}
		for range len(all) {
			refs, next := list(f)
			if next != "" && len(refs) != 2 {
				t.Errorf("paged %s: a page of %d plans has a next cursor, want 2 plans", name, len(refs))
			}
			paged = append(paged, refs...)
			if next == "" {
				break
			}
			f.Cursor = next
		}
		if !slices.Equal(paged, want) {
			t.Errorf("paged %s: with HideStale the pages list %v, want %v", name, paged, want)
		}
	}
}
