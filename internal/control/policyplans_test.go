package control_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/sqldb"
)

// decision is a plan point decision whose results are set:outcome pairs.
func decision(results ...string) []byte {
	var rs []string
	for _, r := range results {
		set, outcome, _ := strings.Cut(r, ":")
		rs = append(rs, fmt.Sprintf(`{"set":%q,"level":"mandatory","rule":"deny","outcome":%q,"message":"m"}`, set, outcome))
	}
	return []byte(`{"format":"writ.policy-decision/v1","point":"plan","outcome":"warn","results":[` + strings.Join(rs, ",") + `]}`)
}

func policyRefs(t *testing.T, s *control.Store, f control.PolicyPlanFilter) []string {
	t.Helper()
	var got []string
	for range 20 {
		plans, next, err := s.PolicyPlans(context.Background(), f, t0)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range plans {
			got = append(got, p.Ref+"="+p.Outcome)
		}
		if next == "" {
			return got
		}
		f.Cursor = next
	}
	t.Fatal("PolicyPlans gave over 20 pages")
	return nil
}

// PolicyPlans lists the plans a set denied or warned on, newest first,
// with the set's worst outcome; holds them to Readable and Keep; pages
// by cursor; leaves out a request that is the same plan as an older one;
// and loses a plan's rows when Prune deletes the plan.
func TestPolicyPlans(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		cfg, err := s.RecordConfig(ctx, "{}", "https://writ.example.com", "test", policy(), t0)
		if err != nil {
			t.Fatal(err)
		}
		for i, p := range []struct {
			ref, id, env, stack string
			status              control.PlanStatus
			policy              []byte
		}{
			{"A", "id-a", "prod", "app", control.RefusedPlan, decision("baseline:warn", "baseline:deny")},
			{"B", "id-b", "prod", "db", control.Ready, decision("baseline:warn", "advice:warn", "other:pass")},
			{"C", "id-c", "staging", "app", control.Ready, decision("baseline:pass")},
			{"D", "id-d", "staging", "net", control.RefusedPlan, decision("baseline:deny")},
			{"E", "id-a", "prod", "app", control.RefusedPlan, decision("baseline:deny")},
			{"F", "id-f", "staging", "app", control.Ready, nil},
		} {
			at := t0.Add(time.Duration(i) * time.Minute)
			en := control.Entry{At: at, Request: p.ref, Kind: "request", Decision: control.Allowed}
			if err := s.CreatePlan(ctx, newPlan(p.ref, cfg, p.env, p.stack, at), control.TokenUse{}, en); err != nil {
				t.Fatal(err)
			}
			res := control.PlanResult{ID: p.id, Status: p.status, MadeAt: at, ExpiresAt: t0.Add(72 * time.Hour), Changes: 1, Saved: []byte("saved"), Policy: p.policy}
			if err := s.FinishPlan(ctx, p.ref, res, control.Entry{At: at, Request: p.ref, Kind: "plan-finished", Decision: control.NoDecision}); err != nil {
				t.Fatal(err)
			}
		}
		all := &control.Readable{Envs: []control.ReadableEnv{{Env: "prod", Stacks: []string{"**"}}, {Env: "staging", Stacks: []string{"**"}}}}
		for _, c := range []struct {
			name string
			f    control.PolicyPlanFilter
			want []string
		}{
			{"every plan of a set", control.PolicyPlanFilter{Set: "baseline", Limit: 10}, []string{"D=deny", "B=warn", "A=deny"}},
			{"a page of one", control.PolicyPlanFilter{Set: "baseline", Limit: 1}, []string{"D=deny", "B=warn", "A=deny"}},
			{"another set", control.PolicyPlanFilter{Set: "advice", Limit: 10}, []string{"B=warn"}},
			{"a set that only passed", control.PolicyPlanFilter{Set: "other", Limit: 10}, nil},
			{"one env", control.PolicyPlanFilter{Set: "baseline", Env: "prod", Limit: 10}, []string{"B=warn", "A=deny"}},
			{"one stack", control.PolicyPlanFilter{Set: "baseline", Stack: "net", Limit: 10}, []string{"D=deny"}},
			{"readable prod", control.PolicyPlanFilter{Set: "baseline", Limit: 10, Readable: &control.Readable{Envs: []control.ReadableEnv{{Env: "prod", Stacks: []string{"**"}}}}}, []string{"B=warn", "A=deny"}},
			{"readable nothing", control.PolicyPlanFilter{Set: "baseline", Limit: 10, Readable: &control.Readable{}}, nil},
			{"kept but db", control.PolicyPlanFilter{Set: "baseline", Limit: 1, Readable: all, Keep: func(_, stack string) bool { return stack != "db" }}, []string{"D=deny", "A=deny"}},
		} {
			t.Run(c.name, func(t *testing.T) {
				if got := policyRefs(t, s, c.f); !slices.Equal(got, c.want) {
					t.Errorf("PolicyPlans: %v, want %v", got, c.want)
				}
			})
		}
		if _, _, err := s.PolicyPlans(ctx, control.PolicyPlanFilter{Set: "baseline", Limit: 1, Cursor: "nope"}, t0); !errors.Is(err, control.ErrBadCursor) {
			t.Errorf("a bad cursor: %v", err)
		}
		if _, err := s.Prune(ctx, t0.Add(48*time.Hour), control.Retention{Plans: time.Hour}); err != nil {
			t.Fatal(err)
		}
		if got, want := policyRefs(t, s, control.PolicyPlanFilter{Set: "baseline", Limit: 10}), []string{"B=warn"}; !slices.Equal(got, want) {
			t.Errorf("after Prune: %v, want %v", got, want)
		}
	})
}

