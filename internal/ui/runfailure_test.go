package ui

import (
	"testing"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

func TestFailedRunProgress(t *testing.T) {
	t.Parallel()
	plan := &mask.Plan{ResourceChanges: []mask.ResourceChange{
		{Address: "demo.done", Change: mask.Change{Actions: []string{"create"}}},
		{Address: "demo.replaced", Change: mask.Change{Actions: []string{"delete", "create"}}},
		{Address: "demo.waiting", Change: mask.Change{Actions: []string{"update"}}},
		{Address: "demo.unchanged", Change: mask.Change{Actions: []string{"no-op"}}},
	}}
	doc := &server.TofuApply{Events: []server.TofuApplyEvent{}}
	outcomes := []tofuRunResource{
		{Addr: "demo.done", Action: "create", Outcome: "complete"},
		{Addr: "demo.replaced", Action: "delete", Outcome: "complete"},
	}
	got := failedRun(plan, doc, outcomes)
	if want := (runProgress{Done: 1, Failed: 1, NotStarted: 1}); got.Progress == nil || *got.Progress != want {
		t.Fatalf("progress = %+v, want %+v", got.Progress, want)
	}
}

func TestExplainRunFailure(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, message, cause, action, resource string
	}{
		{"permission", "AccessDenied: not authorized to perform: demo:CreateEdge on resource: arn:demo:edge:shared", "The apply was denied an IAM permission", "demo:CreateEdge", "arn:demo:edge:shared"},
		{"dependency", "DependencyViolation: the edge is attached", "A dependency blocked the change", "", ""},
		{"duplicate", "The edge already exists", "The resource already exists", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := explainRunFailure([]server.Diagnostic{{Severity: "error", Class: "usage", Message: "tofu apply exited with code 1"},
				{Severity: "error", Class: "usage", Message: tc.message}})
			if got.Cause != tc.cause || got.Action != tc.action || got.Resource != tc.resource {
				t.Fatalf("failure = %+v", got)
			}
		})
	}
}
