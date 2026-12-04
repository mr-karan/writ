package control_test

import (
	"context"
	"slices"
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
