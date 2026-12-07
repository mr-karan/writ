package server_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tfstate"
	"github.com/mr-karan/writ/internal/tofu"
)

const moveReason = "Rename the stack directory"

func moveState(f *fixture, from, to, reason, token string, teams ...string) response {
	f.t.Helper()
	body, err := json.Marshal(server.StateMoveRequest{Format: server.FormatStateMoveRequest, Env: "prod", From: from, To: to, Reason: reason})
	if err != nil {
		f.t.Fatal(err)
	}
	const route = "/v1/state/move"
	if token != "" {
		return f.do("POST", route, token, strings.NewReader(string(body)))
	}
	sess := &server.Session{ID: "operator-session", Display: "Operator", Person: "operator", Issuer: "sso", Subject: "operator", Teams: teams, EndsAt: time.Now().Add(time.Hour)}
	status, out := f.srv.Post(httptest.NewRequest("POST", "/ui/", nil), sess, route, body)
	return response{status: status, body: out}
}

func stateMovePeople(t *testing.T) func(string) string {
	t.Helper()
	people := adoptPeople(t)
	return func(text string) string {
		return people(text) + `
team "admins" {
  issuer = "sso"
  match = { groups = ["operators"] }
}

team "app_admins" {
  issuer = "sso"
  match = { groups = ["app-admins"] }
}

team "web_admins" {
  issuer = "sso"
  match = { groups = ["web-admins"] }
}

grant {
  teams = ["admins"]
  stacks = ["**"]
  envs = ["prod"]
  can = ["read", "adopt"]
}

grant {
  teams = ["admins"]
  stacks = ["**"]
  envs = ["prod"]
  can = ["admin"]
}

grant {
  teams = ["app_admins"]
  stacks = ["app"]
  envs = ["prod"]
  can = ["admin"]
}

grant {
  teams = ["web_admins"]
  stacks = ["web"]
  envs = ["prod"]
  can = ["admin"]
}

grant {
  teams = ["reviewers"]
  stacks = ["web"]
  envs = ["prod"]
  can = ["read", "apply"]
  risks = ["create", "update", "replace", "delete", "data-loss"]
}
`
	}
}

