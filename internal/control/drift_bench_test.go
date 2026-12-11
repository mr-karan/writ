package control_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

// seedDrift indexes stacks stack@envs over envs environments, 30
// resources each, and gives each 7 ended drift checks. One stack in 11
// drifted, and the newest check of one in 37 failed.
func seedDrift(tb testing.TB, s *control.Store, loc string, envs, stacks int) {
	tb.Helper()
	ctx := context.Background()
	rows := make([]control.IndexRow, 30)
	for i := range rows {
		rows[i] = control.IndexRow{Address: fmt.Sprintf("local_file.f%02d", i), Type: "local_file", Provider: "registry.opentofu.org/hashicorp/local", ID: fmt.Sprintf("id-%02d", i)}
	}
	name := func(i int) (env, stack string) { return fmt.Sprintf("env-%02d", i%envs), fmt.Sprintf("stack-%03d", i) }
	for i := range stacks {
		env, stack := name(i)
		if _, err := s.ReplaceIndex(ctx, control.IndexWrite{Env: env, Stack: stack, Backend: control.BackendHTTP, Version: 1, At: t0, Rows: rows}); err != nil {
			tb.Fatal(err)
		}
	}
	raw := controltest.Raw(tb, loc)
	tx, err := raw.BeginTx(ctx, nil)
	if err != nil {
		tb.Fatal(err)
	}
	for i := range stacks {
		env, stack := name(i)
		for k := range 7 {
			status, outside, changes := "clean", 0, "[]"
			switch {
			case i%11 == 0:
				status, outside, changes = "drifted", 2, `[{"address":"local_file.f01","kind":"outside","action":"update","attributes":["content"]},{"address":"local_file.f02","kind":"outside","action":"update","attributes":["content"]}]`
			case i%37 == 1 && k == 6:
				status = "failed"
			}
			at := t0.Add(time.Duration(k) * 6 * time.Hour).UnixMilli()
			if _, err := tx.ExecContext(ctx, `INSERT INTO drift_checks (ref, env, stack, status, started_at, made_at, plan_id, repo, source_commit, outside, changes)
				VALUES (?, ?, ?, ?, ?, ?, ?, 'infra', 'c0ffee', ?, ?)`, fmt.Sprintf("D%03d-%d", i, k), env, stack, status, at, at+60000, fmt.Sprintf("plan-%03d-%d", i, k), outside, changes); err != nil {
				tb.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
}

// BenchmarkOverviewDrift reads what GET /v1/overview reads of drift
// checks, for a caller who may read all of 300 stack@envs in 10
// environments.
func BenchmarkOverviewDrift(b *testing.B) {
	for _, e := range controltest.Engines() {
		b.Run(e.Name, func(b *testing.B) {
			s, loc := controltest.Open(b, e)
			seedDrift(b, s, loc, 10, 300)
			ctx := context.Background()
			all := func(string, string) bool { return true }
			for b.Loop() {
				got, err := s.DriftOverview(ctx, 200, all)
				alerts := 0
				for _, of := range got.Alerts {
					alerts += len(of)
				}
				if err != nil || len(got.Targets) != 300 || len(got.Stacks) != 200 || !got.More || alerts != 36 {
					b.Fatalf("%d targets, %d stacks, more %v, %d alerts, %v", len(got.Targets), len(got.Stacks), got.More, alerts, err)
				}
			}
		})
	}
}
