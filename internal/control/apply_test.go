package control_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

// lifecycle is one store with a config for plan and run tests.
type lifecycle struct {
	t   *testing.T
	s   *control.Store
	cfg int64
	n   int
}

func newLifecycle(t *testing.T, s *control.Store) *lifecycle {
	cfg, err := s.RecordConfig(context.Background(), "{}", "https://writ.example.com", "test", policy(), t0)
	if err != nil {
		t.Fatal(err)
	}
	return &lifecycle{t: t, s: s, cfg: cfg}
}

func (l *lifecycle) entry(op string) control.Entry {
	l.n++
	return control.Entry{At: t0, Request: fmt.Sprintf("R%d", l.n), Kind: "request", Decision: control.Allowed, Op: op, ConfigID: l.cfg}
}

// plan makes a plan of stack@prod by alice, requested at, that ends with
// status and returns its id.
func (l *lifecycle) plan(stack string, at time.Time, status control.PlanStatus) string {
	l.t.Helper()
	ctx := context.Background()
	l.n++
	ref := fmt.Sprintf("REF%022d", l.n)
	id := fmt.Sprintf("%032x", l.n)
	if err := l.s.CreatePlan(ctx, newPlan(ref, l.cfg, "prod", stack, at), control.TokenUse{}, l.entry("plan")); err != nil {
		l.t.Fatal(err)
	}
	res := control.PlanResult{ID: id, Status: status, MadeAt: at, ExpiresAt: at.Add(24 * time.Hour), Risks: []string{"create"}, Changes: 1,
		Saved: []byte("saved")}
	if err := l.s.FinishPlan(ctx, ref, res, l.entry("plan")); err != nil {
		l.t.Fatal(err)
	}
	return id
}

func (l *lifecycle) status(id string, now time.Time) control.PlanStatus {
	l.t.Helper()
	p, err := l.s.Plan(context.Background(), id, now)
	if err != nil {
		l.t.Fatal(err)
	}
	return p.Status
}

var applier = control.Principal{Issuer: "gitlab", Subject: "main", Person: "gitlab.com/user/carol", Display: "carol"}

func (l *lifecycle) begin(id, run, override string, now time.Time) (control.Run, error) {
	return l.s.BeginApply(context.Background(), control.ApplyRequest{RunID: run, PlanID: id, Actor: applier, Via: "gitlab job 2",
		Override: override, Now: now, Audit: l.entry("apply")})
}

// A request whose plan was the same as an earlier request's finds that
// plan by its ref and carries that plan's policy decision. A superseded
// plan still reads as itself and refuses apply.
func TestSamePlanRequests(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		request := func(ref, repo, origin, id string, at time.Time) {
			t.Helper()
			p := newPlan(ref, l.cfg, "prod", "network", at)
			p.Origin, p.Source = json.RawMessage(origin), control.PlanSource{Repo: repo, Ref: "refs/heads/main", Commit: "c1"}
			// As writ serve does, the request learns its digest only when
			// the commit is read, and its plan ends with it.
			p.SourceDigest = ""
			if err := s.CreatePlan(ctx, p, control.TokenUse{}, l.entry("plan")); err != nil {
				t.Fatal(err)
			}
			res := control.PlanResult{ID: id, Status: control.Ready, MadeAt: at, ExpiresAt: at.Add(24 * time.Hour), Changes: 1, Saved: []byte("saved"), SourceDigest: "abc",
				Policy: json.RawMessage(`{"point":"plan","request":"` + ref + `"}`)}
			if err := s.FinishPlan(ctx, ref, res, l.entry("plan")); err != nil {
				t.Fatal(err)
			}
		}
		mr := func(pipeline string) string {
			return `{"kind":"gitlab-merge-request","issuer":"https://gitlab.example.com","project_id":"4242","pipeline":"` + pipeline + `","merge_request":5}`
		}
		x, y := fmt.Sprintf("%032x", 1), fmt.Sprintf("%032x", 2)
		request("REFA", "infra", mr("801"), x, t0)
		request("REFB", "mirror", mr("802"), x, t0.Add(time.Minute))
		request("REFC", "infra", `{"kind":"github-run","issuer":"https://token.actions.githubusercontent.com","repository_id":"77","run":"9"}`, x, t0.Add(2*time.Minute))
		now := t0.Add(3 * time.Minute)

		const policyA = `{"point":"plan","request":"REFA"}`
		for _, ref := range []string{"REFB", "REFC"} {
			if p, err := s.Plan(ctx, ref, now); err != nil || p.ID != x || p.Ref != "REFA" || p.Status != control.Ready || string(p.Policy) != policyA {
				t.Fatalf("request %s reads as %+v, %v; want plan %s", ref, p, err, x)
			}
		}
		rows, _, err := s.Plans(ctx, control.PlanFilter{Limit: 10}, now)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range rows {
			if string(p.Policy) != policyA {
				t.Errorf("request %s keeps the policy decision %s; want plan %s's, %s", p.Ref, p.Policy, x, policyA)
			}
		}
		request("REFD", "infra", mr("803"), y, now)
		later := now.Add(time.Minute)
		for _, ref := range []string{"REFA", "REFB"} {
			if p, err := s.Plan(ctx, ref, later); err != nil || p.ID != x || p.SupersededBy != y {
				t.Fatalf("request %s after a newer plan reads as %+v, %v; want plan %s superseded by %s", ref, p, err, x, y)
			}
		}
		want := "plan " + x + " is stale: plan " + y + " of network@prod is newer; plan again"
		var stale *control.StaleError
		if _, err := l.begin(x, "RUN1", "", later); !errors.As(err, &stale) || stale.Reason != want || l.status(x, later) != control.Superseded {
			t.Fatalf("an apply of plan %s: %v, %s; want %q", x, err, l.status(x, later), want)
		}
		if _, err := l.begin(y, "RUN2", "", later); err != nil {
			t.Fatalf("an apply of plan %s: %v", y, err)
		}
	})
}

