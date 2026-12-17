package control_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

func TestMergeRequestAllPlansAndDetails(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		s, _ := controltest.Open(t, e)
		ctx := context.Background()
		cfg, err := s.RecordConfig(ctx, "{}", "u", "test", policy(), t0)
		if err != nil {
			t.Fatal(err)
		}
		infra := control.Repo{Name: "infra", Forge: "gl", Kind: control.GitLab, Project: "acme/infra", ProjectID: "4242", DefaultBranch: "main", WebURL: "https://gitlab.example/acme/infra", Origin: control.FromAPI, AddedAt: t0}
		web := control.Repo{Name: "web", Forge: "gh", Kind: control.GitHub, Project: "acme/web", ProjectID: "777001", DefaultBranch: "main", WebURL: "https://github.example/acme/web", Origin: control.FromAPI, AddedAt: t0}
		for _, rp := range []control.Repo{infra, web} {
			if err := s.AddRepo(ctx, rp, control.Commit{Repo: rp.Name, SHA: strings.Repeat("a", 40), ReadAt: t0, Stacks: json.RawMessage("[]"), Diagnostics: json.RawMessage("[]")},
				control.Entry{At: t0, Request: "add-" + rp.Name, Kind: "repo-add", Decision: control.Allowed}, nil); err != nil {
				t.Fatal(err)
			}
		}

		add := func(ref, id, repo, stack, env, sourceRef, commit, origin string, status control.PlanStatus, merge control.PlanMerge, at time.Time) {
			t.Helper()
			p := newPlan(ref, cfg, env, stack, at)
			p.Origin = json.RawMessage(origin)
			p.Source = control.PlanSource{Repo: repo, Ref: sourceRef, Commit: commit, RefCheck: control.OnRef}
			p.Merge = merge
			if err := s.CreatePlan(ctx, p, control.TokenUse{}, control.Entry{At: at, Request: ref, Kind: "request", Decision: control.Allowed}); err != nil {
				t.Fatalf("create %s: %v", ref, err)
			}
			if status == control.Planning {
				return
			}
			res := control.PlanResult{
				ID: id, Status: status, MadeAt: at.Add(time.Second),
				ExpiresAt: at.Add(24 * time.Hour), Changes: 1,
				Document: json.RawMessage(`{"format_version":"1.2","resource_changes":[]}`),
				Text:     "plan text for " + ref + "\n",
				Saved:    []byte("saved-" + ref),
				Merge:    merge,
				Tofu:     &control.TofuPlan{},
			}
			if status == control.Failed {
				res.ID, res.Saved = "", nil
			}
			if err := s.FinishPlan(ctx, ref, res, control.Entry{At: res.MadeAt, Request: ref, Kind: "plan-finished", Decision: control.NoDecision}); err != nil {
				t.Fatalf("finish %s: %v", ref, err)
			}
		}

		c1 := strings.Repeat("1", 40)
		c2 := strings.Repeat("2", 40)
		cm := strings.Repeat("3", 40)
		// GitLab MR 42 on infra: planned preview + duplicate retry + failed + planning + merged via merge_info (no merge_request_plans rows).
		add("GLP10000000000000000000001", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1", "infra", "app", "prod", "refs/heads/feat", c1, `{"kind":"gitlab-merge-request","issuer":"https://gl","project_id":"4242","merge_request":42}`, control.Preview, control.PlanMerge{}, t0)
		// Duplicate request producing the exact same plan ID as GLP1.
		add("GLP20000000000000000000002", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1", "infra", "app", "prod", "refs/heads/feat", c1, `{"kind":"gitlab-merge-request","issuer":"https://gl","project_id":"4242","merge_request":42}`, control.Preview, control.PlanMerge{}, t0.Add(time.Second))
		// Failed plan on commit 2.
		add("GLF10000000000000000000003", "", "infra", "db", "prod", "refs/heads/feat", c2, `{"kind":"gitlab-merge-request","issuer":"https://gl","project_id":"4242","merge_request":42}`, control.Failed, control.PlanMerge{}, t0.Add(2*time.Second))
		// Planning plan on commit 2.
		add("GLR10000000000000000000004", "", "infra", "net", "prod", "refs/heads/feat", c2, `{"kind":"gitlab-merge-request","issuer":"https://gl","project_id":"4242","merge_request":42}`, control.Planning, control.PlanMerge{}, t0.Add(3*time.Second))
		// Merged default-branch plan via merge_info (no write token / no merge_request_plans row).
		add("GLM10000000000000000000005", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa5", "infra", "app", "prod", "refs/heads/main", cm, `{}`, control.Ready, control.PlanMerge{Number: 42, Title: "Ship it"}, t0.Add(4*time.Second))
		// Unreadable stack in staging.
		add("GLS10000000000000000000006", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa6", "infra", "secret", "staging", "refs/heads/feat", c2, `{"kind":"gitlab-merge-request","issuer":"https://gl","project_id":"4242","merge_request":42}`, control.Preview, control.PlanMerge{}, t0.Add(5*time.Second))
		// GitHub PR 42 on web (same number, different repo, no merge_request_plans row).
		add("GHP10000000000000000000007", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1", "web", "app", "prod", "refs/pull/42/merge", c1, `{"kind":"github-run","repository_id":"777001","ref":"refs/pull/42/merge"}`, control.Preview, control.PlanMerge{}, t0.Add(6*time.Second))

		prodOnly := &control.Readable{Envs: []control.ReadableEnv{{Env: "prod", Stacks: []string{"**"}}}}
		before := s.Statements()
		rows, err := s.MergeRequestAllPlans(ctx, infra, 42, prodOnly, t0.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Statements() - before; got != 1 {
			t.Errorf("MergeRequestAllPlans ran %d statements, want 1", got)
		}
		// Expect 4 rows: GLM1 (merged), GLR1 (planning), GLF1 (failed), GLP1 (deduped once). No staging, no web!
		if len(rows) != 4 {
			t.Fatalf("got %d rows, want 4: %+v", len(rows), rows)
		}
		if rows[0].Plan.Ref != "GLM10000000000000000000005" || !rows[0].Merged || rows[0].Planned {
			t.Errorf("row[0] = %+v, want GLM1 merged=true planned=false", rows[0])
		}
		if rows[1].Plan.Ref != "GLR10000000000000000000004" || !rows[1].Planned || rows[1].Merged {
			t.Errorf("row[1] = %+v, want GLR1 planned=true merged=false", rows[1])
		}
		if rows[2].Plan.Ref != "GLF10000000000000000000003" || !rows[2].Planned {
			t.Errorf("row[2] = %+v, want GLF1 planned=true", rows[2])
		}
		if rows[3].Plan.Ref != "GLP10000000000000000000001" || !rows[3].Planned {
			t.Errorf("row[3] = %+v, want GLP1 planned=true", rows[3])
		}
		for _, r := range rows {
			if len(r.Plan.Document) != 0 || r.Plan.Text != "" {
				t.Errorf("MergeRequestAllPlans should omit document/text, got doc=%d text=%d", len(r.Plan.Document), len(r.Plan.Text))
			}
		}

		// GitHub repo web PR 42 returns only GHP1.
		webRows, err := s.MergeRequestAllPlans(ctx, web, 42, prodOnly, t0.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if len(webRows) != 1 || webRows[0].Plan.Ref != "GHP10000000000000000000007" || !webRows[0].Planned {
			t.Errorf("web PR 42 = %+v, want [GHP1]", webRows)
		}

		// Batch details query runs in 1 statement and populates Document, Text, HasSaved.
		before = s.Statements()
		details, err := s.MergeRequestPlanDetails(ctx, []string{"GLM10000000000000000000005", "GLP10000000000000000000001"})
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Statements() - before; got != 1 {
			t.Errorf("MergeRequestPlanDetails ran %d statements, want 1", got)
		}
		if d := details["GLM10000000000000000000005"]; len(d.Document) == 0 || !d.HasSaved || !strings.Contains(d.Text, "GLM1") {
			t.Errorf("unexpected GLM1 detail: %+v", d)
		}
		if d := details["GLP10000000000000000000001"]; len(d.Document) == 0 || !strings.Contains(d.Text, "GLP1") {
			t.Errorf("unexpected GLP1 detail: %+v", d)
		}
	})
}

func BenchmarkMergeRequestAllPlans(b *testing.B) {
	for _, e := range controltest.Engines() {
		b.Run(e.Name, func(b *testing.B) {
			s, loc := controltest.Open(b, e)
			ctx := context.Background()
			cfg, err := s.RecordConfig(ctx, "{}", "u", "test", policy(), t0)
			if err != nil {
				b.Fatal(err)
			}
			infra := control.Repo{Name: "infra", Forge: "gl", Kind: control.GitLab, Project: "acme/infra", ProjectID: "4242", DefaultBranch: "main", Origin: control.FromAPI, AddedAt: t0}
			if err := s.AddRepo(ctx, infra, control.Commit{Repo: "infra", SHA: strings.Repeat("a", 40), ReadAt: t0, Stacks: json.RawMessage("[]"), Diagnostics: json.RawMessage("[]")},
				control.Entry{At: t0, Request: "add", Kind: "repo-add", Decision: control.Allowed}, nil); err != nil {
				b.Fatal(err)
			}
			seed := newPlan("SEED0000000000000000000000", cfg, "prod", "app", t0)
			seed.Source = control.PlanSource{Repo: "infra", Ref: "refs/heads/main", Commit: strings.Repeat("a", 40), RefCheck: control.OnRef}
			if err := s.CreatePlan(ctx, seed, control.TokenUse{}, control.Entry{At: t0, Request: "seed", Kind: "request", Decision: control.Allowed}); err != nil {
				b.Fatal(err)
			}
			if err := s.FinishPlan(ctx, seed.Ref, control.PlanResult{ID: "00000000000000000000000000000001", Status: control.Ready, MadeAt: t0, ExpiresAt: t0.Add(time.Hour), Changes: 1, Document: json.RawMessage(`{"format_version":"1.2"}`), Text: "t\n", Saved: []byte("s"), Tofu: &control.TofuPlan{}}, control.Entry{At: t0, Request: "seed", Kind: "plan-finished", Decision: control.NoDecision}); err != nil {
				b.Fatal(err)
			}
			// Seed 5,000 plans across 50 MRs (100 plans per MR, including 100 on MR 42).
			raw := controltest.Raw(b, loc)
			tx, err := raw.BeginTx(ctx, nil)
			if err != nil {
				b.Fatal(err)
			}
			for i := range 5000 {
				mr := int64(1 + i%50)
				if _, err := tx.ExecContext(ctx, `INSERT INTO plans (ref, id, status, env, stack, seq, author_issuer, author_subject, author_person, author_display,
					author, teams, origin, origin_issuer, origin_project_id, origin_merge_request, requested_at, made_at, expires_at, risks, changes, source_digest, config_id, document, text, repo, source_ref, source_commit, source_ref_check, merge_info)
					SELECT ?, ?, 'preview', env, ?, ?, author_issuer, author_subject, author_person, author_display, author, teams, origin, 'https://gl', '4242', ?,
					requested_at + ?, made_at, expires_at, risks, changes, source_digest, config_id, document, text, 'infra', 'refs/heads/mr', ?, 'on-ref', '{}' FROM plans WHERE ref = 'SEED0000000000000000000000'`,
					fmt.Sprintf("B%025d", i), fmt.Sprintf("%032x", i+10), fmt.Sprintf("svc-%02d", i%100), int64(i+2), mr, int64(i+1), fmt.Sprintf("%040x", i/100+1)); err != nil {
					b.Fatal(err)
				}
			}
			if err := tx.Commit(); err != nil {
				b.Fatal(err)
			}
			readable := &control.Readable{Envs: []control.ReadableEnv{{Env: "prod", Stacks: []string{"**"}}}}
			b.ResetTimer()
			for b.Loop() {
				rows, err := s.MergeRequestAllPlans(ctx, infra, 42, readable, t0)
				if err != nil || len(rows) != 100 {
					b.Fatalf("rows=%d err=%v", len(rows), err)
				}
			}
		})
	}
}
