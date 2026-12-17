package ui_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control/controltest"
)

// planGrant lets the people of team platform plan every stack of prod.
const planGrant = `
grant {
  teams  = ["platform"]
  stacks = ["*"]
  envs   = ["prod"]
  can    = ["plan"]
}
`

// planAgainForm is the form that plans stack@env again.
func planAgainForm(body, stack, env string) bool {
	return strings.Contains(body, `<form method="post" action="/ui/stack/plan" data-once><input type="hidden" name="env" value="`+env+`"><input type="hidden" name="stack" value="`+stack+`">`)
}

// Plan again plans a stack at the newest commit of its repository's
// default branch, as the signed-in person, and lands on the new plan. A
// stack's page offers it, and so does the page of a plan that can no
// longer apply and of a run that failed; a plan that still can apply
// offers none.
func TestPlanAgain(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.Default(), planGrant+`
grant {
  teams = ["platform"]
  stacks = ["network"]
  envs = ["prod"]
  can = ["apply"]
  risks = ["create", "replace"]
}
`)
	live := f.planMain()
	b := f.browser()
	b.signIn("/ui/")
	cookie := ""
	for _, c := range b.c.Jar.Cookies(mustURL(f.url + "/ui/")) {
		if c.Name == "__Host-writ_session" {
			cookie = c.Value
		}
	}
	stack := b.get("/ui/stack?stack=network&env=prod")
	if !planAgainForm(stack.body, "network", "prod") {
		t.Fatalf("the stack's page offers no Plan again:\n%s", text(stack.doc))
	}
	if p := b.get("/ui/plans/" + live); planAgainForm(p.body, "network", "prod") {
		t.Error("a plan that can apply offers Plan again")
	}

	// The default branch moved since writ serve read it.
	head := f.gitlab.Commit(4242, "main", stackFiles("planned again"))
	changed := b.get("/ui/plans/" + live)
	if !planAgainForm(changed.body, "network", "prod") || !strings.Contains(text(changed.doc), "different sources for network") ||
		strings.Contains(text(changed.doc), "writ plan --remote --default-branch") {
		t.Fatalf("the plan's sources changed:\n%s", text(changed.doc))
	}
	f.clock.Add(time.Minute)
	p := b.post("/ui/stack/plan", url.Values{"stack": {"network"}, "env": {"prod"}}, "same-origin")
	if p.status != 200 || !strings.HasPrefix(p.url.Path, "/ui/plans/") {
		t.Fatalf("Plan again: %d at %s: %s", p.status, p.url, text(p.doc))
	}
	ref := strings.TrimPrefix(p.url.Path, "/ui/plans/")
	page := p
	for deadline := time.Now().Add(time.Minute); strings.Contains(text(page.doc), "planning"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the new plan still plans: %s", text(page.doc))
		}
		page = b.get("/ui/plans/" + ref)
	}
	checkPage(t, page, cookie)
	for _, want := range []string{"Started bybob, signed in", head[:8], "refs/heads/main"} {
		if !strings.Contains(text(page.doc), want) {
			t.Errorf("the new plan's page lacks %q:\n%s", want, text(page.doc))
		}
	}

	// The new plan replaced the merge request's, whose page now offers it,
	// as a failed run's page does.
	old := b.get("/ui/plans/" + live)
	checkPage(t, old, cookie)
	if !planAgainForm(old.body, "network", "prod") || !strings.Contains(text(old.doc), "Plan againof the default branch's newest commit") {
		t.Errorf("a stale plan's page offers no Plan again:\n%s", text(old.doc))
	}
}

// A person with no grant to plan a stack is refused, and the page says
// why.
func TestPlanAgainNeedsThePlanGrant(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	b := f.browser()
	b.signIn("/ui/")
	stack := b.get("/ui/stack?stack=network&env=prod")
	if planAgainForm(stack.body, "network", "prod") || !strings.Contains(stack.body, `disabled aria-describedby="plan-again-why"`) ||
		!strings.Contains(text(stack.doc), "infra_mr can plan network@prod.") {
		t.Fatalf("Plan again without the grant is not disabled with its reason: %d %s", stack.status, text(stack.doc))
	}
	p := b.post("/ui/stack/plan", url.Values{"stack": {"network"}, "env": {"prod"}}, "same-origin")
	if p.status != 403 || !strings.Contains(text(p.doc), "may not plan") {
		t.Fatalf("Plan again without the grant: %d %s", p.status, text(p.doc))
	}
	if p := b.post("/ui/stack/plan", url.Values{"stack": {"network"}, "env": {"prod"}}, "cross-site"); p.status != 403 || !strings.Contains(text(p.doc), "Writ refuses a form sent from another site") {
		t.Errorf("Plan again from another site: %d %s", p.status, text(p.doc))
	}
}
