package control_test

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/sqldb"
)

func TestFailedDriftCheckBecomesDue(t *testing.T) {
	t.Parallel()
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

// A new head leaves a stack's drift check current only when the poll found
// the stack's sources unchanged from the commit the check is current at.
func TestDriftDueAfterHead(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := t.Context()
		r := control.Repo{Name: "infra", Kind: control.GitLab, ProjectID: "42", DefaultBranch: "main", Origin: control.FromAPI, AddedAt: t0}
		if err := s.AddRepo(ctx, r, control.Commit{Repo: r.Name, SHA: "c1", ReadAt: t0}, control.Entry{Kind: "test", Decision: control.Allowed, At: t0}, nil); err != nil {
			t.Fatal(err)
		}
		at := t0
		stacks := []string{"behind", "changed", "gone", "same"}
		check := func(stack, commit string) {
			t.Helper()
			at = at.Add(time.Second)
			ref := stack + "-" + commit
			if err := s.BeginDrift(ctx, ref, "prod", stack, at); err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.FinishDrift(ctx, control.DriftCheck{Ref: ref, Status: control.DriftClean, MadeAt: at, Repo: r.Name, Commit: commit}); err != nil {
				t.Fatal(err)
			}
		}
		for _, stack := range stacks {
			if _, err := s.ReplaceIndex(ctx, indexWrite(stack, 1)); err != nil {
				t.Fatal(err)
			}
			if stack == "behind" {
				check(stack, "c0")
			} else {
				check(stack, "c1")
			}
		}
		due := func() []string {
			t.Helper()
			got, err := s.DriftDue(ctx, at, time.Hour, nil, 10)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, st := range got {
				names = append(names, st.Stack)
			}
			slices.Sort(names)
			return names
		}
		head := func(sha string, changes *control.DefaultPlanChanges) {
			t.Helper()
			at = at.Add(time.Second)
			if err := s.RecordHeadWithPlans(ctx, control.Commit{Repo: r.Name, SHA: sha, ReadAt: at}, at, nil, changes); err != nil {
				t.Fatal(err)
			}
		}
		head("c2", &control.DefaultPlanChanges{From: "c1", Unchanged: []string{"behind", "same"}, Removed: []string{"gone"},
			Changed: []control.DefaultPlanTarget{{Stack: "changed", Commit: "c2", Digest: "d2"}}})
		if got, want := due(), []string{"behind", "changed", "gone"}; !slices.Equal(got, want) {
			t.Fatalf("due at c2: %v, want %v", got, want)
		}
		// None of them changes in c3, but only same was checked since c1.
		head("c3", &control.DefaultPlanChanges{From: "c2", Unchanged: stacks})
		if got, want := due(), []string{"behind", "changed", "gone"}; !slices.Equal(got, want) {
			t.Fatalf("due at c3: %v, want %v", got, want)
		}
		for _, stack := range []string{"behind", "changed", "gone"} {
			check(stack, "c3")
		}
		if got := due(); len(got) != 0 {
			t.Fatalf("due after each stack was checked at the head: %v", got)
		}
		// A server that doesn't compare sources says nothing of them.
		head("c4", nil)
		if got := due(); !slices.Equal(got, stacks) {
			t.Fatalf("due at a head nothing was compared for: %v, want %v", got, stacks)
		}
	})
}

