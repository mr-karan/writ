package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

// migratePeople is adoptPeople with admins, who have admin on every
// stack in prod.
func migratePeople(t *testing.T) func(string) string {
	people := adoptPeople(t)
	return func(text string) string {
		return people(text) + `
team "admins" {
  issuer = "sso"
  match = { groups = ["acme/admins"] }
}

grant {
  teams = ["admins"]
  stacks = ["*"]
  envs = ["prod"]
  can = ["admin"]
}
`
	}
}

const migrateReason = "move app to the http backend, OPS-412"

// statePost sends a POST of route with body, edited from one for app@prod
// with migrateReason, as carol of teams through the control UI's session,
// or as tok when it is not "".
func statePost(f *fixture, route, format, tok string, teams []string, edit map[string]any) response {
	f.t.Helper()
	body := map[string]any{"format": format, "env": "prod", "stack": "app", "reason": migrateReason}
	for k, v := range edit {
		body[k] = v
	}
	b, _ := json.Marshal(body)
	if tok != "" {
		return f.do("POST", route, tok, strings.NewReader(string(b)))
	}
	sess := &server.Session{ID: "carol-session", Display: "carol", Person: "gitlab/user/3003", Issuer: "sso", Subject: "3003", Teams: teams, EndsAt: time.Now().Add(time.Hour)}
	status, out := f.srv.Post(httptest.NewRequest("POST", "/ui/", nil), sess, route, b)
	r := response{status: status, body: out}
	_ = json.Unmarshal(out, &r.doc)
	return r
}

func migrate(f *fixture, tok string, teams []string) response {
	f.t.Helper()
	return statePost(f, "/v1/state/migrate", server.FormatStateMigrateRequest, tok, teams, nil)
}

