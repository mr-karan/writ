package control_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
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
	ctx := context.Background()
	l.n++
	p := newPlan(fmt.Sprintf("REF%022d", l.n), l.cfg, "prod", stack, at)
	p.Source = control.PlanSource{Repo: "infra", Ref: ref, Commit: commit}
	if err := l.s.CreatePlan(ctx, p, control.TokenUse{}, l.entry("plan")); err != nil {
		l.t.Fatal(err)
	}
	res := control.PlanResult{ID: fmt.Sprintf("%032x", l.n), Status: control.Ready, MadeAt: at, ExpiresAt: at.Add(24 * time.Hour), Risks: []string{"create"}, Changes: 1,
		Saved: []byte("sealed saved plan"), Tofu: &control.TofuPlan{}}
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
	})
}

// A plan of main's newer commit stays applicable when a plan of an older
// commit of main is requested after it, as the default branch planner did
// from a head the poll had yet to move past a merge: Writ read the older
// commit first. A later plan of the same commit, or of a commit Writ read
// later, still replaces it.
func TestNewerPlanOfOlderCommit(t *testing.T) {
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