func TestBeginApply(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		id := l.plan("network", t0, control.Ready)
		var na *control.NotApplicableError
		if _, err := l.begin(id, "RUN1", "short", t0); err == nil {
			t.Fatal("an override of 5 characters")
		}
		run, err := l.begin(id, "RUN1", "", t0)
		if err != nil || run.Env != "prod" || run.Stack != "network" {
			t.Fatalf("begin: %+v, %v", run, err)
		}
		if l.status(id, t0) != control.Applying {
			t.Fatalf("status %s", l.status(id, t0))
		}
		if _, err := l.begin(id, "RUN2", "", t0); !errors.As(err, &na) || na.Status != control.Applying {
			t.Fatalf("a plan applied twice: %v", err)
		}
		got, err := s.GetRun(ctx, "RUN1")
		if err != nil || got.Status != control.RunApplying || got.PlanID != id {
			t.Fatalf("run %+v, %v", got, err)
		}
		voided, err := s.FinishRun(ctx, "RUN1", control.RunResult{Status: control.RunApplied, EndedAt: t0.Add(time.Minute), Text: "Applied 1 change."}, l.entry("apply"))
		if err != nil || len(voided) != 0 || l.status(id, t0) != control.Applied {
			t.Fatalf("finish: %v %v %s", voided, err, l.status(id, t0))
		}
		if _, err := s.FinishRun(ctx, "RUN1", control.RunResult{Status: control.RunFailed, EndedAt: t0}, l.entry("apply")); err == nil {
			t.Fatal("a run ended twice")
		}
		if _, err := l.begin(id, "RUN3", "", t0); !errors.As(err, &na) || na.Status != control.Applied {
			t.Fatalf("an applied plan applied again: %v", err)
		}
	})
}

