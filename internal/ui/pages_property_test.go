package ui_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/sqldb"
	"github.com/mr-karan/writ/internal/ui"
)

// pageEstates are the overview's estates and one where the reader's own
// plan waits behind 200 newer plans of others, which a read of the newest
// 200 leaves out.
var pageEstates = append(slices.Clone(overviewEstates), estate{
	name: "yours behind 200 others",
	plans: []planPart{
		{env: "prod", stack: "web-old", n: 1, status: "pending", by: "platform"},
		{env: "prod", stack: "web-new", n: 200, status: "pending", by: "web"},
	},
}, estate{
	// Plans of each source, oldest first. web-app's default branch was
	// applied, then planned again and approved, so it needs an apply, and
	// the older plans of its merge request and its branch are stale.
	// web-api's default branch was approved before a newer plan of its
	// merge request, so it is stale and needs none. web-job has a plan
	// of a commit alone, and web-db's default branch is applied.
	name: "plans of every source",
	plans: []planPart{
		{env: "prod", stack: "web-app", n: 1, status: "applied", ref: "refs/heads/main"},
		{env: "prod", stack: "web-app", n: 3, status: "pending"},
		{env: "prod", stack: "web-app", n: 2, status: "approved", ref: "refs/heads/fix/params"},
		{env: "prod", stack: "web-app", n: 1, status: "approved", ref: "refs/heads/main", by: "web"},
		{env: "prod", stack: "web-api", n: 1, status: "approved", ref: "refs/heads/main"},
		{env: "prod", stack: "web-api", n: 2, status: "pending"},
		{env: "prod", stack: "web-job", n: 1, status: "approved", ref: "-"},
		{env: "staging", stack: "web-db", n: 2, status: "applied", ref: "refs/heads/main"},
		{env: "staging", stack: "web-db", n: 1, status: "expired", ref: "refs/pull/7/merge"},
	},
})

// The pages a list page shows, by the limit writ serve reads them with.
const (
	plansPage = 50
	runsPage  = 50
	waitRead  = 200
)

// TestPagesProperty renders the approvals, plans, and runs of each
// environment, the three views of some stacks, the repositories, Getting
// started, access, who you are, and settings, for readers of different
// grants over estates of more than 200 plans, on SQLite and Postgres. It
// holds every number of template n in each page's main part to a
// brute-force count of the rows the reader may read, each listing to its
// number, and each sentence of nones to the rows it rests on, and runs
// checkWords on every page. The repositories, access, who you are, and
// settings read nothing of an estate, so they are checked for each reader
// of the first estate only. TestPagesPropertyCrowdsStaging and
// TestPagesPropertyCrowdsEveryList run the crowded estates.
func TestPagesProperty(t *testing.T) {
	pagesProperty(t, estatesWhere(pageEstates, func(name string) bool { return !slices.Contains(crowded, name) }), true)
}

// TestPagesPropertyCrowdsStaging is TestPagesProperty over prod's 201
// stacks and plans of each kind.
func TestPagesPropertyCrowdsStaging(t *testing.T) {
	pagesProperty(t, estatesWhere(pageEstates, func(name string) bool { return name == crowded[0] }), false)
}

// TestPagesPropertyCrowdsEveryList is TestPagesProperty over the web
// stacks that pass 200 in every list.
func TestPagesPropertyCrowdsEveryList(t *testing.T) {
	pagesProperty(t, estatesWhere(pageEstates, func(name string) bool { return name == crowded[1] }), false)
}

