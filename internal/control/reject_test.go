package control_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

const why = "the subnet overlaps the VPN range"

func rejecter(name string) control.Rejection {
	return control.Rejection{Person: "gitlab.com/user/" + name, Display: name, Reason: why}
}

func (l *lifecycle) reject(id string, by control.Rejection, now time.Time) (control.Plan, error) {
	return l.s.Reject(context.Background(), id, by, now, control.TokenUse{}, l.entry("reject"))
}

// A rejection ends a pending or approved plan, records who and why on the
// plan and in its history, and then nothing approves, withdraws, applies,
// or rejects it again: each says who rejected it and why.
func TestReject(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		now := t0.Add(time.Minute)
		l := newLifecycle(t, s)
		for i, c := range []struct {
			name   string
			status control.PlanStatus
			by     control.Rejection
		}{
			{"a pending plan, by a reviewer", control.Pending, rejecter("bob")},
			{"an approved plan, by a reviewer", control.Approved, rejecter("bob")},
			// newPlan's author is gitlab.com/user/1001.
			{"a pending plan, by its author", control.Pending, rejecter("1001")},
		} {
			t.Run(c.name, func(t *testing.T) {
				l.t = t
				id := l.plan(fmt.Sprintf("s%d", i), t0, c.status, 1)
				if c.status == control.Approved {
					if _, err := s.Approve(ctx, person("dave"), []string{id}, need(1), control.TokenUse{}, l.entry("approve")); err != nil {
						t.Fatal(err)
					}
				}
				got, err := l.reject(id, c.by, now)
				if err != nil {
					t.Fatal(err)
				}
				if got.Status != control.Rejected || got.Rejection == nil || *got.Rejection != c.by {
					t.Fatalf("reject answered %s %+v", got.Status, got.Rejection)
				}
				p, err := s.Plan(ctx, id, now)
				if err != nil || p.Status != control.Rejected || p.Rejection == nil || *p.Rejection != c.by {
					t.Fatalf("the plan reads %s %+v, %v", p.Status, p.Rejection, err)
				}
				evs, err := s.PlanEvents(ctx, p.Ref)
				if err != nil {
					t.Fatal(err)
				}
				last := evs[len(evs)-1]
				if last.To != control.Rejected || last.From != c.status || last.Person != c.by.Person || last.Display != c.by.Display || last.Reason != why {
					t.Fatalf("last event %+v", last)
				}

				want := fmt.Sprintf("plan %s was rejected by %s: %s: plan again", id, c.by.Display, why)
				var ae *control.ApprovalError
				if _, err := s.Approve(ctx, person("erin"), []string{id}, need(1), control.TokenUse{}, l.entry("approve")); !errors.As(err, &ae) || err.Error() != want {
					t.Errorf("approve after reject: %v, want %q", err, want)
				}
				if _, err := s.Withdraw(ctx, id, "gitlab.com/user/dave", "dave", need(1), now, l.entry("approve")); !errors.As(err, &ae) || err.Error() != want {
					t.Errorf("withdraw after reject: %v, want %q", err, want)
				}
				var na *control.NotApplicableError
				if _, err := l.begin(id, fmt.Sprintf("RUN%d-1", i), "", now); !errors.As(err, &na) || na.Status != control.Rejected || err.Error() != want {
					t.Errorf("apply after reject: %v, want %q", err, want)
				}
				if _, err := l.begin(id, fmt.Sprintf("RUN%d-2", i), "the approvers are all away today", now); !errors.As(err, &na) || err.Error() != want {
					t.Errorf("override after reject: %v, want %q", err, want)
				}
				var re *control.RejectError
				if _, err := l.reject(id, rejecter("erin"), now); !errors.As(err, &re) || err.Error() != want {
					t.Errorf("reject twice: %v, want %q", err, want)
				}
				if _, err := s.PlanRun(ctx, id); !errors.Is(err, control.ErrNotFound) {
					t.Errorf("a rejected plan has a run: %v", err)
				}
			})
		}
	})
}

// Only a live plan is rejected: one that applies, applied, expired, or was
// superseded keeps its status, and the refusal says which it is.
func TestRejectRefusesEndedPlans(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		now := t0.Add(time.Minute)
		l := newLifecycle(t, s)
		for _, c := range []struct {
			name string
			// make returns the plan's id and the time to reject it at.
			make func(stack string) (string, time.Time)
			want control.PlanStatus
		}{
			{"applying", func(stack string) (string, time.Time) {
				id := l.plan(stack, t0, control.Approved, 0)
				if _, err := l.begin(id, "RUN-"+stack, "", now); err != nil {
					t.Fatal(err)
				}
				return id, now
			}, control.Applying},
			{"applied", func(stack string) (string, time.Time) {
				id := l.plan(stack, t0, control.Approved, 0)
				run, err := l.begin(id, "RUN-"+stack, "", now)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.FinishRun(ctx, run.ID, control.RunResult{Status: control.RunApplied, EndedAt: now}, l.entry("apply")); err != nil {
					t.Fatal(err)
				}
				return id, now
			}, control.Applied},
			{"expired", func(stack string) (string, time.Time) {
				return l.plan(stack, t0, control.Pending, 1), t0.Add(25 * time.Hour)
			}, control.Expired},
			{"superseded", func(stack string) (string, time.Time) {
				id := l.plan(stack, t0, control.Approved, 0)
				if _, err := controltest.Raw(t, loc).ExecContext(ctx, "UPDATE plans SET status = 'superseded' WHERE id = ?", id); err != nil {
					t.Fatal(err)
				}
				return id, now
			}, control.Superseded},
		} {
			t.Run(c.name, func(t *testing.T) {
				l.t = t
				id, at := c.make(c.name)
				if st := l.status(id, at); st != c.want {
					t.Fatalf("the plan is %s before the rejection, want %s", st, c.want)
				}
				var re *control.RejectError
				_, err := l.reject(id, rejecter("bob"), at)
				if !errors.As(err, &re) || re.Status != c.want || !strings.Contains(err.Error(), "only a pending or approved plan can be rejected") {
					t.Fatalf("reject: %v", err)
				}
				if st := l.status(id, at); st != c.want {
					t.Fatalf("the plan is %s after a refused rejection, want %s", st, c.want)
				}
			})
		}
	})
}

