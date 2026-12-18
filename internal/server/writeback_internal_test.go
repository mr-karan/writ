package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/notify"
	"github.com/mr-karan/writ/internal/policy"
)

func TestCommentLeadsWithRemovals(t *testing.T) {
	t.Parallel()
	var plan mask.Plan
	if err := json.Unmarshal([]byte(`{"resource_changes":[
		{"address":"demo.a","change":{"actions":["delete"],"before":{}}},
		{"address":"demo.b","change":{"actions":["create","delete"],"before":{},"replace_paths":[["settings",0,"size"]]}},
		{"address":"demo.c","change":{"actions":["no-op"],"before":{}}},
		{"address":"demo.d","change":{"actions":["create"],"after":{}}}
	]}`), &plan); err != nil {
		t.Fatal(err)
	}
	comment := renderComment(commentView{Stacks: []stackView{{Stack: "demo", Env: "prod", Status: control.Ready, Removals: TofuRemovals(&plan)}}})
	want := "**Destroys 2 of 3 resources.**\n\n- delete `demo.a`\n- replace `demo.b` because of `settings[0].size`"
	summary := strings.Index(comment, "\n#### ")
	if at := strings.Index(comment, want); at < 0 || summary < 0 || at > summary {
		t.Fatalf("destructive changes do not lead the comment:\n%s", comment)
	}
}

func TestCommentCode(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	at := time.Date(2026, 12, 3, 10, 4, 0, 0, time.UTC)
	v := commentView{
		AfterMerge: true,
		Merged: []stackView{{Stack: "app`\n# Owned", Env: "prod", Status: control.Applied, URL: "https://writ.example.com/ui/plans/p(1)",
			Run: &runView{Status: control.RunApplied, By: "@alice <img src=x>", At: at, URL: "https://writ.example.com/ui/runs/R1"}}},
		Stacks: []stackView{{Stack: "<!-- writ:plans -->", Env: "prod", Status: control.Ready, Verdict: ApplyVerdict{Reason: ApplyNotDefaultBranch}, URL: "https://writ.example.com/ui/plans/p1", Commit: "5d1e9a0c7b2f4e1d8a6c3b9e0f7a2d4c6b8e1f3a",
			Resources: &notify.Resources{Create: 1, Changes: []notify.ResourceChange{{Address: "aws_x.y[\"a``b\"] [link](https://evil.example) @bob #1 | </details>\n## x", Action: "create"}}, More: 6},
			Policy:    "passed with warnings", Warnings: 2}},
		Older: 1,
	}
	want := "### Writ plans\n\n" +
		"**Merged.**\n\n" +
		"- ``app` # Owned`` in `prod`: applied by `@alice <img src=x>` at 2026-12-03 10:04 UTC ([run](https://writ.example.com/ui/runs/R1))\n\n" +
		"#### `<!-- writ:plans -->` in `prod`: Preview only. Merge on the Git host, then apply the default-branch plan.\n\n" +
		"[Plan](https://writ.example.com/ui/plans/p1) of `5d1e9a0c`: 1 to add, 0 to change, 0 to replace, 0 to destroy, 0 to import. Policy passed with warnings. 2 OpenTofu warnings.\n\n" +
		"- create ```aws_x.y[\"a``b\"] [link](https://evil.example) @bob #1 | </details> ## x```\n" +
		"- and 6 more\n\n" +
		"_1 stale plan is hidden: a newer plan of its stack replaced it._\n"
	if got := renderComment(v); got != want {
		t.Errorf("comment\n got %q\nwant %q", got, want)
	}
}