func TestListEmptyStates(t *testing.T) {
	f := newFixtureOn(t, controltest.SQLite, "")
	b := f.browser()
	b.signIn("/ui/")
	check := func(path string, want ...string) {
		t.Helper()
		t.Run(path, func(t *testing.T) {
			p := b.get(path)
			if p.status != http.StatusOK || p.doc == nil {
				t.Fatalf("GET %s returned %d", path, p.status)
			}
			empty := append(classTexts(p.doc, "empty"), classTexts(p.doc, "calm")...)
			for _, msg := range want {
				if !slices.ContainsFunc(empty, func(s string) bool { return strings.Contains(s, msg) }) {
					t.Errorf("missing %q in the page's empty states %q", msg, empty)
				}
			}
		})
	}
	for _, tc := range []struct {
		path string
		keys []string
	}{
		{"/ui/", []string{"nothing", "calm", "waiting", "applying", "stateless"}},
		{"/ui/stacks", []string{"no-stack"}},
		{"/ui/approvals?env=prod", []string{"no-others", "no-mine"}},
		{"/ui/plans?env=prod&view=all", []string{"no-plan"}},
		{"/ui/plans?env=prod&view=apply", []string{"no-apply"}},
		{"/ui/stack?env=prod&stack=network&view=plans", []string{"no-stack-plan"}},
	} {
		var want []string
		for _, key := range tc.keys {
			want = append(want, ui.Nones[key])
		}
		check(tc.path, want...)
	}
	if p := b.get("/ui/start"); p.status != http.StatusOK || !strings.Contains(folded(first(p.doc, isTag("main"))), ui.Nones["no-plan-yet"]) {
		t.Error("Getting started must report that there are no plans after a complete empty read")
	}

	const filtered = "/ui/plans?env=prod&q=missing"
	id := f.plan(nil)
	check(filtered, "Every plan is filtered out.")
	raw := controltest.Raw(t, f.loc)
	copyRow(t, raw, "plans", id, 200, func(i int, col string, v any) any {
		return planCopy(col, v, "prod", "network", 1000+i)
	})
	check(filtered, "Every plan of the newest 200 is filtered out. An older plan may match.")

	p := b.get("/ui/plans?env=prod&view=all")
	older := first(p.doc, func(n *html.Node) bool { return n.Data == "a" && folded(n) == "Older plans" })
	if older == nil {
		t.Fatal("the first page does not link the older plans")
	}
	href, _ := attr(older, "href")
	next := mustURL(href)
	q := next.Query()
	q.Set("status", "failed")
	next.RawQuery = q.Encode()
	check(next.String(), "Every older plan that matches is listed before this page.")
}

// pagesProperty checks the pages over estates, and the pages that read
// nothing of an estate over the first when config is set.
func pagesProperty(t *testing.T, estates []estate, config bool) {
	if len(estates) == 0 {
		t.Fatal("no estate to check")
	}
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		for i, est := range estates {
			t.Run(est.name, func(t *testing.T) {
				f := newFixtureOn(t, e, overviewGrants)
				raw := controltest.Raw(t, f.loc)
				seedEstate(t, f, raw, est)
				for _, rd := range overviewReaders {
					t.Run(rd.name, func(t *testing.T) {
						b := signInAs(f, rd)
						pc := &pageCheck{t: t, b: b, rd: rd, w: countTruth(t, raw, f.clock.Now(), rd), rows: readRows(t, raw, f.clock.Now(), rd)}
						for _, env := range rd.envs {
							pc.approvals(env)
							for _, status := range []string{"", "pending", "approved", "applied", "expired"} {
								pc.plans(env, "", status)
							}
							pc.plansByStack(env, "", "")
							pc.plansByStack(env, "", "apply")
							pc.runs(env)
							for _, stack := range pc.someStacks(env) {
								pc.plans(env, stack, "")
								pc.plansByStack(env, stack, "")
								pc.stack(env, stack)
							}
						}
						// The All tab of each list, of every environment.
						pc.approvals("*")
						for _, status := range []string{"", "pending", "approved", "applied", "expired"} {
							pc.plans("*", "", status)
						}
						pc.plansByStack("*", "", "")
						pc.plansByStack("*", "", "apply")
						pc.runs("*")
						pc.opens()
						pc.start()
						if config && i == 0 {
							pc.repos()
							pc.config()
						}
					})
				}
			})
		}
	})
}

// planRow and runRow are the rows of a plan and a run the reader may read.
type planRow struct {
	env, stack, status, person string
	at                         int64
	// ref and seq order the plans, id is "" for a request with no plan
	// of its own, and source is the lane of the view by stack.
	ref, id, source string
	seq             int64
	// tofu is set for a plan of an OpenTofu stack, the only kind a newer
	// plan makes stale.
	tofu bool
}

type runRow struct{ env, stack string }

type estateRows struct {
	// plans are the plans the reader may read, newest first, and all
	// every plan, which decides whether a plan is still its stack's
	// newest.
	plans, all []planRow
	runs       []runRow
	// indexed are the stacks whose state an index row names.
	indexed map[stackKey]bool
}

