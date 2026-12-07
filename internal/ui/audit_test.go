package ui_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
	"github.com/mr-karan/writ/internal/server"
)

// auditUIFixture configures three people roles on the control UI:
// - nora: reads network@prod only
// - rita: reads every stack in every environment
// - root: admin on every stack in every environment
func auditUIFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureOn(t, controltest.SQLite, `
team "net_readers" {
  issuer = "sso"
  match  = { groups = ["acme/net-readers"] }
}

team "all_readers" {
  issuer = "sso"
  match  = { groups = ["acme/all-readers"] }
}

team "admins" {
  issuer = "sso"
  match  = { groups = ["acme/admins"] }
}

grant {
  teams  = ["net_readers"]
  stacks = ["network"]
  envs   = ["prod"]
  can    = ["read"]
}

grant {
  teams  = ["all_readers"]
  stacks = ["**"]
  envs   = ["*"]
  can    = ["read"]
}

grant {
  teams  = ["admins"]
  stacks = ["**"]
  envs   = ["*"]
  can    = ["admin"]
}
`)
}

func signInGroup(f *fixture, sub, name, group string) *browser {
	f.t.Helper()
	claims, info := oidctest.GitLabPerson()
	claims["sub"], claims["preferred_username"], claims["groups_direct"] = sub, name, []string{group}
	info["sub"], info["preferred_username"], info["groups"] = sub, name, []string{"acme", group}
	f.is.SetPerson(claims, info)
	b := f.browser()
	b.signIn("/ui/")
	return b
}

