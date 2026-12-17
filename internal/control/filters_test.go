package control_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
)

func TestPlansStackContainsAndMine(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		alice := control.Principal{Issuer: "https://idp.example", Subject: "alice-sub", Person: "gitlab/101", Display: "Alice"}
		bob := control.Principal{Issuer: "https://idp.example", Subject: "bob-sub", Person: "gitlab/202", Display: "Bob"}
		ci := control.Principal{Issuer: "https://git.example", Subject: "job", Person: "", Display: "CI"}

		seedPlan := func(idx int, ref, id, env, stack string, status control.PlanStatus, author control.Principal, merge control.PlanMerge) {
			t.Helper()
			at := t0.Add(time.Duration(idx) * time.Minute)
			p := newPlan(ref, l.cfg, env, stack, at)
			p.Author = author
			p.Merge = merge
			if err := s.CreatePlan(ctx, p, control.TokenUse{}, l.entry("plan")); err != nil {
				t.Fatal(err)
			}
			res := control.PlanResult{
				ID: id, Status: status, MadeAt: at, ExpiresAt: at.Add(24 * time.Hour),
				Risks: []string{"create"}, Changes: 1, Saved: []byte("saved"),
			}
			if err := s.FinishPlan(ctx, ref, res, l.entry("plan")); err != nil {
				t.Fatal(err)
			}
		}

		// Direct author match, MR merger match, MR opener match, wrong host same UID, Bob's plan, wildcard stack name.
		seedPlan(1, "PLANFILTER0000000000000001", "aaaaaaaaaaaaaaaaaaaaaaaaaaaa0001", "prod", "api-core", control.Ready, alice, control.PlanMerge{})
		seedPlan(2, "PLANFILTER0000000000000002", "aaaaaaaaaaaaaaaaaaaaaaaaaaaa0002", "prod", "api-worker", control.Ready, ci,
			control.PlanMerge{UserID: "101", ForgeURL: "https://git.example/team/repo"})
		seedPlan(3, "PLANFILTER0000000000000003", "aaaaaaaaaaaaaaaaaaaaaaaaaaaa0003", "prod", "api-edge", control.Failed, ci,
			control.PlanMerge{AuthorUserID: "101", UserID: "202", ForgeURL: "https://git.example/team/repo"})
		seedPlan(4, "PLANFILTER0000000000000004", "aaaaaaaaaaaaaaaaaaaaaaaaaaaa0004", "prod", "api-other-forge", control.Ready, ci,
			control.PlanMerge{UserID: "101", ForgeURL: "https://other.example/team/repo"})
		seedPlan(5, "PLANFILTER0000000000000005", "aaaaaaaaaaaaaaaaaaaaaaaaaaaa0005", "prod", "billing", control.Ready, bob, control.PlanMerge{})
		seedPlan(6, "PLANFILTER0000000000000006", "aaaaaaaaaaaaaaaaaaaaaaaaaaaa0006", "prod", "api_100%_test", control.Ready, alice, control.PlanMerge{})
		seedPlan(7, "PLANFILTER0000000000000007", "aaaaaaaaaaaaaaaaaaaaaaaaaaaa0007", "staging", "api-core", control.Ready, alice, control.PlanMerge{})

		owner := &control.PlanOwner{
			Person:           "gitlab/101",
			ForgeUserID:      "101",
			ForgeHostRegexes: []string{`^https?://git\.example(:[0-9]+)?(/|$)`},
		}
		allScope := &control.Readable{Envs: []control.ReadableEnv{
			{Env: "prod", Stacks: []string{"**"}},
			{Env: "staging", Stacks: []string{"**"}},
		}}

		pageAll := func(f control.PlanFilter) ([]string, int) {
			t.Helper()
			var refs []string
			pages := 0
			for {
				got, next, err := s.Plans(ctx, f, t0.Add(time.Hour))
				if err != nil {
					t.Fatalf("Plans(%+v): %v", f, err)
				}
				pages++
				for _, p := range got {
					refs = append(refs, p.Ref)
				}
				if next == "" {
					return refs, pages
				}
				if f.Limit > 0 && len(got) != f.Limit {
					t.Errorf("short page before cursor end: got %d, want %d (next=%q)", len(got), f.Limit, next)
				}
				f.Cursor = next
			}
		}

		// Mine alone across all envs, paged at 2 -> never short while more match.
		got, pages := pageAll(control.PlanFilter{Mine: owner, Limit: 2, Readable: allScope})
		wantMine := []string{
			"PLANFILTER0000000000000007",
			"PLANFILTER0000000000000006",
			"PLANFILTER0000000000000003",
			"PLANFILTER0000000000000002",
			"PLANFILTER0000000000000001",
		}
		if !slices.Equal(got, wantMine) || pages < 3 {
			t.Errorf("Mine paged: got %v (pages=%d), want %v", got, pages, wantMine)
		}

		// StackContains alone (case-insensitive substring).
		got, _ = pageAll(control.PlanFilter{Env: "prod", StackContains: "WORKER", Limit: 2, Readable: allScope})
		if !slices.Equal(got, []string{"PLANFILTER0000000000000002"}) {
			t.Errorf("StackContains WORKER: got %v", got)
		}

		// LIKE wildcard characters in StackContains are literal.
		got, _ = pageAll(control.PlanFilter{Env: "prod", StackContains: "100%", Limit: 10, Readable: allScope})
		if !slices.Equal(got, []string{"PLANFILTER0000000000000006"}) {
			t.Errorf("StackContains literal %%: got %v", got)
		}

		// Combined: Env + StackContains + Mine + Status.
		got, _ = pageAll(control.PlanFilter{Env: "prod", StackContains: "api-", Mine: owner, Status: string(control.Ready), Limit: 1, Readable: allScope})
		wantCombined := []string{"PLANFILTER0000000000000002", "PLANFILTER0000000000000001"}
		if !slices.Equal(got, wantCombined) {
			t.Errorf("combined filters: got %v, want %v", got, wantCombined)
		}

		// Limited readable scope hides billing and api-worker.
		limited := &control.Readable{Envs: []control.ReadableEnv{{Env: "prod", Stacks: []string{"api-core", "api-edge"}}}}
		got, _ = pageAll(control.PlanFilter{Env: "prod", StackContains: "api", Mine: owner, Limit: 1, Readable: limited})
		if !slices.Equal(got, []string{"PLANFILTER0000000000000003", "PLANFILTER0000000000000001"}) {
			t.Errorf("limited readable scope: got %v", got)
		}
	})
}