// readRows reads the plans, the runs, and the indexed stacks rd may read,
// each plan with the status showsNow gives it.
func readRows(t *testing.T, raw *sqldb.DB, now time.Time, rd overviewReader) estateRows {
	t.Helper()
	reads := func(env, stack string) bool { return slices.Contains(rd.envs, env) && rd.reads(env, stack) }
	var out estateRows
	defaults := map[string]string{}
	_, repos := selectRows(t, raw, `SELECT name, default_branch FROM repos`)
	for _, r := range repos {
		defaults[r[0].(string)] = r[1].(string)
	}
	_, plans := selectRows(t, raw, `SELECT env, stack, status, expires_at, author_person, requested_at, `+approvalsOf+`,
		ref, coalesce(id, ''), seq, source_ref, origin_merge_request, repo, tofu_state IS NOT NULL FROM plans`)
	for _, p := range plans {
		r := planRow{env: p[0].(string), stack: p[1].(string), status: showsNow(p[2].(string), p[3], p[6].(int64), now), person: p[4].(string), at: p[5].(int64),
			ref: p[7].(string), id: p[8].(string), seq: p[9].(int64), source: sourceTruth(p[10].(string), p[11], defaults[p[12].(string)]), tofu: truthy(p[13])}
		out.all = append(out.all, r)
		if reads(r.env, r.stack) {
			out.plans = append(out.plans, r)
		}
	}
	// Newest first, as writ serve lists them.
	slices.SortFunc(out.plans, func(a, b planRow) int { return cmp.Or(cmp.Compare(b.at, a.at), strings.Compare(b.ref, a.ref)) })
	_, runs := selectRows(t, raw, `SELECT env, stack FROM runs`)
	for _, r := range runs {
		if env, stack := r[0].(string), r[1].(string); reads(env, stack) {
			out.runs = append(out.runs, runRow{env, stack})
		}
	}
	out.indexed = map[stackKey]bool{}
	_, idx := selectRows(t, raw, `SELECT env, stack FROM state_index_stacks`)
	for _, r := range idx {
		if env, stack := r[0].(string), r[1].(string); reads(env, stack) {
			out.indexed[stackKey{env, stack}] = true
		}
	}
	return out
}

// truthy reads a boolean column, which SQLite gives as an integer.
func truthy(v any) bool {
	switch v := v.(type) {
	case bool:
		return v
	case int64:
		return v != 0
	}
	return false
}

// sourceTruth is the lane of a plan in the view by stack, as its lane's
// data-source and data-name spell it, by the rows' columns: the merge
// request the plan's origin names, the pull request or merge request its
// ref names, its repository's default branch, another branch or ref, or
// a commit alone.
func sourceTruth(ref string, mr any, defaultBranch string) string {
	branch, onBranch := strings.CutPrefix(ref, "refs/heads/")
	switch n, ok := mr.(int64); {
	case ok && n > 0:
		return fmt.Sprintf("mr !%d", n)
	case strings.HasPrefix(ref, "refs/pull/"):
		return "mr #" + strings.Split(ref, "/")[2]
	case strings.HasPrefix(ref, "refs/merge-requests/"):
		return "mr !" + strings.Split(ref, "/")[2]
	case onBranch && branch == defaultBranch:
		return "default " + branch
	case onBranch:
		return "branch " + branch
	case ref != "":
		return "branch " + ref
	}
	return "commit "
}

// inEnv reports whether a row of env shows on the tab of tab, which is
// every environment the reader may read when it is "*".
func inEnv(tab, env string) bool { return tab == "*" || tab == env }

func (r estateRows) countPlans(env, stack, status string) int {
	n := 0
	for _, p := range r.plans {
		if inEnv(env, p.env) && (stack == "" || p.stack == stack) && (status == "" || p.status == status) {
			n++
		}
	}
	return n
}

func (r estateRows) countRuns(env, stack string) int {
	n := 0
	for _, x := range r.runs {
		if inEnv(env, x.env) && (stack == "" || x.stack == stack) {
			n++
		}
	}
	return n
}

type pageCheck struct {
	t    *testing.T
	b    *browser
	rd   overviewReader
	w    *truth
	rows estateRows
}

// figureRule names a number of template n in a page's main part and
// counts what it counts, or reports false for a number it has no rule for.
// A number that is a field of one record, such as a plan's changes, is the
// record's own and counts as field.
type figureRule func(n *html.Node) (what string, want int, ok bool)

const field = -1

