package cli

import (
	"bytes"
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

// printApprovals names the rule that asks for approvals, or says that no
// rule matches when the default asks for one.
func TestPrintApprovals(t *testing.T) {
	commit := server.PlanSourceInfo{Kind: "commit"}
	for _, tc := range []struct {
		name string
		ap   server.PlanApprovals
		want string
	}{
		{"no approval", server.PlanApprovals{Need: 0, Rules: []int{2}}, "It needs no approval. Apply it with: writ apply --remote p1\n"},
		{"a rule", server.PlanApprovals{Need: 2, Rules: []int{1, 3}}, "It needs 2 approvals from someone other than its author (rule 1, 3). Approve it with: writ approve --remote p1\n"},
		{"no rule matches", server.PlanApprovals{Need: 1, Rules: []int{}}, "No approval rule matches it, so it needs 1 approval from someone other than its author. Approve it with: writ approve --remote p1\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			printApprovals(&out, &server.PlanInfo{ID: "p1", Status: "pending", Source: commit, Approvals: tc.ap})
			if out.String() != tc.want {
				t.Fatalf("printed %q, want %q", out.String(), tc.want)
			}
		})
	}
}
