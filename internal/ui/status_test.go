package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/server"
)

// Every status a plan, a run, a drift check, a policy decision, or the
// server's health can have renders as a stamp of its tone, so none
// renders as a plain grey stamp, and a status no table knows does.
func TestStatusStamps(t *testing.T) {
	t.Parallel()
	a, err := loadAssets()
	if err != nil {
		t.Fatal(err)
	}
	u := &UI{assets: a, now: time.Now}
	if u.tmpl, err = parseTemplates(u); err != nil {
		t.Fatal(err)
	}
	tones := map[string]string{
		"planning": "run", "applying": "run",
		"ready": "wait", "drifted": "wait", "warned": "wait",
		"applied": "ok", "clean": "ok", "ok": "ok", "passed": "ok", "allowed": "ok",
		"refused": "bad", "failed": "bad", "failing": "bad", "denied": "bad", "auth-failed": "bad", "error": "bad",
		"expired": "void", "superseded": "void", "rejected": "void",
		"no-changes": "none", "preview": "none",
		"unheard-of": "",
	}
	for _, s := range server.PlanStatuses {
		if _, ok := tones[s]; !ok {
			t.Errorf("plan status %s is missing from the test", s)
		}
	}
	for status, tone := range tones {
		t.Run(status, func(t *testing.T) {
			class := "stamp"
			if tone != "" {
				class += " stamp-" + tone
			}
			want := fmt.Sprintf(`<span class="%s status-%s"><span class="dot" aria-hidden="true"></span>%s</span>`, class, status, status)
			var b bytes.Buffer
			if err := u.tmpl.ExecuteTemplate(&b, "status", status); err != nil {
				t.Fatal(err)
			}
			if b.String() != want {
				t.Errorf("got  %s\nwant %s", b.String(), want)
			}
		})
	}
}

func TestPlanLinksToMergedPlan(t *testing.T) {
	t.Parallel()
	a, err := loadAssets()
	if err != nil {
		t.Fatal(err)
	}
	u := &UI{assets: a, now: time.Now}
	if u.tmpl, err = parseTemplates(u); err != nil {
		t.Fatal(err)
	}
	p := server.PlanInfo{
		ID: strings.Repeat("a", 32), MergedPlan: strings.Repeat("b", 32),
		Env: "prod", Status: server.PlanReady, Stacks: []server.PlanStack{{Stack: "app"}},
		Source:       server.PlanSourceInfo{Kind: server.SourceCommit, Ref: "refs/heads/topic"},
		ApplyVerdict: &server.ApplyVerdict{Reason: server.ApplyNotDefaultBranch, Sentence: "Use the merged plan to apply"},
	}
	var b bytes.Buffer
	if err := u.tmpl.ExecuteTemplate(&b, "plan", &page{Session: &server.Session{}, Data: newPlanView(&p, "", 1)}); err != nil {
		t.Fatal(err)
	}
	want := `href="/ui/plans/` + p.MergedPlan + `">Open merged plan</a>`
	if !strings.Contains(b.String(), want) || strings.Contains(b.String(), "/"+p.ID+"/apply") {
		t.Fatal("the review plan should link to the merged plan while its own apply stays disabled")
	}
}

// A note is a flex box, so its text sits in one child beside its icon:
// text and a time loose in it would be set apart, as "Expired 19:34 UTC
// . It can no longer be applied." was.
func TestNoteHoldsItsTextInOneBox(t *testing.T) {
	t.Parallel()
	a, err := loadAssets()
	if err != nil {
		t.Fatal(err)
	}
	u := &UI{assets: a, now: time.Now}
	if u.tmpl, err = parseTemplates(u); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	for _, p := range []server.PlanInfo{
		{ID: id, Status: "expired", ExpiresAt: "2026-11-18T19:34:00Z"},
		{ID: id, Status: "superseded", SupersededWhy: "a newer plan of app was saved"},
	} {
		t.Run(p.Status, func(t *testing.T) {
			p.Ref, p.Env, p.Stacks, p.Origin = "ref1", "prod", []server.PlanStack{{Stack: "app"}}, json.RawMessage(`{}`)
			var b bytes.Buffer
			if err := u.tmpl.ExecuteTemplate(&b, "plan", &page{Session: &server.Session{Person: "gitlab/user/2002"}, Data: newPlanView(&p, "", 1)}); err != nil {
				t.Fatal(err)
			}
			root, err := html.Parse(&b)
			if err != nil {
				t.Fatal(err)
			}
			notes := 0
			var walk func(*html.Node)
			walk = func(n *html.Node) {
				if n.Type == html.ElementNode && slices.Contains(strings.Fields(attrOf(n, "class")), "note") {
					notes++
					var boxes []string
					for c := n.FirstChild; c != nil; c = c.NextSibling {
						switch {
						case c.Type == html.TextNode && strings.TrimSpace(c.Data) != "":
							boxes = append(boxes, fmt.Sprintf("%q", c.Data))
						case c.Type == html.ElementNode && c.Data != "svg":
							boxes = append(boxes, "<"+c.Data+">")
						}
					}
					if len(boxes) > 1 {
						t.Errorf("a note sets apart %s", strings.Join(boxes, ", "))
					}
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c)
				}
			}
			walk(root)
			if notes == 0 {
				t.Error("the page shows no note")
			}
		})
	}
}