// page gets path, runs checkWords with the sentences of nones judged by
// facts, and holds each number of template n in the main part by rule.
func (pc *pageCheck) page(path string, facts map[string]int, rule figureRule) *html.Node {
	t := pc.t
	t.Helper()
	p := pc.b.get(path)
	if p.status != 200 || p.doc == nil {
		t.Fatalf("%s: %d", path, p.status)
	}
	view := pc.w.sum(pc.rd.envs...)
	checkWords(t, path, p.doc, p.served, pc.w.names(), func(key string, at *html.Node) bool {
		return guards[key](sayCtx{view: view, w: pc.w, page: facts})
	})
	main := first(p.doc, func(n *html.Node) bool { id, _ := attr(n, "id"); return id == "main" })
	for _, n := range everyOf(main, classed("n")) {
		f, ok := readFig(n)
		if !ok {
			continue // checkWords fails it
		}
		what, want, ok := rule(n)
		if !ok {
			t.Errorf("(p) %s: a number the page check has no rule for: %s in %q", path, f, folded(n.Parent))
			continue
		}
		if want != field && (f.n > want || !f.floor && f.n != want) {
			t.Errorf("(p) %s: %s is %s, of %d the reader may read", path, what, f, want)
		}
	}
	return main
}

// rowsOf counts the rows of the tables in root.
func rowsOf(root *html.Node) int {
	if root == nil {
		return 0
	}
	return len(everyOf(root, func(n *html.Node) bool { return n.Data == "tr" && up(n, isTag("tbody")) != nil }))
}

func (pc *pageCheck) approvals(env string) {
	pending, mine := pc.rows.countPlans(env, "", "pending"), 0
	for _, p := range pc.rows.plans {
		if inEnv(env, p.env) && p.status == "pending" && p.person == pc.rd.person() {
			mine++
		}
	}
	path := "/ui/approvals?env=" + env
	main := pc.page(path, map[string]int{"others": pending - mine, "mine": mine}, func(n *html.Node) (string, int, bool) {
		if tab, ok := tabEnv(n); ok {
			return "plans that wait in " + tab, pc.rows.countPlans(tab, "", "pending"), true
		}
		if h := up(n, isTag("h2")); h != nil {
			switch id, _ := attr(h, "id"); id {
			case "h-others":
				return "plans by others that wait", pending - mine, true
			case "h-mine":
				return "plans of the reader that wait", mine, true
			}
		}
		if up(n, classed("note")) != nil {
			return "plans that wait writ serve read", min(pending, waitRead), true
		}
		if up(n, isTag("td")) != nil {
			return "a plan's changes", field, true
		}
		return "", 0, false
	})
	for _, id := range []string{"h-others", "h-mine"} {
		sec := first(main, labelledBy(id))
		f, _ := readFig(first(first(sec, isTag("h2")), classed("n")))
		if got := rowsOf(sec); got != f.n {
			pc.t.Errorf("(p) %s: %s says %s and lists %d", path, id, f, got)
		}
	}
	if cut := pending > waitRead; cut != (first(main, classed("note")) != nil) {
		pc.t.Errorf("(p) %s: %d plans wait and the page says it read only some: %v", path, pending, !cut)
	}
}

func (pc *pageCheck) plans(env, stack, status string) {
	count := pc.rows.countPlans(env, stack, status)
	path := "/ui/plans?" + url.Values{"view": {"all"}, "env": {env}, "stack": {stack}, "status": {status}}.Encode()
	view, facts := "plans that match", map[string]int{"plans": count}
	if stack != "" && status == "" {
		path = "/ui/stack?" + url.Values{"env": {env}, "stack": {stack}, "view": {"plans"}}.Encode()
		view = "plans of " + stack
		facts = pc.stackFacts(env, stack)
		facts["plans"] = count
	}
	drift := pc.driftRule(env, stack)
	main := pc.page(path, facts, func(n *html.Node) (string, int, bool) {
		if tab, ok := tabEnv(n); ok {
			return "live plans in " + tab, pc.livePlans(tab), true
		}
		if up(n, classed("muted")) != nil && up(n, isTag("table")) == nil {
			return "the " + view + " the page lists", min(count, plansPage), true
		}
		if up(n, isTag("td")) != nil {
			return "a plan's changes", field, true
		}
		return drift(n)
	})
	if got := rowsOf(main); got != min(count, plansPage) {
		pc.t.Errorf("(p) %s: lists %d of %d plans that match", path, got, count)
	}
	more := slices.ContainsFunc(everyOf(main, isTag("a")), func(a *html.Node) bool { return folded(a) == "Older plans" })
	if more != (count > plansPage) {
		pc.t.Errorf("(p) %s: %d plans match and the page links older plans: %v", path, count, more)
	}
}

// plansRead is how many plans a view by stack reads.
const plansRead = 200

