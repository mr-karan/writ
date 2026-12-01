package server_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

// A plan with changes that no approval rule matches needs one approval
// from someone other than its author. A rule with need = 0 that matches
// it needs none, unless another matching rule needs more.
func TestUnmatchedApprovals(t *testing.T) {
	rule := func(stacks string, need int) string {
		return fmt.Sprintf("approval {\n  stacks = [%s]\n  envs = [\"prod\"]\n  risks = [\"create\", \"update\", \"replace\", \"delete\", \"data-loss\"]\n  need = %d\n}\n", stacks, need)
	}
	for _, tc := range []struct {
		name      string
		rules     string
		need      int
		wantRules []int
		status    string
	}{
		{"no rule matches", rule(`"platform"`, 2), 1, []int{}, "pending"},
		{"a rule with need 0", rule(`"network"`, 0), 0, []int{1}, "approved"},
		{"need 0 and need 2", rule(`"**"`, 0) + rule(`"network"`, 2), 2, []int{1, 2}, "pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := planFixture(t, withApprovals(t, func(text string) string {
				return strings.Replace(text, `approval {
  stacks = ["*"]
  envs = ["prod"]
  risks = ["create", "update", "replace", "delete", "data-loss"]
  need = 1
}`, tc.rules, 1)
			}), func(o *server.Options) { o.Config.Policy.Unmatched = server.DefaultUnmatchedNeed })
			f.addInfra()
			p := f.mrPlan(f.gitlab.Commit(4242, "mr", changed("resource \"random_pet\" \"pet2\" {}\n")), "mr", "network", "400")
			if p.Plan.Status != tc.status || p.Plan.Approvals.Need != tc.need || !slices.Equal(p.Plan.Approvals.Rules, tc.wantRules) {
				t.Fatalf("plan %s, need %d, rules %v; want %s, %d, %v", p.Plan.Status, p.Plan.Approvals.Need, p.Plan.Approvals.Rules, tc.status, tc.need, tc.wantRules)
			}
			if tc.need != 1 {
				return
			}
			// Its author may not approve it; a maintainer's approval is
			// the one it needs.
			if r := f.do("POST", "/v1/plans/"+p.Plan.ID+"/approvals", f.token(map[string]any{"pipeline_id": "400", "user_access_level": "maintainer"}), nil); r.status != http.StatusForbidden {
				t.Fatalf("the author's approval: %d %s", r.status, r.body)
			}
			if r := f.do("POST", "/v1/plans/"+p.Plan.ID+"/approvals", bob(f, map[string]any{"pipeline_id": "400"}), nil); r.status != http.StatusOK || !strings.Contains(string(r.body), `"status":"approved"`) {
				t.Fatalf("bob's approval: %d %s", r.status, r.body)
			}
		})
	}
}
