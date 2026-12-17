package server_test

import (
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

// A ready plan is stale when a newer plan of its stack@env or of its own
// merge request replaced it; no other plan is.
func TestPlanStale(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		p    server.PlanInfo
		want bool
	}{
		{"ready and alone", server.PlanInfo{ID: "a", Status: "ready"}, false},
		{"a newer plan of the stack", server.PlanInfo{ID: "a", Status: "ready", NewerPlan: "b"}, true},
		{"superseded by a plan of its merge request", server.PlanInfo{ID: "a", Status: "ready", SupersededBy: "b"}, true},
		{"superseded by itself", server.PlanInfo{ID: "a", Status: "ready", SupersededBy: "a"}, false},
		{"applied with a newer plan", server.PlanInfo{ID: "a", Status: "applied", NewerPlan: "b"}, false},
		{"superseded status", server.PlanInfo{ID: "a", Status: "superseded", SupersededBy: "b"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := server.PlanStale(&c.p); got != c.want {
				t.Errorf("PlanStale = %v, want %v", got, c.want)
			}
		})
	}
}
