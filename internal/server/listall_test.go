package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
)

// TestListsOfEveryEnvironment lists plans and runs with no env, which
// means every environment the caller may read, and holds each list to the
// rows its grants give: a reader of one environment sees none of another,
// a reader of a stack pattern sees only the stacks it matches, and a
// principal in no team sees nothing. Each list with an env answers the
// same rows of that environment.
func TestListsOfEveryEnvironment(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		f := newFixtureOn(t, e, func(s string) string {
			return s + `
env "staging" {
  key = "staging.key"
}

env "dev" {
  key = "dev.key"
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
  stacks = ["net/*", "edge"]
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
		raw := controltest.Raw(t, f.loc)
		type row struct{ env, stack, plan, run string }
		var rows []row
		envs := []string{"prod", "staging", "dev", "gone"}
		stacks := []string{"app", "net/lb", "net/lb/v2", "edge", "edge2"}
		for i := range 40 {
			r := row{env: envs[i%len(envs)], stack: stacks[i%len(stacks)]}
			at := now.Add(time.Duration(i-40) * time.Minute)
			ref := fmt.Sprintf("LISTALL%019d", i)
			r.plan = fmt.Sprintf("%032d", i)
			en := control.Entry{At: at, Kind: "test", Decision: control.Allowed, ConfigID: cfgID}
			pl := control.Plan{Ref: ref, Env: r.env, Stack: r.stack, ConfigID: cfgID, RequestedAt: at, SourceDigest: "digest",
				Author: control.Principal{Issuer: "gitlab", Person: "gitlab/user/1001", Display: "alice", Detail: json.RawMessage(`{"kind":"person"}`)},
				Origin: json.RawMessage(`{}`)}
			if err := f.store.CreatePlan(ctx, pl, control.TokenUse{}, en); err != nil {
				t.Fatal(err)
			}
			res := control.PlanResult{ID: r.plan, Status: control.Ready, MadeAt: at, ExpiresAt: now.Add(time.Hour), Changes: 1, Saved: []byte("saved")}
			if err := f.store.FinishPlan(ctx, ref, res, en); err != nil {
				t.Fatal(err)
			}
			if i%2 == 0 {
				r.run = fmt.Sprintf("RUNLISTALL%016d", i)
				if _, err := raw.ExecContext(ctx, `INSERT INTO runs (id, plan_id, env, stack, status, actor_issuer, actor_subject, actor_person, actor_display, actor, via, approvals, named_by, started_at)
					VALUES (?, ?, ?, ?, 'applied', 'gitlab', 'main', 'p', 'alice', '{}', 'job', '[]', 'plan', ?)`, r.run, r.plan, r.env, r.stack, at.UnixMilli()); err != nil {
					t.Fatal(err)
				}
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
			{"a reader of net/* and edge in staging", as("sam"), func(env, stack string) bool {
				return env == "staging" && (authz.MatchStack("net/*", stack) || stack == "edge")
			}},
			{"a reader of every environment", as("rita"), func(env, _ string) bool { return env != "gone" }},
			{"a principal in no team", as("zed"), func(string, string) bool { return false }},
		} {
			t.Run(c.who, func(t *testing.T) {
				for _, env := range []string{"", "prod", "staging"} {
					var wantPlans, wantRuns []string
					for _, r := range rows {
						if (env == "" || r.env == env) && c.reads(r.env, r.stack) {
							wantPlans = append(wantPlans, r.plan)
							if r.run != "" {
								wantRuns = append(wantRuns, r.run)
							}
						}
					}
					q := ""
					if env != "" {
						q = "&env=" + env
					}
					var gotPlans []string
					cursor := ""
					for range 50 {
						r := f.do("GET", "/v1/plans?limit=3"+q+cursor, c.tok, nil)
						var doc server.RemotePlans
						if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil {
							t.Fatalf("GET /v1/plans?limit=3%s%s: %d %s", q, cursor, r.status, r.body)
						}
						for _, p := range doc.Plans {
							if !c.reads(p.Env, p.Stacks[0].Stack) {
								t.Fatalf("GET /v1/plans%s listed %s@%s", q, p.Stacks[0].Stack, p.Env)
							}
							gotPlans = append(gotPlans, p.ID)
						}
						if doc.Next == "" {
							break
						}
						cursor = "&cursor=" + doc.Next
					}
					if !slices.Equal(gotPlans, wantPlans) {
						t.Errorf("GET /v1/plans%s: %v, want %v", q, gotPlans, wantPlans)
					}
					r := f.do("GET", "/v1/applies?limit=200"+q, c.tok, nil)
					var runs server.RemoteRuns
					if r.status != http.StatusOK || json.Unmarshal(r.body, &runs) != nil {
						t.Fatalf("GET /v1/applies%s: %d %s", q, r.status, r.body)
					}
					var gotRuns []string
					for _, run := range runs.Runs {
						gotRuns = append(gotRuns, run.ID)
					}
					if !slices.Equal(gotRuns, wantRuns) || runs.More {
						t.Errorf("GET /v1/applies%s: %v more %v, want %v", q, gotRuns, runs.More, wantRuns)
					}
				}
			})
		}
		for _, q := range []string{"/v1/plans?stack=a%20b", "/v1/applies?stack=a%20b", "/v1/applies?limit=500"} {
			if r := f.do("GET", q, as("rita"), nil); r.status != http.StatusBadRequest || r.class() != "usage" {
				t.Errorf("GET %s: %d %s", q, r.status, r.body)
			}
		}
		if r := f.do("GET", "/v1/plans?env=gone", as("rita"), nil); r.status != http.StatusBadRequest || !strings.Contains(string(r.body), "is not one writ serve plans in") {
			t.Errorf("GET /v1/plans?env=gone: %d %s", r.status, r.body)
		}
	})
}
