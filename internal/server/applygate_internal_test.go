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
		if err := store.FinishPlan(ctx, p.Ref, control.PlanResult{ID: id, Status: control.Approved, MadeAt: now, ExpiresAt: now.Add(time.Hour),
			Risks: []string{authz.RiskCreate}, Saved: saved}, entry); err != nil {
			t.Fatal(err)
		}
		p, err := store.Plan(ctx, id, now)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	old := addPlan("legacy", nil)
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
		{"allowed", "", nil},
		{"stale", ApplyStale, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) { p.SupersededBy = "replacement" }},
		{"state moved", ApplyStateMoved, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) {
			p.Tofu = &control.TofuPlan{StateVersion: 7}
		}},
		{"default branch only", ApplyNotDefaultBranch, func(c *Config, _ *control.Plan, _ *principal, _ *applyOptions) {
			c.ApplyFrom = ApplyFromDefaultBranch
		}},
		{"missing approvals", ApplyApprovalsMissing, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) { p.Need = 2 }},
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
		{"speculative", ApplySpeculative, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) { p.Source.Commit = "" }},
		{"no saved plan", ApplyNoSavedPlan, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) { *p = old }},
		{"unreadable ref", ApplySourceUnavailable, func(_ *Config, p *control.Plan, _ *principal, _ *applyOptions) { p.Source.Ref = "refs/tags/release" }},
		{"another pipeline", ApplyWrongPipeline, func(_ *Config, _ *control.Plan, pr *principal, _ *applyOptions) { pr.tok = &oidc.Token{} }},
		{"short override", ApplyInvalidOverride, func(_ *Config, _ *control.Plan, _ *principal, o *applyOptions) { o.override = "short" }},
		{"unneeded override", ApplyOverrideUnused, func(_ *Config, _ *control.Plan, _ *principal, o *applyOptions) { o.override = "Ticket OPS-123" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, p := cfg, p
			pr := principal{teams: []string{"ops"}}
			var opts applyOptions
			if tc.edit != nil {
				tc.edit(&cfg, &p, &pr, &opts)
			}
			s := &Server{cfg: &cfg, store: store, now: time.Now, log: slog.New(slog.DiscardHandler)}
			got, err := s.applyGate(t.Context(), p, &pr, nil, opts)
			if err != nil || got.Reason != tc.want || got.Allowed() != (tc.want == "") ||
				!got.Allowed() && got.Sentence == "" || got.Overridable != (tc.want == ApplyApprovalsMissing) {
				t.Fatalf("verdict %+v, error %v, want %q", got.ApplyVerdict, err, tc.want)
			}
		})
	}
}

func TestApplyConflictRefusalVerdicts(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want ApplyReason
	}{
		{"busy", control.ErrBusy, ApplyBusy},
		{"approval tally changed", control.ErrApprovalsChanged, ApplyApprovalsChanged},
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