// /ui/audit enforces the same per-row visibility rules as GET /v1/audit:
// a reader of one stack sees only that stack's rows and env-wide rows of
// that env; a reader of every stack sees no server-wide rows; only an
// admin on every stack in every environment sees server-wide rows.
func TestAuditPageAuthorization(t *testing.T) {
	f := auditUIFixture(t)
	at := f.clock.Now().Add(-time.Hour).Truncate(time.Second)
	for i, e := range []control.Entry{
		{Request: "AUDNET00000000000000000001", Env: "prod", Stacks: []string{"network"}, Op: "plan", Method: "POST", Route: "/v1/plans", Status: 202, Principal: "alice-ci", PrincipalKind: "ci-job", Person: "gitlab/user/1001", Decision: control.Allowed},
		{Request: "AUDAPP00000000000000000002", Env: "prod", Stacks: []string{"app"}, Op: "plan", Method: "POST", Route: "/v1/plans", Status: 202, Principal: "bob-dev", PrincipalKind: "person", Person: "gitlab/user/2002", Decision: control.Allowed},
		{Request: "AUDENV00000000000000000003", Env: "prod", Op: "read", Method: "GET", Route: "/v1/applies", Status: 200, Principal: "carol", PrincipalKind: "person", Person: "gitlab/user/3003", Decision: control.Allowed},
		{Request: "AUDSTG00000000000000000004", Env: "staging", Stacks: []string{"network"}, Op: "read", Method: "GET", Route: "/v1/applies", Status: 200, Principal: "dave", PrincipalKind: "person", Person: "gitlab/user/4004", Decision: control.Allowed},
		{Request: "AUDSRV00000000000000000005", Kind: "started", Decision: control.NoDecision, Reason: "writ audit-test-srv"},
	} {
		e.At = at.Add(time.Duration(i) * time.Second)
		if e.Kind == "" {
			e.Kind = "request"
		}
		if err := f.store.Audit(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}

	nora := signInGroup(f, "7001", "nora", "acme/net-readers")
	rita := signInGroup(f, "7002", "rita", "acme/all-readers")
	root := signInGroup(f, "7003", "root", "acme/admins")

	for _, tc := range []struct {
		name string
		b    *browser
		want []string
		deny []string
	}{
		{
			name: "nora reads network@prod only",
			b:    nora,
			want: []string{"AUDNET00000000000000000001", "AUDENV00000000000000000003", "alice-ci", `href="#i-ci"`},
			deny: []string{"AUDAPP00000000000000000002", "AUDSTG00000000000000000004", "AUDSRV00000000000000000005", "writ audit-test-srv"},
		},
		{
			name: "rita reads every stack but not server-wide rows",
			b:    rita,
			want: []string{"AUDNET00000000000000000001", "AUDAPP00000000000000000002", "AUDENV00000000000000000003", "AUDSTG00000000000000000004"},
			deny: []string{"AUDSRV00000000000000000005", "writ audit-test-srv"},
		},
		{
			name: "root admin sees server-wide rows too",
			b:    root,
			want: []string{"AUDNET00000000000000000001", "AUDAPP00000000000000000002", "AUDSRV00000000000000000005", "writ audit-test-srv"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The reads show too, so every row the rules allow shows.
			p := tc.b.get("/ui/audit?reads=1")
			if p.status != http.StatusOK {
				t.Fatalf("GET /ui/audit?reads=1: %d %s", p.status, text(p.doc))
			}
			checkPage(t, p, "")
			for _, w := range tc.want {
				if !strings.Contains(p.body, w) {
					t.Errorf("/ui/audit lacks %q", w)
				}
			}
			for _, d := range tc.deny {
				if strings.Contains(p.body, d) {
					t.Errorf("/ui/audit leaks %q", d)
				}
			}
		})
	}

	// Filtering on an unreadable stack yields an empty page with no cursor.
	p := nora.get("/ui/audit?env=prod&stack=app")
	if p.status != http.StatusOK || strings.Contains(p.body, "AUDAPP00000000000000000002") || strings.Contains(p.body, "Older entries") {
		t.Fatalf("nora filtering on app@prod: %d", p.status)
	}
	checkPage(t, p, "")
}

// Unscoped reasons from other principals, state hashes, and client
// addresses stay out of the audit page, even for an admin.
func TestAuditPageNeverLeaksRequestSecrets(t *testing.T) {
	f := auditUIFixture(t)
	secret := "audit~ui~canary~" + rand.Text()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: f.roots}}}
	ciTok := f.token(nil)
	for _, req := range []struct {
		method, path, token, body string
	}{
		{"GET", "/v1/whoami", secret, ""},
		{"GET", "/v1/plans/" + secret, ciTok, ""},
		{"GET", "/v1/" + secret, ciTok, ""},
		{"GET", "/v1/applies?env=" + secret, ciTok, ""},
		{"GET", "/v1/applies?env=prod&stack=" + secret, ciTok, ""},
		{"POST", "/v1/plans", ciTok, `{"format":"` + secret + `"}`},
		{"POST", "/v1/runs", ciTok, `{"format":"writ.run-request/v1","plan":"` + secret + `"}`},
		{secret, "/v1/whoami", ciTok, ""},
	} {
		r, err := http.NewRequest(req.method, f.url+req.path, strings.NewReader(req.body))
		if err != nil {
			t.Fatal(err)
		}
		if req.token != "" {
			r.Header.Set("Authorization", "Bearer "+req.token)
		}
		if req.body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}

	// Seed a state-write row with a sha256 hash and an allowed row with an
	// empty reason, plus a client address on both.
	sum := sha256.Sum256([]byte("secret-state-payload"))
	hashHex := hex.EncodeToString(sum[:])
	now := f.clock.Now().Add(-time.Minute).Truncate(time.Second)
	for _, e := range []control.Entry{
		{At: now, Request: "STATEWR0000000000000000001", Kind: "request", Method: "POST", Route: "/v1/tfstate/{stack}", Status: 200, Remote: "198.51.100.42", Env: "prod", Stacks: []string{"network"}, Op: "state-write", Decision: control.Allowed, Reason: "state version 1, serial 1, lineage lin-1, sha256 " + hashHex},
		{At: now.Add(time.Second), Request: "EMPTYRS0000000000000000002", Kind: "request", Method: "GET", Route: "/v1/applies", Status: 200, Remote: "198.51.100.43", Env: "prod", Stacks: []string{"network"}, Op: "read", Principal: "nora", PrincipalKind: "person", Person: "gitlab/user/7001", Decision: control.Allowed, Reason: ""},
	} {
		if err := f.store.Audit(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}

	root := signInGroup(f, "7003", "root", "acme/admins")
	reporter := signInGroup(f, "7004", "reporter", "acme/admins")
	for _, q := range []string{"plan=", "env=prod&stack=", "person=", "env=", "op=", "cursor=", "since=", "until="} {
		reporter.get("/ui/audit?" + q + url.QueryEscape(secret))
	}
	// The control database holds the secret, so the page must hold it back.
	held := false
	for _, e := range controltest.Audit(t, f.loc, controltest.AuditFilter{Limit: 1000}) {
		held = held || strings.Contains(e.Reason, secret)
	}
	if !held {
		t.Fatal("no audit row quotes the secret; the test no longer proves the page holds it back")
	}
	// Read every page, with the reads, so no row the secret's requests
	// left is past the first or left out.
	var body strings.Builder
	for next, pages := "/ui/audit?reads=1", 0; next != ""; pages++ {
		if pages == 20 {
			t.Fatal("/ui/audit has over 20 pages")
		}
		p := root.get(next)
		if p.status != http.StatusOK {
			t.Fatalf("GET %s: %d %s", next, p.status, text(p.doc))
		}
		checkPage(t, p, "")
		body.WriteString(p.body)
		next = ""
		each(p.doc, func(n *html.Node) {
			if n.Data == "a" && strings.TrimSpace(text(n)) == "Older entries" {
				next, _ = attr(n, "href")
			}
		})
	}
	all := body.String()
	for _, forbidden := range []string{secret, hashHex, "sha256", "198.51.100.42", "198.51.100.43"} {
		if strings.Contains(all, forbidden) {
			t.Errorf("/ui/audit leaks %q", forbidden)
		}
	}
	if strings.Contains(all, "reason withheld") {
		t.Error("/ui/audit replaces refusal reasons with a withheld label")
	}
	if !strings.Contains(all, "state version 1, serial 1, lineage lin-1") {
		t.Error("/ui/audit missing state-write reason (with hash stripped)")
	}
	if !strings.Contains(all, "OTHER /v1/whoami") {
		t.Error("/ui/audit does not show nonstandard method as OTHER")
	}
	if !strings.Contains(all, "EMPTYRS0000000000000000002") {
		t.Error("/ui/audit lacks the allowed row with an empty reason")
	}
}

