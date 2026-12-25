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

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

// GET /v1/overview counts what waits, works, failed, and drifted in each
// environment, and holds only the stacks, plans, and runs that GET
// /v1/drift, /v1/plans, and /v1/applies answer the same principal: a
// reader of every stack sees app's pending plan, failed run, and drift; a
// reader of web alone sees web and none of app; a principal in no team
// sees no environment and no repository.
func TestOverviewByGrant(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		runner := &fakeTofu{}
		f := driftFixtureOn(t, e, runner)
		failing, _ := f.planCommit(driftFiles(), "main")
		runner.mu.Lock()
		runner.apply = func(context.Context, stateCall) ([]byte, error) {
			return nil, &tofu.StepError{Step: "apply", Code: 1}
		}
		runner.mu.Unlock()
		failed := f.tofuRun(f.reviewer(), map[string]any{"plan": failing.Plan.ID})
		if failed.Run.Status != "failed" {
			t.Fatalf("run %+v", failed.Run)
		}
		waiting, _ := f.planCommit(driftFiles(), "main")
		if waiting.Plan.Status != "ready" {
			t.Fatalf("plan %+v", waiting.Plan)
		}
		runner.mu.Lock()
		runner.plan = driftPlan(true)
		runner.mu.Unlock()
		f.srv.LookForDrift(time.Hour)
		runner.mu.Lock()
		runner.plan = driftPlan(false)
		runner.mu.Unlock()
		f.srv.LookForDrift(time.Hour)

		type want struct {
			envs   []server.OverviewEnv
			stacks []string
			alerts []string
			// pending are the ids of the pending plans.
			pending []string
			repos   bool
		}
		prod := server.OverviewEnv{Name: "prod", Plans: server.LiveCounts{Ready: 1}, Failed: 1, Stacks: 2, Checked: 2, Drifted: 1}
		app := []string{`"app"`, failing.Plan.ID, failed.Run.ID, waiting.Plan.ID}
		for _, c := range []struct {
			name, tok string
			want      want
			// unseen are strings the answer must not hold.
			unseen []string
		}{
			{"reader of every stack", f.token(nil), want{[]server.OverviewEnv{prod}, []string{"app", "web"}, []string{"drifted app", "run-failed app " + failed.Run.ID}, []string{waiting.Plan.ID}, true}, nil},
			{"reader of web", f.token(map[string]any{"project_id": "4343"}), want{[]server.OverviewEnv{{Name: "prod", Stacks: 1, Checked: 1}}, []string{"web"}, nil, nil, true}, app},
			{"principal in no team", f.token(map[string]any{"project_id": "9999"}), want{nil, nil, nil, nil, false}, append([]string{`"web"`, `"prod"`}, app...)},
		} {
			t.Run(c.name, func(t *testing.T) {
				r := f.do("GET", "/v1/overview", c.tok, nil)
				var doc server.OverviewDoc
				if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil || doc.Format != "writ.overview/v0" {
					t.Fatalf("GET /v1/overview: %d %s", r.status, r.body)
				}
				for _, s := range c.unseen {
					if strings.Contains(string(r.body), s) {
						t.Errorf("the answer holds %s: %s", s, r.body)
					}
				}
				if len(doc.Envs)+len(c.want.envs) > 0 && !slices.Equal(doc.Envs, c.want.envs) {
					t.Errorf("envs %+v, want %+v", doc.Envs, c.want.envs)
				}
				var stacks, drifted []string
				for _, st := range doc.Stacks {
					stacks = append(stacks, st.Stack)
					if st.Drift != nil {
						drifted = append(drifted, st.Stack)
					}
				}
				if !slices.Equal(stacks, c.want.stacks) {
					t.Errorf("stacks %v, want %v", stacks, c.want.stacks)
				}
				var alerts []string
				for _, a := range doc.Alerts {
					s := a.Kind + " " + a.Stack
					if a.Run != "" {
						s += " " + a.Run
					}
					alerts = append(alerts, s)
				}
				if !slices.Equal(alerts, c.want.alerts) {
					t.Errorf("alerts %v, want %v", alerts, c.want.alerts)
				}
				if (doc.Repos != nil) != c.want.repos || doc.Repos != nil && (doc.Repos.Count != 1 || len(doc.Repos.Failed) != 0) {
					t.Errorf("repos %+v, want them: %v", doc.Repos, c.want.repos)
				}

				var fromDrift []string
				for _, st := range f.drift(c.tok, "?limit=200").Stacks {
					fromDrift = append(fromDrift, st.Stack)
				}
				if !slices.Equal(drifted, fromDrift) {
					t.Errorf("the stacks with state %v, GET /v1/drift %v", drifted, fromDrift)
				}
				var fromPlans []string
				var plans server.RemotePlans
				if r := f.do("GET", "/v1/plans?env=prod&status=ready", c.tok, nil); r.status != http.StatusOK || json.Unmarshal(r.body, &plans) != nil {
					t.Fatalf("GET /v1/plans: %d %s", r.status, r.body)
				}
				for _, p := range plans.Plans {
					fromPlans = append(fromPlans, p.ID)
				}
				if !slices.Equal(fromPlans, c.want.pending) {
					t.Errorf("ready plans %v, want %v", fromPlans, c.want.pending)
				}
				var runs server.RemoteRuns
				if r := f.do("GET", "/v1/applies?env=prod", c.tok, nil); r.status != http.StatusOK || json.Unmarshal(r.body, &runs) != nil {
					t.Fatalf("GET /v1/applies: %d %s", r.status, r.body)
				}
				failedRuns := 0
				for _, run := range runs.Runs {
					if run.Status == "failed" {
						failedRuns++
					}
				}
				counted := 0
				for _, e := range doc.Envs {
					counted += e.Failed
				}
				if counted != failedRuns {
					t.Errorf("%d failed runs, GET /v1/applies %d", counted, failedRuns)
				}
			})
		}
	})
}