func TestRunsFiltersAndCursor(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		alice := control.Principal{Issuer: "https://idp.example", Subject: "a", Person: "gitlab/1", Display: "Alice"}
		bob := control.Principal{Issuer: "https://idp.example", Subject: "b", Person: "gitlab/2", Display: "Bob"}

		seedRun := func(idx int, runID, stack string, actor control.Principal, override string, status control.RunStatus) {
			t.Helper()
			at := t0.Add(time.Duration(idx) * time.Minute)
			pid := l.plan(stack, at, control.Ready)
			req := control.ApplyRequest{
				RunID: runID, PlanID: pid, Actor: actor, Via: "browser", Override: override,
				Now: at, Audit: l.entry("apply"), Owner: "test",
			}
			if _, err := s.BeginApply(ctx, req); err != nil {
				t.Fatal(err)
			}
			if _, err := s.FinishRun(ctx, runID, control.RunResult{Status: status, EndedAt: at.Add(time.Second)}, l.entry("apply")); err != nil {
				t.Fatal(err)
			}
		}

		seedRun(1, "RUNFILTER00000000000000001", "api-core", alice, "", control.RunApplied)
		seedRun(2, "RUNFILTER00000000000000002", "api-worker", bob, "emergency hotfix override", control.RunApplied)
		seedRun(3, "RUNFILTER00000000000000003", "api-edge", alice, "breakglass override reason", control.RunFailed)
		seedRun(4, "RUNFILTER00000000000000004", "billing", alice, "", control.RunApplied)
		seedRun(5, "RUNFILTER00000000000000005", "api-jobs", alice, "second override reason", control.RunApplied)

		allScope := &control.Readable{Envs: []control.ReadableEnv{{Env: "prod", Stacks: []string{"**"}}}}

		pageRuns := func(f control.RunFilter) []string {
			t.Helper()
			var ids []string
			for {
				got, next, err := s.Runs(ctx, f)
				if err != nil {
					t.Fatalf("Runs(%+v): %v", f, err)
				}
				for _, r := range got {
					ids = append(ids, r.ID)
				}
				if next == "" {
					return ids
				}
				if f.Limit > 0 && len(got) != f.Limit {
					t.Errorf("short run page before end: got %d, want %d", len(got), f.Limit)
				}
				f.Cursor = next
			}
		}

		// StackContains + ActorPerson + pagination at 2.
		got := pageRuns(control.RunFilter{Env: "prod", StackContains: "api-", ActorPerson: "gitlab/1", Limit: 2, Readable: allScope})
		if want := []string{"RUNFILTER00000000000000005", "RUNFILTER00000000000000003", "RUNFILTER00000000000000001"}; !slices.Equal(got, want) {
			t.Errorf("runs api- + alice: got %v, want %v", got, want)
		}

		// Override only + Status applied.
		got = pageRuns(control.RunFilter{Env: "prod", Override: true, Status: string(control.RunApplied), Limit: 1, Readable: allScope})
		if want := []string{"RUNFILTER00000000000000005", "RUNFILTER00000000000000002"}; !slices.Equal(got, want) {
			t.Errorf("runs override + applied: got %v, want %v", got, want)
		}

		// Status failed.
		got = pageRuns(control.RunFilter{Env: "prod", Status: string(control.RunFailed), Limit: 10, Readable: allScope})
		if want := []string{"RUNFILTER00000000000000003"}; !slices.Equal(got, want) {
			t.Errorf("runs failed: got %v, want %v", got, want)
		}

		// Limited readable scope hides api-jobs and billing.
		limited := &control.Readable{Envs: []control.ReadableEnv{{Env: "prod", Stacks: []string{"api-core", "api-edge"}}}}
		got = pageRuns(control.RunFilter{Env: "prod", StackContains: "api", Limit: 1, Readable: limited})
		if want := []string{"RUNFILTER00000000000000003", "RUNFILTER00000000000000001"}; !slices.Equal(got, want) {
			t.Errorf("runs limited scope: got %v, want %v", got, want)
		}
	})
}

