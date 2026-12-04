package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/notify"
	"github.com/mr-karan/writ/internal/policy"
)

func TestCommentLeadsWithRemovals(t *testing.T) {
	var plan mask.Plan
	if err := json.Unmarshal([]byte(`{"resource_changes":[
		{"address":"demo.a","change":{"actions":["delete"],"before":{}}},
		{"address":"demo.b","change":{"actions":["create","delete"],"before":{},"replace_paths":[["settings",0,"size"]]}},
		{"address":"demo.c","change":{"actions":["no-op"],"before":{}}},
		{"address":"demo.d","change":{"actions":["create"],"after":{}}}
	]}`), &plan); err != nil {
		t.Fatal(err)
	}
	comment := renderComment(commentView{Stacks: []stackView{{Stack: "demo", Env: "prod", Status: control.Approved, Removals: TofuRemovals(&plan)}}})
	want := "**Destroys 2 of 3 resources.**\n\n- delete `demo.a`\n- replace `demo.b` because of `settings[0].size`"
	summary := strings.Index(comment, "\n#### ")
	if at := strings.Index(comment, want); at < 0 || summary < 0 || at > summary {
		t.Fatalf("destructive changes do not lead the comment:\n%s", comment)
	}
}

func TestCommentCode(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"app", "`app`"},
		{"a`b", "``a`b``"},
		{"``x", "``` ``x ```"},
		{"x\ny\r\tz", "`x y  z`"},
		{"line sep", "`line sep`"},
		{" pad", "`  pad `"},
	} {
		t.Run(tc.in, func(t *testing.T) {
			if got := code(tc.in); got != tc.want {
				t.Errorf("code(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestRenderCommentHostile holds names from a plan to code spans: a stack
// name or an address cannot add a heading, a link, a mention, HTML, or a
// second marker.
func TestRenderCommentHostile(t *testing.T) {
	at := time.Date(2026, 12, 3, 10, 4, 0, 0, time.UTC)
	v := commentView{
		Merged: []stackView{{Stack: "app`\n# Owned", Env: "prod", Status: control.Applied, URL: "https://writ.example.com/ui/plans/p(1)",
			Run: &runView{Status: control.RunApplied, By: "@alice <img src=x>", At: at, URL: "https://writ.example.com/ui/runs/R1"}}},
		Stacks: []stackView{{Stack: "<!-- writ:plans -->", Env: "prod", Status: control.Pending, URL: "https://writ.example.com/ui/plans/p1", Commit: "5d1e9a0c7b2f4e1d8a6c3b9e0f7a2d4c6b8e1f3a",
			Resources: &notify.Resources{Create: 1, Changes: []notify.ResourceChange{{Address: "aws_x.y[\"a``b\"] [link](https://evil.example) @bob #1 | </details>\n## x", Action: "create"}}, More: 6},
			Policy:    "passed with warnings", Warnings: 2}},
		Older: 1,
	}
	want := "### Writ plans\n\n" +
		"**Merged.**\n\n" +
		"- ``app` # Owned`` in `prod`: applied by `@alice <img src=x>` at 2026-12-03 10:04 UTC ([run](https://writ.example.com/ui/runs/R1))\n\n" +
		"#### `<!-- writ:plans -->` in `prod`: waiting for approval. Open the plan below and choose **Approve this plan**.\n\n" +
		"[Plan](https://writ.example.com/ui/plans/p1) of `5d1e9a0c`: 1 to add, 0 to change, 0 to replace, 0 to destroy, 0 to import. Policy passed with warnings. 2 OpenTofu warnings.\n\n" +
		"- create ```aws_x.y[\"a``b\"] [link](https://evil.example) @bob #1 | </details> ## x```\n" +
		"- and 6 more\n\n" +
		"_1 stale plan is hidden: a newer plan of its stack replaced it._\n"
	if got := renderComment(v); got != want {
		t.Errorf("comment\n got %q\nwant %q", got, want)
	}
}

// TestCommentStates holds each state of a plan and its run to words that
// end with what to do next.
func TestCommentStates(t *testing.T) {
	at := time.Date(2026, 12, 3, 10, 4, 0, 0, time.UTC)
	plan, run := "https://writ.example.com/ui/plans/P1", "https://writ.example.com/ui/runs/R1"
	for _, tc := range []struct {
		name       string
		st         stackView
		mr, merged string
	}{
		{"planning", stackView{Status: control.Planning, URL: plan},
			"planning: this comment updates when the plan ends", "planning the merged commit: this comment updates when the plan ends"},
		{"pending", stackView{Status: control.Pending, URL: plan},
			"waiting for approval. Open the plan below and choose **Approve this plan**.", "waiting for approval. Open the [merged plan](" + plan + ") and choose **Approve this plan**. Once approved, choose **Apply this plan**."},
		{"approved", stackView{Status: control.Approved, URL: plan},
			"approved. Merge when ready, then follow the post-merge Writ comment.", "approved. Open the [merged plan](" + plan + ") and choose **Apply this plan**. If the apply window is closed, reload the plan after it opens."},
		{"pending without UI", stackView{ID: "P1", Status: control.Pending},
			"waiting for approval. Run `writ approve --remote P1`.", "waiting for approval. Run `writ approve --remote P1`."},
		{"approved without UI", stackView{ID: "P1", Status: control.Approved},
			"approved. Merge when ready, then follow the post-merge Writ comment.", "approved. Run `writ apply --remote P1`."},
		{"expired with UI", stackView{Status: control.Expired, URL: plan},
			"expired: plans expire after 24h: re-run the writ-plan job of this merge request", "expired. Open the [merged plan](" + plan + ") and choose **Plan again**."},
		{"no changes", stackView{Status: control.NoChanges, URL: plan}, "no changes: nothing to apply", "nothing to apply: [plan](" + plan + ")."},
		{"superseded by a newer plan", stackView{Status: control.Superseded, NewerURL: "https://writ.example.com/ui/plans/P2"},
			"superseded: a newer plan replaced this one: [plan](https://writ.example.com/ui/plans/P2)", "superseded: a newer plan replaced this one: [plan](https://writ.example.com/ui/plans/P2)"},
		{"superseded by a state change", stackView{Status: control.Superseded, Branch: "add-cert"},
			"superseded: the stack's state changed after this plan: re-run the writ-plan job on `add-cert`", "superseded: the stack's state changed after this plan: re-run the writ-plan job on `add-cert`"},
		{"expired", stackView{Status: control.Expired, Branch: "x`y\n@bob"},
			"expired: plans expire after 24h: re-run the writ-plan job on ``x`y @bob``", "expired: plans expire after 24h: re-run the writ-plan job on ``x`y @bob``"},
		{"expired on a pull request's ref", stackView{Status: control.Expired},
			"expired: plans expire after 24h: re-run the writ-plan job of this merge request", "expired: plans expire after 24h: re-run the writ-plan job of this merge request"},
		{"failed", stackView{Status: control.Failed}, "failed: fix the code and push", "failed: fix the code and push"},
		{"refused", stackView{Status: control.RefusedPlan}, "refused: fix the code and push", "refused: fix the code and push"},
		{"refused by policy", stackView{Status: control.RefusedPlan, Policy: "denied"}, "refused by policy: fix the code and push", "refused by policy: fix the code and push"},
		{"rejected", stackView{Status: control.Rejected}, "rejected: fix the code and push", "rejected: fix the code and push"},
		{"applying", stackView{Status: control.Applying, Run: &runView{Status: control.RunApplying, By: "karan", URL: run}},
			"applying, started by `karan`: [run](" + run + ")", "applying, started by `karan`: [run](" + run + ")"},
		{"applied", stackView{Status: control.Applied, Run: &runView{Status: control.RunApplied, By: "karan", At: at, URL: run}},
			"applied by `karan` at 2026-12-03 10:04 UTC ([run](" + run + "))", "applied by `karan` at 2026-12-03 10:04 UTC ([run](" + run + "))"},
		{"apply failed", stackView{Status: control.Failed, Run: &runView{Status: control.RunFailed, By: "karan", At: at, URL: run}},
			"apply failed by `karan` at 2026-12-03 10:04 UTC. Open the [run](" + run + "). For a transient failure, choose **Retry** to create a new plan.",
			"apply failed by `karan` at 2026-12-03 10:04 UTC. Open the [run](" + run + "). For a transient failure, choose **Retry** to create a new plan."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := statusWords(tc.st, 24*time.Hour); got != tc.mr {
				t.Errorf("statusWords\n got %q\nwant %q", got, tc.mr)
			}
			if got := mergedWords(tc.st, 24*time.Hour); got != tc.merged {
				t.Errorf("mergedWords\n got %q\nwant %q", got, tc.merged)
			}
		})
	}
}

func TestPolicyOutcome(t *testing.T) {
	for _, tc := range []struct {
		name    string
		outcome policy.Outcome
		want    string
	}{
		{"pass", policy.Pass, "passed"},
		{"warn", policy.Warn, "passed with warnings"},
		{"deny", policy.Deny, "denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, _ := json.Marshal(policy.Decision{Format: policy.DecisionFormat, Outcome: tc.outcome})
			if got := policyOutcome(doc); got != tc.want {
				t.Errorf("policyOutcome = %q, want %q", got, tc.want)
			}
		})
	}
	if got := policyOutcome(json.RawMessage("null")); got != "" {
		t.Errorf("policyOutcome(null) = %q", got)
	}
}

func TestCompareWords(t *testing.T) {
	doc := func(changes ...string) control.Plan {
		var rcs []string
		for _, c := range changes {
			action, address, _ := strings.Cut(c, " ")
			rcs = append(rcs, `{"address":"`+address+`","mode":"managed","change":{"actions":[`+action+`]}}`)
		}
		return control.Plan{Document: json.RawMessage(`{"format_version":"1.2","resource_changes":[` + strings.Join(rcs, ",") + `]}`)}
	}
	reviewed := doc(`"create" random_pet.p`, `"delete","create" random_id.i`)
	for _, tc := range []struct {
		name   string
		merged control.Plan
		ok     bool
		want   string
	}{
		{"same", doc(`"create" random_pet.p`, `"delete","create" random_id.i`), true, "Same resource addresses and actions as the reviewed plan."},
		{"more", doc(`"create" random_pet.p`, `"create" random_pet.q`, `"delete","create" random_id.i`), true, "Differs: create 2 (was 1)."},
		{"other actions", doc(`"create" random_pet.p`, `"update" random_id.i`), true, "Differs: update 1 (was 0), replace 0 (was 1)."},
		{"other addresses", doc(`"create" random_pet.z`, `"delete","create" random_id.i`), true, "Differs: the same counts, on other addresses."},
		{"none reviewed", doc(), false, "No plan of this stack was reviewed in this merge request."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := compareWords(reviewed, tc.merged, tc.ok); got != tc.want {
				t.Errorf("compareWords = %q, want %q", got, tc.want)
			}
		})
	}
}
