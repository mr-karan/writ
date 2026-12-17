package ui_test

import (
	"strings"
	"testing"
)

// The plans list can leave out the stale plans, those a newer plan
// replaced, with a picker that works with no script. The ready view hides
// them unless the person asks for them; every other view shows them until
// the person hides them. Every link of the page keeps the choice.
func TestPlansHideStale(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	older := f.planMain()
	newer := f.planMain()
	b := f.browser()
	b.signIn("/ui/")
	for _, c := range []struct {
		path       string
		older      bool
		picker     string
		hiddenLink string
	}{
		{"/ui/plans?env=prod", true, `<summary>Stale plans <b>shown</b></summary>`, ""},
		{"/ui/plans?env=prod&hide_stale=true", false, `<summary>Stale plans <b>hidden</b></summary>`, `<input type="hidden" name="hide_stale" value="true">`},
		{"/ui/plans?env=prod&status=ready", false, `<summary>Stale plans <b>hidden</b></summary>`, ""},
		{"/ui/plans?env=prod&status=ready&hide_stale=false", true, `<summary>Stale plans <b>shown</b></summary>`, `<input type="hidden" name="hide_stale" value="false">`},
	} {
		t.Run(c.path, func(t *testing.T) {
			p := b.get(c.path)
			if p.status != 200 {
				t.Fatalf("%d: %s", p.status, text(p.doc))
			}
			if rowOf(p, newer) == "" {
				t.Errorf("the page lacks the newest plan %s", short(newer))
			}
			if got := rowOf(p, older) != ""; got != c.older {
				t.Errorf("the page lists the stale plan %s: %v, want %v", short(older), got, c.older)
			}
			for _, want := range []string{c.picker, c.hiddenLink} {
				if !strings.Contains(p.body, want) {
					t.Errorf("the page lacks %s", want)
				}
			}
		})
	}

	// Every link keeps the choice, and the status keeps what the person
	// chose, not what the status chose for them.
	p := b.get("/ui/plans?env=prod&hide_stale=true&started_by=person")
	for _, want := range []string{
		`<a href="/ui/plans?env=prod&amp;hide_stale=true&amp;started_by=person&amp;status=ready">ready</a>`,
		`<a href="/ui/plans?env=prod&amp;hide_stale=true">all</a>`,
		`<a href="/ui/plans?env=prod&amp;hide_stale=false&amp;started_by=person">shown</a>`,
		`<a href="/ui/plans?env=prod&amp;hide_stale=true&amp;started_by=person"`,
	} {
		if !strings.Contains(p.body, want) {
			t.Errorf("the plans with the stale hidden lack %s", want)
		}
	}
	if !strings.Contains(p.body, `<a href="/ui/plans?env=%2A&amp;hide_stale=true&amp;started_by=person">All`) {
		t.Error("an environment tab loses the choice")
	}
	// The expiry of a stale plan is no news: it can no longer apply.
	list := b.get("/ui/plans?env=prod")
	for id, wantExpiry := range map[string]bool{older: false, newer: true} {
		_, cell, _ := strings.Cut(rowOf(list, id), `data-label="Expires">`)
		cell, _, _ = strings.Cut(cell, "</td>")
		if got := strings.Contains(cell, "<time"); got != wantExpiry {
			t.Errorf("the row of plan %s shows its expiry: %v, want %v", short(id), got, wantExpiry)
		}
	}

	// A person's newer plan of the stack makes every plan of the CI job
	// stale. The ready view of the CI job's plans then has only stale
	// plans, says it hides them, and offers them.
	f.personPlan(newer)
	if p := b.get("/ui/plans?env=prod&status=ready&started_by=ci"); !strings.Contains(text(p.doc), "Stale plans are hidden.") ||
		!strings.Contains(p.body, `<a href="/ui/plans?env=prod&amp;hide_stale=false&amp;started_by=ci&amp;status=ready">Show stale plans</a>`) {
		t.Errorf("an empty ready view says nothing of the hidden stale plans: %s", text(p.doc))
	}
	// With nothing stale to hide, the empty view says nothing of it.
	if p := b.get("/ui/plans?env=prod&status=applied&hide_stale=true"); strings.Contains(text(p.doc), "Stale plans are hidden.") {
		t.Errorf("a view with no stale plan says it hides them: %s", text(p.doc))
	}
	// With nothing stale to hide, the empty view says nothing of it.
	if p := b.get("/ui/plans?env=prod&status=applied&hide_stale=true"); strings.Contains(text(p.doc), "Stale plans are hidden.") {
		t.Errorf("a view with no stale plan says it hides them: %s", text(p.doc))
	}
	if p := b.get("/ui/plans?env=prod&hide_stale=nonsense"); p.status != 200 || !strings.Contains(p.body, `<summary>Stale plans <b>shown</b></summary>`) {
		t.Errorf("an unknown hide_stale: %d", p.status)
	}
}
