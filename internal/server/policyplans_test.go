package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
)

// GET /v1/plans?policy_set= lists the plans a set denied or warned on,
// newest first, each with the set's outcome, and holds each list to the
// rows the caller's grants give, as the list without the filter does: a
// reader of one environment sees none of another, a reader of a stack
// pattern only the stacks it matches, and a principal in no team nothing.
func TestListPlansByPolicySet(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		f := newFixtureOn(t, e, func(s string) string {
			return s + `
env "staging" {
  key = "staging.key"
}

team "prod_readers" {
  issuer = "gitlab"
  match = { user_login = ["pat"] }
}

team "net_readers" {
  issuer = "gitlab"
  match = { user_login = ["sam"] }
}

team "all_readers" {
  issuer = "gitlab"
  match = { user_login = ["rita"] }
}

grant {
  teams = ["prod_readers"]
  stacks = ["**"]
  envs = ["prod"]
  can = ["read"]
}

grant {
  teams = ["net_readers"]
  stacks = ["net/*"]
  envs = ["staging"]
  can = ["read"]
}

grant {
  teams = ["all_readers"]
  stacks = ["**"]
  envs = ["*"]
  can = ["read"]
}

limits {
  requests_per_second = 1000
  requests_per_address = 1000
}
`
		})
		ctx := context.Background()
		now := time.Now()
		cfgID, err := f.store.RecordConfig(ctx, f.cfg.Text, f.cfg.URL, "test", &f.cfg.Policy, now)
		if err != nil {
			t.Fatal(err)
		}
		// Each plan's decision: baseline denies every third plan and warns
		// on every other, advice warns on every fifth, and a plan no set
		// flagged has a decision that passed.
		type row struct{ env, stack, plan, baseline, advice string }
		var rows []row
		envs := []string{"prod", "staging"}
		stacks := []string{"app", "net/lb", "edge"}
		for i := range 30 {
			r := row{env: envs[i%len(envs)], stack: stacks[i%len(stacks)], plan: fmt.Sprintf("%032d", i)}
			type result struct{ Set, Level, Rule, Outcome, Message string }
			results := []result{}
			switch {
			case i%3 == 0:
				r.baseline = "deny"
				results = append(results, result{"baseline", "mandatory", "warn", "warn", "a warning"}, result{"baseline", "mandatory", "deny", "deny", "a deny"})
			case i%2 == 0:
				r.baseline = "warn"
				results = append(results, result{"baseline", "mandatory", "warn", "warn", "a warning"})
			}
			if i%5 == 0 {
				r.advice = "warn"
				results = append(results, result{"advice", "advisory", "deny", "warn", "advice"})
			}
			outcome := "pass"
			if r.baseline == "deny" {
				outcome = "deny"
			} else if r.baseline != "" || r.advice != "" {
				outcome = "warn"
			}
			decision, _ := json.Marshal(map[string]any{"format": "writ.policy-decision/v1", "point": "plan", "outcome": outcome, "results": results})
			at := now.Add(time.Duration(i-30) * time.Minute)
			ref := fmt.Sprintf("POLICY%020d", i)
			en := control.Entry{At: at, Kind: "test", Decision: control.Allowed, ConfigID: cfgID}
			pl := control.Plan{Ref: ref, Env: r.env, Stack: r.stack, ConfigID: cfgID, RequestedAt: at, SourceDigest: "digest",
				Author: control.Principal{Issuer: "gitlab", Person: "gitlab/user/1001", Display: "alice", Detail: json.RawMessage(`{"kind":"person"}`)},
				Origin: json.RawMessage(`{}`)}
			if err := f.store.CreatePlan(ctx, pl, control.TokenUse{}, en); err != nil {
				t.Fatal(err)
			}
			status := control.Ready
			if r.baseline == "deny" {
				status = control.RefusedPlan
			}
			res := control.PlanResult{ID: r.plan, Status: status, MadeAt: at, ExpiresAt: now.Add(time.Hour), Changes: 1, Saved: []byte("saved"), Policy: decision}
			if err := f.store.FinishPlan(ctx, ref, res, en); err != nil {
				t.Fatal(err)
			}
			rows = append(rows, r)
		}
		slices.Reverse(rows)
		as := func(login string) string { return f.token(map[string]any{"user_login": login, "project_id": "5000"}) }
		for _, c := range []struct {
			who   string
			tok   string
			reads func(env, stack string) bool
		}{
			{"a reader of prod", as("pat"), func(env, _ string) bool { return env == "prod" }},
			{"a reader of net/* in staging", as("sam"), func(env, stack string) bool { return env == "staging" && authz.MatchStack("net/*", stack) }},
			{"a reader of every environment", as("rita"), func(string, string) bool { return true }},
			{"a principal in no team", as("zed"), func(string, string) bool { return false }},
		} {
			t.Run(c.who, func(t *testing.T) {
				for _, set := range []string{"baseline", "advice", "gone"} {
					for _, env := range []string{"", "prod"} {
						var want []string
						for _, r := range rows {
							outcome := map[string]string{"baseline": r.baseline, "advice": r.advice}[set]
							if outcome != "" && (env == "" || r.env == env) && c.reads(r.env, r.stack) {
								want = append(want, r.plan+"="+outcome)
							}
						}
						q := "policy_set=" + set
						if env != "" {
							q += "&env=" + env
						}
						var got []string
						cursor := ""
						for range 50 {
							r := f.do("GET", "/v1/plans?limit=2&"+q+cursor, c.tok, nil)
							var doc server.RemotePlans
							if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil {
								t.Fatalf("GET /v1/plans?%s%s: %d %s", q, cursor, r.status, r.body)
							}
							for _, p := range doc.Plans {
								got = append(got, p.ID+"="+p.PolicyOutcome)
							}
							if doc.Next == "" {
								break
							}
							cursor = "&cursor=" + doc.Next
						}
						if !slices.Equal(got, want) {
							t.Errorf("GET /v1/plans?%s: %v, want %v", q, got, want)
						}
					}
				}
			})
		}
		for _, q := range []string{"policy_set=", "policy_set=baseline&status=refused", "policy_set=baseline&started_by=ci"} {
			if r := f.do("GET", "/v1/plans?"+q, as("rita"), nil); r.status != http.StatusBadRequest || r.class() != "usage" {
				t.Errorf("GET /v1/plans?%s: %d %s", q, r.status, r.body)
			}
		}
		r := f.do("GET", "/v1/plans?limit=50", as("rita"), nil)
		var all server.RemotePlans
		if r.status != http.StatusOK || json.Unmarshal(r.body, &all) != nil || len(all.Plans) != 30 {
			t.Fatalf("GET /v1/plans: %d %s", r.status, r.body)
		}
		for _, p := range all.Plans {
			if p.PolicyOutcome != "" {
				t.Fatalf("GET /v1/plans without policy_set gives plan %s the outcome %q", p.ID, p.PolicyOutcome)
			}
		}
	})
}
