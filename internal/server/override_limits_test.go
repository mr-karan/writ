package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

// An override never lifts apply_from = "default-branch" and
// never stands in for a missing apply grant.
func TestOverrideLimits(t *testing.T) {
	const reason = "Emergency maintenance in OPS-123"
	const allRisks = `["create", "update", "replace", "delete", "data-loss"]`
	for _, tc := range []struct {
		name       string
		applyGrant bool
		more       string
		want       server.ApplyReason
	}{
		{"default-branch with override", true, "apply_from = \"default-branch\"\n", server.ApplyNotDefaultBranch},
		{"override grant without apply grant", false, "", server.ApplyNoGrant},
		{"control: override allowed", true, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeTofu{apply: func(context.Context, stateCall) ([]byte, error) {
				return []byte(`{"type":"change_summary","changes":{"add":0,"change":0,"import":0,"remove":0,"operation":"apply"}}` + "\n"), nil
			}}
			f := tofuApplyFixtureEdit(t, runner, func(text string) string {
				text = tc.more + text + peopleUI(t) + `
team "ops" {
  issuer = "sso"
  match = { sub = ["3003"] }
}
grant {
  teams = ["ops"]
  stacks = ["app"]
  envs = ["prod"]
  can = ["read", "override"]
  risks = ` + allRisks + `
}
`
				if tc.applyGrant {
					text += `
grant {
  teams = ["ops"]
  stacks = ["app"]
  envs = ["prod"]
  can = ["apply"]
  risks = ` + allRisks + `
}
`
				}
				return text
			})
			p, _ := f.planCommit(tofuFiles(), "maintenance")
			if p.Plan.Status != server.PlanPending {
				t.Fatalf("plan status %s, want pending", p.Plan.Status)
			}
			sess := &server.Session{ID: "session", Display: "operator", Person: "sso/user/3003", Issuer: "sso", Subject: "3003", Teams: []string{"ops"}, EndsAt: time.Now().Add(time.Hour)}
			body, _ := json.Marshal(server.RunRequest{Format: server.FormatRunRequest, Plan: p.Plan.ID, Override: reason})
			status, resp := f.srv.Post(httptest.NewRequest("POST", "/ui/", nil), sess, "/v1/runs", body)
			if tc.want == "" {
				if status != http.StatusAccepted {
					t.Fatalf("control override %d %s", status, resp)
				}
				return
			}
			if status == http.StatusAccepted || !strings.Contains(string(resp), string(tc.want)) {
				t.Fatalf("override %d %s, want refusal %s", status, resp, tc.want)
			}
			if n := len(runner.appliedSoFar()); n != 0 {
				t.Fatalf("applied %d times", n)
			}
		})
	}
}