// A server that starts on migration 0040 checks no stack again that was
// checked at the head.
func TestMigrateDriftCurrentCommit(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		ctx := t.Context()
		loc := e.New(t)
		files := fstest.MapFS{}
		names, err := filepath.Glob("migrations/*.sql")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if strings.HasPrefix(filepath.Base(name), "0040_") {
				break
			}
			b, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			files[name] = &fstest.MapFile{Data: b}
		}
		raw := controltest.Raw(t, loc)
		if err := raw.Migrate(ctx, sqldb.Migrations{Files: files, Dir: "migrations", Schema: control.Schema, What: "db at 0039", Now: time.Now}); err != nil {
			t.Fatal(err)
		}
		at := t0.UnixMilli()
		if _, err := raw.ExecContext(ctx, `INSERT INTO repos (name, forge, kind, forge_url, project, project_id, path, prefix, default_branch, web_url, origin, added_by, added_at, head, polled_at)
			VALUES ('infra', 'gitlab', 'gitlab', 'https://gitlab.example.com', 'acme/infra', '4242', '', '', 'main', '', 'api', 'alice', ?, 'c1', ?)`, at, at+1); err != nil {
			t.Fatal(err)
		}
		for stack, commit := range map[string]string{"app": "c1", "web": "c0"} {
			for _, q := range []struct {
				sql  string
				args []any
			}{
				{"INSERT INTO state_index_stacks (env, stack, backend, version, indexed_at) VALUES ('prod', ?, 'http', 1, ?)", []any{stack, at}},
				{"INSERT INTO drift_checks (ref, env, stack, status, started_at, made_at, repo, source_commit) VALUES (?, 'prod', ?, 'clean', ?, ?, 'infra', ?)", []any{stack, stack, at, at, commit}},
			} {
				if _, err := raw.ExecContext(ctx, q.sql, q.args...); err != nil {
					t.Fatal(err)
				}
			}
		}
		s, err := control.Open(ctx, control.Options{Location: loc})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		want := []control.StackEnv{{Env: "prod", Stack: "web"}}
		if got, err := s.DriftDue(ctx, t0.Add(time.Minute), time.Hour, nil, 10); err != nil || !slices.Equal(got, want) {
			t.Fatalf("due after the migration: %v, %v; want %v", got, err, want)
		}
	})
}

// DriftOverview lists what DriftStacks lists, counts every stack@env the
// caller may read, and gives each environment its own alerts and limit.
func TestDriftOverview(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
			got, moved, err := s.UntrackMissing(ctx, "CHK-"+stack, "prod", stack, t0.Add(time.Minute))
			if err != nil || (got == control.DriftBranchOnly) != want || moved != "" {
				t.Errorf("untrack %s: %v %q %v, want %v and no destination", stack, got, moved, err, want)
				continue
			}
			if want {
				assertDriftAudit(t, loc, stack, "drift-untracked", "only plans of other branches")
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
		if _, _, err := s.UntrackMissing(ctx, "CHK-movein", "prod", "movein", t0.Add(time.Minute)); err == nil {
			t.Error("an untrack of a check that no longer plans succeeded")
		}
	})
}