// TestCommentCountsForget keeps a plan that only forgets from reading as
// one that does nothing.
func TestCommentCountsForget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		r    notify.Resources
		want string
	}{
		{"nothing forgotten", notify.Resources{Create: 1}, "1 to add, 0 to change, 0 to replace, 0 to destroy, 0 to import."},
		{"only one forgotten", notify.Resources{Forget: 1}, "0 to add, 0 to change, 0 to replace, 0 to destroy, 0 to import, 1 to forget (leaves the state, not destroyed)."},
		{"some forgotten", notify.Resources{Update: 2, Forget: 3}, "0 to add, 2 to change, 0 to replace, 0 to destroy, 0 to import, 3 to forget (leave the state, not destroyed)."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := renderComment(commentView{Stacks: []stackView{{Stack: "app", Env: "prod", Status: control.Ready, Resources: &tc.r}}})
			if !strings.Contains(got, "Plan: "+tc.want) {
				t.Errorf("comment %q lacks %q", got, tc.want)
			}
		})
	}
}

// TestCommentGroupsUnchangedStacks keeps the stacks a change reached and
// left alone on one line, and a plan with more to say in its own entry.
func TestCommentGroupsUnchangedStacks(t *testing.T) {
	t.Parallel()
	same := func(stack string) stackView {
		return stackView{Stack: stack, Env: "prod", Status: control.NoChanges, URL: "https://writ.example.com/ui/plans/" + stack, Policy: policyPassed, Resources: &notify.Resources{}}
	}
	warned, differs, gate := same("warned"), same("differs"), same("gate")
	warned.Policy, differs.Compare, gate.SkippedGate = "passed with warnings", "Differs: create 0 (was 1).", true
	reviewed := same("reviewed")
	reviewed.Compare = sameAsReviewed
	changed := same("changed")
	changed.Status = control.Ready

	rest, unchanged := splitUnchanged([]stackView{same("one"), changed, warned, differs, gate, reviewed})
	var names []string
	for _, v := range rest {
		names = append(names, v.Stack)
	}
	if want := []string{"changed", "warned", "differs", "gate"}; !slices.Equal(names, want) {
		t.Errorf("stacks with their own entry %v, want %v", names, want)
	}
	const line = "**No changes in 2 stacks:** `one` in `prod` ([plan](https://writ.example.com/ui/plans/one)), `reviewed` in `prod` ([plan](https://writ.example.com/ui/plans/reviewed)).\n"
	if got := renderComment(commentView{Unchanged: unchanged}); got != "### Writ plans\n\n"+line {
		t.Errorf("reviewed commit: %q", got)
	}
	if got := renderComment(commentView{AfterMerge: true, Unchanged: unchanged}); got != "### Writ plans\n\n**Merged.**\n\n"+line {
		t.Errorf("merge commit: %q", got)
	}

	many := slices.Repeat([]stackView{{Stack: "web`\n# x", Env: "prod"}}, maxCommentStacks+2)
	if got := unchangedWords(many); !strings.HasPrefix(got, "**No changes in 22 stacks:** ``web` # x`` in `prod`, ") || !strings.HasSuffix(got, ", and 2 more.") {
		t.Errorf("many stacks: %q", got)
	}
}