// plansByStack holds a view by stack of env, of stack alone when stack is
// not "", to the newest 200 plans the reader may read: one group a
// stack@env, one lane a source with its older plans counted, the stacks
// whose default branch's newest plan is approved and still the newest
// plan of its stack counted as needing an apply, and, on view apply, only
// those listed.
func (pc *pageCheck) plansByStack(env, stack, view string) {
	var window []planRow
	held := map[string]bool{}
	total := 0
	for _, p := range pc.rows.plans {
		if !inEnv(env, p.env) || stack != "" && p.stack != stack {
			continue
		}
		if total++; len(window) < plansRead {
			window = append(window, p)
			held[p.id] = p.id != ""
		}
	}
	cut := total > plansRead
	type lane struct {
		key    stackKey
		source string
	}
	groups, lanes, heads := map[stackKey]int{}, map[lane]int{}, map[stackKey]planRow{}
	needs := map[stackKey]bool{}
	for _, p := range window {
		k := stackKey{p.env, p.stack}
		groups[k]++
		lanes[lane{k, p.source}]++
		if _, ok := heads[k]; !ok && strings.HasPrefix(p.source, "default ") {
			heads[k] = p
			// The newest plan of a default branch needs an apply while it
			// is approved and writ serve holds no newer plan of its stack.
			needs[k] = p.status == "approved" && !(p.tofu && slices.ContainsFunc(pc.rows.all, func(o planRow) bool {
				return o.env == p.env && o.stack == p.stack && o.id != "" && o.ref != p.ref && o.seq > p.seq
			}))
		}
	}
	waiting := 0
	for k := range groups {
		if needs[k] {
			waiting++
		} else if view == "apply" {
			for l, n := range lanes {
				if l.key == k {
					delete(lanes, l)
					groups[k] -= n
				}
			}
			delete(groups, k)
		}
	}
	listed := 0
	for _, n := range groups {
		listed += n
	}
	path := "/ui/plans?" + url.Values{"env": {env}, "stack": {stack}, "view": {view}}.Encode()
	main := pc.page(path, map[string]int{"plans": total, "needs-apply": waiting}, func(n *html.Node) (string, int, bool) {
		if tab, ok := tabEnv(n); ok {
			return "live plans in " + tab, pc.livePlans(tab), true
		}
		if up(n, classed("seg")) != nil {
			return "stacks that need an apply", waiting, true
		}
		if up(n, classed("pl-changes")) != nil {
			return "a plan's changes", field, true
		}
		if l := up(n, classed("lane")); l != nil && up(n, isTag("summary")) != nil {
			g := up(l, classed("pg"))
			genv, _ := attr(g, "data-env")
			gstack, _ := attr(g, "data-stack")
			kind, _ := attr(l, "data-source")
			name, _ := attr(l, "data-name")
			return "older plans of " + kind + " " + name + " of " + gstack + "@" + genv, lanes[lane{stackKey{genv, gstack}, kind + " " + name}] - 1, true
		}
		if up(n, classed("card-foot")) != nil {
			if after := n.NextSibling; after != nil && strings.HasPrefix(strings.TrimSpace(after.Data), "stack") {
				return "stacks the page lists", len(groups), true
			}
			return "plans the page lists", listed, true
		}
		return "", 0, false
	})
	if got := len(everyOf(main, classed("pg"))); got != len(groups) {
		pc.t.Errorf("(p) %s: lists %d stacks of %d", path, got, len(groups))
	}
	if got := len(everyOf(main, classed("lane"))); got != len(lanes) {
		pc.t.Errorf("(p) %s: lists %d sources of %d", path, got, len(lanes))
	}
	if got := len(everyOf(main, classed("pl"))); got != listed {
		pc.t.Errorf("(p) %s: lists %d plans of %d", path, got, listed)
	}
	for _, g := range everyOf(main, classed("pg")) {
		genv, _ := attr(g, "data-env")
		gstack, _ := attr(g, "data-stack")
		k := stackKey{genv, gstack}
		says := first(g, classed("pg-main"))
		if got := strings.Contains(folded(says), "needs apply"); got != needs[k] {
			pc.t.Errorf("(p) %s: %s@%s says it needs an apply: %v, want %v: %q", path, gstack, genv, got, needs[k], folded(says))
		}
		if _, has := heads[k]; has != (first(says, classed("stamp")) != nil) {
			pc.t.Errorf("(p) %s: %s@%s judges a default branch's plan: %v, and the reader may read one: %v", path, gstack, genv, !has, has)
		}
	}
	more := slices.ContainsFunc(everyOf(main, isTag("a")), func(a *html.Node) bool { return folded(a) == "Older plans" })
	if more != cut {
		pc.t.Errorf("(p) %s: %d plans and the page links older plans: %v", path, total, more)
	}
}