// GET /v1/overview counts drift over every stack the principal may read,
// not only the 200 it lists: with 200 stacks named before app and web, app's
// drift still counts and still alerts, and the audit row names app.
func TestOverviewDriftPastTheList(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		runner := &fakeTofu{}
		f := driftFixtureOn(t, e, runner)
		runner.mu.Lock()
		runner.plan = driftPlan(true)
		runner.mu.Unlock()
		f.srv.LookForDrift(time.Hour)
		runner.mu.Lock()
		runner.plan = driftPlan(false)
		runner.mu.Unlock()
		f.srv.LookForDrift(time.Hour)
		for i := range 200 {
			if _, err := f.store.ReplaceIndex(context.Background(), control.IndexWrite{Env: "prod", Stack: fmt.Sprintf("a%03d", i), Backend: control.BackendHTTP, Version: 1, At: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}
		r := f.do("GET", "/v1/overview", f.token(nil), nil)
		var doc server.OverviewDoc
		if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil {
			t.Fatalf("GET /v1/overview: %d %s", r.status, r.body)
		}
		if len(doc.Stacks) != 200 || !doc.StacksMore || slices.ContainsFunc(doc.Stacks, func(st server.OverviewStack) bool { return st.Stack == "app" }) {
			t.Fatalf("the overview lists %d stacks, more %v, want the 200 named before app and more", len(doc.Stacks), doc.StacksMore)
		}
		want := server.OverviewEnv{Name: "prod", Stacks: 202, Checked: 2, Drifted: 1}
		if len(doc.Envs) != 1 || doc.Envs[0] != want {
			t.Errorf("envs %+v, want %+v", doc.Envs, want)
		}
		var alerts []string
		for _, a := range doc.Alerts {
			alerts = append(alerts, a.Kind+" "+a.Stack)
		}
		if !slices.Equal(alerts, []string{"drifted app"}) || doc.Envs[0].AlertsMore {
			t.Errorf("alerts %v, more %v, want app's drift", alerts, doc.Envs[0].AlertsMore)
		}
		rows := f.audit(controltest.AuditFilter{})
		if !slices.ContainsFunc(rows, func(e control.Entry) bool {
			return strings.Contains(e.Route, "/v1/overview") && slices.Contains(e.Stacks, "app")
		}) {
			t.Errorf("no audit row of the overview names app: %+v", rows)
		}
	})
}