// An apply of a plan that expired, or whose state changed after it was
// requested, is refused, and the plan becomes expired or superseded.
func TestStalePlans(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		var se *control.StaleError
		old := l.plan("network", t0, control.Ready)
		if _, err := l.begin(old, "RUN0", "", t0.Add(25*time.Hour)); !errors.As(err, &se) || se.Status != control.Expired {
			t.Fatalf("an expired plan: %v", err)
		}
		if p, _ := s.Plan(ctx, old, t0); p.Status != control.Expired {
			t.Fatalf("the expired plan is stored %s", p.Status)
		}

		first := l.plan("network", t0, control.Ready)
		second := l.plan("network", t0.Add(time.Second), control.Ready)
		other := l.plan("database", t0, control.Ready)
		if _, err := l.begin(first, "RUN1", "", t0.Add(2*time.Second)); err != nil {
			t.Fatal(err)
		}
		// While RUN1 applies, a plan of network made then is superseded, and
		// one of database is not.
		during := l.plan("network", t0.Add(3*time.Second), control.Ready)
		if got := l.status(during, t0); got != control.Superseded {
			t.Fatalf("a plan made during a run is %s", got)
		}
		if _, err := l.begin(second, "RUN2", "", t0.Add(4*time.Second)); !errors.As(err, &se) || se.Status != control.Superseded {
			t.Fatalf("a second apply on the stack while one runs: %v", err)
		}
		voided, err := s.FinishRun(ctx, "RUN1", control.RunResult{Status: control.RunFailed, EndedAt: t0.Add(5 * time.Second)}, l.entry("apply"))
		if err != nil || len(voided) != 0 {
			t.Fatalf("voided %v, %v", voided, err)
		}
		if l.status(first, t0) != control.Failed || l.status(other, t0) != control.Ready {
			t.Fatalf("after the run: %s, %s", l.status(first, t0), l.status(other, t0))
		}
		// A plan made after the run ended applies.
		after := l.plan("network", t0.Add(6*time.Second), control.Ready)
		if _, err := l.begin(after, "RUN3", "", t0.Add(7*time.Second)); err != nil {
			t.Fatalf("a plan made after the run: %v", err)
		}
		live := l.plan("network", t0.Add(8*time.Second), control.Ready)
		_ = live
		voided, err = s.FinishRun(ctx, "RUN3", control.RunResult{Status: control.RunApplied, EndedAt: t0.Add(7 * time.Second)}, l.entry("apply"))
		if err != nil {
			t.Fatal(err)
		}
		// live was made while RUN3 ran, so it was superseded when it ended
		// planning, not by the voiding rule.
		if len(voided) != 0 || l.status(live, t0) != control.Superseded {
			t.Fatalf("voided %v, live is %s", voided, l.status(live, t0))
		}
		// The voiding rule: a live plan made before a run ends is
		// superseded when it ends.
		a := l.plan("cache", t0.Add(10*time.Second), control.Ready)
		b := l.plan("cache", t0.Add(11*time.Second), control.Ready)
		if _, err := l.begin(a, "RUN4", "", t0.Add(12*time.Second)); err != nil {
			t.Fatal(err)
		}
		voided, err = s.FinishRun(ctx, "RUN4", control.RunResult{Status: control.RunApplied, EndedAt: t0.Add(13 * time.Second)}, l.entry("apply"))
		if err != nil || !slices.Equal(voided, []string{b}) || l.status(b, t0) != control.Superseded {
			t.Fatalf("voided %v (%v), b is %s", voided, err, l.status(b, t0))
		}
		p, _ := s.Plan(ctx, b, t0)
		if p.SupersededWhy == "" {
			t.Fatal("no reason for the supersede")
		}
		var na *control.NotApplicableError
		if _, err := l.begin(b, "RUN5", "", t0.Add(14*time.Second)); !errors.As(err, &na) || na.Status != control.Superseded {
			t.Fatalf("a superseded plan: %v", err)
		}
		if last, err := s.LastApplied(ctx, "prod", "cache", t0); err != nil || last.ID != a {
			t.Fatalf("last applied %+v, %v", last, err)
		}
	})
}

func TestFailApplying(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		id := l.plan("network", t0, control.Ready)
		waiting := l.plan("network", t0, control.Ready)
		if _, err := l.begin(id, "RUN1", "", t0); err != nil {
			t.Fatal(err)
		}
		ended, err := s.FailApplying(ctx, t0.Add(time.Minute), "NEXT", func(string) bool { return false })
		if err != nil || !slices.Equal(ended, []string{"RUN1"}) {
			t.Fatalf("ended %v, %v", ended, err)
		}
		run, _ := s.GetRun(ctx, "RUN1")
		if run.Status != control.RunFailed || run.EndedAt.IsZero() || len(run.Document) == 0 {
			t.Fatalf("run %+v", run)
		}
		if l.status(id, t0) != control.Failed || l.status(waiting, t0) != control.Superseded {
			t.Fatalf("after a crash: %s, %s", l.status(id, t0), l.status(waiting, t0))
		}
	})
}