func TestAuditResultAndPeople(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)
		entries := []control.Entry{
			{At: t0.Add(1 * time.Second), Request: "A1", Kind: "request", Op: "plan", Env: "prod", Stacks: []string{"app"}, Person: "oidc/sam1", Principal: "Sam Chen", Decision: control.Allowed, ConfigID: l.cfg},
			{At: t0.Add(2 * time.Second), Request: "A2", Kind: "request", Op: "apply", Env: "prod", Stacks: []string{"app"}, Person: "oidc/sam2", Principal: "Sam Patel", Decision: control.Denied, ConfigID: l.cfg},
			{At: t0.Add(3 * time.Second), Request: "A3", Kind: "request", Op: "plan", Env: "prod", Stacks: []string{"secret"}, Person: "oidc/sam3", Principal: "Sam Secret", Decision: control.Allowed, ConfigID: l.cfg},
		}
		for _, e := range entries {
			if err := s.Audit(ctx, e); err != nil {
				t.Fatal(err)
			}
		}

		// Default keeps refusals visible; done and refused narrow cleanly.
		allRows, _, err := s.AuditRows(ctx, control.AuditFilter{Env: "prod", Limit: 50})
		if err != nil || len(allRows) != 3 {
			t.Fatalf("default audit rows: %d %v", len(allRows), err)
		}
		doneRows, _, err := s.AuditRows(ctx, control.AuditFilter{Env: "prod", Result: "done", Limit: 50})
		if err != nil || len(doneRows) != 2 {
			t.Fatalf("done audit rows: %d %v", len(doneRows), err)
		}
		refusedRows, _, err := s.AuditRows(ctx, control.AuditFilter{Env: "prod", Result: "refused", Limit: 50})
		if err != nil || len(refusedRows) != 1 || refusedRows[0].Request != "A2" {
			t.Fatalf("refused audit rows: %+v %v", refusedRows, err)
		}

		// AuditPeople obeys visibility callback and never leaks people from hidden stacks.
		people, err := s.AuditPeople(ctx, "sam", 50, func(e control.Entry) bool {
			return !slices.Contains(e.Stacks, "secret")
		})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range people {
			got = append(got, p.Person)
		}
		if want := []string{"oidc/sam2", "oidc/sam1"}; !slices.Equal(got, want) {
			t.Errorf("AuditPeople visible: got %v, want %v", got, want)
		}
	})
}