func (pc *pageCheck) runs(env string) {
	count := pc.rows.countRuns(env, "")
	path := "/ui/runs?env=" + env
	main := pc.page(path, map[string]int{"runs": count}, func(n *html.Node) (string, int, bool) {
		if up(n, labelledBy("h-applies")) != nil && up(n, isTag("h2")) != nil {
			return "runs", count, true
		}
		return "", 0, false
	})
	if got := rowsOf(main); got != min(count, runsPage) {
		pc.t.Errorf("(p) %s: lists %d of %d runs", path, got, count)
	}
	heading := first(main, labelledBy("h-applies"))
	got, ok := readFig(first(first(heading, isTag("h2")), classed("n")))
	want := fig{n: min(count, runsPage), floor: count > runsPage}
	if !ok || got != want {
		pc.t.Errorf("(p) %s: runs count is %s, want %s", path, got, want)
	}
	pc.checkOlderRuns(path, main, count)
}

func (pc *pageCheck) checkOlderRuns(path string, main *html.Node, count int) {
	shown := strings.Contains(folded(first(main, classed("card-foot"))), "Older runs are left out.")
	if shown != (count > runsPage) {
		pc.t.Errorf("(p) %s: %d runs and an older runs notice: %v", path, count, shown)
	}
}

// tabEnv is the environment of the tab whose count n is.
func tabEnv(n *html.Node) (string, bool) {
	a := up(n, isTag("a"))
	if a == nil || up(a, classed("tabs")) == nil {
		return "", false
	}
	href, _ := attr(a, "href")
	u, err := url.Parse(href)
	if err != nil {
		return "", false
	}
	return u.Query().Get("env"), true
}

// livePlans counts the plans of env of a live status.
func (pc *pageCheck) livePlans(env string) int {
	n := 0
	for _, s := range liveStatuses {
		n += pc.rows.countPlans(env, "", s)
	}
	return n
}

// opens holds Approvals, Plans, and Runs with no ?env= to the environment
// they open on: the one with the most plans that wait, the most live
// plans, and the most plans that apply, then failed runs, then live
// plans, the first of the tabs on a tie. writ serve reads 200 plans of
// each status, so with more in any environment the scores it compares
// may differ from the rows', and only a tab must be current.
func (pc *pageCheck) opens() {
	cut := false
	for _, env := range pc.rd.envs {
		for _, s := range liveStatuses {
			cut = cut || pc.rows.countPlans(env, "", s) > waitRead
		}
	}
	for _, c := range []struct {
		path  string
		score func(env string) []int
	}{
		{"/ui/approvals", func(env string) []int { return []int{pc.rows.countPlans(env, "", "pending")} }},
		{"/ui/plans", func(env string) []int { return []int{pc.livePlans(env)} }},
		{"/ui/runs", func(env string) []int {
			return []int{pc.rows.countPlans(env, "", "applying"), pc.w.failed[env], pc.livePlans(env)}
		}},
	} {
		p := pc.b.get(c.path)
		if p.status != 200 || p.doc == nil {
			pc.t.Fatalf("%s: %d", c.path, p.status)
		}
		var tabs []string
		current := ""
		for _, a := range everyOf(first(p.doc, classed("tabs")), isTag("a")) {
			href, _ := attr(a, "href")
			u, _ := url.Parse(href)
			if _, ok := attr(a, "aria-current"); ok {
				current = u.Query().Get("env")
			}
			if u.Query().Get("env") == "*" {
				continue // the All tab, which a list never opens on
			}
			tabs = append(tabs, u.Query().Get("env"))
		}
		if len(pc.rd.envs) == 0 {
			continue
		}
		want, top := "", []int(nil)
		for _, env := range tabs {
			if sc := c.score(env); want == "" || slices.Compare(sc, top) > 0 {
				want, top = env, sc
			}
		}
		switch {
		case current == "":
			pc.t.Errorf("(p) %s: no tab is current, of %q", c.path, tabs)
		case !cut && current != want:
			pc.t.Errorf("(p) %s: opens on %s, want %s of %q", c.path, current, want, tabs)
		}
	}
}

// someStacks are stacks of env to open: the first and last the reader may
// read with state, one a plan names and none has state of, and one that
// does not exist.
func (pc *pageCheck) someStacks(env string) []string {
	var state, planned []string
	for k, s := range pc.w.stacks {
		switch {
		case k.env != env:
		case s.state:
			state = append(state, k.stack)
		case s.live() > 0:
			planned = append(planned, k.stack)
		}
	}
	slices.Sort(state)
	slices.Sort(planned)
	out := []string{"web-missing"}
	if len(state) > 0 {
		out = append(out, state[0], state[len(state)-1])
	}
	if len(planned) > 0 {
		out = append(out, planned[0])
	}
	return slices.Compact(out)
}

