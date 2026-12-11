package ui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"golang.org/x/net/html"
)

// TestOverviewAndSidebarCount checks that the overview's cards and alerts,
// the sidebar's counts, and the Stacks page follow the plans and runs
// writ serve holds while a plan waits for apply and after its run fails.
func TestOverviewAndSidebarCount(t *testing.T) {
	f := newFixture(t)
	id := f.planMain()
	b := f.browser()
	b.signIn("/ui/")

	p := b.get("/ui/")
	if got := classTexts(p.doc, "stat"); !slices.Equal(got, []string{
		"Applying00 planning",
		"Failed0runs in the last 24 hours",
		"Drifted0of 0 stacks checked",
	}) {
		t.Errorf("the stat cards with a plan that waits: %q", got)
	}
	if got := classTexts(p.doc, "count"); !slices.Contains(got, "1 need action") {
		t.Errorf("the sidebar's counts lack the plan that waits or its stack: %q", got)
	}
	if got := stackRows(b.get("/ui/stacks").doc); !slices.Equal(got, []string{"network prod waiting 1 ready no state yet"}) {
		t.Errorf("the Stacks page: %q", got)
	}

	if q := b.get("/ui/stacks?find=NET"); len(stackRows(q.doc)) != 1 {
		t.Errorf("the filter NET lost network: %s", text(q.doc))
	}
	if q := b.get("/ui/stacks?find=queue"); len(stackRows(q.doc)) != 0 || !strings.Contains(text(q.doc), "0 stacks match “queue”") {
		t.Errorf("the filter queue kept a stack: %s", text(q.doc))
	}

	run := f.apply(id)
	p = b.get("/ui/")
	if got := classTexts(p.doc, "stat"); len(got) != 3 || got[1] != "Failed1runs in the last 24 hours" {
		t.Errorf("the stat cards after a failed run: %q", got)
	}
	alerts := classTexts(p.doc, "alerts")
	if len(alerts) != 1 || !strings.Contains(alerts[0], "Run failed network@prod") {
		t.Errorf("no alert of the failed run: %q", alerts)
	}
	found := false
	each(p.doc, func(n *html.Node) {
		if h, _ := attr(n, "href"); n.Data == "a" && h == "/ui/runs/"+run {
			found = true
		}
	})
	if !found {
		t.Errorf("no alert links the run %s", run)
	}
}