// A rejection takes a person and a reason of 10 to 500 characters, and
// changes nothing without them.
func TestRejectNeedsAReason(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, _ string) {
		l := newLifecycle(t, s)
		id := l.plan("network", t0, control.Pending, 1)
		for _, by := range []control.Rejection{
			{Person: "gitlab.com/user/bob", Display: "bob", Reason: "too short"},
			{Person: "gitlab.com/user/bob", Display: "bob", Reason: strings.Repeat("x", 501)},
			{Display: "bob", Reason: why},
		} {
			if _, err := l.reject(id, by, t0); err == nil {
				t.Errorf("rejected with %+v", by)
			}
		}
		if st := l.status(id, t0); st != control.Pending {
			t.Fatalf("the plan is %s", st)
		}
	})
}

// A rejection that races an approval or the start of a run: exactly one
// wins, and the plan ends consistent with it. A rejected plan has no run
// and no approval recorded after the rejection; an applying plan has its
// run.
func TestRejectRaces(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		for i := range 20 {
			at := t0.Add(time.Duration(i) * time.Hour)
			now := at.Add(time.Minute)
			stack := fmt.Sprintf("s%d", i)

			// Against an approval of a plan that needs one.
			id := l.plan(stack, at, control.Pending, 1)
			var wg sync.WaitGroup
			var rejectErr, approveErr error
			wg.Go(func() {
				_, rejectErr = s.Reject(ctx, id, rejecter("bob"), now, control.TokenUse{}, control.Entry{At: at, Request: fmt.Sprintf("J%d", i), Kind: "request", Decision: control.Allowed})
			})
			wg.Go(func() {
				_, approveErr = s.Approve(ctx, person("dave"), []string{id}, need(1), control.TokenUse{}, control.Entry{At: at, Request: fmt.Sprintf("P%d", i), Kind: "request", Decision: control.Allowed})
			})
			wg.Wait()
			if rejectErr != nil {
				t.Fatalf("round %d: a rejection of a live plan failed: %v", i, rejectErr)
			}
			if st := l.status(id, now); st != control.Rejected {
				t.Fatalf("round %d: the plan is %s after the rejection", i, st)
			}
			// Either the approval came first, and the plan went approved
			// then rejected, or it came second and was refused.
			p, _ := s.Plan(ctx, id, now)
			evs, err := s.PlanEvents(ctx, p.Ref)
			if err != nil {
				t.Fatal(err)
			}
			var moves []string
			for _, ev := range evs {
				moves = append(moves, string(ev.To))
			}
			got := strings.Join(moves, ">")
			switch {
			case approveErr == nil && got != "pending>approved>rejected":
				t.Fatalf("round %d: the approval passed and the history is %s", i, got)
			case approveErr != nil && got != "pending>rejected":
				t.Fatalf("round %d: the approval was refused (%v) and the history is %s", i, approveErr, got)
			}

			// Against the start of a run of an approved plan.
			id = l.plan(stack+"-apply", at, control.Approved, 0)
			var beginErr error
			wg.Go(func() {
				_, rejectErr = s.Reject(ctx, id, rejecter("bob"), now, control.TokenUse{}, control.Entry{At: at, Request: fmt.Sprintf("K%d", i), Kind: "request", Decision: control.Allowed})
			})
			wg.Go(func() {
				_, beginErr = s.BeginApply(ctx, control.ApplyRequest{RunID: fmt.Sprintf("R%d", i), PlanID: id, Actor: applier,
					Rules: need(0), Now: now, Audit: control.Entry{At: at, Request: fmt.Sprintf("A%d", i), Kind: "request", Decision: control.Allowed}})
			})
			wg.Wait()
			if (rejectErr == nil) == (beginErr == nil) {
				t.Fatalf("round %d: reject %v, begin %v: want exactly one to win", i, rejectErr, beginErr)
			}
			st := l.status(id, now)
			_, runErr := s.PlanRun(ctx, id)
			if rejectErr == nil {
				if st != control.Rejected || !errors.Is(runErr, control.ErrNotFound) {
					t.Fatalf("round %d: the rejection won and the plan is %s, run %v", i, st, runErr)
				}
				continue
			}
			var re *control.RejectError
			if !errors.As(rejectErr, &re) || re.Status != control.Applying || st != control.Applying || runErr != nil {
				t.Fatalf("round %d: the run won and the plan is %s, run %v, rejection %v", i, st, runErr, rejectErr)
			}
		}
	})
}

// Prune deletes an old rejected plan with its events, as it deletes any
// plan that can never apply.
func TestPruneRejected(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		id := l.plan("network", t0, control.Pending, 1)
		if _, err := l.reject(id, rejecter("bob"), t0); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Prune(ctx, t0.Add(48*time.Hour), control.Retention{Plans: time.Hour}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Plan(ctx, id, t0); !errors.Is(err, control.ErrNotFound) {
			t.Fatalf("a rejected plan outlived its retention: %v", err)
		}
	})
}
