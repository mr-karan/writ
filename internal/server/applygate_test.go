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

	"github.com/mr-karan/writ/internal/notify"
	"github.com/mr-karan/writ/internal/policy"
	"github.com/mr-karan/writ/internal/server"
)

func TestApplyOverrideVerdicts(t *testing.T) {
	const (
		reason    = "Emergency maintenance in OPS-123"
		warn      = `warn contains "review" if true`
		deny      = `deny contains "maintenance policy" if true`
		applyDeny = `deny contains "maintenance policy" if input.writ.decision == "apply"`
		evalError = `deny contains "invalid conversion" if {
			input.writ.decision == "apply"
			to_number("seven") > 1
		}`
	)
	for _, tc := range []struct {
		name, rego, override, risks string
		level                       policy.Level
		approve                     bool
		normal, refused             server.ApplyReason
		want                        int
	}{
		{"override cannot replace approval", warn, reason, "all", policy.Mandatory, false, server.ApplyApprovalsMissing, server.ApplyApprovalsMissing, http.StatusForbidden},
		{"policy override with approvals", deny, reason, "all", policy.Overridable, true, server.ApplyPolicyDenied, "", http.StatusAccepted},
		{"policy override still needs approval", deny, reason, "all", policy.Overridable, false, server.ApplyApprovalsMissing, server.ApplyApprovalsMissing, http.StatusForbidden},
		{"mandatory deny", applyDeny, reason, "all", policy.Mandatory, true, server.ApplyPolicyDenied, server.ApplyPolicyDenied, http.StatusForbidden},
		{"overridable policy evaluation error", evalError, reason, "all", policy.Overridable, true, server.ApplyPolicyError, server.ApplyPolicyError, http.StatusForbidden},
		{"advisory error does not need an override", evalError, reason, "all", policy.Advisory, true, "", server.ApplyOverrideUnused, http.StatusBadRequest},
		{"missing override grant", deny, reason, "", policy.Overridable, true, server.ApplyPolicyDenied, server.ApplyNoGrant, http.StatusForbidden},
		{"missing override risk", deny, reason, "create", policy.Overridable, true, server.ApplyPolicyDenied, server.ApplyNoGrant, http.StatusForbidden},
		{"reason too short", deny, "123456789", "all", policy.Overridable, true, server.ApplyPolicyDenied, server.ApplyInvalidOverride, http.StatusBadRequest},
		{"reason too long", deny, strings.Repeat("é", 501), "all", policy.Overridable, true, server.ApplyPolicyDenied, server.ApplyInvalidOverride, http.StatusBadRequest},
		{"override not needed", warn, reason, "all", policy.Overridable, true, "", server.ApplyOverrideUnused, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const allRisks = `["create", "update", "replace", "delete", "data-loss"]`
			slack := newHookSink(t)
			urlFile := writeSecretFile(t, "notify-url", slack.srv.URL)
			runner := &fakeTofu{apply: func(context.Context, stateCall) ([]byte, error) {
				return []byte(`{"type":"change_summary","changes":{"add":0,"change":0,"import":0,"remove":0,"operation":"apply"}}` + "\n"), nil
			}}
			withPolicy := policyConfig(t, tc.rego)
			f := tofuApplyFixtureEdit(t, runner, func(text string) string {
				text = strings.Replace(withPolicy(text), `set "base" {`, fmt.Sprintf("set \"base\" {\n    level = %q", tc.level), 1)
				text += peopleUI(t) + `
team "ops" {
  issuer = "sso"
  match = { sub = ["3003"] }
}
grant {
  teams = ["ops"]
  stacks = ["app"]
  envs = ["prod"]
  can = ["read", "apply"]
  risks = ` + allRisks + `
}
`
				risks := tc.risks
				switch risks {
				case "all":
					risks = allRisks
				case "create":
					risks = `["create"]`
				}
				if risks != "" {
					text += `
grant {
  teams = ["ops"]
  stacks = ["app"]
  envs = ["prod"]
  can = ["override"]
  risks = ` + risks + `
}
`
				}
				return text + fmt.Sprintf(`
notify "ops" {
  kind = "slack"
  url_file = %q
  events = ["applied"]
  envs = ["prod"]
  stacks = ["app"]
}
`, urlFile)
			})
			p, _ := f.planCommit(tofuFiles(), "main")
			if p.Plan.Status != server.PlanPending {
				t.Fatalf("plan status %s, want pending", p.Plan.Status)
			}
			id := p.Plan.ID
			if tc.approve {
				if r := f.do("POST", "/v1/plans/"+id+"/approvals", bob(f), nil); r.status != http.StatusOK {
					t.Fatalf("approve %d %s", r.status, r.body)
				}
			}
			sess := &server.Session{ID: "session", Display: "operator", Person: "sso/user/3003", Issuer: "sso", Subject: "3003", Teams: []string{"ops"}, EndsAt: time.Now().Add(time.Hour)}
			read := func() server.RemotePlan {
				t.Helper()
				status, body := f.srv.Call(httptest.NewRequest("GET", "/ui/", nil), sess, "/v1/plans/"+id)
				var p server.RemotePlan
				if err := json.Unmarshal(body, &p); status != http.StatusOK || err != nil || p.Plan == nil || p.Plan.ApplyVerdict == nil {
					t.Fatalf("read plan %d %s", status, body)
				}
				return p
			}
			apply := func(reason string) (int, []byte) {
				body, _ := json.Marshal(server.RunRequest{Format: server.FormatRunRequest, Plan: id, Override: reason})
				return f.srv.Post(httptest.NewRequest("POST", "/ui/", nil), sess, "/v1/runs", body)
			}
			normal := read().Plan.ApplyVerdict
			if normal.Reason != tc.normal {
				t.Fatalf("normal apply verdict %+v, want %s", normal, tc.normal)
			}
			if tc.normal != "" {
				status, body := apply("")
				got := decodeApplyVerdict(t, body)
				if status != http.StatusForbidden || got.Reason != normal.Reason || got.Sentence != normal.Sentence || got.CanOverride != normal.CanOverride {
					t.Fatalf("normal apply %d %+v, plan shows %+v", status, got, normal)
				}
			}
			if want := tc.risks == "all" && (tc.normal == server.ApplyPolicyDenied && tc.level == policy.Overridable); normal.CanOverride != want {
				t.Fatalf("override availability is %t, want %t", normal.CanOverride, want)
			}
			status, body := apply(tc.override)
			if status != tc.want {
				t.Fatalf("override status %d, want %d: %s", status, tc.want, body)
			}
			if tc.refused != "" {
				if v := decodeApplyVerdict(t, body); v.Reason != tc.refused || len(runner.appliedSoFar()) != 0 {
					t.Fatalf("refusal %+v, want %q and no execution", v, tc.refused)
				}
				return
			}
			var started server.RemoteRun
			if err := json.Unmarshal(body, &started); err != nil || started.Run == nil {
				t.Fatalf("start response %s", body)
			}
			run := f.waitRun(bob(f), started.Run.ID)
			if run.Run.Status != server.RunApplied || run.Run.Override != reason || read().Plan.Override != reason {
				t.Fatalf("override was not recorded on the run and plan: %+v", run.Run)
			}
			if d := decisionOf(t, run.Policy); d.Overridable() != (tc.level == policy.Overridable) {
				t.Fatalf("run policy %+v", d)
			}
			if got := slack.waitFor(notify.EventApplied); !strings.Contains(string(got.raw), reason) {
				t.Fatalf("the Slack notification lacks the reason: %s", got.raw)
			}
			rows, _ := f.auditAll(admin(f), nil)
			if !slices.ContainsFunc(rows, func(row server.AuditRow) bool { return row.Run == run.Run.ID && row.Reason == "override: "+reason }) {
				t.Fatal("the audit log lacks the recorded reason")
			}
		})
	}
}