// TestOverviewPastTheList checks that the overview and the sidebar never
// read as all clear from a list writ serve cut short: network's drift,
// behind 200 stacks named before it, still counts and alerts, 200 more
// plans that wait than writ serve reads mark the counts as floors, and
// the Stacks page says it left network out.
func TestOverviewPastTheList(t *testing.T) {
	f := newFixture(t)
	id := f.planMain()
	f.driftCheck()
	ctx := context.Background()
	for i := range 200 {
		if _, err := f.store.ReplaceIndex(ctx, control.IndexWrite{Env: "prod", Stack: fmt.Sprintf("a%03d", i), Backend: control.BackendHTTP, Version: 1, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	b := f.browser()
	b.signIn("/ui/")

	p := b.get("/ui/")
	if got := classTexts(p.doc, "stat"); len(got) != 3 || got[2] != "Drifted1of 2 stacks checked" {
		t.Errorf("the stat cards with network's drift past the list: %q", got)
	}
	if got := classTexts(p.doc, "alerts"); len(got) != 1 || !strings.Contains(got[0], "Drift found network@prod") {
		t.Errorf("no alert of network's drift: %q", got)
	}
	if body := strings.Join(strings.Fields(text(p.doc)), " "); strings.Contains(body, "No drift, no failed run in the last 24 hours, no plan about to expire") || !strings.Contains(body, "Stacks with state 202") {
		t.Errorf("the overview with 202 stacks: %s", body)
	}

	raw := controltest.Raw(t, f.loc)
	cols, err := raw.QueryContext(ctx, "SELECT * FROM plans WHERE id = ?", id)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cols.Columns()
	cols.Close()
	if err != nil {
		t.Fatal(err)
	}
	pick := slices.Clone(names)
	for i, c := range pick {
		switch c {
		case "ref", "id":
			pick[i] = c + " || ?"
		case "seq":
			pick[i] = "seq - ?"
		case "tofu_state":
			// A plan with no OpenTofu state is never stale, so the 200
			// copies crowd the read as plans that wait.
			pick[i] = "NULL"
		}
	}
	for i := range 200 {
		suffix := fmt.Sprintf("-%d", i)
		args := []any{}
		for _, c := range names {
			switch c {
			case "ref", "id":
				args = append(args, suffix)
			case "seq":
				args = append(args, i+1)
			}
		}
		if _, err := raw.ExecContext(ctx, "INSERT INTO plans ("+strings.Join(names, ", ")+") SELECT "+strings.Join(pick, ", ")+" FROM plans WHERE id = ?", append(args, id)...); err != nil {
			t.Fatal(err)
		}
	}
	// prod holds network and the 200 stacks named before it, and with
	// plans left unread its count of stacks is a floor. network has state
	// and comes after the 200 stacks listed, so the Stacks page leaves it
	// out and says so, and never lists it as a stack with no state.
	q := b.get("/ui/stacks")
	if got := stackRows(q.doc); len(got) != 200 || slices.ContainsFunc(got, func(r string) bool { return strings.HasPrefix(r, "network ") }) {
		t.Errorf("the Stacks page with 201 plans that wait lists %d rows: %q", len(got), got[:min(len(got), 3)])
	}
	if got := strings.Join(classTexts(q.doc, "card-foot"), " | "); !strings.Contains(got, "so 1 more in prod is not listed") || !strings.Contains(got, "newest 200 plans of each status in prod") {
		t.Errorf("the Stacks page's foot with 201 plans that wait: %q", got)
	}
	// The palette lists the same stacks, so it says the list is cut.
	var pal struct {
		StacksMore bool `json:"stacks_more"`
	}
	if p := b.get("/ui/palette"); p.status != 200 || json.Unmarshal([]byte(p.body), &pal) != nil || !pal.StacksMore {
		t.Errorf("GET /ui/palette with 201 stacks: %d stacks_more %v", p.status, pal.StacksMore)
	}
}

// stackRows is the text of each row of the Stacks page.
func stackRows(doc *html.Node) []string {
	var out []string
	each(doc, func(n *html.Node) {
		if n.Data == "tr" && inside(n, "tbody") {
			out = append(out, strings.Join(strings.Fields(text(n)), " "))
		}
	})
	return out
}

// classTexts is the text of each element whose class list holds class.
func classTexts(doc *html.Node, class string) []string {
	var out []string
	each(doc, func(n *html.Node) {
		if c, _ := attr(n, "class"); slices.Contains(strings.Fields(c), class) {
			out = append(out, strings.Join(strings.Fields(text(n)), " "))
		}
	})
	return out
}

// TestWaitingToApply checks that the overview and the stack page list the
// default branch's plan that waits for its apply, that a plan of another
// branch is never listed, that the plan drops out once its run ends, and
// that the old link to the plans that need an apply lands on the list.
func TestWaitingToApply(t *testing.T) {
	f := newFixture(t)
	f.plan(nil)
	id := f.planMain()
	b := f.browser()
	b.signIn("/ui/")

	waiting := func(path string) []string {
		t.Helper()
		p := b.get(path)
		checkPage(t, p, "")
		sec := first(p.doc, func(n *html.Node) bool { v, _ := attr(n, "aria-labelledby"); return v == "h-pending" })
		if sec == nil {
			return nil
		}
		var rows []string
		each(sec, func(n *html.Node) {
			if h, _ := attr(n, "href"); n.Data == "a" && hasClass(n, "row") {
				rows = append(rows, h+" "+strings.Join(strings.Fields(text(n)), " "))
			}
		})
		return rows
	}
	for _, path := range []string{"/ui/", "/ui/stack?env=prod&stack=network"} {
		got := waiting(path)
		if len(got) != 1 || !strings.HasPrefix(got[0], "/ui/plans/"+id+" network@prod ready") || !strings.Contains(got[0], "Review and apply") {
			t.Errorf("%s lists %q, want the plan %s of main", path, got, id)
		}
	}

	b.follow = false
	for from, to := range map[string]string{"/ui/plans?view=apply&env=prod": "/ui/?env=prod#h-pending", "/ui/plans?view=apply": "/ui/#h-pending"} {
		if p := b.get(from); p.status != 303 || p.header.Get("Location") != to {
			t.Errorf("the old link %s to the plans that need an apply returns %d to %q, want %q", from, p.status, p.header.Get("Location"), to)
		}
	}
	b.follow = true

	f.apply(id)
	if got := waiting("/ui/"); len(got) != 0 {
		t.Errorf("the overview lists %q after the plan's run failed", got)
	}
	if got := waiting("/ui/stack?env=prod&stack=network"); got != nil {
		t.Errorf("the stack page has a list %q after the plan's run failed", got)
	}
}