// Requests that race on one plan, or on one stack@env, leave the plan in
// one status the lifecycle allows, with at most one run of it, and a run
// Concurrent applies on one stack can start only one run.
func TestApplyRaces(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		for i := range 20 {
			at := t0.Add(time.Duration(i) * time.Hour)
			id := l.plan(fmt.Sprintf("s%d", i), at, control.Ready)
			rival := l.plan(fmt.Sprintf("s%d", i), at, control.Ready)
			var wg sync.WaitGroup
			began := make([]bool, 4)
			for k := range 4 {
				wg.Go(func() {
					target := id
					if k == 3 {
						target = rival
					}
					_, err := s.BeginApply(ctx, control.ApplyRequest{RunID: fmt.Sprintf("R%d-%d", i, k), PlanID: target, Actor: applier,
						Now: at.Add(time.Minute), Audit: control.Entry{At: at, Request: fmt.Sprintf("A%d-%d", i, k), Kind: "request", Decision: control.Allowed}})
					began[k] = err == nil
				})
			}
			wg.Wait()
			n := 0
			for _, b := range began {
				if b {
					n++
				}
			}
			if n != 1 {
				t.Fatalf("round %d: %d applies began on one stack@env", i, n)
			}
			for _, p := range []string{id, rival} {
				st := l.status(p, at)
				run, err := s.PlanRun(ctx, p)
				switch {
				case errors.Is(err, control.ErrNotFound):
					if st == control.Applying {
						t.Fatalf("round %d: plan %s applying with no run", i, p)
					}
				case err != nil:
					t.Fatal(err)
				default:
					if st != control.Applying {
						t.Fatalf("round %d: plan %s is %s with run %+v", i, p, st, run)
					}
				}
			}
		}
	})
}

func TestPruneLifecycle(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := t.Context()
		l := newLifecycle(t, s)
		superseded := l.plan("network", t0, control.Ready)
		raw := controltest.Raw(t, loc)
		if _, err := raw.ExecContext(ctx, "UPDATE plans SET status = 'superseded' WHERE id = ?", superseded); err != nil {
			t.Fatal(err)
		}
		expired := l.plan("database", t0, control.Ready)
		live := l.plan("app", t0.Add(47*time.Hour), control.Ready)
		got, err := s.Prune(ctx, t0.Add(48*time.Hour), control.Retention{Plans: 24 * time.Hour})
		if err != nil || got.Expired != 1 || got.Plans != 2 {
			t.Fatalf("pruned %+v, %v", got, err)
		}
		for _, id := range []string{superseded, expired} {
			if _, err := s.Plan(ctx, id, t0); !errors.Is(err, control.ErrNotFound) {
				t.Errorf("plan %s stayed: %v", id, err)
			}
		}
		if _, err := s.Plan(ctx, live, t0.Add(47*time.Hour)); err != nil {
			t.Errorf("recent plan went: %v", err)
		}
	})
}

// Runs lists an environment's runs, or one stack's, newest first, up to
// a limit, and says when it left older ones out. It reads no document.
func TestRuns(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		for i, stack := range []string{"network", "app", "network"} {
			at := t0.Add(time.Duration(i) * time.Minute)
			id := l.plan(stack, at, control.Ready)
			run := fmt.Sprintf("RUN%d", i+1)
			if _, err := l.begin(id, run, "", at); err != nil {
				t.Fatal(err)
			}
			if _, err := s.FinishRun(ctx, run, control.RunResult{Status: control.RunApplied, EndedAt: at.Add(time.Second), Document: []byte(`{"ok":true}`), Text: "Applied."}, l.entry("apply")); err != nil {
				t.Fatal(err)
			}
		}
		ids := func(runs []control.ListedRun) string {
			var out []string
			for _, r := range runs {
				out = append(out, r.ID+"@"+r.Stack)
				if r.Document != nil || r.Text != "" || r.Status != control.RunApplied {
					t.Errorf("run %s in a list: %+v", r.ID, r)
				}
			}
			return strings.Join(out, " ")
		}
		for _, tc := range []struct {
			env, stack string
			limit      int
			want       string
			more       bool
			only       string
		}{
			{"prod", "", 10, "RUN3@network RUN2@app RUN1@network", false, ""},
			{"prod", "network", 10, "RUN3@network RUN1@network", false, ""},
			{"prod", "", 2, "RUN3@network RUN2@app", true, ""},
			{"staging", "", 10, "", false, ""},
			{"prod", "", 1, "RUN3@network", true, "network"},
			{"prod", "", 2, "RUN3@network RUN1@network", false, "network"},
			{"prod", "app", 1, "", false, "network"},
		} {
			keep := func(control.Run) bool { return true }
			if tc.only != "" {
				keep = func(r control.Run) bool { return r.Stack == tc.only }
			}
			runs, more, err := s.Runs(ctx, control.RunFilter{Env: tc.env, Stack: tc.stack, Limit: tc.limit, Keep: keep})
			if err != nil || ids(runs) != tc.want || more != tc.more {
				t.Errorf("Runs(%s, %q, %d, only %q) = %s, %v, %v; want %s, %v", tc.env, tc.stack, tc.limit, tc.only, ids(runs), more, err, tc.want, tc.more)
			}
		}
	})
}