// rowsOfKind are carol's audit rows of kind.
func rowsOfKind(f *fixture, kind string) []control.Entry {
	var out []control.Entry
	for _, e := range f.audit(controltest.AuditFilter{Person: "gitlab/user/3003"}) {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

// httpVersions counts the state versions of app@prod on the http backend.
func httpVersions(t *testing.T, f *fixture) int {
	t.Helper()
	var n int
	if err := controltest.Raw(t, f.loc).QueryRowContext(context.Background(), "SELECT count(*) FROM tfstate_versions WHERE env = 'prod' AND stack = 'app'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A stack on S3 moves to the http backend with writ state migrate. Before
// it, a plan whose code says backend "http" is refused, since it would
// create every resource again, and a serial with no secret set must be
// adopted first. The migration pulls the newest serial with the plan
// role, refuses one the bucket moved past, and stores the pulled state as
// state version 1 with a secret set, the index, and an audit row. After
// it, a plan and an apply of code on S3 are refused, the timer reads the
// bucket no more, a plan of code on the http backend reads version 1 and
// shows no changes, and a second migration is refused. A person with
// admin pulls the state back, unsealed, with an audit row.
func TestMigrateStateS3(t *testing.T) {
	pulledState := `{"version":4,"terraform_version":"1.13.9","serial":6,"lineage":"L","outputs":{},"resources":[]}`
	runner := &fakeTofu{
		plan: func() (tofu.Plan, error) {
			return tofu.Plan{File: savedPlan(t, "L", 5), JSON: []byte(adoptPlanJSON)}, nil
		},
		pull: func() (tofu.State, error) {
			return tofu.State{Serial: tofu.Serial{Lineage: "L", Serial: 5}, Unmasked: []byte(adoptStateJSON), Pulled: []byte(`{"serial":5,"lineage":"L"}`)}, nil
		},
		applyS3: func() (tofu.Applied, error) {
			return tofu.Applied{Plan: []byte(adoptPlanJSON), State: tofu.State{Serial: tofu.Serial{Lineage: "L", Serial: 6}, Unmasked: []byte(adoptStateJSON)}}, nil
		},
	}
	f := tofuS3Fixture(t, runner, migratePeople(t))
	f.gitlab.Commit(4242, "main", tofuS3Files())
	f.srv.Poll()
	stewards := []string{"stewards"}
	if p, _ := f.planCommit(tofuS3Files(), "before"); p.Plan.Status != "failed" || !strings.Contains(p.Text, "no secret set for state version 5 of app@prod") {
		t.Fatalf("a plan of the state the bucket held: %+v\n%s", p.Plan, p.Text)
	}
	if r := migrate(f, "", stewards); r.status != http.StatusConflict ||
		!strings.Contains(string(r.body), "serial 5 of the state of app@prod on S3 has no secret set") || !strings.Contains(string(r.body), "writ state adopt app --env prod --serial 5 --reason REASON") {
		t.Fatalf("a migration of a serial with no secret set: %d %s", r.status, r.body)
	}
	if p, _ := f.planCommit(tofuFiles(), "early-http"); p.Plan.Status != "failed" ||
		!strings.Contains(p.Text, "writ serve keeps no state of it there but read serial 5 of its state on S3, so this plan would create every resource again") ||
		!strings.Contains(p.Text, "run writ state migrate app --env prod --reason REASON") {
		t.Fatalf("a plan on the http backend before the migration: %+v\n%s", p.Plan, p.Text)
	}
	if r := adopt(f, "", stewards, map[string]any{"version": nil, "serial": 5}); r.status != http.StatusOK {
		t.Fatalf("carol's adoption of serial 5: %d %s", r.status, r.body)
	}
	p, _ := f.planCommit(tofuS3Files(), "first")
	if r := f.do("POST", "/v1/plans/"+p.Plan.ID+"/approvals", bob(f), nil); r.status != http.StatusOK {
		t.Fatalf("bob's approval: %d %s", r.status, r.body)
	}
	if run := f.tofuRun(bob(f), map[string]any{"plan": p.Plan.ID}); run.Run.Status != "applied" {
		t.Fatalf("the apply that writes serial 6: %+v\n%s", run.Run, run.Text)
	}
	runner.mu.Lock()
	runner.plan = func() (tofu.Plan, error) {
		return tofu.Plan{File: savedPlan(t, "L", 6), JSON: []byte(adoptPlanJSON)}, nil
	}
	runner.mu.Unlock()
	late, _ := f.planCommit(tofuS3Files(), "second")
	if r := f.do("POST", "/v1/plans/"+late.Plan.ID+"/approvals", bob(f), nil); r.status != http.StatusOK {
		t.Fatalf("bob's approval of a plan on S3: %d %s", r.status, r.body)
	}

	runner.mu.Lock()
	runner.pull = func() (tofu.State, error) {
		return tofu.State{Serial: tofu.Serial{Lineage: "L", Serial: 7}, Unmasked: []byte(adoptStateJSON), Pulled: []byte(`{"serial":7,"lineage":"L"}`)}, nil
	}
	pulls := len(runner.pulled)
	runner.mu.Unlock()
	for _, tc := range []struct {
		name   string
		tok    string
		teams  []string
		edit   map[string]any
		status int
		want   string
		pulled int
	}{
		{"a CI job", bob(f), nil, nil, http.StatusForbidden, "a CI job cannot migrate a state", 0},
		{"no adopt grant", "", []string{"app_readers"}, nil, http.StatusForbidden, "carol may not adopt app@prod", 0},
		{"admin alone", "", []string{"admins"}, nil, http.StatusForbidden, "carol may not adopt app@prod", 0},
		{"a short reason", "", stewards, map[string]any{"reason": "move"}, http.StatusBadRequest, "reason needs 10 to 500 characters", 0},
		{"a serial the bucket moved past", "", stewards, nil, http.StatusConflict,
			"the bucket holds serial 7 of lineage L of the state of app@prod, not serial 6 of lineage L, which writ serve read last, so writ serve kept nothing", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner.mu.Lock()
			n := len(runner.pulled)
			runner.mu.Unlock()
			r := statePost(f, "/v1/state/migrate", server.FormatStateMigrateRequest, tc.tok, tc.teams, tc.edit)
			if r.status != tc.status || !strings.Contains(string(r.body), tc.want) {
				t.Fatalf("got %d %s, want %d %q", r.status, r.body, tc.status, tc.want)
			}
			runner.mu.Lock()
			n = len(runner.pulled) - n
			runner.mu.Unlock()
			if n != tc.pulled || httpVersions(t, f) != 0 || len(rowsOfKind(f, "state-migrate")) != 0 {
				t.Fatalf("a refused migration pulled %d times, want %d, and left %d state versions and %d migration rows", n, tc.pulled, httpVersions(t, f), len(rowsOfKind(f, "state-migrate")))
			}
		})
	}

	runner.mu.Lock()
	runner.pull = func() (tofu.State, error) {
		return tofu.State{Serial: tofu.Serial{Lineage: "L", Serial: 6}, Unmasked: []byte(adoptStateJSON), Pulled: []byte(pulledState)}, nil
	}
	runner.mu.Unlock()
	r := migrate(f, "", stewards)
	var doc server.StateMigrateDoc
	if err := json.Unmarshal(r.body, &doc); r.status != http.StatusOK || err != nil {
		t.Fatalf("carol's migration: %d %v %s", r.status, err, r.body)
	}
	if doc.Format != server.FormatStateMigrate || !doc.OK || doc.Version != 1 || doc.Serial != 6 || doc.Lineage != "L" || doc.Repo != "infra" || doc.Commit == "" ||
		doc.Resources != 3 || len(doc.Diagnostics) != 1 || doc.Diagnostics[0].Message != server.AdoptLimit {
		t.Fatalf("the migration's answer: %s", r.body)
	}
	runner.mu.Lock()
	pulled := slices.Clone(runner.pulled[pulls:])
	runner.mu.Unlock()
	if last := pulled[len(pulled)-1]; len(pulled) != 2 || !last.StateCreds || envValue(last.Creds, "AWS_CONTAINER_CREDENTIALS_FULL_URI") == "" || last.User == nil {
		t.Fatalf("the migration's pulls: %+v", pulled)
	}
	var serial int64
	var lineage, run string
	var set bool
	if err := controltest.Raw(t, f.loc).QueryRowContext(context.Background(), "SELECT serial, lineage, run_id, index_secrets IS NOT NULL FROM tfstate_versions WHERE env = 'prod' AND stack = 'app' AND version = 1").
		Scan(&serial, &lineage, &run, &set); err != nil || serial != 6 || lineage != "L" || run != "" || !set || httpVersions(t, f) != 1 {
		t.Fatalf("the stored state version: serial %d, lineage %q, run %q, set %t, %d versions: %v", serial, lineage, run, set, httpVersions(t, f), err)
	}
	var backend string
	var version, outside int64
	if err := controltest.Raw(t, f.loc).QueryRowContext(context.Background(), "SELECT backend, version, outside_serial FROM state_index_stacks WHERE env = 'prod' AND stack = 'app'").
		Scan(&backend, &version, &outside); err != nil || backend != "http" || version != 1 || outside != 0 {
		t.Fatalf("the index after the migration: backend %q, version %d, outside serial %d: %v", backend, version, outside, err)
	}
	if got := indexDump(t, f); !strings.Contains(got, `terraform_data.loose["`+adoptUnmarked+`"]`) {
		t.Fatalf("the index after the migration:\n%s", got)
	}
	rows := rowsOfKind(f, "state-migrate")
	if len(rows) != 1 {
		t.Fatalf("%d migration rows, want 1", len(rows))
	}
	if e := rows[0]; e.Op != "adopt" || e.Env != "prod" || !slices.Equal(e.Stacks, []string{"app"}) || e.Decision != control.Allowed || e.Status != http.StatusOK ||
		e.Principal != "carol" || e.Reason != "migrated serial 6 of lineage L of the state of app@prod from S3 to state version 1 on the http backend: "+migrateReason {
		t.Fatalf("the migration's audit row: %+v", e)
	}
	if r := migrate(f, "", stewards); r.status != http.StatusConflict || !strings.Contains(string(r.body), "app@prod was migrated already: serial 6 of lineage L moved to the http backend") {
		t.Fatalf("a second migration: %d %s", r.status, r.body)
	}

	f.srv.RefreshIndexes()
	runner.mu.Lock()
	n := len(runner.pulled) - pulls
	runner.mu.Unlock()
	if n != 2 {
		t.Fatalf("the timer pulled the S3 state of a migrated stack: %d pulls since the migration's", n-2)
	}
	moved := "the state of app@prod moved to writ serve's http backend: writ state migrate moved serial 6 of lineage L"
	if p, _ := f.planCommit(tofuS3Files(), "still-s3"); p.Plan.Status != "failed" || !strings.Contains(p.Text, moved) || !strings.Contains(p.Text, `switch the stack's code to backend "http" {}`) {
		t.Fatalf("a plan on S3 after the migration: %+v\n%s", p.Plan, p.Text)
	}
	// The plan read no state version, and version 1 is newer, so it is
	// stale before its code's backend is read.
	if r := f.do("POST", "/v1/runs", bob(f), runRequest(map[string]any{"plan": late.Plan.ID})); r.status != http.StatusConflict ||
		!strings.Contains(string(r.body), "the state of app@prod is at version 1, and the plan read version 0") {
		t.Fatalf("an apply of a plan on S3 after the migration: %d %s", r.status, r.body)
	}
	runner.mu.Lock()
	runner.plan = tofuPlanJSONOf("["+petNoOp+"]", outputSame, "[]")
	runner.mu.Unlock()
	if p, _ := f.planCommit(tofuFiles(), "to-http"); p.Plan.Status != "no-changes" || p.Plan.Stacks[0].Changes != 0 {
		t.Fatalf("a plan on the http backend after the migration: %+v\n%s", p.Plan, p.Text)
	}
	runner.mu.Lock()
	during := runner.during[len(runner.during)-1]
	runner.mu.Unlock()
	if during != http.StatusOK {
		t.Fatalf("the plan on the http backend read the state with %d, want 200", during)
	}
	// The drift check plans the default branch's head: refused while it
	// keeps the state on S3, and against version 1 once it switches.
	f.srv.LookForDrift(time.Hour)
	if c := checkOf(t, f.drift(f.token(nil), "?env=prod&stack=app"), "app"); c.Status != "failed" || !strings.Contains(c.Error, moved) {
		t.Fatalf("the drift check of code on S3 after the migration: %+v", c)
	}
	f.gitlab.Commit(4242, "main", tofuFiles())
	f.srv.Poll()
	time.Sleep(5 * time.Millisecond)
	f.srv.LookForDrift(0)
	if c := checkOf(t, f.drift(f.token(nil), "?env=prod&stack=app"), "app"); c.Status != "clean" {
		t.Fatalf("the drift check of code on the http backend after the migration: %+v", c)
	}

	pull := func(tok string, teams []string, edit map[string]any) response {
		return statePost(f, "/v1/state/pull", server.FormatStatePullRequest, tok, teams, edit)
	}
	for _, tc := range []struct {
		name   string
		tok    string
		teams  []string
		edit   map[string]any
		status int
		want   string
	}{
		{"a CI job", bob(f), nil, nil, http.StatusForbidden, "a CI job cannot read a state"},
		{"adopt is not admin", "", stewards, nil, http.StatusForbidden, "carol may not admin app@prod"},
		{"a short reason", "", []string{"admins"}, map[string]any{"reason": "look"}, http.StatusBadRequest, "reason needs 10 to 500 characters"},
		{"a stack with no state on the http backend", "", []string{"admins"}, map[string]any{"stack": "web"}, http.StatusNotFound, "keeps no state version of web@prod on the http backend"},
	} {
		t.Run("pull/"+tc.name, func(t *testing.T) {
			if r := pull(tc.tok, tc.teams, tc.edit); r.status != tc.status || !strings.Contains(string(r.body), tc.want) {
				t.Fatalf("got %d %s, want %d %q", r.status, r.body, tc.status, tc.want)
			}
		})
	}
	r = pull("", []string{"admins"}, nil)
	var got server.StatePullDoc
	if err := json.Unmarshal(r.body, &got); r.status != http.StatusOK || err != nil {
		t.Fatalf("the admin's pull: %d %v %s", r.status, err, r.body)
	}
	if got.Format != server.FormatStatePull || !got.OK || got.Version != 1 || got.Serial != 6 || got.Lineage != "L" || string(got.State) != pulledState {
		t.Fatalf("the pulled state: %s", r.body)
	}
	pullRows := rowsOfKind(f, "state-pull")
	if len(pullRows) != 1 {
		t.Fatalf("%d pull rows, want 1", len(pullRows))
	}
	want := fmt.Sprintf("pulled state version 1 of app@prod, serial 6 of lineage L: %s", migrateReason)
	if e := pullRows[0]; e.Op != "admin" || e.Decision != control.Allowed || e.Status != http.StatusOK || e.Reason != want {
		t.Fatalf("the pull's audit row: %+v", e)
	}
	scanForCanaries(t, f, adoptMarked, tofuEnvSecret)
}
