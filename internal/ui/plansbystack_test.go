package ui_test

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
)

// carolPlan stores a ready plan of network in prod, with id, that the
// person carol started from her session of ref of repository infra, with
// the document of plan from, and returns its id.
func (f *fixture) carolPlan(from, ref, id, sourceRef string) string {
	f.t.Helper()
	ctx := context.Background()
	src, err := f.store.Plan(ctx, from, f.clock.Now())
	if err != nil {
		f.t.Fatal(err)
	}
	now := f.clock.Now()
	source := src.Source
	source.Ref = sourceRef
	p := control.Plan{Ref: ref, Env: "prod", Stack: "network", RequestedAt: now, SourceDigest: src.SourceDigest, ConfigID: src.ConfigID, Source: source,
		Author: control.Principal{Issuer: "sso", Subject: "3003", Person: "gitlab/user/3003", Display: "carol",
			Detail: json.RawMessage(`{"kind":"person","issuer":"sso","subject":"3003","display":"carol","person":"gitlab/user/3003"}`)},
		Teams: []string{"platform"}, Origin: json.RawMessage(`{"kind":"session"}`)}
	if err := f.store.CreatePlan(ctx, p, control.TokenUse{}, control.Entry{At: now, Request: ref, Kind: "request", Decision: control.Allowed}); err != nil {
		f.t.Fatal(err)
	}
	res := control.PlanResult{ID: id, Status: control.Ready, MadeAt: now, ExpiresAt: now.Add(time.Hour), Risks: src.Risks, Changes: src.Changes,
		Document: src.Document, Text: src.Text, Saved: []byte("saved"), Tofu: src.Tofu}
	if err := f.store.FinishPlan(ctx, ref, res, control.Entry{At: now, Request: ref, Kind: "plan-finished", Decision: control.NoDecision}); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// laneOf is the lane of source kind in the page's one group.
func laneOf(t *testing.T, doc *html.Node, kind string) *html.Node {
	t.Helper()
	lane := first(doc, func(n *html.Node) bool {
		got, _ := attr(n, "data-source")
		return hasClass(n, "lane") && got == kind
	})
	if lane == nil {
		t.Fatalf("the page has no lane of source %s:\n%s", kind, words(doc))
	}
	return lane
}

// The plans page groups a stack's plans by source, nests a source's older
// plans under its newest, says in words what replaced a stale plan, and
// marks the stack whose default branch's plan waits for its apply. This
// is the case the page was made for: a merge request's plan that a later
// plan of the default branch, made by a person from the CLI, replaced.
func TestPlansByStack(t *testing.T) {
	f := newFixture(t)
	// The fixture's clock stands still, and plans asked for at one instant
	// list in the order of their refs, so each plan is asked for a minute
	// after the last.
	first42 := f.plan(nil)
	f.clock.Add(time.Minute)
	second42 := f.plan(nil)
	f.clock.Add(time.Minute)
	b := f.browser()
	b.signIn("/ui/")
	cookie := ""
	for _, c := range b.c.Jar.Cookies(mustURL(f.url + "/ui/")) {
		if c.Name == "__Host-writ_session" {
			cookie = c.Value
		}
	}

	all := b.get("/ui/plans?env=*&view=all")
	checkPage(t, all, cookie)
	if got := words(first(all.doc, isTag("thead"))); !strings.Contains(got, "Env") {
		t.Errorf("All plans table headers = %q, want Env", got)
	}

	// Before any plan of the default branch, the stack needs no apply.
	p := b.get("/ui/plans?env=prod")
	if p.status != 200 {
		t.Fatalf("%d: %s", p.status, text(p.doc))
	}
	checkPage(t, p, cookie)
	if got := words(first(p.doc, classed("pg-main"))); got != "" {
		t.Errorf("a stack with no plan of its default branch is judged: %q", got)
	}
	if got := words(first(p.doc, classed("seg"))); got != "Needs apply By stack All plans" {
		t.Errorf("the views with nothing to apply count a stack: %q", got)
	}
	apply := b.get("/ui/plans?env=prod&view=apply")
	checkPage(t, apply, cookie)
	if got := words(first(apply.doc, classed("empty"))); got != "No plan of a default branch waits for an apply here." {
		t.Errorf("the stacks that need an apply, with no plan of a default branch: %q", got)
	}

	main := f.carolPlan(second42, "CAR0LMAINCAR0LMAINCAR0LMAI", "c0ffee11c0ffee11c0ffee11c0ffee11", "refs/heads/main")

	p = b.get("/ui/plans?env=prod")
	checkPage(t, p, cookie)
	groups := everyOf(p.doc, classed("pg"))
	if len(groups) != 1 {
		t.Fatalf("%d groups, want network@prod alone:\n%s", len(groups), words(p.doc))
	}
	if _, open := attr(groups[0], "open"); !open {
		t.Error("the stack that needs an apply is folded")
	}
	summary := words(first(groups[0], isTag("summary")))
	for _, want := range []string{"network@prod", "Default branch needs apply " + short(main), "Source !42 ready", "Review and apply"} {
		if !strings.Contains(summary, want) {
			t.Errorf("the stack's row lacks %q: %s", want, summary)
		}
	}
	if !strings.Contains(p.body, `<a class="button primary small" href="/ui/plans/`+main+`">Review and apply</a>`) {
		t.Error("the stack's row does not link its default branch's plan to review and apply")
	}
	if got := words(first(p.doc, classed("seg"))); !strings.Contains(got, "Needs apply 1 stacks") {
		t.Errorf("the views do not count the stack that needs an apply: %q", got)
	}

	// The default branch's lane comes first, and holds its one plan.
	lanes := everyOf(groups[0], classed("lane"))
	if len(lanes) != 2 || lanes[0] != laneOf(t, p.doc, "default") {
		t.Fatalf("%d lanes, want the default branch's, then the merge request's", len(lanes))
	}
	if got := words(lanes[0]); !strings.HasPrefix(got, "main default branch "+short(main)+" ready") || !strings.Contains(got, "carol from the CLI") {
		t.Errorf("the default branch's lane: %s", got)
	}

	// The merge request's newest plan heads its lane, stale, and says what
	// replaced it. Its older plan sits folded under it, and names the
	// plan of its own merge request that replaced it.
	mr := laneOf(t, p.doc, "mr")
	rows := everyOf(mr, classed("pl"))
	if len(rows) != 2 {
		t.Fatalf("the merge request's lane lists %d plans, want 2: %s", len(rows), words(mr))
	}
	head, older := words(rows[0]), words(rows[1])
	if !strings.HasPrefix(head, short(second42)+" ready") {
		t.Errorf("the merge request's newest plan: %s", head)
	}
	if want := "Replaced by " + short(second42) + ", a newer plan of this merge request made by a CI job, gitlab acme/infra #1849213 (alice)."; !strings.HasPrefix(older, short(first42)+" stale") || !strings.Contains(older, want) {
		t.Errorf("the merge request's older plan: %s\nwant it stale, with %q", older, want)
	}
	fold := up(rows[1], isTag("details"))
	if fold == nil || !hasClass(fold, "same") || up(rows[0], func(n *html.Node) bool { return n == fold }) != nil {
		t.Error("the older plan is not folded under the lane's newest plan")
	}
	if got := words(first(fold, isTag("summary"))); got != "1 older plan" {
		t.Errorf("the fold of older plans is headed %q", got)
	}
	if got := words(first(p.doc, classed("card-foot"))); got != "3 plans, in 1 stack" {
		t.Errorf("the list's foot: %q", got)
	}

	// The view of the stacks that need an apply lists the stack, and a
	// filter narrows the plans while the stack keeps its verdict.
	apply = b.get("/ui/plans?env=prod&view=apply")
	checkPage(t, apply, cookie)
	if n := len(everyOf(apply.doc, classed("pg"))); n != 1 {
		t.Errorf("the stacks that need an apply: %d, want 1", n)
	}
	for _, c := range []struct {
		query string
		plans []string
	}{
		{"source=mr", []string{second42, first42}},
		{"source=default", []string{main}},
		{"source=cli", []string{main}},
		{"status=stale", []string{first42}},
		{"q=add-subnet", []string{second42, first42}},
		{"q=CAROL", []string{main}},
		{"author=" + url.QueryEscape("gitlab/user/3003"), []string{main}},
		{"repo=infra&made=hour", []string{main, second42, first42}},
		{"q=" + short(first42), []string{first42}},
	} {
		t.Run(c.query, func(t *testing.T) {
			p := b.get("/ui/plans?env=prod&" + c.query)
			if p.status != 200 {
				t.Fatalf("%d: %s", p.status, text(p.doc))
			}
			checkPage(t, p, cookie)
			var got []string
			for _, row := range everyOf(p.doc, classed("pl")) {
				rec, _ := attr(row, "data-record")
				got = append(got, strings.TrimPrefix(rec, "id="))
			}
			if strings.Join(got, " ") != strings.Join(c.plans, " ") {
				t.Errorf("lists %q, want %q", got, c.plans)
			}
			if got := words(first(p.doc, classed("pg-main"))); !strings.Contains(got, "needs apply") {
				t.Errorf("the narrowed stack lost its verdict: %q", got)
			}
		})
	}
	// A switch between the two views by stack keeps the filter.
	if p := b.get("/ui/plans?env=prod&source=mr"); !strings.Contains(p.body, `href="/ui/plans?env=prod&amp;source=mr&amp;view=apply"`) || !strings.Contains(p.body, `href="/ui/plans?env=prod&amp;view=all"`) {
		t.Errorf("the views of a filtered page: %s", words(first(p.doc, classed("seg"))))
	}
	none := b.get("/ui/plans?env=prod&q=nothing-like-this")
	checkPage(t, none, cookie)
	if got := words(first(none.doc, classed("empty"))); !strings.HasPrefix(got, "Every plan is filtered out.") {
		t.Errorf("a search that matches nothing: %q", got)
	}
	for _, bad := range []string{"view=tree", "source=fork", "made=year", "status=fresh"} {
		if p := b.get("/ui/plans?env=prod&" + bad); p.status != 400 {
			t.Errorf("%s: %d, want 400", bad, p.status)
		}
	}

	// The stale plan's own page names its replacement the same way, and
	// links the stack's plans by source.
	page := b.get("/ui/plans/" + first42)
	checkPage(t, page, cookie)
	stale := first(page.doc, func(n *html.Node) bool { id, _ := attr(n, "id"); return id == "ended-why" })
	if got, want := words(stale), short(second42)+", a plan of !42 made by a CI job"; !strings.Contains(got, want) {
		t.Errorf("the stale plan's page: %q, want it to include %q", got, want)
	}
	if !strings.Contains(page.body, `href="/ui/plans?env=prod&amp;stack=network"`) {
		t.Error("the stale plan's page does not link the stack's plans by source")
	}
}

func TestPastPlanReview(t *testing.T) {
	f := newFixture(t)
	id := f.plan(nil)
	ctx := t.Context()
	now := f.clock.Now()
	p, err := f.store.Plan(ctx, id, now)
	if err != nil {
		t.Fatal(err)
	}
	raw := controltest.Raw(t, f.loc)
	if _, err := raw.ExecContext(ctx, "UPDATE plans SET status = 'rejected' WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO plan_events (plan_ref, at, from_status, to_status, person, display, reason)
		VALUES (?, ?, 'pending', 'rejected', 'gitlab/user/3003', 'Carol', 'Keep the database')`, p.Ref, now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO approvals (plan_id, person, display, issuer, subject, via, approved_at)
		VALUES (?, 'gitlab/user/2002', 'Bob', 'gitlab', '2002', 'ui', ?)`, id, now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	b := f.browser()
	b.signIn("/ui/")
	page := b.get("/ui/plans/" + id)
	if page.status != 200 {
		t.Fatalf("plan page status = %d, want 200", page.status)
	}
	checkPage(t, page, "")
	for _, want := range []string{"Rejected by Carol", "Keep the database", "Past approvals Bob"} {
		if !strings.Contains(words(page.doc), want) {
			t.Errorf("plan page lacks %q", want)
		}
	}
	if strings.Contains(page.body, "/plans/"+id+"/apply") {
		t.Error("plan page offers apply for a rejected plan")
	}
}
