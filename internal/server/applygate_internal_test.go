package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/oidc"
	"github.com/mr-karan/writ/internal/policy"
)

func TestApplyGateVerdicts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	now := time.Now()
	cfg := Config{Envs: map[string]Env{"prod": {Name: "prod"}}, Policy: authz.Policy{Grants: []authz.Grant{{
		Teams: []string{"ops"}, Stacks: []string{"app"}, Envs: []string{"prod"},
		Can: []authz.Op{authz.Apply, authz.Override}, Risks: []string{authz.RiskCreate},
	}}}}
	store, _ := controltest.Open(t, controltest.Default())
	cfgID, err := store.RecordConfig(ctx, "{}", "https://writ.example.com", "test", &cfg.Policy, now)
	if err != nil {
		t.Fatal(err)
	}
	entry := control.Entry{At: now, Kind: "test", Decision: control.Allowed, ConfigID: cfgID}
	addPlan := func(id string, saved []byte) control.Plan {
		t.Helper()
		p := control.Plan{Ref: id, Env: "prod", Stack: "app", RequestedAt: now, ConfigID: cfgID, Source: control.PlanSource{Commit: "commit"}}
		if err := store.CreatePlan(ctx, p, control.TokenUse{}, entry); err != nil {
			t.Fatal(err)
		}
		if err := store.FinishPlan(ctx, p.Ref, control.PlanResult{ID: id, Status: control.Ready, MadeAt: now, ExpiresAt: now.Add(time.Hour),
			Risks: []string{authz.RiskCreate}, Saved: saved}, entry); err != nil {
			t.Fatal(err)
		}
		p, err := store.Plan(ctx, id, now)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	addPlan("legacy", nil)
	p := addPlan("saved", []byte("saved plan"))
	decision := func(rule string) json.RawMessage {
		b, err := json.Marshal(policy.Decision{Outcome: policy.Deny, Results: []policy.Result{{Outcome: policy.Deny, Level: policy.Mandatory, Rule: rule}}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, tc := range []struct {
		name string
		want ApplyReason
		edit func(*Config, *control.Plan, *principal, *applyOptions)
	}{
		{"missing repository", ApplyNotDefaultBranch, nil},
		{"stale", ApplyStale, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) { p.SupersededBy = "replacement" }},
		{"state moved", ApplyStateMoved, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) {
			p.Tofu = &control.TofuPlan{StateVersion: 7}
		}},
		{"refused by policy", ApplyPolicyDenied, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) {
			p.Status, p.Policy = control.RefusedPlan, decision("deny")
		}},
		{"policy error", ApplyPolicyError, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) {
			p.Status, p.Policy = control.RefusedPlan, decision("error")
		}},
		{"grant missing a risk", ApplyNoGrant, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) {
			p.Risks = []string{authz.RiskCreate, authz.RiskDelete}
		}},
		{"expired", ApplyExpired, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) { p.Status = control.Expired }},
		{"superseded", ApplySuperseded, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) { p.Status = control.Superseded }},
		{"no changes", ApplyNoChanges, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) { p.Status = control.NoChanges }},
		{"already applied", ApplyPlanStatus, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) { p.Status = control.Applied }},
		{"environment removed", ApplyNoEnvironment, func(c *Config, _ *control.Plan, _ *principal, _ *applyOptions) { c.Envs = nil }},
		{"CI job", ApplyPersonRequired, func(_ *Config, _ *control.Plan, pr *principal, _ *applyOptions) {
			*pr = principal{tok: &oidc.Token{}, info: Principal{Kind: control.CIJob}, teams: pr.teams}
		}},
		{"background planner", ApplyPersonRequired, func(_ *Config, _ *control.Plan, pr *principal, _ *applyOptions) {
			*pr = principal{info: defaultPlanPrincipal.info, teams: pr.teams}
		}},
		{"short override", ApplyInvalidOverride, func(_ *Config, _ *control.Plan, _ *principal, o *applyOptions) { o.override = "short" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, p := cfg, p
			pr := sessionPrincipal(&Session{ID: "session", Teams: []string{"ops"}}, "browser session")
			var opts applyOptions
			if tc.edit != nil {
				tc.edit(&cfg, &p, pr, &opts)
			}
			s := &Server{cfg: &cfg, store: store, now: time.Now, log: slog.New(slog.DiscardHandler)}
			got, err := s.applyGate(t.Context(), p, pr, opts)
			if err != nil || got.Reason != tc.want || got.Allowed() != (tc.want == "") ||
				!got.Allowed() && got.Sentence == "" || got.Overridable {
				t.Fatalf("verdict %+v, error %v, want %q", got.ApplyVerdict, err, tc.want)
			}
		})
	}
}

