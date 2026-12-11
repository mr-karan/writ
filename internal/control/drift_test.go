package control_test

import (
	"cmp"
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

func TestFailedDriftCheckBecomesDue(t *testing.T) {
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		ctx := context.Background()
		s, _ := controltest.Open(t, e)
		at := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
		for _, stack := range []string{"failed", "clean", "planning"} {
			if _, err := s.ReplaceIndex(ctx, indexWrite(stack, 1)); err != nil {
				t.Fatal(err)
			}
			if err := s.BeginDrift(ctx, stack, "prod", stack, at); err != nil {
				t.Fatal(err)
			}
		}
		finished := at.Add(2 * time.Minute)
		for _, status := range []control.DriftStatus{control.DriftFailed, control.DriftClean} {
			if _, _, err := s.FinishDrift(ctx, control.DriftCheck{Ref: string(status), Status: status, MadeAt: finished}); err != nil {
				t.Fatal(err)
			}
		}
		for _, tc := range []struct {
			name         string
			sinceFailure time.Duration
			every        time.Duration
			want         []control.StackEnv
		}{
			{"during backoff", 15*time.Minute - time.Millisecond, 6 * time.Hour, nil},
			{"end of backoff", 15 * time.Minute, 6 * time.Hour, []control.StackEnv{{Env: "prod", Stack: "failed"}}},
			{"short regular interval", 4 * time.Minute, 5 * time.Minute, []control.StackEnv{{Env: "prod", Stack: "clean"}, {Env: "prod", Stack: "failed"}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				now := finished.Add(tc.sinceFailure)
				got, err := s.DriftDue(ctx, now, tc.every, nil, 5)
				if err != nil || !slices.Equal(got, tc.want) {
					t.Fatalf("due stacks: %v, %v; want %v", got, err, tc.want)
				}
			})
		}
	})
}

