package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/policy"
)

// labelPlan is a plan of stack in prod with status and one resource
// change for each of actions, an action list such as "create" or
// "delete,create", or "import" for a no-op import.
func labelPlan(t *testing.T, stack string, status control.PlanStatus, actions ...string) control.Plan {
	t.Helper()
	var changes []string
	for i, a := range actions {
		change := `{"actions":["` + strings.ReplaceAll(a, ",", `","`) + `"],"before":{},"after":{}}`
		if a == "import" {
			change = `{"actions":["no-op"],"before":{},"after":{},"importing":{"id":"x"}}`
		}
		changes = append(changes, `{"address":"random_pet.p`+string(rune('a'+i))+`","change":`+change+`}`)
	}
	doc := json.RawMessage(`{"format_version":"1.2","resource_changes":[` + strings.Join(changes, ",") + `]}`)
	if planResources(doc) == nil {
		t.Fatalf("planResources cannot read %s", doc)
	}
	return control.Plan{Stack: stack, Env: "prod", Status: status, Tofu: &control.TofuPlan{}, Document: doc}
}

func decision(t *testing.T, outcome policy.Outcome, level policy.Level) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(policy.Decision{Format: policy.DecisionFormat, Point: policy.PlanPoint, Outcome: outcome,
		Results: []policy.Result{{Set: "s", Level: level, Rule: "r", Outcome: outcome, Message: "m"}}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func labelNames(ls []forge.Label) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Name)
	}
	return out
}