// attrOf is n's attribute key, "" when it has none.
func attrOf(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// A plan's page offers Plan again when the plan cannot apply and a plan
// of the default branch is the way on, and never for a plan that still
// can, or one whose next step is its merge.
func TestPlanOfferPlanAgain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, status, ref, newer, blocked string
		kind                              string
		want                              bool
	}{
		{"a plan that waits", server.PlanReady, "refs/heads/main", "", "", server.SourceCommit, false},
		{"an approved plan", server.PlanReady, "refs/heads/main", "", "", server.SourceCommit, false},
		{"an applied plan", server.PlanApplied, "refs/heads/main", "", "", server.SourceCommit, false},
		{"a plan with no changes", server.PlanNoChanges, "refs/heads/main", "", "", server.SourceCommit, false},
		{"a failed plan", server.PlanFailed, "refs/heads/main", "", "", server.SourceCommit, true},
		{"an expired plan", server.PlanExpired, "refs/heads/feat", "", "", server.SourceCommit, true},
		{"a superseded plan", server.PlanSuperseded, "", "", "", server.SourceCommit, true},
		{"a stale plan", server.PlanReady, "refs/heads/feat", strings.Repeat("b", 32), "", server.SourceCommit, true},
		{"a plan of a commit with no branch that cannot apply", server.PlanReady, "", "", "plan aaaa is of a commit with no branch", server.SourceCommit, true},
		{"a branch's plan that waits for its merge", server.PlanReady, "refs/heads/feat", "", "plan aaaa is of branch feat", server.SourceCommit, false},
		{"a plan of files a client sent", server.PlanFailed, "", "", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := server.PlanInfo{ID: strings.Repeat("a", 32), Env: "prod", Status: tc.status, Stacks: []server.PlanStack{{Stack: "app"}}, NewerPlan: tc.newer,
				Source: server.PlanSourceInfo{Kind: tc.kind, Ref: tc.ref}}
			if tc.newer != "" {
				p.ApplyVerdict = &server.ApplyVerdict{Reason: server.ApplyStale}
			} else if tc.blocked != "" {
				p.ApplyVerdict = &server.ApplyVerdict{Reason: server.ApplyNotDefaultBranch, Sentence: tc.blocked}
			}
			if got := offerOf(&p).PlanAgain; got != tc.want {
				t.Errorf("the page offers Plan again: %v, want %v", got, tc.want)
			}
		})
	}
}

// A plan's page calls a ready plan stale by the rule the Plans list uses,
// whether a newer plan of its stack@env or of its merge request replaced
// it, and names the plan that did.
func TestPlanOfferStale(t *testing.T) {
	t.Parallel()
	a, b := strings.Repeat("a", 32), strings.Repeat("b", 32)
	for _, tc := range []struct {
		name, newer, superseded, want string
	}{
		{"a plan that waits", "", "", ""},
		{"a plan with a newer plan", b, "", b},
		{"a plan a newer plan of its merge request replaced", "", b, b},
		{"a plan that names itself", "", a, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := server.PlanInfo{ID: a, Env: "prod", Status: server.PlanReady, Stacks: []server.PlanStack{{Stack: "app"}}, NewerPlan: tc.newer, SupersededBy: tc.superseded}
			o := offerOf(&p)
			if o.Stale != (tc.want != "") || o.Replaced != tc.want {
				t.Errorf("stale %v, replaced by %q; want replaced by %q", o.Stale, o.Replaced, tc.want)
			}
			if stale := planSteps(&p)[1].Note == planStale; stale != (tc.want != "") {
				t.Errorf("the apply step says stale: %v", stale)
			}
		})
	}
}

func TestPlanApplyForm(t *testing.T) {
	t.Parallel()
	a, err := loadAssets()
	if err != nil {
		t.Fatal(err)
	}
	u := &UI{assets: a, now: time.Now}
	if u.tmpl, err = parseTemplates(u); err != nil {
		t.Fatal(err)
	}
	const action = `action="/ui/plans/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/apply"`
	for _, tc := range []struct {
		name    string
		verdict server.ApplyVerdict
		want    string
		form    bool
	}{
		{"ready", server.ApplyVerdict{}, "Apply this plan", true},
		{"preview", server.ApplyVerdict{Reason: server.ApplyNotDefaultBranch}, "Preview only", false},
		{"policy deny", server.ApplyVerdict{Reason: server.ApplyPolicyDenied, Sentence: "A policy denies this apply"}, "A policy denies this apply", false},
		{"changed sources", server.ApplyVerdict{Reason: server.ApplySourceChanged, Sentence: "The stack's sources changed",
			Fix: "Run writ apply --remote BBBBBBBBBBBBBBBBBBBBBBBBBB.", FixPlan: "BBBBBBBBBBBBBBBBBBBBBBBBBB"},
			`The stack&#39;s sources changed.</span> <a href="/ui/plans/BBBBBBBBBBBBBBBBBBBBBBBBBB">Open the new plan</a>`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := server.PlanInfo{ID: strings.Repeat("a", 32), Ref: "ref", Env: "prod", Stacks: []server.PlanStack{{Stack: "app"}}, Status: server.PlanReady, ApplyVerdict: &tc.verdict}
			var b bytes.Buffer
			if err := u.tmpl.ExecuteTemplate(&b, "plan", &page{Session: &server.Session{}, Data: newPlanView(&p, "", 1)}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(b.String(), tc.want) || strings.Contains(b.String(), action) != tc.form ||
				strings.Contains(b.String(), "Run writ apply") || strings.Contains(b.String(), "/approve") || strings.Contains(b.String(), "/reject") {
				t.Fatalf("unexpected plan page: %s", b.String())
			}
		})
	}
}
