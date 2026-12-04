package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/tofu"
)

func destructivePlan(typ string, actions ...string) func() (tofu.Plan, error) {
	encoded, _ := json.Marshal(actions)
	resources := fmt.Sprintf(`[{"address":%q,"mode":"managed","type":%q,"name":"example","change":{"actions":%s}}]`, typ+".example", typ, encoded)
	return tofuPlanJSONOf(resources, "{}", "[]")
}

func TestDataLossRisk(t *testing.T) {
	for _, tc := range []struct {
		name, typ, config string
		actions           []string
		risks             []string
	}{
		{"database delete", "aws_db_instance", "", []string{"delete"}, []string{authz.RiskDelete, authz.RiskDataLoss}},
		{"cache replacement", "aws_elasticache_cluster", "", []string{"delete", "create"}, []string{authz.RiskReplace, authz.RiskDataLoss}},
		{"volume replacement", "nomad_csi_volume", "", []string{"create", "delete"}, []string{authz.RiskReplace, authz.RiskDataLoss}},
		{"forget and create", "aws_s3_bucket", "", []string{"forget", "create"}, []string{authz.RiskReplace}},
		{"non-storage delete", "random_pet", "", []string{"delete"}, []string{authz.RiskDelete}},
		{"storage update", "aws_ebs_volume", "", []string{"update"}, []string{authz.RiskUpdate}},
		{"custom prefix", "custom_store_db", `data_loss_types = ["custom_store_*"]`, []string{"delete"}, []string{authz.RiskDelete, authz.RiskDataLoss}},
		{"explicit empty", "aws_db_instance", `data_loss_types = []`, []string{"delete"}, []string{authz.RiskDelete}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := tofuFixtureEdit(t, &fakeTofu{plan: destructivePlan(tc.typ, tc.actions...)}, uidLines(t), withForge(t, tc.config))
			f.addInfra()
			p := f.mrPlan(f.gitlab.Commit(4242, "topic", changed("# edited\n")), "topic", "network", "41")
			if !slices.Equal(p.Plan.Risks, tc.risks) {
				t.Fatalf("risks = %v, want %v", p.Plan.Risks, tc.risks)
			}
			if got, want := strings.Contains(p.Text, "Risk: data-loss."), slices.Contains(tc.risks, authz.RiskDataLoss); got != want {
				t.Fatalf("data-loss line present = %t, want %t in %s", got, want, p.Text)
			}
		})
	}
}

func TestDataLossRiskControlsApply(t *testing.T) {
	f := tofuFixtureEdit(t, &fakeTofu{plan: destructivePlan("aws_rds_cluster", "delete")}, uidLines(t), withForge(t, `
approval {
  stacks = ["network"]
  envs = ["prod"]
  risks = ["data-loss"]
  need = 2
}

grant {
  teams = ["reviewers"]
  stacks = ["network"]
  envs = ["prod"]
  can = ["apply"]
  risks = ["delete"]
}
`))
	f.addInfra()
	p := f.mrPlan(f.gitlab.Commit(4242, "topic", changed("# edited\n")), "topic", "network", "41")
	if p.Plan.Status != server.PlanPending || p.Plan.Approvals.Need != 2 {
		t.Fatalf("plan status = %s with %d approvals needed", p.Plan.Status, p.Plan.Approvals.Need)
	}
	body, _ := io.ReadAll(runRequest(map[string]any{"plan": p.Plan.ID}))
	r := postAsPerson(f, "/v1/runs", body, "2002")
	if r.status != http.StatusForbidden || !strings.Contains(string(r.body), "data-loss") {
		t.Fatalf("apply without data-loss grant: %d %s", r.status, r.body)
	}
	rows, _ := f.auditAll(f.token(nil), url.Values{"plan": {p.Plan.ID}, "op": {"apply"}})
	if len(rows) != 1 || rows[0].Reason != "no grant gives the data-loss risk" || !rows[0].ReasonWithheld {
		t.Errorf("apply refusal as the CI reader sees it: %+v", rows)
	}
}

func TestWriteBackDataLossRisk(t *testing.T) {
	f := writeBackFixture(t, &fakeTofu{plan: destructivePlan("aws_dynamodb_table", "delete")}, true, "")
	_, branch := f.mrPlanOf("topic", "remove storage", 42)
	f.waitNote(t, 42, "Risk: `data-loss`.")
	head := f.commitNote("main", "remove storage")
	f.gitlab.Merge(4242, 42, head, branch)
	p := f.planAt(head, "main", 0)
	f.waitNote(t, 42, "[merged plan]("+f.cfg.URL+"/ui/plans/"+p.Plan.ID+")", "Risk: `data-loss`.")
	run := f.tofuRun(bob(f, mainPipeline), map[string]any{"plan": p.Plan.ID})
	if run.Run.Status != server.RunApplied {
		t.Fatalf("apply with data-loss grant: %+v; %s", run.Run, run.Text)
	}
}
