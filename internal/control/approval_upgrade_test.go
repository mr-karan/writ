package control_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/sqldb"
)

// TestApprovalRemovalUpgradeFrom0032 builds a database as a 0032 build left it, with
// old plans, approvals, and a run, then checks that this build can apply
// live plans, read review history, and remove eligible plans.
func TestApprovalRemovalUpgradeFrom0032(t *testing.T) {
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
			if strings.SplitN(filepath.Base(name), "_", 2)[0] > "0032" {
				break
			}
			b, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			files[name] = &fstest.MapFile{Data: b}
		}
		raw := controltest.Raw(t, loc)
		if err := raw.Migrate(ctx, sqldb.Migrations{Files: files, Dir: "migrations", Schema: control.Schema, What: "db at 0032", Now: time.Now}); err != nil {
			t.Fatal(err)
		}
		var cfg int64
		if err := raw.QueryRowContext(ctx, `INSERT INTO configs (digest, url, text, first_loaded, last_loaded, loaded_by)
			VALUES ('digest', 'https://writ.example.com', '{}', ?, ?, 'test') RETURNING id`, t0.UnixMilli(), t0.UnixMilli()).Scan(&cfg); err != nil {
			t.Fatal(err)
		}
		seq := 0
		insert := func(ref, id, status string, stack string, requested time.Time) {
			t.Helper()
			seq++
			_, err := raw.ExecContext(ctx, `INSERT INTO plans (ref, id, status, env, stack, author_issuer, author_subject, author_person, author_display, author, teams, origin,
				requested_at, made_at, expires_at, source_digest, config_id, seq, saved)
				VALUES (?, ?, ?, 'prod', ?, 'gitlab', '1001', 'gitlab/user/1001', 'alice', '{}', '[]', '{}', ?, ?, ?, 'digest', ?, ?, ?)`,
				ref, id, status, stack, requested.UnixMilli(), requested.UnixMilli(), requested.Add(time.Hour).UnixMilli(), cfg, seq, []byte{0})
			if err != nil {
				t.Fatal(err)
			}
		}
		id := func(c byte) string { return strings.Repeat(string(c), 32) }
		old := t0.Add(-90 * 24 * time.Hour)
		insert("REFP", id('a'), "pending", "s1", t0)
		insert("REFA", id('b'), "approved", "s2", t0)
		insert("REFR", id('c'), "rejected", "s3", t0)
		insert("REFS", id('d'), "superseded", "s4", t0)
		insert("REFX", id('e'), "applied", "s5", old)
		insert("REFOLD", id('f'), "expired", "s6", old)
		insert("REFOLDR", id('1'), "rejected", "s7", old)
		insert("REFOLDAP", id('2'), "superseded", "s8", old)
		for _, plan := range []string{id('a'), id('b'), id('e'), id('2')} {
			if _, err := raw.ExecContext(ctx, `INSERT INTO approvals (plan_id, person, display, issuer, subject, via, approved_at)
				VALUES (?, 'gitlab/user/2', 'bob', 'gitlab', '2', 'ui', ?)`, plan, old.UnixMilli()); err != nil {
				t.Fatal(err)
			}
		}
		for _, q := range []string{
			`INSERT INTO plan_pipeline_reuses (origin_issuer, origin_project_id, origin_pipeline, plan_ref)
				VALUES ('gitlab', '42', '77', 'REFOLDAP')`,
			`UPDATE plans SET rejected_person = 'gitlab/user/2', rejected_display = 'bob', rejected_why = 'keep the db' WHERE ref = 'REFR'`,
			`INSERT INTO approvals (plan_id, person, display, issuer, subject, via, approved_at) VALUES ('` + id('c') + `', 'gitlab/user/3', 'eve', 'gitlab', '3', 'ui', 1)`,
			`INSERT INTO runs (id, plan_id, env, stack, status, actor_issuer, actor_subject, actor_person, actor_display, actor, via, approvals, named_by, started_at, ended_at)
				VALUES ('RUN1', '` + id('e') + `', 'prod', 's5', 'applied', 'gitlab', 'main', 'gitlab/user/1001', 'alice', '{}', 'ui', '[{"person":"gitlab/user/2","display":"bob","issuer":"gitlab","subject":"2","via":"ui","at":1}]', 'plan', 1, 2)`,
			`INSERT INTO plan_events (plan_ref, at, from_status, to_status, person, display, reason) VALUES ('REFA', 1, 'planning', 'pending', '', '', '')`,
			`INSERT INTO plan_events (plan_ref, at, from_status, to_status, person, display, reason) VALUES ('REFA', 2, 'pending', 'approved', 'gitlab/user/2', 'bob', '1 of 1 approvals')`,
			`INSERT INTO plan_events (plan_ref, at, from_status, to_status, person, display, reason) VALUES ('REFR', 2, 'pending', 'rejected', 'gitlab/user/2', 'bob', 'keep the db')`,
		} {
			if _, err := raw.ExecContext(ctx, q); err != nil {
				t.Fatal(err)
			}
		}

		s, err := control.Open(ctx, control.Options{Location: loc})
		if err != nil {
			t.Fatalf("open after upgrade: %v", err)
		}
		defer s.Close()

		for ref, want := range map[string]control.PlanStatus{"REFP": control.Ready, "REFA": control.Ready, "REFR": control.Rejected, "REFS": control.Superseded, "REFX": control.Applied} {
			p, err := s.Plan(ctx, ref, t0)
			if err != nil || p.Status != want {
				t.Errorf("plan %s: %s, %v; want %s", ref, p.Status, err, want)
			}
		}
		events, err := s.PlanEvents(ctx, "REFA")
		if err != nil || len(events) != 2 || events[1].Display != "bob" || events[1].Reason != "1 of 1 approvals" {
			t.Errorf("approval events = %+v, %v", events, err)
		}
		events, err = s.PlanEvents(ctx, "REFR")
		if err != nil || len(events) != 1 || events[0].To != control.Rejected || events[0].Display != "bob" || events[0].Reason != "keep the db" {
			t.Errorf("rejection events = %+v, %v", events, err)
		}
		run, err := s.GetRun(ctx, "RUN1")
		if err != nil || run.Status != control.RunApplied {
			t.Errorf("existing run = %+v, %v", run, err)
		}

		begin := func(planID, runID string) error {
			_, err := s.BeginApply(ctx, control.ApplyRequest{RunID: runID, PlanID: planID, Actor: applier, Via: "ui", Now: t0.Add(time.Minute),
				Audit: control.Entry{At: t0, Request: "Q" + runID, Kind: "request", Decision: control.Allowed, Op: "apply", ConfigID: cfg}})
			return err
		}
		if err := begin(id('b'), "RUNA"); err != nil {
			t.Errorf("old approved plan did not begin: %v", err)
		}
		if err := begin(id('a'), "RUNP"); err != nil {
			t.Errorf("old pending plan did not begin: %v", err)
		}
		var approvals string
		if err := raw.QueryRowContext(ctx, "SELECT approvals FROM runs WHERE id = 'RUNP'").Scan(&approvals); err != nil || approvals != "[]" {
			t.Errorf("new run approvals = %q, %v; want []", approvals, err)
		}
		var na *control.NotApplicableError
		if err := begin(id('c'), "RUNR"); !errors.As(err, &na) {
			t.Errorf("old rejected plan: %v", err)
		}
		repository := control.Repo{Name: "infra", Kind: control.GitLab, ProjectID: "42",
			DefaultBranch: "trunk", Origin: control.FromAPI, AddedAt: t0}
		head := control.Commit{Repo: "infra", SHA: "head", ReadAt: t0}
		entry := control.Entry{Kind: "repo-added", Decision: control.Allowed, At: t0}
		if err := s.AddRepo(ctx, repository, head, entry, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := raw.ExecContext(ctx, `UPDATE plans SET repo = 'infra', source_ref = 'refs/heads/trunk',
			source_ref_check = 'on-ref', source_commit = 'head' WHERE ref = 'REFR'`); err != nil {
			t.Fatal(err)
		}
		changes := &control.DefaultPlanChanges{Changed: []control.DefaultPlanTarget{{Stack: "s3", Commit: head.SHA, Digest: "digest"}}}
		if err := s.RecordHeadWithPlans(ctx, head, t0, nil, changes); err != nil {
			t.Fatal(err)
		}
		due, err := s.DefaultPlansDue(ctx, []string{"infra"}, []string{"prod"}, t0, t0, 10)
		if err != nil || len(due) != 1 || due[0].Stack != "s3" {
			t.Fatalf("automatic planning after rejection: %+v, %v", due, err)
		}
		if err := begin(id('d'), "RUNS"); !errors.As(err, &na) {
			t.Errorf("old superseded plan: %v", err)
		}
		if err := begin(id('e'), "RUNX"); err == nil {
			t.Errorf("old applied plan began")
		}

		pruned, err := s.Prune(ctx, t0, control.Retention{Plans: 24 * time.Hour})
		if err != nil || pruned.Plans != 3 {
			t.Errorf("pruned = %+v, %v; want three plans removed", pruned, err)
		}
		for _, ref := range []string{"REFOLD", "REFOLDR", "REFOLDAP"} {
			if _, err := s.Plan(ctx, ref, t0); !errors.Is(err, control.ErrNotFound) {
				t.Errorf("lookup after pruning %s: %v; want not found", ref, err)
			}
		}
		if p, err := s.Plan(ctx, "REFX", t0); err != nil || p.Status != control.Applied {
			t.Errorf("applied plan after prune = %s, %v", p.Status, err)
		}
		var reused int
		if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM plan_pipeline_reuses WHERE plan_ref = 'REFOLDAP'").Scan(&reused); err != nil || reused != 0 {
			t.Errorf("pruned plan's pipeline references = %d, %v; want 0", reused, err)
		}
		var kept int
		if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM approvals WHERE plan_id = ?", id('2')).Scan(&kept); err != nil || kept != 0 {
			t.Errorf("pruned plan's approval count = %d, %v; want 0", kept, err)
		}
	})
}