// Migration 25 fills plan_policy from the decisions of the plans stored
// before it: one row a set that denied or warned, with its worst outcome,
// none for a set that passed, a decision with no results, or a request
// that is the same plan as an older one.
func TestMigratePlanPolicy(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		ctx := context.Background()
		loc := e.New(t)
		files := fstest.MapFS{}
		names, err := filepath.Glob("migrations/*.sql")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if strings.HasPrefix(filepath.Base(name), "0025_") {
				break
			}
			b, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			files[name] = &fstest.MapFile{Data: b}
		}
		raw := controltest.Raw(t, loc)
		if err := raw.Migrate(ctx, sqldb.Migrations{Files: files, Dir: "migrations", Schema: control.Schema, What: "database before migration 25", Now: time.Now}); err != nil {
			t.Fatal(err)
		}
		var cfg int64
		if err := raw.QueryRowContext(ctx, `INSERT INTO configs (digest, url, text, first_loaded, last_loaded, loaded_by)
			VALUES ('digest', 'https://writ.example.com', '{}', ?, ?, 'test') RETURNING id`, t0.UnixMilli(), t0.UnixMilli()).Scan(&cfg); err != nil {
			t.Fatal(err)
		}
		for i, p := range []struct {
			ref    string
			id     any
			policy any
		}{
			{"A", "id-a", string(decision("baseline:warn", "baseline:deny", "advice:warn"))},
			{"B", "id-b", string(decision("baseline:pass"))},
			{"C", "id-c", `{"format":"writ.policy-decision/v1","outcome":"pass","results":null}`},
			{"D", nil, string(decision("baseline:deny"))},
			{"E", "id-e", nil},
			{"F", "id-f", string(decision("baseline:warn"))},
		} {
			if _, err := raw.ExecContext(ctx, `INSERT INTO plans (ref, id, status, env, stack, author_issuer, author_subject, author_person, author_display, author, teams, origin,
				requested_at, source_digest, config_id, policy) VALUES (?, ?, 'refused', 'prod', 'app', 'gitlab', '1001', 'gitlab/user/1001', 'alice', '{}', '[]', '{}', ?, 'digest', ?, ?)`,
				p.ref, p.id, t0.Add(time.Duration(i)*time.Minute).UnixMilli(), cfg, p.policy); err != nil {
				t.Fatal(err)
			}
		}
		s, err := control.Open(ctx, control.Options{Location: loc})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		rows, err := raw.QueryContext(ctx, "SELECT plan_ref, set_name, outcome, env, stack, requested_at FROM plan_policy ORDER BY plan_ref, set_name")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var ref, set, outcome, env, stack string
			var at int64
			if err := rows.Scan(&ref, &set, &outcome, &env, &stack, &at); err != nil {
				t.Fatal(err)
			}
			got = append(got, fmt.Sprintf("%s %s %s %s@%s %d", ref, set, outcome, stack, env, (at-t0.UnixMilli())/60000))
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
		want := []string{"A advice warn app@prod 0", "A baseline deny app@prod 0", "F baseline warn app@prod 5"}
		if !slices.Equal(got, want) {
			t.Fatalf("plan_policy after the migration: %v, want %v", got, want)
		}
	})
}