// /ui/audit filters work as GET parameters with scripts off, pages with the
// sealed cursor ("Older entries"), and is linked from the sidebar, plan
// pages, and run pages.
func TestAuditPageFiltersPagingAndLinks(t *testing.T) {
	f := auditUIFixture(t)
	planID := f.planMain()
	rita := signInGroup(f, "7002", "rita", "acme/all-readers")
	root := signInGroup(f, "7003", "root", "acme/admins")

	// The sidebar, plan page, and run page each link to the audit log.
	planPage := rita.get("/ui/plans/" + planID)
	if planPage.status != http.StatusOK {
		t.Fatalf("plan page: %d", planPage.status)
	}
	checkPage(t, planPage, "")
	for _, want := range []string{`href="/ui/audit"`, `href="/ui/audit?plan=` + planID + `">Plan timeline</a>`} {
		if !strings.Contains(planPage.body, want) {
			t.Errorf("plan page lacks %s", want)
		}
	}

	runID := f.apply(planID)
	runPage := rita.get("/ui/runs/" + runID)
	if runPage.status != http.StatusOK {
		t.Fatalf("run page: %d", runPage.status)
	}
	checkPage(t, runPage, "")
	if want := `href="/ui/audit?run=` + runID + `">Audit trail</a>`; !strings.Contains(runPage.body, want) {
		t.Errorf("run page lacks %s", want)
	}

	// Seed 55 rows in a clean time window to verify every filter and cursor paging.
	base := f.clock.Now().Add(-2 * time.Hour).Truncate(time.Second)
	for i := range 55 {
		e := control.Entry{
			At:            base.Add(time.Duration(i) * time.Second),
			Request:       "PAGE" + strings.Repeat("A", 20) + string(rune('A'+i/26)) + string(rune('A'+i%26)),
			Kind:          "request",
			Method:        "GET",
			Route:         "/v1/plans",
			Status:        200,
			Env:           "prod",
			Stacks:        []string{"network"},
			Op:            "read",
			Principal:     "alice",
			PrincipalKind: "person",
			Person:        "gitlab/user/1001",
			Decision:      control.Allowed,
		}
		if err := f.store.Audit(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}

	since := base.Format(time.RFC3339)
	until := base.Add(time.Minute).Format(time.RFC3339)
	q := url.Values{"env": {"prod"}, "stack": {"network"}, "person": {"gitlab/user/1001"}, "op": {"read"}, "since": {since}, "until": {until}}
	p1 := root.get("/ui/audit?" + q.Encode())
	if p1.status != http.StatusOK {
		t.Fatalf("filtered audit page 1: %d %s", p1.status, text(p1.doc))
	}
	checkPage(t, p1, "")
	if !strings.Contains(p1.body, `alice <small><code>gitlab/user/1001</code></small>`) {
		t.Errorf("the active person filter lacks the display name and secondary id")
	}
	if !strings.Contains(p1.body, "Older entries") {
		t.Fatalf("page 1 with 55 matching rows lacks Older entries link")
	}

	// Follow the "Older entries" sealed cursor link.
	var nextHref string
	each(p1.doc, func(n *html.Node) {
		if n.Data == "a" && strings.TrimSpace(text(n)) == "Older entries" {
			nextHref, _ = attr(n, "href")
		}
	})
	if nextHref == "" || !strings.Contains(nextHref, "cursor=") {
		t.Fatalf("Older entries href: %q", nextHref)
	}
	p2 := root.get(nextHref)
	if p2.status != http.StatusOK {
		t.Fatalf("filtered audit page 2: %d %s", p2.status, text(p2.doc))
	}
	checkPage(t, p2, "")
	if strings.Contains(p2.body, "Older entries") {
		t.Errorf("page 2 still has Older entries when only 5 rows remain")
	}

	// Filtering by plan and by run both render cleanly and pass render checks.
	for _, path := range []string{"/ui/audit?plan=" + planID, "/ui/audit?run=" + runID} {
		p := root.get(path)
		if p.status != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, p.status, text(p.doc))
		}
		checkPage(t, p, "")
	}
	// JSON link returns writ.audit/v0.
	if body := root.read("/ui/audit?env=prod&as=json"); !strings.Contains(string(body), `"format":"`+server.FormatAudit+`"`) {
		t.Errorf("/ui/audit?as=json: %s", body)
	}
}

