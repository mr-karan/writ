package ui

import (
	"fmt"
	"testing"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

// TestLinkMessage keeps a policy message from linking to a resource it
// does not name.
func TestLinkMessage(t *testing.T) {
	t.Parallel()
	changes := map[string]string{
		"aws_instance.web":          "#web",
		"aws_instance.web_old":      "#old",
		`aws_instance.web["a"]`:     "#a",
		"module.m.aws_instance.web": "#m",
	}
	for _, tc := range []struct{ msg, addr, href string }{
		{"aws_instance.web: needs a tag", "aws_instance.web", "#web"},
		{"the change to aws_instance.web.", "aws_instance.web", "#web"},
		{"aws_instance.web_old is deleted", "aws_instance.web_old", "#old"},
		{`aws_instance.web["a"] is deleted`, `aws_instance.web["a"]`, "#a"},
		{"module.m.aws_instance.web is deleted", "module.m.aws_instance.web", "#m"},
		{`aws_instance.web["b"] is deleted`, "", ""},
		{"module.other.aws_instance.web is deleted", "", ""},
		{"aws_instance.web.tags is empty", "", ""},
		{"aws_instance.website2 and aws_instance.web", "aws_instance.web", "#web"},
		{"nothing here", "", ""},
	} {
		t.Run(tc.msg, func(t *testing.T) {
			got := linkMessage(tc.msg, changes)
			if got.Addr != tc.addr || got.Href != tc.href || got.Before+got.Addr+got.After != tc.msg {
				t.Errorf("got %+v, want %q at %q", got, tc.addr, tc.href)
			}
		})
	}
}

func TestExplainPolicy(t *testing.T) {
	t.Parallel()
	sets := []server.PolicySetInfo{{Name: "base", Rules: []server.PolicyRuleInfo{{Name: "warn_tags", Title: "Tag it", Description: "Owners need tags."}}},
		{Name: "extra", Rules: []server.PolicyRuleInfo{{Name: "warn_tags", Title: "Another set's rule"}}}}
	p := policyView{Results: []policyResult{
		{Set: "base", Rule: "warn_tags", Outcome: "warn", Message: "a.b has no tags"},
		{Set: "base", Rule: "deny_gone", Outcome: "deny", Message: "m"},
		{Set: "base", Rule: "warn_tags", Outcome: "warn", Message: "c.d has no tags"},
	}}
	p.explain(sets, nil)
	if len(p.Rules) != 2 {
		t.Fatalf("%d rules, want one entry for each of two: %+v", len(p.Rules), p.Rules)
	}
	if r := p.Rules[0]; r.Title != "Tag it" || r.Description != "Owners need tags." || !r.Known || len(r.Messages) != 2 {
		t.Errorf("the rule the policy has: %+v", r)
	}
	if r := p.Rules[1]; r.Title != "" || r.Known || len(r.Messages) != 1 {
		t.Errorf("a rule the policy no longer has: %+v", r)
	}
}

// TestChangeLinks follows a change to the page of the plan that lists it,
// which is another one when the list is long or filtered.
func TestChangeLinks(t *testing.T) {
	t.Parallel()
	doc := &mask.Plan{}
	for i := range changesPerPage + 1 {
		doc.ResourceChanges = append(doc.ResourceChanges, mask.ResourceChange{Address: fmt.Sprintf("random_pet.p%03d", i), Mode: "managed", Change: mask.Change{Actions: []string{"create"}}})
	}
	view := func(page int, action string) map[string]string {
		v := newPlanView(&server.PlanInfo{ID: "p1", Status: server.PlanReady}, "", page)
		v.Filter.Action = action
		var err error
		if v.Tofu, err = newTofuView(doc, v); err != nil {
			t.Fatal(err)
		}
		return v.changeLinks()
	}
	for _, tc := range []struct {
		name, action, addr, want string
		page                     int
	}{
		{"on this page", "", "random_pet.p000", "#change-1", 1},
		{"on the next page", "", "random_pet.p200", "/ui/plans/p1?page=2#change-201", 1},
		{"on the page before", "", "random_pet.p000", "/ui/plans/p1?page=1#change-1", 2},
		{"left out by the filter", "delete", "random_pet.p000", "/ui/plans/p1?page=1#change-1", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := view(tc.page, tc.action)[tc.addr]; got != tc.want {
				t.Errorf("link %q, want %q", got, tc.want)
			}
		})
	}
}