func TestShortIDPrefixLookup(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, _ string) {
		ctx := context.Background()
		l := newLifecycle(t, s)

		seedPlan := func(ref, id, stack string, at time.Time) {
			t.Helper()
			if err := s.CreatePlan(ctx, newPlan(ref, l.cfg, "prod", stack, at), control.TokenUse{}, l.entry("plan")); err != nil {
				t.Fatal(err)
			}
			if id != "" {
				if err := s.FinishPlan(ctx, ref, control.PlanResult{
					ID: id, Status: control.Ready, MadeAt: at, ExpiresAt: at.Add(time.Hour),
					Risks: []string{"create"}, Changes: 1, Saved: []byte("saved"),
				}, l.entry("plan")); err != nil {
					t.Fatal(err)
				}
			}
		}

		// Two plans sharing 8-char prefix deadbeef: one on app, one on secret.
		seedPlan("PLANREFUNIQUE0000000000001", "deadbeef111111111111111111111111", "app", t0)
		seedPlan("PLANREFUNIQUE0000000000002", "deadbeef222222222222222222222222", "secret", t0.Add(time.Second))
		// Two readable plans sharing cafebabe.
		seedPlan("PLANREFAMBIG00000000000001", "cafebabe111111111111111111111111", "app2", t0.Add(2*time.Second))
		seedPlan("PLANREFAMBIG00000000000002", "cafebabe222222222222222222222222", "app", t0.Add(3*time.Second))
		// Planning plan with ref only (no id yet).
		seedPlan("PLANNINGONLY00000000000001", "", "app", t0.Add(4*time.Second))

		readAll := func(env, stack string) bool { return true }
		readApp := func(env, stack string) bool { return stack == "app" || stack == "app2" }

		// Too short (< 8) always fails.
		if _, ok, err := s.PlanByPrefix(ctx, "deadbee", readAll); err != nil || ok {
			t.Errorf("<8 prefix matched: ok=%v err=%v", ok, err)
		}
		// Ambiguous for full reader, unique for app-only reader.
		if _, ok, err := s.PlanByPrefix(ctx, "deadbeef", readAll); err != nil || ok {
			t.Errorf("ambiguous prefix for full reader: ok=%v err=%v", ok, err)
		}
		if key, ok, err := s.PlanByPrefix(ctx, "deadbeef", readApp); err != nil || !ok || key != "deadbeef111111111111111111111111" {
			t.Errorf("unique readable prefix for app reader: key=%q ok=%v err=%v", key, ok, err)
		}
		// Case-sensitive even on SQLite.
		if _, ok, err := s.PlanByPrefix(ctx, "DEADBEEF", readApp); err != nil || ok {
			t.Errorf("wrong case matched on PlanByPrefix: ok=%v err=%v", ok, err)
		}
		// Two readable matches -> ambiguous.
		if _, ok, err := s.PlanByPrefix(ctx, "cafebabe", readApp); err != nil || ok {
			t.Errorf("two readable plans matched: ok=%v err=%v", ok, err)
		}
		// Unreadable plan alone -> not found.
		if _, ok, err := s.PlanByPrefix(ctx, "deadbeef2", readApp); err != nil || ok {
			t.Errorf("unreadable plan matched: ok=%v err=%v", ok, err)
		}
		// Ref-only plan resolves to its ref.
		if key, ok, err := s.PlanByPrefix(ctx, "PLANNING", readApp); err != nil || !ok || key != "PLANNINGONLY00000000000001" {
			t.Errorf("ref-only plan: key=%q ok=%v err=%v", key, ok, err)
		}

		// Runs: unique, ambiguous, unreadable.
		actor := control.Principal{Person: "oidc/a", Display: "A"}
		seedPlan("PLANREFSECRET0000000000001", "bbbbbbbb111111111111111111111111", "secret2", t0.Add(5*time.Second))
		for i, rc := range []struct{ id, plan, stack string }{
			{"RUNSAMEPREFIX0000000000001", "deadbeef111111111111111111111111", "app"},
			{"RUNSAMEPREFIX0000000000002", "deadbeef222222222222222222222222", "secret"},
			{"RUNUNIQUEAAAA0000000000001", "cafebabe111111111111111111111111", "app2"},
			{"RUNSECRETAAAA0000000000001", "bbbbbbbb111111111111111111111111", "secret2"},
		} {
			at := t0.Add(time.Duration(i+10) * time.Second)
			if _, err := s.BeginApply(ctx, control.ApplyRequest{RunID: rc.id, PlanID: rc.plan, Actor: actor, Via: "browser", Now: at, Audit: l.entry("apply"), Owner: "test"}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.FinishRun(ctx, rc.id, control.RunResult{Status: control.RunApplied, EndedAt: at.Add(time.Second)}, l.entry("apply")); err != nil {
				t.Fatal(err)
			}
		}
		if key, ok, err := s.RunByPrefix(ctx, "RUNUNIQUE", readApp); err != nil || !ok || key != "RUNUNIQUEAAAA0000000000001" {
			t.Errorf("unique run: key=%q ok=%v err=%v", key, ok, err)
		}
		if _, ok, err := s.RunByPrefix(ctx, "RUNSAMEP", readAll); err != nil || ok {
			t.Errorf("ambiguous run for full reader: ok=%v err=%v", ok, err)
		}
		if key, ok, err := s.RunByPrefix(ctx, "RUNSAMEP", readApp); err != nil || !ok || key != "RUNSAMEPREFIX0000000000001" {
			t.Errorf("unique readable run for app reader: key=%q ok=%v err=%v", key, ok, err)
		}
		if _, ok, err := s.RunByPrefix(ctx, "RUNSECRE", readApp); err != nil || ok {
			t.Errorf("unreadable run matched: ok=%v err=%v", ok, err)
		}

		// Drift checks: unique by ref, unique by plan_id, ambiguous, unreadable.
		for i, dc := range []control.DriftCheck{
			{Ref: "DRIFTREF000000000000000001", Env: "prod", Stack: "app", Status: control.DriftDrifted, PlanID: "12345678aaaaaaaaaaaaaaaaaaaaaaaa"},
			{Ref: "DRIFTREF000000000000000002", Env: "prod", Stack: "secret", Status: control.DriftDrifted, PlanID: "12345678bbbbbbbbbbbbbbbbbbbbbbbb"},
		} {
			dc.StartedAt = t0.Add(time.Duration(i+30) * time.Second)
			dc.MadeAt = dc.StartedAt.Add(time.Second)
			if err := s.BeginDrift(ctx, dc.Ref, dc.Env, dc.Stack, dc.StartedAt); err != nil {
				t.Fatal(err)
			}
			stored, _, err := s.FinishDrift(ctx, dc)
			if err != nil || !stored {
				t.Fatalf("FinishDrift(%s): stored=%v err=%v", dc.Ref, stored, err)
			}
		}
		if _, ok, err := s.DriftByPrefix(ctx, "DRIFTREF", readAll); err != nil || ok {
			t.Errorf("ambiguous drift for full reader: ok=%v err=%v", ok, err)
		}
		if key, ok, err := s.DriftByPrefix(ctx, "DRIFTREF", readApp); err != nil || !ok || key != "DRIFTREF000000000000000001" {
			t.Errorf("unique readable drift by ref: key=%q ok=%v err=%v", key, ok, err)
		}
		if key, ok, err := s.DriftByPrefix(ctx, "12345678", readApp); err != nil || !ok || key != "DRIFTREF000000000000000001" {
			t.Errorf("unique readable drift by plan_id: key=%q ok=%v err=%v", key, ok, err)
		}
		if _, ok, err := s.DriftByPrefix(ctx, "12345678b", readApp); err != nil || ok {
			t.Errorf("unreadable drift matched: ok=%v err=%v", ok, err)
		}
	})
}