// TestCommentStates holds each state of a plan and its run to words that
// end with what to do next.
func TestCommentStates(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 3, 10, 4, 0, 0, time.UTC)
	plan, run := "https://writ.example.com/ui/plans/P1", "https://writ.example.com/ui/runs/R1"
	for _, tc := range []struct {
		name       string
		st         stackView
		mr, merged string
	}{
		{"planning", stackView{Status: control.Planning, URL: plan},
			"planning: this comment updates when the plan ends", "planning the merged commit: this comment updates when the plan ends"},
		{"ready", stackView{Status: control.Ready, URL: plan},
			"Preview only. Merge on the Git host, then apply the default-branch plan.", "Ready to apply. Open the [merged plan](" + plan + ") and choose **Apply this plan**."},
		{"ready without UI", stackView{Status: control.Ready, ID: "plan-id"},
			"Preview only. Merge on the Git host, then apply the default-branch plan.", "Ready to apply. Run `writ apply --remote plan-id`."},
		{"expired", stackView{Status: control.Expired, URL: plan, Verdict: planStatusVerdict(control.Plan{Status: control.Expired}).ApplyVerdict},
			"This plan expired. Plan again.", "This plan expired. Plan again."},
		{"superseded by a newer plan", stackView{Status: control.Superseded, NewerURL: "https://writ.example.com/ui/plans/P2", Verdict: conflictVerdict(control.Plan{}, control.ApplyConflict{Newer: "P2"}).ApplyVerdict},
			"A newer plan replaced this one. [Open the newer plan](https://writ.example.com/ui/plans/P2).",
			"A newer plan replaced this one. [Open the newer plan](https://writ.example.com/ui/plans/P2)."},
		{"applying", stackView{Status: control.Applying, Run: &runView{Status: control.RunApplying, By: "karan", URL: run}},
			"applying, started by `karan`: [run](" + run + ")", "applying, started by `karan`: [run](" + run + ")"},
		{"applied", stackView{Status: control.Applied, Run: &runView{Status: control.RunApplied, By: "karan", At: at, URL: run}},
			"applied by `karan` at 2026-12-03 10:04 UTC ([run](" + run + "))", "applied by `karan` at 2026-12-03 10:04 UTC ([run](" + run + "))"},
		{"apply failed", stackView{Status: control.Failed, Run: &runView{Status: control.RunFailed, By: "karan", At: at, URL: run}},
			"apply failed by `karan` at 2026-12-03 10:04 UTC. Open the [run](" + run + "). For a transient failure, choose **Retry** to create a new plan.",
			"apply failed by `karan` at 2026-12-03 10:04 UTC. Open the [run](" + run + "). For a transient failure, choose **Retry** to create a new plan."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := statusWords(tc.st); got != tc.mr {
				t.Errorf("statusWords\n got %q\nwant %q", got, tc.mr)
			}
			if got := mergedWords(tc.st); got != tc.merged {
				t.Errorf("mergedWords\n got %q\nwant %q", got, tc.merged)
			}
		})
	}
}