// GET /v1/overview counts every failed run of the last day, not only those
// among each environment's newest 200 runs, and marks the plan counts of
// an environment that holds more than 200 plans of a status as floors.
func TestOverviewCountsPastTheList(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		runner := &fakeTofu{}
		f := driftFixtureOn(t, e, runner)
		failing, _ := f.planCommit(tofuFiles(), "main")
		runner.mu.Lock()
		runner.apply = func(context.Context, stateCall) ([]byte, error) {
			return nil, &tofu.StepError{Step: "apply", Code: 1}
		}
		runner.mu.Unlock()
		failed := f.tofuRun(f.reviewer(), map[string]any{"plan": failing.Plan.ID})
		if failed.Run.Status != "failed" {
			t.Fatalf("run %+v", failed.Run)
		}
		waiting, _ := f.planCommit(tofuFiles(), "main")
		if waiting.Plan.Status != "ready" {
			t.Fatalf("plan %+v", waiting.Plan)
		}
		copyPlan(t, f.loc, waiting.Plan.ID, "prod", 200)
		copyRun(t, f.loc, failed.Run.ID, "applied", 200)

		r := f.do("GET", "/v1/overview", f.token(nil), nil)
		var doc server.OverviewDoc
		if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil || len(doc.Envs) != 1 {
			t.Fatalf("GET /v1/overview: %d %s", r.status, r.body)
		}
		if env := doc.Envs[0]; env.Failed != 1 || !env.PlansMore || env.Plans.Ready != 200 {
			t.Errorf("prod %+v, want 1 failed run and 200 pending plans or more", env)
		}
		if !slices.ContainsFunc(doc.Alerts, func(a server.Alert) bool { return a.Kind == "run-failed" && a.Run == failed.Run.ID }) {
			t.Errorf("no alert of run %s: %+v", failed.Run.ID, doc.Alerts)
		}
	})
}

// A ready plan that a newer plan replaced can no longer apply, so the
// overview counts neither it as waiting nor its expiry as an alert.
func TestOverviewIgnoresStalePlans(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		f := driftFixtureOn(t, e, &fakeTofu{})
		older, _ := f.planCommit(tofuFiles(), "main")
		newest, _ := f.planCommit(tofuFiles(), "main")
		soon := time.Now().Add(5 * time.Minute).UnixMilli()
		if _, err := controltest.Raw(t, f.loc).ExecContext(t.Context(), "UPDATE plans SET expires_at = ? WHERE id IN (?, ?)", soon, older.Plan.ID, newest.Plan.ID); err != nil {
			t.Fatal(err)
		}
		r := f.do("GET", "/v1/overview", f.token(nil), nil)
		var doc server.OverviewDoc
		if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil || len(doc.Envs) != 1 {
			t.Fatalf("GET /v1/overview: %d %s", r.status, r.body)
		}
		if got := doc.Envs[0].Plans.Ready; got != 1 {
			t.Errorf("prod has %d ready plans, want 1: the older plan is stale", got)
		}
		for _, st := range doc.Stacks {
			if st.Stack == "app" && st.Plans.Ready != 1 {
				t.Errorf("app has %d ready plans, want 1", st.Plans.Ready)
			}
		}
		var expiring []string
		for _, a := range doc.Alerts {
			if a.Kind == server.AlertPlanExpiring {
				expiring = append(expiring, a.Plan)
			}
		}
		if len(expiring) != 1 || expiring[0] != newest.Plan.ID {
			t.Errorf("plans that expire soon: %v, want only the newest plan %s", expiring, newest.Plan.ID)
		}
	})
}

// Stale plans don't fill the overview's read of 200 ready plans: more than
// 200 of them, all newer than a plan that can apply, leave that plan
// counted and its expiry in the alerts.
func TestOverviewReadsPastStalePlans(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		f := driftFixtureOn(t, e, &fakeTofu{})
		waiting, _ := f.planCommit(tofuFiles(), "main")
		// 201 copies in a stack of their own, each newer than the last and
		// than the plan: all but the newest copy are stale.
		copyRows(t, f.loc, "plans", waiting.Plan.ID, 201, func(i int, col string, v any) any {
			switch col {
			case "ref":
				return fmt.Sprintf("prod-ref-%d", i)
			case "id":
				return fmt.Sprintf("prod-id-%d", i)
			case "stack":
				return "web-copies"
			case "requested_at", "seq":
				return v.(int64) + int64(i) + 1
			}
			return v
		})
		soon := time.Now().Add(5 * time.Minute).UnixMilli()
		if _, err := controltest.Raw(t, f.loc).ExecContext(t.Context(), "UPDATE plans SET expires_at = ? WHERE id = ?", soon, waiting.Plan.ID); err != nil {
			t.Fatal(err)
		}
		r := f.do("GET", "/v1/overview", f.token(nil), nil)
		var doc server.OverviewDoc
		if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil || len(doc.Envs) != 1 {
			t.Fatalf("GET /v1/overview: %d %s", r.status, r.body)
		}
		if env := doc.Envs[0]; env.Plans.Ready != 2 || env.PlansMore {
			t.Errorf("prod %+v, want 2 ready plans, the one that waits and the newest copy, and no cut", env)
		}
		if !slices.ContainsFunc(doc.Alerts, func(a server.Alert) bool { return a.Kind == server.AlertPlanExpiring && a.Plan == waiting.Plan.ID }) {
			t.Errorf("no alert that plan %s expires: %+v", waiting.Plan.ID, doc.Alerts)
		}
	})
}

