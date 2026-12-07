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