// TestMergeRequestLabels sums up each stack's newest plan of one commit
// as labels.
func TestMergeRequestLabels(t *testing.T) {
	t.Parallel()
	with := func(p control.Plan, edit func(*control.Plan)) control.Plan {
		edit(&p)
		return p
	}
	failed := control.Plan{Stack: "app", Env: "prod", Status: control.Failed}
	for _, tc := range []struct {
		name  string
		plans func(t *testing.T) []control.Plan
		want  []string
	}{
		{"no changes", func(t *testing.T) []control.Plan {
			return []control.Plan{labelPlan(t, "app", control.NoChanges), labelPlan(t, "db", control.NoChanges)}
		}, []string{"writ: no-changes"}},
		{"create", func(t *testing.T) []control.Plan {
			return []control.Plan{labelPlan(t, "app", control.Preview, "create")}
		}, []string{"writ: changes"}},
		{"update", func(t *testing.T) []control.Plan {
			return []control.Plan{labelPlan(t, "app", control.Preview, "update")}
		}, []string{"writ: changes"}},
		{"a replace destroys", func(t *testing.T) []control.Plan {
			return []control.Plan{labelPlan(t, "app", control.Preview, "delete,create")}
		}, []string{"writ: changes", "writ: destroy"}},
		{"create before destroy", func(t *testing.T) []control.Plan {
			return []control.Plan{labelPlan(t, "app", control.Preview, "create,delete")}
		}, []string{"writ: changes", "writ: destroy"}},
		{"delete only", func(t *testing.T) []control.Plan {
			return []control.Plan{labelPlan(t, "app", control.Preview, "delete")}
		}, []string{"writ: destroy"}},
		{"forget only", func(t *testing.T) []control.Plan {
			return []control.Plan{labelPlan(t, "app", control.Preview, "forget")}
		}, []string{"writ: forget"}},
		{"forget beside a delete", func(t *testing.T) []control.Plan {
			return []control.Plan{labelPlan(t, "app", control.Preview, "forget", "delete")}
		}, []string{"writ: destroy", "writ: forget"}},
		{"import only", func(t *testing.T) []control.Plan {
			return []control.Plan{labelPlan(t, "app", control.Preview, "import")}
		}, []string{"writ: import"}},
		{"data loss", func(t *testing.T) []control.Plan {
			return []control.Plan{with(labelPlan(t, "app", control.Preview, "delete"), func(p *control.Plan) {
				p.Risks = []string{authz.RiskDelete, authz.RiskDataLoss}
			})}
		}, []string{"writ: destroy", "writ: data-loss"}},
		{"a mandatory deny", func(t *testing.T) []control.Plan {
			return []control.Plan{with(labelPlan(t, "app", control.RefusedPlan, "create"), func(p *control.Plan) {
				p.Policy = decision(t, policy.Deny, policy.Mandatory)
			})}
		}, []string{"writ: changes", "writ: policy-denied"}},
		{"an overridable deny", func(t *testing.T) []control.Plan {
			return []control.Plan{with(labelPlan(t, "app", control.RefusedPlan, "update"), func(p *control.Plan) {
				p.Policy = decision(t, policy.Deny, policy.Overridable)
			})}
		}, []string{"writ: changes", "writ: policy-denied"}},
		{"a policy warning", func(t *testing.T) []control.Plan {
			return []control.Plan{with(labelPlan(t, "app", control.Preview, "create"), func(p *control.Plan) {
				p.Policy = decision(t, policy.Warn, policy.Advisory)
			})}
		}, []string{"writ: changes"}},
		{"a failed plan", func(t *testing.T) []control.Plan {
			return []control.Plan{failed}
		}, []string{"writ: plan-failed"}},
		{"a plan OpenTofu refused", func(t *testing.T) []control.Plan {
			return []control.Plan{{Stack: "app", Env: "prod", Status: control.RefusedPlan}}
		}, []string{"writ: plan-failed"}},
		{"every label across stacks", func(t *testing.T) []control.Plan {
			return []control.Plan{
				labelPlan(t, "network", control.Preview, "create", "import"),
				labelPlan(t, "legacy", control.Preview, "forget"),
				with(labelPlan(t, "db", control.RefusedPlan, "delete"), func(p *control.Plan) {
					p.Risks, p.Policy = []string{authz.RiskDataLoss}, decision(t, policy.Deny, policy.Mandatory)
				}),
				with(failed, func(p *control.Plan) { p.Stack = "dns" }),
				labelPlan(t, "app", control.NoChanges),
			}
		}, []string{"writ: changes", "writ: import", "writ: destroy", "writ: forget", "writ: data-loss", "writ: policy-denied", "writ: plan-failed"}},
		{"one stack in two envs", func(t *testing.T) []control.Plan {
			return []control.Plan{
				labelPlan(t, "app", control.NoChanges),
				with(labelPlan(t, "app", control.Preview, "create"), func(p *control.Plan) { p.Env = "staging" }),
			}
		}, []string{"writ: changes"}},
		// Plans are newest first: an older plan of a stack@env no longer
		// counts.
		{"a newer plan replaces an older one", func(t *testing.T) []control.Plan {
			return []control.Plan{labelPlan(t, "app", control.NoChanges), labelPlan(t, "app", control.Preview, "delete"), failed}
		}, []string{"writ: no-changes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := mrLabels(tc.plans(t))
			if !ok || !slices.Equal(labelNames(got), tc.want) {
				t.Fatalf("labels %q, %v; want %q", labelNames(got), ok, tc.want)
			}
			for _, l := range got {
				if !strings.HasPrefix(l.Name, labelPrefix) || len(l.Color) != 6 || l.Description == "" || len(l.Description) > 100 {
					t.Errorf("label %+v needs the prefix, a color of six hex digits, and a description of at most 100 bytes", l)
				}
			}
		})
	}

	t.Run("a stack still planning", func(t *testing.T) {
		plans := []control.Plan{labelPlan(t, "app", control.Preview, "create"), {Stack: "db", Env: "prod", Status: control.Planning}}
		if got, ok := mrLabels(plans); ok {
			t.Fatalf("labels %q while a stack plans", labelNames(got))
		}
	})
	t.Run("no plan", func(t *testing.T) {
		if got, ok := mrLabels(nil); ok {
			t.Fatalf("labels %q of no plan", labelNames(got))
		}
	})
}

// TestMergeRequestLabelColors keeps each label's color its own, so a
// reviewer tells the labels apart at a glance.
func TestMergeRequestLabelColors(t *testing.T) {
	t.Parallel()
	seen := map[string]string{}
	for _, l := range mrLabelOrder {
		if other, ok := seen[l.Color]; ok {
			t.Errorf("labels %q and %q share the color %s", other, l.Name, l.Color)
		}
		seen[l.Color] = l.Name
	}
}