func decodeApplyVerdict(t *testing.T, body []byte) server.ApplyVerdict {
	t.Helper()
	var reply struct {
		Verdict *server.ApplyVerdict `json:"apply_verdict"`
	}
	if err := json.Unmarshal(body, &reply); err != nil || reply.Verdict == nil {
		t.Fatalf("missing apply verdict: %s", body)
	}
	return *reply.Verdict
}

func TestApplyVerdictInMergeRequest(t *testing.T) {
	f := writeBackFixture(t, &fakeTofu{}, true, "")
	const mr = 42
	p, sha := f.mrPlanOf("review", "change under review", mr)
	sess := &server.Session{ID: "browser-session", Display: "reviewer", Person: "gitlab/user/2002", Issuer: "gitlab", Subject: "2002", Teams: []string{"reviewers"}, EndsAt: time.Now().Add(time.Hour)}
	status, body := f.srv.Call(httptest.NewRequest("GET", "/ui/", nil), sess, "/v1/plans/"+p.Plan.ID)
	var read server.RemotePlan
	if err := json.Unmarshal(body, &read); status != http.StatusOK || err != nil || read.Plan == nil || read.Plan.ApplyVerdict == nil {
		t.Fatalf("read plan %d %s", status, body)
	}
	post, _ := json.Marshal(server.RunRequest{Format: server.FormatRunRequest, Plan: p.Plan.ID})
	refused := postAsPerson(f, "/v1/runs", post, "2002")
	got := decodeApplyVerdict(t, refused.body)
	if refused.status != http.StatusConflict || got.Reason != server.ApplyNotDefaultBranch || got.Fix == "" ||
		got.Sentence != read.Plan.ApplyVerdict.Sentence || got.Text() != read.Plan.ApplyBlocked {
		t.Fatalf("refusal %d %+v, plan shows %+v", refused.status, got, read.Plan.ApplyVerdict)
	}
	note := f.waitNote(t, mr, "<!-- writ:plans:"+sha+" -->", "Merge when ready, then follow the post-merge Writ comment.")
	if strings.Contains(note, "writ apply") {
		t.Fatalf("merge request note suggests a CLI apply: %s", note)
	}
}