// TestNoGrantVerdict holds a permission refusal to what is missing, where,
// and what to ask an administrator for.
func TestNoGrantVerdict(t *testing.T) {
	t.Parallel()
	pol := authz.Policy{Grants: []authz.Grant{
		{Teams: []string{"ops"}, Stacks: []string{"app"}, Envs: []string{"prod"}, Can: []authz.Op{authz.Apply}, Risks: []string{authz.RiskCreate}},
		{Teams: []string{"ops"}, Stacks: []string{"app"}, Envs: []string{"prod"}, Can: []authz.Op{authz.Apply}, Risks: []string{authz.RiskUpdate}},
	}}
	for _, tc := range []struct {
		name, stack   string
		op            authz.Op
		risks         []string
		sentence, fix string
		audit         string
	}{
		{"no grant on the stack", "web", authz.Apply, []string{authz.RiskCreate, authz.RiskUpdate, authz.RiskDelete},
			"You may not apply to web@prod: no grant gives you apply there",
			"Ask an administrator to grant one of your teams apply on web@prod with the risk classes create, update and delete.",
			"no grant allows apply"},
		{"a plan with no risk", "web", authz.Apply, nil,
			"You may not apply to web@prod: no grant gives you apply there", "Ask an administrator to grant one of your teams apply on web@prod.",
			"no grant allows apply"},
		{"one risk missing", "app", authz.Apply, []string{authz.RiskCreate, authz.RiskUpdate, authz.RiskDelete},
			"You may not apply to app@prod: your apply grants do not cover the risk class delete",
			"Ask an administrator to add the risk class delete to your apply grant on app@prod.",
			"no grant gives the delete risk"},
		{"every missing risk at once", "app", authz.Apply, []string{authz.RiskCreate, authz.RiskDelete, authz.RiskDataLoss},
			"You may not apply to app@prod: your apply grants do not cover the risk classes delete and data-loss",
			"Ask an administrator to add the risk classes delete and data-loss to your apply grant on app@prod.",
			"no grant gives the risk classes delete and data-loss"},
		{"override", "app", authz.Override, []string{authz.RiskCreate},
			"You may not override on app@prod: no grant gives you override there",
			"Ask an administrator to grant one of your teams override on app@prod with the risk class create.", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := control.Plan{Stack: tc.stack, Env: "prod", Risks: tc.risks}
			d := pol.Decide([]string{"ops"}, tc.op, []string{p.Stack}, p.Env, p.Risks)
			got := noGrantVerdict(tc.op, p, d)
			if got.Reason != ApplyNoGrant || got.Sentence != tc.sentence || got.Fix != tc.fix {
				t.Errorf("got %q / %q\nwant %q / %q", got.Sentence, got.Fix, tc.sentence, tc.fix)
			}
			if audit := applyGrantSummary(d); tc.audit != "" && audit != tc.audit {
				t.Errorf("audit summary %q, want %q", audit, tc.audit)
			}
		})
	}
}

func TestApplyConflictRefusalVerdicts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		err  error
		want ApplyReason
	}{
		{"busy", control.ErrBusy, ApplyBusy},
		{"stack moved", &control.MovedStateError{Env: "prod", From: "app", To: "web"}, ApplyStackMoved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Server{}
			w := httptest.NewRecorder()
			r := httptest.NewRequestWithContext(context.WithValue(t.Context(), ctxKey{}, &request{}), http.MethodPost, "/v1/runs", nil)
			s.refuseApply(w, r, control.Plan{Stack: "app", Env: "prod"}, tc.err)
			var doc refusal
			if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil || doc.ApplyVerdict == nil || doc.ApplyVerdict.Reason != tc.want ||
				w.Code != http.StatusConflict || len(doc.Diagnostics) != 1 || doc.Diagnostics[0].Message != doc.ApplyVerdict.Text() {
				t.Fatalf("refusal %d %s, want %q", w.Code, w.Body.String(), tc.want)
			}
		})
	}
}