// stackFacts are what the sentences of a stack's page rest on: whether it
// has state, an index, and a drift check, and how many resources.
func (pc *pageCheck) stackFacts(env, stack string) map[string]int {
	s := pc.w.stacks[stackKey{env, stack}]
	if s == nil {
		s = &stackTruth{plans: map[string]int{}}
	}
	return map[string]int{"state": b2i(s.state), "indexed": b2i(pc.rows.indexed[stackKey{env, stack}]), "resources": s.resources, "checked": b2i(s.check != "")}
}

// stack checks a stack's four views. Plans goes through pc.plans.
func (pc *pageCheck) stack(env, stack string) {
	facts := pc.stackFacts(env, stack)
	base := url.Values{"env": {env}, "stack": {stack}}
	drift := pc.driftRule(env, stack)
	main := pc.page("/ui/stack?"+base.Encode(), facts, drift)
	if s := pc.w.stacks[stackKey{env, stack}]; s != nil && s.resources > 0 {
		sum := 0
		for _, n := range everyOf(first(main, classed("svc-strip")), classed("n")) {
			f, _ := readFig(n)
			sum += f.n
		}
		if sum != s.resources {
			pc.t.Errorf("(p) %s@%s resources: the strip counts %d of %d", stack, env, sum, s.resources)
		}
	}
	base.Set("view", "drift")
	pc.page("/ui/stack?"+base.Encode(), facts, drift)
	runs := pc.rows.countRuns(env, stack)
	facts["runs"] = runs
	base.Set("view", "runs")
	path := "/ui/stack?" + base.Encode()
	main = pc.page(path, facts, drift)
	pc.checkOlderRuns(path, main, runs)
	if got := rowsOf(main); got != min(runs, runsPage) {
		pc.t.Errorf("(p) %s@%s runs: lists %d of %d", stack, env, got, runs)
	}
}