func TestStateMoveSameRepository(t *testing.T) {
	runner := &fakeTofu{}
	f := tofuApplyFixtureEdit(t, runner, stateMovePeople(t))
	applied := appliedApp(t, f, "before-rename")
	original, err := f.store.LatestState(t.Context(), "prod", "app")
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string]forgetest.File)
	for path, file := range tofuFiles() {
		files[strings.Replace(path, "infra/app/", "infra/web/", 1)] = file
	}

	before, _ := f.planCommitStack(files, "rename", "web")
	if before.Plan.Stacks[0].Changes == 0 || !slices.Contains([]string{"approved", "pending"}, before.Plan.Status) {
		t.Fatalf("plan of the destination before moving state: %+v", before.Plan)
	}
	if home, err := f.store.StateHomeOf(t.Context(), "prod", "web"); err != nil || home.HTTP || home.Migrated != nil || home.S3Serial != 0 || home.MovedTo != "" {
		t.Fatalf("planning an empty HTTP backend changed its state home: %+v, %v", home, err)
	}

	moved := moveState(f, "app", "web", moveReason, "", "admins")
	var doc server.StateMoveDoc
	if moved.status != http.StatusOK || json.Unmarshal(moved.body, &doc) != nil || !doc.OK || doc.From != "app" || doc.To != "web" ||
		doc.Version != original.Version || doc.Serial != original.Serial || doc.Lineage != original.Lineage {
		t.Fatalf("move returned %d %s", moved.status, moved.body)
	}
	if p, err := f.store.Plan(t.Context(), before.Plan.ID, time.Now()); err != nil || p.Status != control.Superseded || !strings.Contains(p.SupersededWhy, "use web@prod because writ state move") {
		t.Fatalf("pre-move plan was not superseded: %+v, %v", p, err)
	}
	if r := f.do("POST", "/v1/runs", f.reviewer(), runRequest(map[string]any{"plan": before.Plan.ID})); r.status != http.StatusConflict ||
		!strings.Contains(string(r.body), "superseded") {
		t.Fatalf("applying the pre-move plan returned %d %s", r.status, r.body)
	}
	r := f.do("POST", "/v1/runs", f.reviewer(), runRequest(map[string]any{"plan": applied.Run.Plan}))
	if r.status != http.StatusConflict || !strings.Contains(string(r.body), "use web@prod because writ state move") {
		t.Fatalf("applying under the old name returned %d %s", r.status, r.body)
	}
	if v := decodeApplyVerdict(t, r.body); v.Reason != server.ApplyStackMoved {
		t.Errorf("old name apply reason: %q", v.Reason)
	}
	refusals, _, err := f.store.AuditRows(t.Context(), control.AuditFilter{Plan: applied.Run.Plan, Op: "apply", Limit: 1})
	if err != nil || len(refusals) != 1 || refusals[0].Status != http.StatusConflict || refusals[0].Summary != "the stack's state moved to another name" {
		t.Errorf("old name apply audit rows: %+v, %v", refusals, err)
	}
	sha := f.gitlab.Commit(4242, "old-name", tofuFiles())
	tok := f.token(map[string]any{"sha": sha, "ref_path": "refs/heads/old-name"})
	if r := f.do("POST", "/v1/plans", tok, planRequest(func(m map[string]any) {
		m["source"] = map[string]any{}
		m["stacks"] = []string{"app"}
	})); r.status != http.StatusConflict || !strings.Contains(string(r.body), "use web@prod because writ state move") {
		t.Fatalf("planning the old name returned %d %s", r.status, r.body)
	}
	if r := moveState(f, "app", "unused", moveReason, "", "admins"); r.status != http.StatusConflict ||
		!strings.Contains(string(r.body), "use web@prod") {
		t.Fatalf("moving again from the old name returned %d %s", r.status, r.body)
	}

	// Read through the same backend token as the runner's plan and build
	// its saved plan from that state, so a GET of empty state fails the test.
	runner.mu.Lock()
	runner.plan = func() (tofu.Plan, error) {
		runner.mu.Lock()
		call := runner.tokens[len(runner.tokens)-1]
		runner.mu.Unlock()
		u, err := url.Parse(call.addr)
		if err != nil {
			return tofu.Plan{}, err
		}
		req, err := http.NewRequest(http.MethodGet, runner.base+u.EscapedPath(), nil)
		if err != nil {
			return tofu.Plan{}, err
		}
		req.SetBasicAuth("writ", call.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return tofu.Plan{}, err
		}
		defer resp.Body.Close()
		var state struct {
			Serial  int64
			Lineage string
		}
		if resp.StatusCode != http.StatusOK {
			return tofu.Plan{}, fmt.Errorf("read state returned %d", resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(&state); err != nil {
			return tofu.Plan{}, err
		}
		if state.Serial != original.Serial || state.Lineage != original.Lineage {
			return tofu.Plan{}, fmt.Errorf("plan read serial %d of lineage %s", state.Serial, state.Lineage)
		}
		p, err := tofuPlanJSONOf("["+petNoOp+"]", outputSame, "[]")()
		p.File = savedPlan(t, state.Lineage, state.Serial)
		return p, err
	}
	runner.mu.Unlock()
	after, _ := f.planCommitStack(files, "rename", "web")
	if after.Plan.Status != "no-changes" || !strings.Contains(after.Text, "No changes") {
		t.Fatalf("plan after the move: %+v\n%s", after.Plan, after.Text)
	}
	if back := moveState(f, "web", "app", "Undo the directory rename", "", "admins"); back.status != http.StatusOK {
		t.Fatalf("undo returned %d %s", back.status, back.body)
	}
	if restored, _ := f.planCommit(tofuFiles(), "after-undo"); restored.Plan.Status != "no-changes" {
		t.Fatalf("plan after undo: %+v\n%s", restored.Plan, restored.Text)
	}
	rows := f.audit(controltest.AuditFilter{Person: "operator", Stack: "web", Decision: control.Allowed})
	if len(rows) != 2 || rows[1].Kind != "state-move" || !slices.Equal(rows[1].Stacks, []string{"app", "web"}) ||
		rows[1].Env != "prod" || len(rows[1].Grants) != 2 || !strings.Contains(rows[1].Reason, "serial 1 of lineage lineage-1") ||
		!strings.Contains(rows[1].Reason, moveReason) {
		t.Fatalf("state move audit rows: %+v", rows)
	}
}

func TestStateMoveRefusesUnreadS3Backend(t *testing.T) {
	runner := &fakeTofu{}
	f := tofuS3Fixture(t, runner, stateMovePeople(t))
	appliedApp(t, f, "initial")
	runner.mu.Lock()
	runner.plan = func() (tofu.Plan, error) {
		return tofu.Plan{File: savedPlan(t, "s3-lineage", 7), JSON: []byte(adoptPlanJSON)}, nil
	}
	runner.mu.Unlock()
	files := make(map[string]forgetest.File)
	for path, file := range tofuS3Files() {
		files[strings.Replace(path, "infra/app/", "infra/web/", 1)] = file
	}
	if r := moveState(f, "app", "web", moveReason, "", "admins"); r.status != http.StatusOK {
		t.Fatalf("move to the unread stack returned %d %s", r.status, r.body)
	}
	p, _ := f.planCommitStack(files, "main", "web")
	if p.Plan.Status != "failed" || !strings.Contains(p.Text, "web@prod received state on Writ's http backend through writ state move") ||
		!strings.Contains(p.Text, `Switch the stack's code to backend "http" {}`) {
		t.Errorf("plan of the destination on S3: %+v\n%s", p.Plan, p.Text)
	}
	if h, err := f.store.StateHomeOf(t.Context(), "prod", "web"); err != nil || h.S3Serial != 0 {
		t.Errorf("the refused plan recorded S3 state: %+v, %v", h, err)
	}
	for _, names := range [][2]string{{"web", "app"}, {"app", "web"}} {
		if r := moveState(f, names[0], names[1], moveReason, "", "admins"); r.status != http.StatusOK {
			t.Fatalf("move %v returned %d %s", names, r.status, r.body)
		}
	}
}

func TestStateMoveRefusalWithCopiedMigration(t *testing.T) {
	f := tofuS3Fixture(t, &fakeTofu{}, stateMovePeople(t))
	appliedApp(t, f, "initial")
	ctx := t.Context()
	key, err := tfstate.ReadKey(f.cfg.Envs["prod"].Key)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	seq, err := f.store.PutSerial(ctx, control.StateSerial{Env: "prod", Stack: "web", Lineage: "s3-lineage",
		Serial: 7, From: 6, RunID: "s3-apply", SeenAt: at}, []byte("set"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.MigrateState(ctx, control.StateMigrate{Env: "prod", Stack: "web", Lineage: "s3-lineage", Serial: 7, Seq: seq,
		Sealed: key.SealState([]byte(`{"serial":7,"lineage":"s3-lineage"}`), "prod", "web", 1),
		Set:    key.SealIndexSecrets(nil, "prod", "web", 1), At: at, Audit: control.Entry{Decision: control.Allowed, At: at}}); err != nil {
		t.Fatal(err)
	}
	for _, names := range [][2]string{{"web", "archive"}, {"app", "web"}, {"web", "app"}} {
		if r := moveState(f, names[0], names[1], moveReason, "", "admins"); r.status != http.StatusOK {
			t.Fatalf("move %v returned %d %s", names, r.status, r.body)
		}
	}
	p, _ := f.planCommit(tofuS3Files(), "main")
	if p.Plan.Status != "failed" || !strings.Contains(p.Text, `the state of app@prod is on Writ's http backend. Switch the stack's code to backend "http" {}`) {
		t.Errorf("plan refusal with the copied migration: %+v\n%s", p.Plan, p.Text)
	}
	if r := migrate(f, "", []string{"admins"}); r.status != http.StatusConflict || !strings.Contains(string(r.body), "the state of app@prod is already on Writ's http backend, so there is nothing to migrate") {
		t.Errorf("migration refusal with the copied migration returned %d %s", r.status, r.body)
	}
}

func TestStateMoveRefusals(t *testing.T) {
	f := tofuApplyFixtureEdit(t, &fakeTofu{}, stateMovePeople(t))
	appliedApp(t, f, "initial")
	ctx := t.Context()
	raw := controltest.Raw(t, f.loc)
	for _, test := range []struct {
		name, from, to, reason, token string
		teams                         []string
		status                        int
		want                          string
	}{
		{"no source", "missing", "web", moveReason, "", []string{"admins"}, 404, "missing@prod has none"},
		{"target has state", "missing", "app", moveReason, "", []string{"admins"}, 409, "choose an unused destination"},
		{"short reason", "app", "web", "short", "", []string{"admins"}, 400, "reason of 10 to 500 characters"},
		{"source grant only", "app", "web", moveReason, "", []string{"stewards"}, 403, "adopt grant on both"},
		{"destination grant only", "app", "web", moveReason, "", []string{"web_stewards"}, 403, "adopt grant on both"},
		{"admin on neither", "app", "web", moveReason, "", []string{"stewards", "web_stewards"}, 403, "admin grant on both"},
		{"admin on source only", "app", "web", moveReason, "", []string{"stewards", "web_stewards", "app_admins"}, 403, "admin grant on both"},
		{"admin on destination only", "app", "web", moveReason, "", []string{"stewards", "web_stewards", "web_admins"}, 403, "admin grant on both"},
		{"CI credentials", "app", "web", moveReason, bob(f), nil, 403, "sign in as a person"},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := moveState(f, test.from, test.to, test.reason, test.token, test.teams...)
			if r.status != test.status || !strings.Contains(string(r.body), test.want) {
				t.Fatalf("got %d %s", r.status, r.body)
			}
		})
	}
	if _, err := raw.ExecContext(ctx, "INSERT INTO state_migrations (env, stack, lineage, serial, person, migrated_at) VALUES ('prod', 'used', 'lineage', 4, 'operator', 0)"); err != nil {
		t.Fatal(err)
	}
	if r := moveState(f, "app", "used", moveReason, "", "admins"); r.status != http.StatusConflict || !strings.Contains(string(r.body), "a migration from S3") {
		t.Fatalf("migration marker returned %d %s", r.status, r.body)
	}
	if _, err := f.store.PutSerial(ctx, control.StateSerial{Env: "prod", Stack: "s3-stack", Lineage: "lineage", Serial: 4, From: 4, SeenAt: time.Now()}, nil); err != nil {
		t.Fatal(err)
	}
	if r := moveState(f, "app", "s3-stack", moveReason, "", "admins"); r.status != http.StatusConflict ||
		!strings.Contains(string(r.body), "Writ has read state of s3-stack@prod on S3") {
		t.Fatalf("S3 destination returned %d %s", r.status, r.body)
	}
	for _, stack := range []string{"app", "web"} {
		t.Run("busy "+stack, func(t *testing.T) {
			at := time.Now()
			auth := control.StateAuth{Hash: []byte(stack), RunID: "lock-" + stack, Now: at}
			if err := f.store.AddStateToken(ctx, auth.Hash, control.StateToken{RunID: auth.RunID, Env: "prod", Stack: stack, Scope: control.StateApply, ExpiresAt: at.Add(time.Hour)}, at); err != nil {
				t.Fatal(err)
			}
			if _, err := f.store.LockState(ctx, auth, "prod", stack, control.StateLock{ID: auth.RunID, RunID: auth.RunID, Info: "{}", At: at}, control.Entry{Decision: control.Allowed}); err != nil {
				t.Fatal(err)
			}
			if r := moveState(f, "app", "web", moveReason, "", "admins"); r.status != http.StatusConflict || !strings.Contains(string(r.body), "state lock on "+stack+"@prod") {
				t.Fatalf("locked stack returned %d %s", r.status, r.body)
			}
			if err := f.store.EndStateRun(ctx, auth.RunID); err != nil {
				t.Fatal(err)
			}
			ref := "planning-" + stack
			if err := f.store.BeginDrift(ctx, ref, "prod", stack, at); err != nil {
				t.Fatal(err)
			}
			if r := moveState(f, "app", "web", moveReason, "", "admins"); r.status != http.StatusConflict || !strings.Contains(string(r.body), "wait for the plan of "+stack+"@prod") {
				t.Fatalf("busy plan returned %d %s", r.status, r.body)
			}
			if err := f.store.DiscardDrift(ctx, ref, at); err != nil {
				t.Fatal(err)
			}
		})
	}
	if _, err := f.store.LatestState(ctx, "prod", "web"); !errors.Is(err, control.ErrNotFound) {
		t.Fatalf("a refused move wrote destination state: %v", err)
	}
	if _, err := f.store.LatestState(ctx, "prod", "app"); err != nil {
		t.Fatalf("a refused move lost source state: %v", err)
	}
}