func TestPlanTimelineFoldsTheBrowserApply(t *testing.T) {
	x := newTofuUI(t)
	plan := x.plan(second).Plan
	status, location, body := visit(t, x.c, "POST", x.base+"/ui/plans/"+plan.ID+"/apply", url.Values{})
	runID, ok := strings.CutPrefix(location, "/ui/runs/")
	if status != http.StatusOK || !ok {
		t.Fatalf("apply form: %d %s %s", status, location, body)
	}
	var run server.RemoteRun
	x.wait("/v1/runs/"+runID, "run", "applying", &run)
	if run.Run.Status != server.RunApplied {
		t.Fatalf("apply status: %s", run.Run.Status)
	}
	status, _, body = visit(t, x.c, "GET", x.base+"/ui/plans/"+plan.ID, nil)
	if status != http.StatusOK {
		t.Fatalf("plan page: %d %s", status, body)
	}
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var timeline string
	each(doc, func(n *html.Node) {
		if n.Data == "a" && text(n) == "Plan timeline" {
			timeline, _ = attr(n, "href")
		}
	})
	if timeline == "" {
		t.Fatal("plan page has no timeline link")
	}
	status, _, body = visit(t, x.c, "GET", x.base+timeline, nil)
	if status != http.StatusOK {
		t.Fatalf("timeline: %d %s", status, body)
	}
	doc, err = html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	each(doc, func(n *html.Node) {
		if class, _ := attr(n, "class"); class == "audit-line" {
			lines = append(lines, strings.Join(strings.Fields(text(n)), " "))
		}
	})
	want := []string{
		"tester (dev) requested plan " + short(plan.Ref),
		"plan " + short(plan.ID) + " finished with changes",
		"tester (dev) applied plan " + short(plan.ID) + " (run " + short(runID) + ")",
		"run " + short(runID) + " of plan " + short(plan.ID) + " succeeded",
	}
	i := 0
	for _, line := range lines {
		if strings.Contains(line, "asked to apply") {
			t.Fatalf("duplicate browser apply: %q", lines)
		}
		if i < len(want) && line == want[i] {
			i++
		}
	}
	if i != len(want) {
		t.Fatalf("timeline got %q, want %q in order", lines, want)
	}
}

