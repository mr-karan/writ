package cli

import (
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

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

// A preview never says how to apply, whatever stops the viewer applying.
func TestShowPreviewPlanNextStep(t *testing.T) {
	const want = "Merge the change, then apply the default-branch plan."
	for _, tc := range []struct {
		name    string
		verdict *server.ApplyVerdict
	}{
		{"no verdict", nil},
		{"not default branch", &server.ApplyVerdict{Reason: server.ApplyNotDefaultBranch, Fix: want}},
		{"CI job", &server.ApplyVerdict{Reason: server.ApplyPersonRequired, Fix: "Remove the CI apply job."}},
		{"no grant", &server.ApplyVerdict{Reason: server.ApplyNoGrant, Fix: "Ask an administrator to check your apply grants."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			printPlanLine(&out, &server.PlanInfo{ID: "plan-id", Status: server.PlanPreview, ApplyVerdict: tc.verdict})
			text := out.String()
			if !strings.Contains(text, want) || strings.Contains(text, "CI apply job") || strings.Contains(text, "grants") {
				t.Fatalf("preview output: %s", text)
			}
		})
	}
}