func TestPolicyRuleHitsAndMigration(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *control.Store, loc string) {
		ctx := context.Background()
		cfg, err := s.RecordConfig(ctx, "{}", "https://writ.example.com", "test", policy(), t0)
		if err != nil {
			t.Fatal(err)
		}
		makeDec := func(items ...string) []byte {
			var rs []string
			for _, it := range items {
				parts := strings.Split(it, ":")
				rs = append(rs, fmt.Sprintf(`{"set":%q,"level":"mandatory","rule":%q,"outcome":%q,"message":"m"}`, parts[0], parts[1], parts[2]))
			}
			return []byte(`{"format":"writ.policy-decision/v1","point":"plan","outcome":"warn","results":[` + strings.Join(rs, ",") + `]}`)
		}
		now := t0.Add(10 * 24 * time.Hour)
		for _, p := range []struct {
			ref, id, env, stack string
			at                  time.Time
			status              control.PlanStatus
			pol                 []byte
		}{
			{"R1", "id-r1", "prod", "app", now.Add(-10 * 24 * time.Hour), control.RefusedPlan, makeDec("base:deny_delete:deny")},
			{"R2", "id-r2", "prod", "app", now.Add(-2 * time.Hour), control.RefusedPlan, makeDec("base:deny_delete:deny", "base:warn_replace:warn")},
			{"R3", "id-r3", "staging", "net", now.Add(-1 * time.Hour), control.Ready, makeDec("base:warn_replace:warn", "advice:warn_tags:warn")},
		} {
			en := control.Entry{At: p.at, Request: p.ref, Kind: "request", Decision: control.Allowed}
			if err := s.CreatePlan(ctx, newPlan(p.ref, cfg, p.env, p.stack, p.at), control.TokenUse{}, en); err != nil {
				t.Fatal(err)
			}
			res := control.PlanResult{ID: p.id, Status: p.status, MadeAt: p.at, ExpiresAt: now.Add(time.Hour), Changes: 1, Saved: []byte("saved"), Policy: p.pol}
			if err := s.FinishPlan(ctx, p.ref, res, control.Entry{At: p.at, Request: p.ref, Kind: "plan-finished", Decision: control.NoDecision}); err != nil {
				t.Fatal(err)
			}
		}
		res, err := s.PolicyRuleHits(ctx, control.PolicyRuleHitsFilter{Since: now.Add(-7 * 24 * time.Hour)}, now)
		if err != nil {
			t.Fatal(err)
		}
		if res.Denies != 1 || res.Warns != 3 || res.More {
			t.Fatalf("totals = (%d denies, %d warns, more=%v), want (1, 3, false)", res.Denies, res.Warns, res.More)
		}
		if len(res.Rules) != 3 {
			t.Fatalf("rules = %+v, want 3", res.Rules)
		}
		// base/deny_delete has 1 hit in 7d, 2 recent hits (R2 then R1).
		var dd *control.PolicyRuleStats
		for i := range res.Rules {
			if res.Rules[i].Set == "base" && res.Rules[i].Rule == "deny_delete" {
				dd = &res.Rules[i]
			}
		}
		if dd == nil || dd.Hits != 1 || len(dd.Recent) != 2 || dd.Recent[0].PlanID != "id-r2" || dd.Recent[1].PlanID != "id-r1" {
			t.Fatalf("deny_delete stats = %+v", dd)
		}
		// Grant filtering: only prod/app readable.
		prodOnly := &control.Readable{Envs: []control.ReadableEnv{{Env: "prod", Stacks: []string{"app"}}}}
		res, err = s.PolicyRuleHits(ctx, control.PolicyRuleHitsFilter{Since: now.Add(-7 * 24 * time.Hour), Readable: prodOnly}, now)
		if err != nil {
			t.Fatal(err)
		}
		if res.Denies != 1 || res.Warns != 1 || len(res.Rules) != 2 {
			t.Fatalf("prod-only stats = %+v", res)
		}
	})
}