// copyPlan writes n copies of the plan with id into env, each newer than
// it, as rows a config that dropped env leaves behind. Each is a plan of a
// stack of its own, so no copy makes another stale.
func copyPlan(t *testing.T, loc, id, env string, n int) {
	t.Helper()
	copyRows(t, loc, "plans", id, n, func(i int, col string, v any) any {
		switch col {
		case "ref":
			return fmt.Sprintf("%s-ref-%d", env, i)
		case "id":
			return fmt.Sprintf("%s-id-%d", env, i)
		case "env":
			return env
		case "stack":
			return fmt.Sprintf("%s-%d", v, i)
		case "requested_at", "seq":
			return v.(int64) + int64(i) + 1
		}
		return v
	})
}

// copyRun writes n runs with status, each a copy of the run with id that
// started and ended after it, of its own copy of the run's plan.
func copyRun(t *testing.T, loc, id, status string, n int) {
	t.Helper()
	var plan string
	if err := controltest.Raw(t, loc).QueryRowContext(context.Background(), "SELECT plan_id FROM runs WHERE id = ?", id).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	copyRows(t, loc, "plans", plan, n, func(i int, col string, v any) any {
		switch col {
		case "ref", "id":
			return fmt.Sprintf("%v-run-%d", v, i)
		case "seq":
			return v.(int64) + int64(i) + 1000
		}
		return v
	})
	copyRows(t, loc, "runs", id, n, func(i int, col string, v any) any {
		switch col {
		case "id":
			return fmt.Sprintf("%s-%d", id, i)
		case "plan_id":
			return fmt.Sprintf("%s-run-%d", plan, i)
		case "status":
			return status
		case "started_at", "ended_at":
			return v.(int64) + int64(i) + 1
		}
		return v
	})
}

// copyRows writes n copies of the row of table with id, each with the
// columns edit gives the ith copy.
func copyRows(t *testing.T, loc, table, id string, n int, edit func(i int, col string, v any) any) {
	t.Helper()
	ctx := context.Background()
	raw := controltest.Raw(t, loc)
	rows, err := raw.QueryContext(ctx, "SELECT * FROM "+table+" WHERE id = ?", id)
	if err != nil {
		t.Fatal(err)
	}
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if !rows.Next() {
		t.Fatalf("no row %s in %s", id, table)
	}
	if err := rows.Scan(ptrs...); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	marks := "(" + strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ") + ")"
	var tuples []string
	var args []any
	for i := range n {
		for j, c := range cols {
			args = append(args, edit(i, c, vals[j]))
		}
		tuples = append(tuples, marks)
	}
	if _, err := raw.ExecContext(ctx, "INSERT INTO "+table+" ("+strings.Join(cols, ", ")+") VALUES "+strings.Join(tuples, ", "), args...); err != nil {
		t.Fatal(err)
	}
}

// GET /v1/plans pages over the plans the caller may read: a reader of web
// gets no page and no cursor from app's plans, however many there are.
func TestPlansPageOnlyReadable(t *testing.T) {
	t.Parallel()
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		f := driftFixtureOn(t, e, &fakeTofu{})
		waiting, _ := f.planCommit(tofuFiles(), "main")
		copyRows(t, f.loc, "plans", waiting.Plan.ID, 60, func(i int, col string, v any) any {
			switch col {
			case "ref":
				return fmt.Sprintf("app-ref-%d", i)
			case "id":
				return fmt.Sprintf("app-id-%d", i)
			case "requested_at", "seq":
				return v.(int64) + int64(i) + 1
			}
			return v
		})
		r := f.do("GET", "/v1/plans?env=prod&limit=50", f.token(map[string]any{"project_id": "4343"}), nil)
		var doc server.RemotePlans
		if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil {
			t.Fatalf("GET /v1/plans: %d %s", r.status, r.body)
		}
		if len(doc.Plans) != 0 || doc.Next != "" {
			t.Fatalf("a reader of web got %d plans and the cursor %q, want none of app's", len(doc.Plans), doc.Next)
		}
	})
}
