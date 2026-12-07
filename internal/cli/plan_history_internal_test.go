package cli

import (
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

func TestShowPastPlanReview(t *testing.T) {
	var out strings.Builder
	printPlanLine(&out, &server.PlanInfo{
		ID: "plan", Status: server.PlanRejected,
		History:           []server.PlanEvent{{To: server.PlanRejected, By: "Carol", Reason: "Keep the database"}},
		RecordedApprovals: []server.RecordedApproval{{Person: "gitlab/user/2002", Display: "Bob", At: "2026-12-07T10:00:00Z"}},
	})
	for _, want := range []string{"Rejected by Carol: Keep the database", "Past approval by Bob on 2026-12-07T10:00:00Z."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("plan output lacks %q: %s", want, out.String())
		}
	}
}

func TestShowReadyPlanNextStep(t *testing.T) {
	for _, tc := range []struct {
		name    string
		verdict server.ApplyVerdict
		want    string
	}{
		{"default branch", server.ApplyVerdict{}, "writ apply --remote plan-id"},
		{"preview", server.ApplyVerdict{Reason: server.ApplyNotDefaultBranch, Fix: "Merge the change, then apply the default-branch plan."},
			"Merge the change, then apply the default-branch plan."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			printPlanLine(&out, &server.PlanInfo{ID: "plan-id", Status: server.PlanReady, ApplyVerdict: &tc.verdict})
			text := out.String()
			if !strings.Contains(text, tc.want) || tc.verdict.Reason != "" && strings.Contains(text, "writ apply --remote plan-id") {
				t.Fatalf("plan output: %s", text)
			}
		})
	}
}
