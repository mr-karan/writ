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

// A drift check that finds a stack at no default branch's head stops
// tracking the stack@env when only reads of its state on S3 back it, an
// outside write's mark among them, and keeps it, to fail and alert, when
// anything else does: a serial an apply wrote, a run, an index read or
// an adoption, state on the http backend, a migration, a move, a default
// branch's plan, a check that found the stack, or a default branch that
// lists it.
func TestUntrackUnheld(t *testing.T) {
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		raw := controltest.Raw(t, loc)
		at := t0.UnixMilli()
		exec := func(q string, args ...any) {
			t.Helper()
			if _, err := raw.ExecContext(ctx, q, args...); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		var cfg int64
		if err := raw.QueryRowContext(ctx, `INSERT INTO configs (digest, url, text, first_loaded, last_loaded, loaded_by)
			VALUES ('digest', 'https://writ.example.com', '{}', ?, ?, 'test') RETURNING id`, at, at).Scan(&cfg); err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO repos (name, forge, kind, forge_url, project, project_id, path, prefix, default_branch, web_url, origin, added_by, added_at)
			VALUES ('infra', 'gitlab', 'gitlab', 'https://gitlab.example.com', 'acme/infra', '4242', '', '', 'main', 'https://gitlab.example.com/acme/infra', 'api', 'alice', ?)`, at)
		plan := func(ref, id, stack, branch string) {
			t.Helper()
			var planID any
			if id != "" {
				planID = id
			}
			exec(`INSERT INTO plans (ref, id, status, env, stack, author_issuer, author_subject, author_person, author_display, author, teams, origin,
				requested_at, source_digest, config_id, repo, source_ref, source_commit, source_ref_check)
				VALUES (?, ?, 'failed', 'prod', ?, 'gitlab', '1001', 'gitlab/user/1001', 'alice', '{}', '[]', '{}', ?, 'digest', ?, 'infra', ?, 'abcdef', 'on-ref')`,
				ref, planID, stack, at, cfg, "refs/heads/"+branch)
		}
		// Each stack@env's state on S3 was read by a merge request's plan,
		// and a check of it plans now. Only what backing adds backs it.
		backing := map[string]func(stack string){
			"movein": func(string) {},
			"outsideonly": func(stack string) {
				exec(`INSERT INTO state_index_stacks (env, stack, backend, version, lineage, indexed_at, outside_serial, outside_at) VALUES ('prod', ?, 's3', 0, '', 0, 6, ?)`, stack, at)
			},
			"applied": func(stack string) {
				exec(`INSERT INTO state_serials (env, stack, lineage, serial, run_id, from_serial, seen_at, read_seq) VALUES ('prod', ?, 'L', 6, 'RUN0', 5, ?, 2)`, stack, at+1)
			},
			"ran": func(stack string) {
				plan("RANPLAN", "11111111111111111111111111111111", stack, "move-in")
				exec(`INSERT INTO runs (id, plan_id, env, stack, status, actor_issuer, actor_subject, actor_person, actor_display, actor, via, approvals, named_by, started_at, ended_at)
					VALUES ('RUN1', '11111111111111111111111111111111', 'prod', ?, 'failed', 'gitlab', '1001', 'gitlab/user/1001', 'alice', '{}', 'cli', '[]', 'plan', ?, ?)`, stack, at, at)
			},
			"httpstate": func(stack string) {
				exec(`INSERT INTO tfstate_versions (env, stack, version, serial, lineage, sha256, run_id, created_at, sealed) VALUES ('prod', ?, 1, 1, 'L', 'sha', '', ?, ?)`, stack, at, []byte("sealed"))
			},
			"indexed": func(stack string) {
				exec("INSERT INTO state_index_stacks (env, stack, backend, version, indexed_at) VALUES ('prod', ?, 's3', 5, ?)", stack, at)
			},
			"adopted": func(stack string) {
				exec("INSERT INTO state_index_stacks (env, stack, backend, version, indexed_at, adopted_at) VALUES ('prod', ?, 's3', 0, 0, ?)", stack, at)
			},
			"migrated": func(stack string) {
				exec("INSERT INTO state_migrations (env, stack, lineage, serial, person, migrated_at) VALUES ('prod', ?, 'L', 5, 'alice', ?)", stack, at)
			},
			"moved": func(stack string) {
				exec("INSERT INTO state_moves (env, stack, moved_to) VALUES ('prod', ?, 'http')", stack)
			},
			"mainplan": func(stack string) { plan("MAIN", "", stack, "main") },
			"cleancheck": func(stack string) {
				exec("INSERT INTO drift_checks (ref, env, stack, status, started_at) VALUES ('CLEAN', 'prod', ?, 'clean', ?)", stack, at-1)
			},
			"target": func(stack string) {
				exec(`INSERT INTO default_plan_targets (repo, stack, source_commit, source_digest, merge_info, changed_at) VALUES ('infra', ?, 'abcdef', 'digest', '{}', ?)`, stack, at)
			},
		}
		for stack, back := range backing {
			exec("INSERT INTO state_s3_stacks (env, stack, read_seq) VALUES ('prod', ?, 2)", stack)
			exec(`INSERT INTO state_serials (env, stack, lineage, serial, run_id, from_serial, seen_at, read_seq) VALUES ('prod', ?, 'L', 5, '', 5, ?, 1)`, stack, at)
			exec("INSERT INTO drift_checks (ref, env, stack, status, started_at, error) VALUES (?, 'prod', ?, 'failed', ?, 'earlier')", "OLD-"+stack, stack, at)
			exec("INSERT INTO drift_checks (ref, env, stack, status, started_at) VALUES (?, 'prod', ?, 'planning', ?)", "CHK-"+stack, stack, at+10)
			plan("MR-"+stack, "", stack, "move-in")
			back(stack)
		}
		count := func(table, stack string) int {
			t.Helper()
			var n int
			if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE env = 'prod' AND stack = ?", stack).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		for stack := range backing {
			want := stack == "movein" || stack == "outsideonly"
			got, err := s.UntrackUnheld(ctx, "CHK-"+stack, "prod", stack, t0.Add(time.Minute))
			if err != nil || got != want {
				t.Errorf("untrack %s: %v %v, want %v", stack, got, err, want)
				continue
			}
			for _, table := range []string{"state_s3_stacks", "state_serials", "drift_checks", "state_index_stacks"} {
				if n := count(table, stack); want && n != 0 || !want && table != "state_index_stacks" && n == 0 {
					t.Errorf("%s of %s after untrack %v: %d rows", table, stack, want, n)
				}
			}
		}
		ov, err := s.DriftOverview(ctx, 1000, func(string, string) bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		for _, tg := range ov.Targets {
			if tg.Stack == "movein" || tg.Stack == "outsideonly" {
				t.Errorf("%s is still a drift target", tg.Stack)
			}
		}
		if _, err := s.UntrackUnheld(ctx, "CHK-movein", "prod", "movein", t0.Add(time.Minute)); err == nil {
			t.Error("an untrack of a check that no longer plans succeeded")
		}
	})
}