func TestPolicyOutcome(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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

func TestCommentMergeRequestLinkAndCut(t *testing.T) {
	t.Parallel()
	url := "https://writ.example.com/ui/repos/infra/merge-requests/42"
	gl := renderComment(commentView{
		Stacks: []stackView{{Stack: "app", Env: "prod", Status: control.Preview}},
		MRURL:  url,
	})
	if want := "[All plans of this merge request](" + url + ")"; !strings.Contains(gl, want) {
		t.Errorf("GitLab comment lacks %q:\n%s", want, gl)
	}
	gh := renderComment(commentView{
		Stacks:      []stackView{{Stack: "web/app", Env: "prod", Status: control.Preview}},
		MRURL:       "https://writ.example.com/ui/repos/web/merge-requests/7",
		PullRequest: true,
	})
	if want := "[All plans of this pull request](https://writ.example.com/ui/repos/web/merge-requests/7)"; !strings.Contains(gh, want) {
		t.Errorf("GitHub comment lacks %q:\n%s", want, gh)
	}

	// Cutting an oversized comment must keep the marker, fit within the byte
	// limit, stay valid UTF-8, and keep the merge request link intact.
	marker := "<!-- writ:plans:0123456789abcdef0123456789abcdef01234567 -->"
	footer := "[All plans of this merge request](" + url + ")"
	bigBody := "### Writ plans\n\n" + strings.Repeat("- create `aws_s3_bucket.example_é`\n", 500) + "\n" + footer + "\n"
	for _, limit := range []int{400, 1000, 5000} {
		got := fitComment(marker, bigBody, footer, limit)
		if len(got) > limit {
			t.Errorf("limit %d: got %d bytes", limit, len(got))
		}
		if !strings.HasPrefix(got, marker+"\n") {
			t.Errorf("limit %d: missing marker prefix", limit)
		}
		if !strings.Contains(got, footer) {
			t.Errorf("limit %d: link did not survive the cut:\n%s", limit, got)
		}
		if !strings.Contains(got, "_Comment truncated._") {
			t.Errorf("limit %d: missing truncation note:\n%s", limit, got)
		}
		if strings.Count(got, footer) != 1 {
			t.Errorf("limit %d: link appeared %d times, want 1", limit, strings.Count(got, footer))
		}
	}
}

// TestPlanStatusSentences holds each status that no other verdict covers
// to a sentence that says why the plan can't apply, ending with a period.
func TestPlanStatusSentences(t *testing.T) {
	t.Parallel()
	for status, want := range map[control.PlanStatus]string{
		control.Planning:    "Writ is still creating this plan.",
		control.Applying:    "This plan is being applied.",
		control.Applied:     "This plan is already applied.",
		control.RefusedPlan: "OpenTofu couldn't complete this plan.",
		control.Failed:      "This plan failed.",
		control.Rejected:    "This plan was rejected.",
		control.NoChanges:   "This plan changes nothing.",
		control.Expired:     "This plan expired. Plan again.",
	} {
		t.Run(string(status), func(t *testing.T) {
			if got := planStatusVerdict(control.Plan{Status: status}).Text(); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// TestCommentMergedJoinsSentences keeps a verdict and the comparison with
// the reviewed plan two sentences on a merged plan's line.
func TestCommentMergedJoinsSentences(t *testing.T) {
	t.Parallel()
	m := stackView{Stack: "app", Env: "prod", Status: control.NoChanges, Verdict: planStatusVerdict(control.Plan{Status: control.NoChanges}).ApplyVerdict,
		Compare: compareWords(control.Plan{}, control.Plan{}, false)}
	want := "- `app` in `prod`: This plan changes nothing. No plan of this stack was reviewed in this merge request.\n"
	if got := renderComment(commentView{AfterMerge: true, Merged: []stackView{m}}); !strings.Contains(got, want) {
		t.Errorf("comment\n%s\nlacks %q", got, want)
	}
}

// TestPlanFailure holds a failed plan's comment to the first error that
// says why, past the line that says how the step ended, and to the
// warning of a withheld preview, which no other plan shows.
func TestPlanFailure(t *testing.T) {
	t.Parallel()
	refusal := func(diags ...Diagnostic) json.RawMessage {
		b, _ := json.Marshal(refusal{Format: "writ.plan.json/v2", Diagnostics: diags})
		return b
	}
	step := Diagnostic{"error", "tofu-error", "tofu plan exited with code 1"}
	missing := Diagnostic{"error", "tofu-error", "providers.tf:2:20: Missing required argument"}
	withheld := withheldDiagnostic("prod", false, true, false)
	legacyWithheld := Diagnostic{"warning", "usage", "env prod sets preview_provider_env = false, so this preview ran with -refresh=false and without the environment's provider_env."}
	for _, tc := range []struct {
		name         string
		p            control.Plan
		err, warning string
	}{
		{"OpenTofu's error", control.Plan{Env: "prod", Document: refusal(step, missing, Diagnostic{"error", "tofu-error", "main.tf:1:1: second"})}, missing.Message, ""},
		{"only the step's", control.Plan{Env: "prod", Document: refusal(step)}, step.Message, ""},
		{"Writ's own", control.Plan{Env: "prod", Document: refusal(Diagnostic{"error", "state", "read the state version of app@prod: boom"})}, "read the state version of app@prod: boom", ""},
		{"a withheld preview", control.Plan{Env: "prod", NoRefresh: true, Document: refusal(step, missing, withheld)}, missing.Message, withheld.Message},
		{"a legacy withheld preview", control.Plan{Env: "prod", NoRefresh: true, Document: refusal(step, missing, legacyWithheld)}, missing.Message, legacyWithheld.Message},
		{"the warning of another setting", control.Plan{Env: "prod", PreviewEnv: true, Document: refusal(step, missing, withheld)}, missing.Message, ""},
		{"no document", control.Plan{Env: "prod"}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err, warning := planFailure(tc.p); err != tc.err || warning != tc.warning {
				t.Errorf("planFailure = %q, %q; want %q, %q", err, warning, tc.err, tc.warning)
			}
		})
	}
}