// driftRule names the numbers every view of a stack shows, and those of
// its drift and resources views: the resources its index holds, the
// changes its newest check found outside OpenTofu and in the code, and
// those shown. A count of the resources view is of the index, the one
// document of the view, so it is a field; stack checks the strip's sum.
func (pc *pageCheck) driftRule(env, stack string) figureRule {
	return func(n *html.Node) (string, int, bool) {
		s := pc.w.stacks[stackKey{env, stack}]
		if s == nil {
			return "", 0, false
		}
		switch {
		case up(n, classed("page-head")) != nil:
			return "resources of the index", s.resources, true
		case up(n, classed("tabs")) != nil:
			return "changes the drift check found", s.driftOut + s.driftCode, true
		case up(n, isTag("h2")) != nil && up(n, labelledBy("h-drift")) != nil:
			return "changes the drift check found", s.driftOut + s.driftCode, true
		case up(n, labelledBy("h-drift-history")) != nil:
			return "recent drift checks", field, true
		case up(n, classed("svc-strip")) != nil, up(n, classed("bar")) != nil, up(n, func(n *html.Node) bool { id, _ := attr(n, "id"); return id == "index-rows" }) != nil:
			return "resources of a category, a group, or the drift check", field, true
		case up(n, func(n *html.Node) bool { id, _ := attr(n, "id"); return id == "matches" }) != nil:
			return "resources that match", field, true
		}
		m := up(n, classed("meta"))
		if m == nil || up(m, labelledBy("h-drift")) == nil {
			return "", 0, false
		}
		switch slices.Index(everyOf(m, classed("n")), n) {
		case 0:
			return "changes outside OpenTofu", s.driftOut, true
		case 1:
			return "changes the code would make", s.driftCode, true
		case 2:
			return "changes shown", s.driftOut + s.driftCode, true
		}
		return "", 0, false
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// repos holds the stacks counted of each repository to what writ serve
// found at its head, and each repository's page to the same.
func (pc *pageCheck) repos() {
	found := map[string]int{}
	for _, name := range pc.repoNames() {
		var doc struct {
			Stacks []json.RawMessage `json:"stacks"`
		}
		pc.getJSON("/ui/repos/"+name+"?as=json", &doc)
		found[name] = len(doc.Stacks)
		pc.page("/ui/repos/"+name, map[string]int{"found": len(doc.Stacks)}, func(n *html.Node) (string, int, bool) {
			if up(n, labelledBy("h-found")) != nil && up(n, isTag("h2")) != nil {
				return "stacks found", len(doc.Stacks), true
			}
			if up(n, isTag("dd")) != nil {
				return "files of the commit read", field, true
			}
			return "", 0, false
		})
	}
	pc.page("/ui/repos", map[string]int{}, func(n *html.Node) (string, int, bool) {
		tr := up(n, isTag("tr"))
		if tr == nil {
			return "", 0, false
		}
		name := folded(first(first(tr, isTag("th")), isTag("a")))
		want, ok := found[name]
		return "stacks found in " + name, want, ok
	})
}

func (pc *pageCheck) repoNames() []string {
	var doc struct {
		Repos []struct {
			Name string `json:"name"`
		} `json:"repos"`
	}
	pc.getJSON("/ui/repos?as=json", &doc)
	var names []string
	for _, r := range doc.Repos {
		names = append(names, r.Name)
	}
	return names
}

func (pc *pageCheck) getJSON(path string, into any) {
	pc.t.Helper()
	p := pc.b.get(path)
	if p.status != 200 || json.Unmarshal([]byte(p.body), into) != nil {
		pc.t.Fatalf("%s: %d %.300s", path, p.status, p.body)
	}
}

// start holds Getting started's counts: the stacks found in every
// repository, those served, and the plans of every environment.
func (pc *pageCheck) start() {
	stacks, served := 0, 0
	for _, name := range pc.repoNames() {
		var doc struct {
			Stacks []struct {
				Served []string `json:"served"`
			} `json:"stacks"`
		}
		pc.getJSON("/ui/repos/"+name+"?as=json", &doc)
		for _, s := range doc.Stacks {
			stacks++
			if len(s.Served) > 0 {
				served++
			}
		}
	}
	plans := 0
	for _, env := range pc.rd.envs {
		plans += pc.rows.countPlans(env, "", "")
	}
	pc.page("/ui/start", map[string]int{"plans": plans}, func(n *html.Node) (string, int, bool) {
		li := up(n, isTag("li"))
		if li == nil {
			return "", 0, false
		}
		switch label := folded(first(li, isTag("strong"))); {
		case label == "Stacks found" && slices.Index(everyOf(li, classed("n")), n) == 0:
			return "stacks found", stacks, true
		case label == "Stacks found":
			return "stacks served", served, true
		case label == "First plan":
			return "plans", plans, true
		}
		return "", 0, false
	})
}

// config holds access to the config it reads, who you are to the session
// it reads, and settings to the words it may say.
func (pc *pageCheck) config() {
	var cfg struct {
		Grants    []json.RawMessage `json:"grants"`
		Teams     []json.RawMessage `json:"teams"`
		Approvals []struct {
			Rule int `json:"rule"`
			Need int `json:"need"`
		} `json:"approvals"`
	}
	pc.getJSON("/ui/access?as=json", &cfg)
	pc.page("/ui/access", map[string]int{"approval-rules": len(cfg.Approvals)}, func(n *html.Node) (string, int, bool) {
		if td := up(n, isTag("td")); td != nil {
			if label, _ := attr(td, "data-label"); label == "Needs" {
				id, _ := attr(up(td, isTag("tr")), "id")
				for _, a := range cfg.Approvals {
					if id == fmt.Sprintf("approval-rule-%d", a.Rule) {
						return "the approvals rule " + strconv.Itoa(a.Rule) + " needs", a.Need, true
					}
				}
			}
		}
		h := up(n, isTag("h2"))
		if h == nil {
			return "", 0, false
		}
		switch id, _ := attr(h, "id"); id {
		case "h-grants":
			return "grants", len(cfg.Grants), true
		case "h-teams":
			return "teams", len(cfg.Teams), true
		case "h-approval-rules":
			return "approval rules", len(cfg.Approvals), true
		}
		return "", 0, false
	})
	var me struct {
		Teams  []string          `json:"teams"`
		Grants []json.RawMessage `json:"grants"`
	}
	pc.getJSON("/ui/whoami?as=json", &me)
	facts := map[string]int{"teams": len(me.Teams), "grants": len(me.Grants)}
	pc.page("/ui/whoami", facts, func(n *html.Node) (string, int, bool) {
		if h := up(n, isTag("h2")); h != nil && strings.HasPrefix(folded(h), "What you may do") {
			return "the reader's grants", len(me.Grants), true
		}
		return "", 0, false
	})
	pc.page("/ui/settings", facts, func(*html.Node) (string, int, bool) { return "", 0, false })
}