func TestUntrackMissingState(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, backend, destinationEnv, forward string
		indexVersion, migratedSerial           int64
		resources, newerRead, destinationState bool
		retired, moved, otherLineage           bool
	}{
		{name: "empty HTTP", backend: control.BackendHTTP, indexVersion: 2, retired: true},
		{name: "stale empty HTTP index", backend: control.BackendHTTP, indexVersion: 1},
		{name: "unindexed HTTP", backend: control.BackendHTTP},
		{name: "HTTP with resources", backend: control.BackendHTTP, indexVersion: 2, resources: true},
		{name: "newer S3 read than HTTP index", backend: control.BackendHTTP, indexVersion: 2, newerRead: true},
		{name: "empty S3", backend: control.BackendS3, indexVersion: 5, retired: true},
		{name: "stale empty S3 index", backend: control.BackendS3, indexVersion: 5, newerRead: true},
		{name: "migrated S3", backend: control.BackendS3, indexVersion: 5, resources: true, destinationEnv: "prod", migratedSerial: 5, destinationState: true, moved: true},
		{name: "migrated destination moved again", backend: control.BackendS3, indexVersion: 5, resources: true, destinationEnv: "prod", migratedSerial: 5, destinationState: true, moved: true, forward: "service"},
		{name: "migration with new destination lineage", backend: control.BackendS3, indexVersion: 5, resources: true, destinationEnv: "prod", migratedSerial: 5, destinationState: true, otherLineage: true},
		{name: "empty S3 also migrated", backend: control.BackendS3, indexVersion: 5, destinationEnv: "prod", migratedSerial: 5, destinationState: true, retired: true},
		{name: "older S3 state migrated", backend: control.BackendS3, indexVersion: 5, resources: true, destinationEnv: "prod", migratedSerial: 4, destinationState: true},
		{name: "S3 state migrated in another environment", backend: control.BackendS3, indexVersion: 5, resources: true, destinationEnv: "test", migratedSerial: 5, destinationState: true},
		{name: "migration without destination state", backend: control.BackendS3, indexVersion: 5, resources: true, destinationEnv: "prod", migratedSerial: 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			each(t, func(t *testing.T, s *control.Store, loc string) {
				ctx := t.Context()
				raw := controltest.Raw(t, loc)
				const env, stack = "prod", "app"
				exec := func(q string, args ...any) {
					t.Helper()
					if _, err := raw.ExecContext(ctx, q, args...); err != nil {
						t.Fatal(err)
					}
				}
				putHTTP := func(env, stack string, version, serial int64, sealed string) {
					t.Helper()
					exec(`INSERT INTO tfstate_versions (env, stack, version, serial, lineage, sha256, run_id, created_at, sealed)
						VALUES (?, ?, ?, ?, 'L', 'sha', '', ?, ?)`, env, stack, version, serial, t0.UnixMilli(), []byte(sealed))
				}
				w := control.IndexWrite{Env: env, Stack: stack, Backend: tc.backend, Version: tc.indexVersion, At: t0}
				if tc.resources {
					w.Rows = []control.IndexRow{{Address: "random_pet.app"}}
				}
				switch tc.backend {
				case control.BackendHTTP:
					putHTTP(env, stack, 1, 1, "previous")
					putHTTP(env, stack, 2, 2, "latest")
				case control.BackendS3:
					var err error
					w.Lineage = "L"
					v := control.StateSerial{Env: env, Stack: stack, Lineage: w.Lineage, Serial: 4, RunID: "older-apply", SeenAt: t0.Add(-time.Minute)}
					if _, err := s.PutSerial(ctx, v, nil); err != nil {
						t.Fatal(err)
					}
					v.Serial, v.RunID, v.SeenAt = 5, "apply", t0
					w.Seq, err = s.PutSerial(ctx, v, []byte("sealed set"))
					if err != nil {
						t.Fatal(err)
					}
				}
				if tc.indexVersion > 0 {
					if replaced, err := s.ReplaceIndex(ctx, w); err != nil || !replaced {
						t.Fatalf("index state: %v %v", replaced, err)
					}
				}
				if tc.backend == control.BackendS3 {
					read := control.SerialRead{Env: env, Stack: stack, Lineage: "L", Serial: 5, At: t0.Add(time.Second), Since: t0}
					if tc.newerRead {
						read.Lineage = "new"
					}
					if _, _, err := s.ObserveSerial(ctx, read); err != nil {
						t.Fatal(err)
					}
				} else if tc.newerRead {
					_, _, err := s.ObserveSerial(ctx, control.SerialRead{Env: env, Stack: stack, Lineage: "S3", Serial: 5, At: t0.Add(time.Second), Since: t0})
					if err != nil {
						t.Fatal(err)
					}
				}
				if tc.destinationEnv != "" {
					exec(`INSERT INTO state_migrations (env, stack, lineage, serial, person, migrated_at)
						VALUES (?, 'next', 'L', ?, 'test', ?)`, tc.destinationEnv, tc.migratedSerial, t0.UnixMilli())
					if tc.destinationState {
						putHTTP(tc.destinationEnv, "next", 1, tc.migratedSerial, "migrated")
						putHTTP(tc.destinationEnv, "next", 2, tc.migratedSerial+1, "after migration")
						if tc.otherLineage {
							exec("UPDATE tfstate_versions SET lineage = 'new' WHERE env = ? AND stack = 'next' AND version = 2", tc.destinationEnv)
						}
						if tc.forward != "" {
							if _, err := moveStateUnchanged(newLifecycle(t, s), "next", tc.forward); err != nil {
								t.Fatal(err)
							}
						}
					}
				}
				for _, check := range []struct {
					ref    string
					status control.DriftStatus
				}{{"clean", control.DriftClean}, {"failed", control.DriftFailed}, {"current", control.DriftPlanning}} {
					if err := s.BeginDrift(ctx, check.ref, env, stack, t0.Add(time.Minute)); err != nil {
						t.Fatal(err)
					}
					if check.status != control.DriftPlanning {
						if _, _, err := s.FinishDrift(ctx, control.DriftCheck{Ref: check.ref, Status: check.status, MadeAt: t0.Add(time.Minute)}); err != nil {
							t.Fatal(err)
						}
					}
				}

				now := t0.Add(time.Hour)
				action, destination, err := s.UntrackMissing(ctx, "current", env, stack, now)
				wantStopped := tc.retired || tc.moved
				var wantAction control.DriftMissingAction
				wantDestination := ""
				if tc.retired {
					wantAction = control.DriftRetired
				}
				if tc.moved {
					wantAction = control.DriftMigrated
					wantDestination = cmp.Or(tc.forward, "next")
				}
				if err != nil || action != wantAction || destination != wantDestination {
					t.Fatalf("untrack: %q %q %v, want %q %q", action, destination, err, wantAction, wantDestination)
				}
				keep := func(e, st string) bool { return e == env && st == stack }
				ov, err := s.DriftOverview(ctx, 10, keep)
				if err != nil || (len(ov.Targets) == 0) != wantStopped || (len(ov.Alerts[env]) == 0) != wantStopped {
					t.Fatalf("Overview targets %+v, alerts %+v, error %v", ov.Targets, ov.Alerts, err)
				}
				if !wantStopped {
					return
				}
				due, err := s.DriftDue(ctx, now, time.Minute, nil, 10)
				if err != nil || slices.Contains(due, control.StackEnv{Env: env, Stack: stack}) {
					t.Fatalf("untracked stack is due: %v %v", due, err)
				}
				for _, ref := range []string{"current", "failed"} {
					if _, err := s.DriftCheck(ctx, ref); !errors.Is(err, control.ErrNotFound) {
						t.Fatalf("untracked check %s: %v, want not found", ref, err)
					}
				}
				if tc.retired {
					assertDriftAudit(t, loc, stack, "drift-retired", "state index has no resources")
					if _, err := s.DriftCheck(ctx, "clean"); err != nil {
						t.Fatal(err)
					}
					if ix, err := s.Index(ctx, env, stack); err != nil || ix.Version != tc.indexVersion || len(ix.Rows) != 0 {
						t.Fatalf("empty index after retirement: %+v %v", ix, err)
					}
				}
				if tc.retired && tc.backend == control.BackendHTTP {
					if envs, err := s.Environments(ctx); err != nil || !slices.Contains(envs, env) {
						t.Fatalf("environment with retained state: %v %v", envs, err)
					}
					previous, err := s.SealedState(ctx, env, stack, 1)
					if err != nil || string(previous) != "previous" {
						t.Fatalf("previous HTTP state: %q %v", previous, err)
					}
					if v, err := s.LatestState(ctx, env, stack); err != nil || v.Version != 2 || string(v.Sealed) != "latest" {
						t.Fatalf("latest HTTP state: %+v %v", v, err)
					}
				}
				if tc.retired && tc.backend == control.BackendS3 {
					set, err := s.SerialSecrets(ctx, env, stack, "L", 5)
					if err != nil || string(set) != "sealed set" {
						t.Fatalf("retired S3 serial's secret set: %q %v", set, err)
					}
					if stacks, err := s.S3Stacks(ctx, 10); err != nil || len(stacks) != 0 {
						t.Fatalf("S3 refresh targets: %+v %v", stacks, err)
					}
					if _, seq, err := s.ObserveSerial(ctx, control.SerialRead{
						Env: env, Stack: stack, Lineage: "L", Serial: 6, At: now, Since: now, NotAtHead: true,
					}); err != nil || seq != 0 {
						t.Fatalf("S3 read of retired stack: %d %v, want no recorded read", seq, err)
					}
				}
				if tc.moved {
					assertDriftAudit(t, loc, stack, "drift-untracked", destination+"@"+env)
					if _, err := s.NewestStateOf(ctx, env, stack, control.BackendS3); !errors.Is(err, control.ErrNotFound) {
						t.Fatalf("old S3 serial: %v, want not found", err)
					}
					if v, err := s.LatestState(ctx, env, destination); err != nil || string(v.Sealed) != "after migration" {
						t.Fatalf("destination state: %+v %v", v, err)
					}
				}
			})
		})
	}
}

