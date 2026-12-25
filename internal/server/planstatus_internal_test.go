package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/oidc"
)

// The status of a plan names the same status and newer plan as the plan's
// document, for each kind of caller: a plan page is made from the
// document and reloads when the status differs from it, so a rule of its
// own here would reload an unchanged page every 15 seconds.
func TestPlanStatusAgreesWithThePlan(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	now := time.Now()
	grant := func(team string, can ...authz.Op) authz.Grant {
		return authz.Grant{Teams: []string{team}, Stacks: []string{"app"}, Envs: []string{"prod"}, Can: can, Risks: []string{authz.RiskCreate}}
	}
	policy := authz.Policy{Grants: []authz.Grant{grant("ops", authz.Read, authz.Apply), grant("viewers", authz.Read)}}
	prod := map[string]Env{"prod": {Name: "prod"}}
	person := func(team string) *principal {
		return sessionPrincipal(&Session{ID: "session", Teams: []string{team}}, "browser session")
	}
	callers := map[string]*principal{
		"applies": person("ops"),
		"reads":   person("viewers"),
		"CI job":  {tok: &oidc.Token{}, info: Principal{Kind: control.CIJob}, teams: []string{"ops"}},
	}
	id := func(c string) string { return strings.Repeat(c, 32) }
	older, middle, newest := id("a"), id("b"), id("c")
	for _, tc := range []struct {
		name string
		// exec changes the control database before the reads.
		exec []string
		envs map[string]Env
		at   time.Time
		plan string
		// want is the newer plan each caller gets.
		status string
		want   map[string]string
	}{
		{"the newest plan", nil, prod, now, newest, PlanReady, nil},
		{"a plan with newer ones", nil, prod, now, older, PlanReady,
			map[string]string{"applies": newest, "reads": newest, "CI job": newest}},
		// The apply gate names the plan that replaced it first.
		{"a ready plan its merge request replaced", []string{"UPDATE plans SET superseded_by = '" + middle + "' WHERE id = '" + older + "'"}, prod, now, older, PlanReady,
			map[string]string{"applies": middle, "reads": newest, "CI job": newest}},
		{"a stack whose state moved", []string{"INSERT INTO state_moves (env, stack, moved_to) VALUES ('prod', 'app', 'web')"}, prod, now, older, PlanReady,
			map[string]string{"applies": "", "reads": newest, "CI job": newest}},
		{"an environment the config dropped", nil, nil, now, older, PlanReady,
			map[string]string{"applies": "", "reads": "", "CI job": newest}},
		{"an expired plan", nil, prod, now.Add(2 * time.Hour), older, PlanExpired, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, loc := controltest.Open(t, controltest.Default())
			cfgID, err := store.RecordConfig(ctx, "{}", "https://writ.example.com", "test", &policy, now)
			if err != nil {
				t.Fatal(err)
			}
			entry := control.Entry{At: now, Kind: "test", Decision: control.Allowed, ConfigID: cfgID}
			for i, id := range []string{older, middle, newest} {
				ref := strings.Repeat(string("ABC"[i]), 26)
				if err := store.CreatePlan(ctx, control.Plan{Ref: ref, Env: "prod", Stack: "app", RequestedAt: now.Add(time.Duration(i) * time.Second), ConfigID: cfgID,
					Source: control.PlanSource{Repo: "infra", Ref: "refs/heads/main", Commit: "commit", RefCheck: control.OnRef}}, control.TokenUse{}, entry); err != nil {
					t.Fatal(err)
				}
				if err := store.FinishPlan(ctx, ref, control.PlanResult{ID: id, Status: control.Ready, MadeAt: now, ExpiresAt: now.Add(time.Hour), Risks: []string{authz.RiskCreate},
					Saved: []byte("saved"), Tofu: &control.TofuPlan{}, Document: json.RawMessage(`{"format_version":"1.2"}`), Text: "the plan as text"}, entry); err != nil {
					t.Fatal(err)
				}
			}
			for _, q := range tc.exec {
				if _, err := controltest.Raw(t, loc).ExecContext(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			s := &Server{cfg: &Config{Envs: tc.envs, Policy: policy}, store: store, now: func() time.Time { return tc.at }, log: slog.New(slog.DiscardHandler)}
			ask := func(h http.HandlerFunc, pr *principal, into any) (int, control.Entry) {
				t.Helper()
				req := &request{principal: pr, entry: control.Entry{Decision: control.NoDecision}}
				r := httptest.NewRequestWithContext(context.WithValue(ctx, ctxKey{}, req), http.MethodGet, "/", nil)
				r.SetPathValue("id", tc.plan)
				w := httptest.NewRecorder()
				h(w, r)
				if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
					t.Fatalf("%v: %s", err, w.Body)
				}
				return w.Code, req.entry
			}
			for name, pr := range callers {
				var doc RemotePlan
				var status PlanStatus
				code, read := ask(s.getPlan, pr, &doc)
				statusCode, asked := ask(s.getPlanStatus, pr, &status)
				if code != http.StatusOK || statusCode != http.StatusOK {
					t.Fatalf("%s: the plan answers %d, and its status %d", name, code, statusCode)
				}
				if status.Status != doc.Plan.Status || status.NewerPlan != doc.Plan.NewerPlan {
					t.Errorf("%s: the status says %q, newer plan %q, and the plan's document %q, %q", name, status.Status, status.NewerPlan, doc.Plan.Status, doc.Plan.NewerPlan)
				}
				if status.Status != tc.status || status.NewerPlan != tc.want[name] {
					t.Errorf("%s: status %q, newer plan %q, want %q, %q", name, status.Status, status.NewerPlan, tc.status, tc.want[name])
				}
				// Both reads leave the same audit row.
				if !reflect.DeepEqual(read, asked) || asked.Plan != tc.plan || asked.Env != "prod" || !slices.Equal(asked.Stacks, []string{"app"}) {
					t.Errorf("%s: the audit row of the status is %+v, and of the plan %+v", name, asked, read)
				}
			}
			var refused refusal
			if code, row := ask(s.getPlanStatus, person("strangers"), &refused); code != http.StatusForbidden || refused.Format != FormatPlanStatus || refused.OK || row.Decision != control.Denied {
				t.Errorf("a person who may not read the stack: %d %+v, audit row %+v", code, refused, row)
			}
		})
	}
}
