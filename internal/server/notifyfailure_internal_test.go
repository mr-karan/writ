package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/notify"
)

func TestFailureNotificationDetails(t *testing.T) {
	t.Parallel()
	const base = "https://writ.example.com"
	events := make(chan notify.Event, 1)
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ev notify.Event
		if err := json.NewDecoder(r.Body).Decode(&ev); err != nil {
			t.Error(err)
		}
		events <- ev
	}))
	defer h.Close()

	dispatcher := notify.New(notify.Options{Targets: []notify.Target{
		{Kind: notify.KindWebhook, URL: h.URL, Events: []notify.EventKind{notify.EventPlanFailed}},
	}})
	defer dispatcher.Close()
	s := Server{cfg: &Config{URL: base, UI: true}, notifier: dispatcher, now: time.Now}

	for _, tc := range []struct {
		name, doc, reason, fix string
		policy                 string
	}{
		{
			name: "OpenTofu",
			doc: `{"diagnostics":[
				{"severity":"error","class":"tofu-error","message":"tofu plan exited with code 1"},
				{"severity":"warning","class":"tofu-error","message":"Provider warning"},
				{"severity":"error","class":"tofu-error","message":"main.tf:2:1: Unsupported argument\nCheck its spelling","fix":{"message":"writ plan --remote --default-branch"}}
			]}`,
			reason: "main.tf:2:1: Unsupported argument Check its spelling", fix: "writ plan --remote --default-branch",
		},
		{
			name:   "denied",
			doc:    `{"diagnostics":[{"severity":"error","class":"denied","message":"The plan grant does not cover network@prod"}]}`,
			reason: "The plan grant does not cover network@prod", fix: "Check the grants for this stack and environment.",
		},
		{
			name: "policy", doc: `{}`,
			policy: `{"outcome":"deny","results":[{"outcome":"deny","level":"mandatory","set":"storage","message":"Enable encryption on the bucket"}]}`,
			reason: "deny: [storage] Enable encryption on the bucket", fix: "Review the policy results and update the change.",
		},
		{
			name:   "truncated",
			doc:    `{"diagnostics":[{"severity":"error","class":"usage","message":"` + strings.Repeat("é", 320) + `"}]}`,
			reason: strings.Repeat("é", 299) + "…",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := control.Plan{ID: "PLAN1234", Stack: "network", Env: "prod"}
			link := base + "/ui/plans/" + plan.ID
			s.notifyPlan(plan.ID, plan.Env, plan.Stack, control.PlanResult{Status: control.RefusedPlan, Document: json.RawMessage(tc.doc), Policy: json.RawMessage(tc.policy)}, &principal{}, true, nil)
			select {
			case ev := <-events:
				if ev.Reason != tc.reason || ev.Fix != tc.fix || ev.URL != link {
					t.Errorf("reason %q, fix %q, link %q; want %q, %q, %q", ev.Reason, ev.Fix, ev.URL, tc.reason, tc.fix, link)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no failure notification")
			}
		})
	}
}