// /ui/audit shows only the changes by default: the reads that its own
// pages, their static files, and CI polls write are left out, as GET
// /v1/audit?changes=true leaves them out. Show reads, a link that works
// with scripts off, shows every row, and every link and the filter form
// of that view keep it. An op filter shows that op's rows, reads too. The
// By column keeps a principal and its person id on one line each.
func TestAuditPageShowsChangesUnlessReadsAreAsked(t *testing.T) {
	f := auditUIFixture(t)
	at := f.clock.Now().Add(-time.Hour).Truncate(time.Second)
	for i, e := range []control.Entry{
		{Request: "CHGPLAN0000000000000000001", Env: "prod", Stacks: []string{"network"}, Op: "plan", Method: "POST", Route: "/v1/plans", Status: 202, Principal: "tester (dev)", PrincipalKind: "person", Person: "dev/tester", Decision: control.Allowed},
		{Request: "CHGREAD0000000000000000002", Env: "prod", Stacks: []string{"network"}, Op: "read", Method: "GET", Route: "/v1/applies", Status: 200, Principal: "tester (dev)", PrincipalKind: "person", Person: "dev/tester", Decision: control.Allowed},
		{Request: "CHGSTAT0000000000000000003", Method: "GET", Route: "/ui/static/", Status: 200, Decision: control.NoDecision},
		{Request: "CHGAPLY0000000000000000004", Env: "prod", Stacks: []string{"network"}, Op: "apply", Method: "POST", Route: "/v1/runs", Status: 202, Principal: "tester (dev)", PrincipalKind: "person", Person: "dev/tester", Decision: control.Allowed},
	} {
		e.At, e.Kind = at.Add(time.Duration(i)*time.Second), "request"
		if err := f.store.Audit(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	root := signInGroup(f, "7003", "root", "acme/admins")
	has := func(p page, ids ...string) string {
		var out []string
		for _, id := range ids {
			if strings.Contains(p.body, id) {
				out = append(out, id[:7])
			}
		}
		return strings.Join(out, " ")
	}
	ids := []string{"CHGPLAN0000000000000000001", "CHGREAD0000000000000000002", "CHGSTAT0000000000000000003", "CHGAPLY0000000000000000004"}
	window := "&since=" + url.QueryEscape(at.Format(time.RFC3339))

	changes := root.get("/ui/audit?since=" + url.QueryEscape(at.Format(time.RFC3339)))
	checkPage(t, changes, "")
	if got := has(changes, ids...); got != "CHGPLAN CHGAPLY" {
		t.Errorf("the default view shows %s, want CHGPLAN CHGAPLY", got)
	}
	if !strings.Contains(changes.body, `<p>CLI <code>writ audit --remote --changes --since`) {
		t.Errorf("the default view's command lacks --changes")
	}
	var readsHref string
	each(changes.doc, func(n *html.Node) {
		if n.Data == "a" && strings.TrimSpace(text(n)) == "Show reads" {
			readsHref, _ = attr(n, "href")
		}
	})
	if want := "/ui/audit?reads=1" + window; readsHref != want {
		t.Fatalf("Show reads links %q, want %q", readsHref, want)
	}
	if !strings.Contains(changes.body, `aria-current="true">Changes</a>`) || strings.Contains(changes.body, `name="reads"`) {
		t.Errorf("the default view's toggle or form:\n%s", changes.body)
	}

	reads := root.get(readsHref)
	checkPage(t, reads, "")
	if got := has(reads, ids...); got != "CHGPLAN CHGREAD CHGSTAT CHGAPLY" {
		t.Errorf("Show reads shows %s, want every row", got)
	}
	if !strings.Contains(reads.body, `aria-current="true">Show reads</a>`) || !strings.Contains(reads.body, `<input type="hidden" name="reads" value="1">`) {
		t.Errorf("the reads view's toggle or form:\n%s", reads.body)
	}
	if strings.Contains(reads.body, "--changes") {
		t.Errorf("the reads view's command has --changes")
	}
	// Every link of the reads view to the page keeps reads=1, but Changes
	// and Clear filters.
	each(reads.doc, func(n *html.Node) {
		href, _ := attr(n, "href")
		if n.Data != "a" || !strings.HasPrefix(href, "/ui/audit?") {
			return
		}
		if label := strings.TrimSpace(text(n)); label != "Changes" && !strings.Contains(href, "reads=1") {
			t.Errorf("the link %q, %s, drops reads=1", label, href)
		}
	})

	// An op filter shows that op's rows, reads too, and no toggle.
	op := root.get("/ui/audit?op=read" + window)
	if got := has(op, ids...); got != "CHGREAD" || strings.Contains(op.body, "Show reads") {
		t.Errorf("op=read shows %s", got)
	}

	// The sentence keeps "tester (dev)" on one line, and its details
	// link the person id.
	if !strings.Contains(reads.body, `<span class="by">`) || !strings.Contains(reads.body, `href="/ui/audit?person=dev%2Ftester&amp;reads=1"`) {
		t.Error("a row lacks its principal or its person's link")
	}
}

// seen is the text of n a sighted reader sees, each text node apart.
func seen(n *html.Node) string {
	var out []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if cls, _ := attr(n, "class"); cls == "sr-only" {
			return
		}
		if n.Type == html.TextNode {
			out = append(out, n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(strings.Join(out, " ")), " ")
}

// Each row of /ui/audit says what happened as one sentence led by who
// acted. Its method, path, and status, never a route pattern with
// braces, and its reason, serial, and lineage are folded in its details.
// Refusal summaries appear in the sentence and full reasons appear in
// details for a reader who may see them.
func TestAuditPageSentences(t *testing.T) {
	f := auditUIFixture(t)
	at := f.clock.Now().Add(-time.Hour).Truncate(time.Second)
	plan := strings.Repeat("b0d1a40a", 4)
	approved := strings.Repeat("5be0c1d2", 4)
	run := strings.Repeat("7a11c0de", 4)
	const lineage = "1193a10c-5631-b9aa-51d0-c1d3f4bfa548"
	alice := control.Entry{Principal: "alice", PrincipalKind: "person", Person: "gitlab/user/1001", Env: "prod", Stacks: []string{"network"}}
	with := func(e control.Entry, edit func(*control.Entry)) control.Entry { edit(&e); return e }
	rows := []struct {
		id   string
		e    control.Entry
		want string
	}{
		{"SENPLAN0000000000000000001", with(alice, func(e *control.Entry) {
			e.Kind, e.Method, e.Route, e.Status, e.Op, e.Plan, e.Decision = "request", "POST", "/v1/plans", 202, "plan", plan, control.Allowed
		}), "alice requested plan b0d1a40a"},
		{"SENDONE0000000000000000002", with(alice, func(e *control.Entry) {
			e.Kind, e.Op, e.Plan, e.Decision, e.Reason = "plan-finished", "plan", plan, control.NoDecision, "pending"
			e.Summary = "policy passed"
		}), "plan b0d1a40a finished with changes: policy passed"},
		{"SENFAIL0000000000000000012", with(alice, func(e *control.Entry) {
			e.Kind, e.Op, e.Plan, e.Decision, e.Reason, e.Summary = "plan-finished", "plan", approved, control.NoDecision, "refused", "OpenTofu could not plan"
		}), "plan 5be0c1d2 was refused: OpenTofu could not plan"},
		{"SENSAME0000000000000000014", with(alice, func(e *control.Entry) {
			e.Kind, e.Op, e.Plan, e.Decision, e.Reason = "plan-finished", "plan", approved, control.NoDecision, "no-changes"
		}), "plan 5be0c1d2 found the stack up to date"},
		{"SENAPPR0000000000000000003", with(alice, func(e *control.Entry) {
			e.Principal, e.Person = "bob", "gitlab/user/2002"
			e.Kind, e.Method, e.Route, e.Status, e.Op, e.Plan, e.Decision = "request", "POST", "/v1/plans/{id}/approvals", 200, "approve", approved, control.Allowed
		}), "bob approved plan 5be0c1d2"},
		{"SENADPT0000000000000000004", with(alice, func(e *control.Entry) {
			e.Kind, e.Method, e.Route, e.Status, e.Op, e.Decision = "state-adopt", "POST", "/v1/state/adopt", 200, "adopt", control.Allowed
			e.Reason = "adopted serial 568 of lineage " + lineage + " of the state of network@prod on S3: state from before writ, OPS-311"
		}), "alice adopted serial 568"},
		{"SENHOOK0000000000000000005", control.Entry{
			Kind: "request", Method: "POST", Route: "/v1/hooks/{forge}/{repo}", Status: 202, Op: "hook", Principal: "forge gitlab",
			Via: "webhook of repository demo", Decision: control.Allowed, Reason: "repository demo: a read of the default branch's head is queued",
		}, "GitLab push queued a read of the default branch"},
		{"SENDENY0000000000000000006", with(alice, func(e *control.Entry) {
			e.Principal, e.PrincipalKind, e.Person = "gitlab example/demo #9001 (carol)", "ci-job", "gitlab/user/3003"
			e.Kind, e.Method, e.Route, e.Status, e.Op, e.Plan, e.Decision = "request", "POST", "/v1/runs", 403, "apply", plan, control.Denied
			e.Reason, e.Summary = "no grant gives the release team the data-loss risk", "no grant gives the data-loss risk"
		}), "CI job #9001 (carol) could not apply plan b0d1a40a: no grant gives the data-loss risk"},
		{"SENNEED0000000000000000013", with(alice, func(e *control.Entry) {
			e.Kind, e.Method, e.Route, e.Status, e.Op, e.Plan, e.Decision = "request", "POST", "/v1/runs", 403, "apply", plan, control.Denied
			e.Summary = "approvals missing: 0 of 1"
		}), "alice could not apply plan b0d1a40a: approvals missing: 0 of 1"},
		{"SENRUNF0000000000000000007", with(alice, func(e *control.Entry) {
			e.Kind, e.Op, e.Plan, e.Run, e.Decision, e.Reason = "apply-finished", "apply", plan, run, control.NoDecision, "applied"
		}), "run 7a11c0de of plan b0d1a40a succeeded"},
		{"SENREJT0000000000000000009", with(alice, func(e *control.Entry) {
			e.Principal, e.Person = "bob", "gitlab/user/2002"
			e.Kind, e.Method, e.Route, e.Status, e.Op, e.Plan, e.Decision = "request", "POST", "/v1/plans/{id}/reject", 200, "approve", approved, control.Allowed
			e.Reason = "the subnet overlaps the VPN range"
		}), "bob rejected plan 5be0c1d2 for prod (network): the subnet overlaps the VPN range"},
		{"SENMIGR0000000000000000010", with(alice, func(e *control.Entry) {
			e.Kind, e.Method, e.Route, e.Status, e.Op, e.Decision = "state-migrate", "POST", "/v1/state/migrate", 200, "adopt", control.Allowed
			e.Reason = "migrated serial 568 of lineage " + lineage + " of the state of network@prod from S3 to state version 1 on the http backend: move to http, OPS-412"
		}), "alice moved the state to Writ's http backend"},
		{"SENMOVE0000000000000000015", with(alice, func(e *control.Entry) {
			e.Kind, e.Method, e.Route, e.Status, e.Op, e.Decision = "state-move", "POST", "/v1/state/move", 200, "adopt", control.Allowed
			e.Stacks = []string{"network", "platform/network"}
			e.Reason = "moved state version 1, serial 568 of lineage " + lineage + ", from network@prod to platform/network@prod: move the directory"
		}), "alice moved state from network@prod to platform/network@prod"},
		{"SENPULL0000000000000000011", with(alice, func(e *control.Entry) {
			e.Kind, e.Method, e.Route, e.Status, e.Op, e.Decision = "state-pull", "POST", "/v1/state/pull", 200, "admin", control.Allowed
			e.Reason = "pulled state version 1 of network@prod, serial 568 of lineage " + lineage + ": incident OPS-413"
		}), "alice pulled the unsealed state"},
		{"SENUNKN0000000000000000008", with(alice, func(e *control.Entry) {
			e.Kind, e.Method, e.Route, e.Status, e.Op, e.Decision = "request", "PUT", "/v1/unknown/{id}", 200, "admin", control.Allowed
		}), "PUT /v1/unknown/… 200"},
	}
	for i, r := range rows {
		r.e.Request, r.e.At = r.id, at.Add(time.Duration(i)*time.Second)
		if err := f.store.Audit(context.Background(), r.e); err != nil {
			t.Fatal(err)
		}
	}
	root := signInGroup(f, "7003", "root", "acme/admins")
	p := root.get("/ui/audit?reads=1&since=" + url.QueryEscape(at.Format(time.RFC3339)))
	if p.status != http.StatusOK {
		t.Fatalf("GET /ui/audit: %d %s", p.status, text(p.doc))
	}
	checkPage(t, p, "")
	lines, details := map[string]string{}, map[string]string{}
	each(p.doc, func(n *html.Node) {
		if n.Data != "tr" {
			return
		}
		id, _ := attr(n, "id")
		each(n, func(c *html.Node) {
			switch cls, _ := attr(c, "class"); {
			case (c.Data == "p" || c.Data == "span") && cls == "audit-line":
				lines[id] = strings.Join(strings.Fields(text(c)), " ")
			case c.Data == "details":
				details[id] = seen(c)
			}
		})
	})
	line := func(req string) (string, string) {
		for id, l := range lines {
			if strings.HasSuffix(id, "-"+req) {
				return l, details[id]
			}
		}
		return "", ""
	}
	for _, r := range rows {
		t.Run(r.want, func(t *testing.T) {
			got, more := line(r.id)
			if got != r.want {
				t.Errorf("the row says %q, want %q", got, r.want)
			}
			if strings.ContainsAny(more, "{}") {
				t.Errorf("the details show a route pattern: %q", more)
			}
		})
	}
	if _, more := line("SENADPT0000000000000000004"); !strings.Contains(more, "Request POST /v1/state/adopt 200") ||
		!strings.Contains(more, "Serial 568") || !strings.Contains(more, "Lineage "+lineage) || !strings.Contains(more, "OPS-311") {
		t.Errorf("the adoption's details: %q", more)
	}
	if _, more := line("SENMOVE0000000000000000015"); !strings.Contains(more, "serial 568 of lineage "+lineage) ||
		!strings.Contains(more, "move the directory") {
		t.Errorf("the move's details: %q", more)
	}
	if _, more := line("SENHOOK0000000000000000005"); !strings.Contains(more, "Request POST /v1/hooks/gitlab/demo 202") {
		t.Errorf("the webhook's details: %q", more)
	}
	if _, more := line("SENDENY0000000000000000006"); !strings.Contains(more, "no grant gives the release team the data-loss risk") {
		t.Errorf("the admin's refusal details: %q", more)
	}
	rita := signInGroup(f, "7002", "rita", "acme/all-readers")
	p = rita.get("/ui/audit?plan=" + plan)
	if !strings.Contains(p.body, "no grant gives the data-loss risk") || strings.Contains(p.body, "no grant gives the release team") {
		t.Error("the reader should see the summary without the full reason")
	}
	if strings.Contains(p.body, "status-allowed") || strings.Contains(p.body, "status-none") {
		t.Error("an allowed row or a row with no decision carries a pill")
	}
	p = rita.get("/ui/audit?plan=" + approved)
	for _, want := range []string{"Plan timeline", "bob approved plan 5be0c1d2", "bob rejected plan 5be0c1d2"} {
		if p.status != http.StatusOK || !strings.Contains(text(p.doc), want) {
			t.Errorf("historical plan timeline: %d, want %q", p.status, want)
		}
	}
}