// A plan and a run keep the network document of their run as it was
// given, and a run that had none reads as none.
func TestNetworkRecord(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		const planNet = `{"format":"writ.network/v1","mode":"enforce","destinations":[{"host":"sts.amazonaws.com","port":443,"verdict":"allowed","count":2}]}`
		const runNet = `{"format":"writ.network/v1","mode":"enforce","destinations":[]}`
		if err := s.CreatePlan(ctx, newPlan("REFNET", l.cfg, "prod", "network", t0), control.TokenUse{}, l.entry("plan")); err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("%032x", 77)
		res := control.PlanResult{ID: id, Status: control.Ready, MadeAt: t0, ExpiresAt: t0.Add(24 * time.Hour), Changes: 1, Saved: []byte("saved"),
			Network: json.RawMessage(planNet)}
		if err := s.FinishPlan(ctx, "REFNET", res, l.entry("plan")); err != nil {
			t.Fatal(err)
		}
		p, err := s.Plan(ctx, id, t0)
		if err != nil || string(p.Network) != planNet {
			t.Fatalf("plan network %s, %v; want %s", p.Network, err, planNet)
		}
		if _, err := l.begin(id, "RUNNET", "", t0); err != nil {
			t.Fatal(err)
		}
		if run, err := s.GetRun(ctx, "RUNNET"); err != nil || run.Network != nil {
			t.Fatalf("a running run's network %s, %v; want none", run.Network, err)
		}
		if _, err := s.FinishRun(ctx, "RUNNET", control.RunResult{Status: control.RunApplied, EndedAt: t0.Add(time.Minute), Network: json.RawMessage(runNet)}, l.entry("apply")); err != nil {
			t.Fatal(err)
		}
		if run, err := s.GetRun(ctx, "RUNNET"); err != nil || string(run.Network) != runNet {
			t.Fatalf("run network %s, %v; want %s", run.Network, err, runNet)
		}
		other := l.plan("dns", t0, control.Ready)
		if p, err := s.Plan(ctx, other, t0); err != nil || p.Network != nil {
			t.Fatalf("a plan with no network reads %s, %v", p.Network, err)
		}
	})
}

func TestHistoricalPlanStatuses(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		raw := controltest.Raw(t, loc)
		for _, status := range []string{"pending", "approved", "rejected"} {
			id := l.plan(status, t0, control.Ready)
			if _, err := raw.ExecContext(ctx, "UPDATE plans SET status = ?, need = 10 WHERE id = ?", status, id); err != nil {
				t.Fatal(err)
			}
			p, err := s.Plan(ctx, id, t0)
			want := control.Ready
			if status == "rejected" {
				want = control.Rejected
			}
			if err != nil || p.Status != want {
				t.Fatalf("stored %q reads as %q, want %q: %v", status, p.Status, want, err)
			}
			var stored string
			if err := raw.QueryRowContext(ctx, "SELECT status FROM plans WHERE id = ?", id).Scan(&stored); err != nil || stored != status {
				t.Fatalf("read changed stored status from %q to %q: %v", status, stored, err)
			}
			if status == "approved" {
				if _, err := raw.ExecContext(ctx, "UPDATE plan_events SET to_status = 'pending' WHERE plan_ref = ? AND to_status = 'ready'", p.Ref); err != nil {
					t.Fatal(err)
				}
				if _, err := raw.ExecContext(ctx, `INSERT INTO plan_events (plan_ref, at, from_status, to_status, person, display, run, reason)
					VALUES (?, ?, 'pending', 'approved', 'bob', 'Bob', '', '')`, p.Ref, t0.UnixMilli()); err != nil {
					t.Fatal(err)
				}
				history, err := s.PlanEvents(ctx, p.Ref)
				if err != nil || len(history) != 2 || history[0].To != control.Ready ||
					history[1].From != "pending" || history[1].To != "approved" || history[1].Display != "Bob" {
					t.Fatalf("want a ready plan with its past approval event: %+v, %v", history, err)
				}
			}
			_, err = l.begin(id, "run-"+status, "", t0)
			if status == "rejected" {
				var refused *control.NotApplicableError
				if !errors.As(err, &refused) || refused.Status != control.Rejected {
					t.Fatalf("applying a rejected plan: %v", err)
				}
			} else if err != nil {
				t.Fatalf("apply the previously %s plan: %v", status, err)
			}
		}
	})
}