func assertDriftAudit(t *testing.T, loc, stack, kind, reason string) {
	t.Helper()
	rows := controltest.Audit(t, loc, controltest.AuditFilter{Stack: stack})
	if len(rows) == 0 || rows[0].Kind != kind || rows[0].PrincipalKind != control.StartedByDrift || !strings.Contains(rows[0].Reason, reason) {
		t.Fatalf("drift audit for %s: %+v, want %s with %q", stack, rows, kind, reason)
	}
}

func TestRetirementAndApply(t *testing.T) {
	t.Parallel()
	for _, overlap := range []bool{false, true} {
		t.Run(map[bool]string{false: "apply resumes drift", true: "overlapping apply prevents retirement"}[overlap], func(t *testing.T) {
			each(t, func(t *testing.T, s *control.Store, _ string) {
				ctx := t.Context()
				l := newLifecycle(t, s)
				writeState(t, l, "app", "first", 1)
				if ok, err := s.ReplaceIndex(ctx, indexWrite("app", 1)); !ok || err != nil {
					t.Fatalf("index empty state: %v %v", ok, err)
				}
				at := t0.Add(time.Hour)
				plan := l.plan("app", at, control.Ready)
				if err := s.BeginDrift(ctx, "check", "prod", "app", at); err != nil {
					t.Fatal(err)
				}
				apply := func() {
					t.Helper()
					if _, err := l.begin(plan, "apply", "", at.Add(time.Minute)); err != nil {
						t.Fatal(err)
					}
				}
				if overlap {
					apply()
					if _, err := s.FinishRun(ctx, "apply", control.RunResult{Status: control.RunApplied, EndedAt: at.Add(90 * time.Second)}, l.entry("apply")); err != nil {
						t.Fatal(err)
					}
				}
				want := control.DriftRetired
				if overlap {
					want = ""
				}
				if action, _, err := s.UntrackMissing(ctx, "check", "prod", "app", at.Add(2*time.Minute)); err != nil || action != want {
					t.Fatalf("untrack: %q %v, want %q", action, err, want)
				}
				if !overlap {
					apply()
				}
				if at, err := s.DriftRetiredAt(ctx, "prod", "app"); err != nil || at != 0 {
					t.Fatalf("retirement after apply: %v %v", at, err)
				}
			})
		})
	}
}

func TestResumeDriftKeepsLaterRetirement(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := t.Context()
		if err := s.BeginDrift(ctx, "check", "prod", "app", t0); err != nil {
			t.Fatal(err)
		}
		raw := controltest.Raw(t, loc)
		later := t0.Add(time.Minute).UnixMilli()
		if _, err := raw.ExecContext(ctx, "UPDATE stack_turns SET drift_retired_at = ? WHERE env = 'prod' AND stack = 'app'", later); err != nil {
			t.Fatal(err)
		}
		if err := s.ResumeDrift(ctx, "prod", "app", t0.UnixMilli()); err != nil {
			t.Fatal(err)
		}
		if at, err := s.DriftRetiredAt(ctx, "prod", "app"); err != nil || at != later {
			t.Fatalf("retirement after an older plan: %v %v, want %v", at, err, later)
		}
	})
}
