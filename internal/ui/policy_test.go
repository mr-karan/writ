package ui_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/policy"
	_ "github.com/mr-karan/writ/internal/policy/policytest" // evaluations end at once under -race
	"github.com/mr-karan/writ/internal/server"
)

// A mandatory policy deny shows each rule, its set and level, what the rule
// says it is for, and its masked messages, linked to the rule and the change.
// The page offers no way to submit an apply.
func TestTofuPlanPolicy(t *testing.T) {
	t.Parallel()
	examples, err := policy.LoadDir("../../examples/policy")
	if err != nil {
		t.Fatal(err)
	}
	x := newTofuUI(t, func(c *server.Config) {
		c.Policies = &server.Policies{Timeout: time.Minute, Memory: policy.DefaultMemory, Sets: []server.PolicySet{
			{Name: "examples", Level: policy.Mandatory, Files: examples},
			{Name: "forgets", Level: policy.Mandatory, Files: map[string]string{"forget.rego": `package main

import rego.v1

deny contains sprintf("%s is forgotten, with keepers %v", [rc.address, rc.change.before.keepers]) if {
	some rc in input.resource_changes
	rc.change.actions == ["forget"]
}
`}},
		}}
	})
	x.tofu.set(second)
	status, body := x.post("/v1/plans", map[string]any{"format": "writ.plan-request/v1", "stacks": []string{"app"}, "source": map[string]any{"repo": "demo", "commit": x.commit}})
	if status != http.StatusAccepted {
		t.Fatalf("plan: %d %s", status, body)
	}
	var created, p server.RemotePlan
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	x.wait("/v1/plans/"+created.Plan.Ref, "plan", "planning", &p)
	if p.Plan.Status != "refused" || p.Plan.ID == "" {
		t.Fatalf("plan %+v\n%s", p.Plan, p.Text)
	}
	page, doc := x.page("/ui/plans/" + p.Plan.ID)
	section := words(up(byID(t, doc, "h-policy"), isTag("section")))
	for _, want := range []string{
		"A policy denies this plan, so it cannot be applied.",
		"deny deny forgets mandatory random_pet.gone is forgotten, with keepers",
		"warn Warn on resource replacements examples mandatory Flags resources that OpenTofu will delete and recreate. random_pet.rotated is replaced: OpenTofu deletes it and creates it again",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the policy section lacks %q:\n%s", want, section)
		}
	}
	policySection := up(byID(t, doc, "h-policy"), isTag("section"))
	rule := first(policySection, func(n *html.Node) bool {
		href, _ := attr(n, "href")
		return href == "/ui/policies#rule-examples-warn_replace"
	})
	change := first(policySection, func(n *html.Node) bool { return n.Data == "a" && text(n) == "random_pet.rotated" })
	if rule == nil || change == nil {
		t.Fatalf("the policy section links to the rule: %t, to the change: %t", rule != nil, change != nil)
	}
	href, _ := attr(change, "href")
	if to := byID(t, doc, strings.TrimPrefix(href, "#")); !strings.Contains(words(to), "random_pet.rotated") {
		t.Errorf("%s is another change: %s", href, words(to))
	}
	if strings.Contains(page, `action="/ui/plans/`+p.Plan.ID+`/apply"`) {
		t.Error("the page offers an apply form for a plan denied by mandatory policy")
	}
	for _, c := range []string{canaryFirst, canarySecond} {
		if strings.Contains(page, c) || strings.Contains(p.Text, c) || strings.Contains(string(p.Policy), c) {
			t.Fatalf("the plan's page, text, or decision holds the canary %s", c)
		}
	}
}