// DriftOverview lists what DriftStacks lists, counts every stack@env the
// caller may read, and gives each environment its own alerts and limit.
func TestDriftOverview(t *testing.T) {
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		ctx := context.Background()
		s, loc := controltest.Open(t, e)
		at := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
		// The newest ended check of each stack@env, "" for none, and
		// "planning" for one that only plans.
		for _, st := range []struct {
			env, stack string
			last       control.DriftStatus
		}{
			{"prod", "a", control.DriftDrifted}, {"prod", "b", control.DriftClean}, {"prod", "c", control.DriftFailed},
			{"prod", "d", ""}, {"prod", "e", control.DriftPlanning},
			{"staging", "a", control.DriftClean}, {"staging", "x", control.DriftDrifted},
		} {
			w := indexWrite(st.stack, 1)
			w.Env = st.env
			if _, err := s.ReplaceIndex(ctx, w); err != nil {
				t.Fatal(err)
			}
			if st.last == "" {
				continue
			}
			// An older check that ended drifted is not the newest.
			for i, status := range []control.DriftStatus{control.DriftDrifted, st.last} {
				ref := st.env + "-" + st.stack + "-" + string(status) + []string{"-old", ""}[i]
				if err := s.BeginDrift(ctx, ref, st.env, st.stack, at.Add(time.Duration(i)*time.Hour)); err != nil {
					t.Fatal(err)
				}
				if status == control.DriftPlanning {
					continue
				}
				if _, _, err := s.FinishDrift(ctx, control.DriftCheck{Ref: ref, Status: status, MadeAt: at.Add(time.Duration(i)*time.Hour + time.Minute)}); err != nil {
					t.Fatal(err)
				}
			}
		}
		// A state on S3 that no apply wrote needs a person too.
		if _, err := controltest.Raw(t, loc).ExecContext(ctx, "UPDATE state_index_stacks SET outside_serial = 9, outside_at = ? WHERE env = 'staging' AND stack = 'a'", at.UnixMilli()); err != nil {
			t.Fatal(err)
		}
		all := func(string, string) bool { return true }
		names := func(sts []control.DriftStack) string {
			var out []string
			for _, st := range sts {
				out = append(out, st.Stack+"@"+st.Env)
			}
			return strings.Join(out, " ")
		}
		for _, tc := range []struct {
			name                  string
			limit                 int
			keep                  func(env, stack string) bool
			targets, stacks       string
			more                  bool
			prod, staging         string
			prodMore, stagingMore bool
		}{
			{"every stack", 10, all, "a@prod=drifted b@prod=clean c@prod=failed d@prod= e@prod=drifted a@staging=clean x@staging=drifted",
				"a@prod b@prod c@prod d@prod e@prod a@staging x@staging", false, "a@prod c@prod e@prod", "a@staging x@staging", false, false},
			{"a limit cuts the stacks and each environment's alerts", 2, all, "a@prod=drifted b@prod=clean c@prod=failed d@prod= e@prod=drifted a@staging=clean x@staging=drifted",
				"a@prod b@prod", true, "a@prod c@prod", "a@staging x@staging", true, false},
			{"a stack the caller may not read counts for nothing", 2, func(env, stack string) bool { return env+stack != "proda" },
				"b@prod=clean c@prod=failed d@prod= e@prod=drifted a@staging=clean x@staging=drifted", "b@prod c@prod", true, "c@prod e@prod", "a@staging x@staging", false, false},
			{"an environment the caller may not read", 10, func(env, _ string) bool { return env == "staging" },
				"a@staging=clean x@staging=drifted", "a@staging x@staging", false, "", "a@staging x@staging", false, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, err := s.DriftOverview(ctx, tc.limit, tc.keep)
				if err != nil {
					t.Fatal(err)
				}
				var targets []string
				for _, tg := range got.Targets {
					targets = append(targets, tg.Stack+"@"+tg.Env+"="+string(tg.Last))
				}
				slices.SortFunc(targets, func(a, b string) int {
					return cmp.Or(strings.Compare(a[strings.Index(a, "@"):strings.Index(a, "=")], b[strings.Index(b, "@"):strings.Index(b, "=")]), strings.Compare(a, b))
				})
				if strings.Join(targets, " ") != tc.targets {
					t.Errorf("targets %q, want %q", strings.Join(targets, " "), tc.targets)
				}
				if names(got.Stacks) != tc.stacks || got.More != tc.more {
					t.Errorf("stacks %q, more %v; want %q, %v", names(got.Stacks), got.More, tc.stacks, tc.more)
				}
				if names(got.Alerts["prod"]) != tc.prod || got.AlertsMore["prod"] != tc.prodMore {
					t.Errorf("alerts of prod %q, more %v; want %q, %v", names(got.Alerts["prod"]), got.AlertsMore["prod"], tc.prod, tc.prodMore)
				}
				if names(got.Alerts["staging"]) != tc.staging || got.AlertsMore["staging"] != tc.stagingMore {
					t.Errorf("alerts of staging %q, more %v; want %q, %v", names(got.Alerts["staging"]), got.AlertsMore["staging"], tc.staging, tc.stagingMore)
				}
				listed, more, err := s.DriftStacks(ctx, "", "", tc.limit, tc.keep)
				if err != nil || more != got.More || !reflect.DeepEqual(listed, got.Stacks) {
					t.Errorf("DriftStacks lists %q, more %v, %v; the overview %q, %v", names(listed), more, err, names(got.Stacks), got.More)
				}
				for _, st := range append(got.Alerts["prod"], got.Alerts["staging"]...) {
					one, _, err := s.DriftStacks(ctx, st.Env, st.Stack, 1, all)
					if err != nil || len(one) != 1 || !reflect.DeepEqual(one[0], st) {
						t.Errorf("the alert of %s@%s is not the stack DriftStacks reads: %v", st.Stack, st.Env, err)
					}
				}
			})
		}
	})
}
