package ui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/forge/forgetest"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/ui"
)

func TestPendingFiltersAndOwnership(t *testing.T) {
	t.Parallel()
	ghe := oidctest.New(t)
	gheIssuer := ghe.ServeAt("/_services/token")
	gh := forgetest.GitHubHandler("github_pat_UITEST_read_0123456789")
	gh.URL = ghe.URL
	ghe.Mount("/api/v3/", gh)
	gh.AddProject(777001, "acme/web", "main")
	gh.Commit(777001, "main", stackFiles("gh"))

	dir := t.TempDir()
	gheCA, ghTok := filepath.Join(dir, "ghe.pem"), filepath.Join(dir, "gh_read")
	if err := os.WriteFile(gheCA, ghe.CAPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ghTok, []byte("github_pat_UITEST_read_0123456789\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	extra := fmt.Sprintf(`
issuer "ghe" {
  kind     = "github-actions"
  identity = "ghe"
  url      = %q
  ca_file  = %q
}

forge "ghe" {
  kind            = "github"
  url             = %q
  read_token_file = %q
  ca_file         = %q
}

repo {
  name    = "web"
  forge   = "ghe"
  project = "acme/web"
  prefix  = "web/"
}
`, gheIssuer, gheCA, ghe.URL, ghTok, gheCA)

	f := newFixtureOn(t, controltest.SQLite, extra)
	ctx := context.Background()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if rp, err := f.store.Repo(ctx, "web"); err == nil && rp.Head != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the pinned GitHub repository was not read")
		}
	}

	cfgID, err := f.store.RecordConfig(ctx, "{}", "", "test", &f.opts.Config.Policy, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	now := f.clock.Now().Truncate(time.Second)
	entry := control.Entry{At: now, Kind: "plan-started", Decision: control.Allowed}

	seed := func(idx int, repo, env, stack string, status control.PlanStatus, author control.Principal, merge control.PlanMerge) string {
		t.Helper()
		ref := fmt.Sprintf("UIPEND%020d", idx)
		id := fmt.Sprintf("%032x", idx)
		if len(author.Detail) == 0 {
			b, _ := json.Marshal(server.Principal{Kind: control.StartedByWrit, Person: author.Person, Display: author.Display})
			author.Detail = b
		}
		p := control.Plan{
			Ref: ref, Env: env, Stack: stack, RequestedAt: now.Add(time.Duration(idx) * time.Second), ConfigID: cfgID,
			Author: author,
			Source: control.PlanSource{Repo: repo, Ref: "refs/heads/main", Commit: strings.Repeat(fmt.Sprintf("%x", idx), 40)[:40], RefCheck: control.OnRef},
			Merge:  merge,
		}
		if err := f.store.CreatePlan(ctx, p, control.TokenUse{}, entry); err != nil {
			t.Fatal(err)
		}
		if status == control.Planning {
			return ref
		}
		res := control.PlanResult{
			ID: id, Status: control.Ready, MadeAt: p.RequestedAt, ExpiresAt: now.Add(time.Hour),
			Changes: 1, Risks: []string{"update"}, Saved: []byte("saved"), Tofu: &control.TofuPlan{}, Merge: merge,
		}
		if err := f.store.FinishPlan(ctx, ref, res, entry); err != nil {
			t.Fatal(err)
		}
		if status == control.Applying {
			raw := controltest.Raw(t, f.loc)
			if _, err := raw.ExecContext(ctx, "UPDATE plans SET status = 'applying' WHERE id = ?", id); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}

	writAuthor := control.Principal{Person: control.DefaultPlanPerson, Display: "Writ"}
	aliceDetail, _ := json.Marshal(server.Principal{Kind: "person", Issuer: "sso", Subject: "1001", Person: "gitlab/user/1001", Display: "Alice 2"})

	// 1. Started by Alice on prod (ready)
	startedID := seed(1, "infra", "prod", "net-started", control.Ready,
		control.Principal{Issuer: "sso", Subject: "1001", Person: "gitlab/user/1001", Display: "Alice 2", Detail: aliceDetail},
		control.PlanMerge{})
	// 2. Writ plan on prod from MR opened by Alice (1001), merged by Carol (2002) (ready)
	openedID := seed(2, "infra", "prod", "net-opened", control.Ready, writAuthor, control.PlanMerge{
		Number: 42, Title: "Update subnet", URL: f.gitlab.URL + "/acme/infra/-/merge_requests/42",
		Display: "Carol 3", UserID: "2002", AuthorDisplay: "Alice 2", AuthorUserID: "1001", ForgeURL: f.gitlab.URL,
	})
	// 3. Writ plan on prod from MR opened and merged by Carol (2002) (ready)
	carolID := seed(3, "infra", "prod", "db-carol", control.Ready, writAuthor, control.PlanMerge{
		Number: 43, Title: "Tune db", URL: f.gitlab.URL + "/acme/infra/-/merge_requests/43",
		Display: "Carol 3", UserID: "2002", AuthorDisplay: "Carol 3", AuthorUserID: "2002", ForgeURL: f.gitlab.URL,
	})
	// 4. Old row on staging with no stored author, merged by Alice (1001) (ready)
	oldRowID := seed(4, "infra", "staging", "net-old", control.Ready, writAuthor, control.PlanMerge{})
	raw := controltest.Raw(t, f.loc)
	oldJSON := fmt.Sprintf(`{"number":7,"title":"Old MR","url":"%s/acme/infra/-/merge_requests/7","display":"Alice 2","user_id":"1001","forge_url":"%s"}`, f.gitlab.URL, f.gitlab.URL)
	if _, err := raw.ExecContext(ctx, "UPDATE plans SET merge_info = ? WHERE id = ?", oldJSON, oldRowID); err != nil {
		t.Fatal(err)
	}
	// 5. Writ plan on prod currently planning, opened by Bob (3003) and merged by Carol (2002)
	planningRef := seed(5, "infra", "prod", "app-plan", control.Planning, writAuthor, control.PlanMerge{
		Number: 44, Title: "Plan app", URL: f.gitlab.URL + "/acme/infra/-/merge_requests/44",
		Display: "Carol 3", UserID: "2002", AuthorDisplay: "Bob", AuthorUserID: "3003", ForgeURL: f.gitlab.URL,
	})
	// 6. Writ plan on prod currently applying, opened by Alice (1001) and merged by Carol (2002)
	applyingID := seed(6, "infra", "prod", "app-apply", control.Applying, writAuthor, control.PlanMerge{
		Number: 45, Title: "Apply app", URL: f.gitlab.URL + "/acme/infra/-/merge_requests/45",
		Display: "Carol 3", UserID: "2002", AuthorDisplay: "Alice 2", AuthorUserID: "1001", ForgeURL: f.gitlab.URL,
	})
	// 7. GitHub PR by numeric user id 1001 on the other forge: NOT Alice (gitlab/user/1001)
	ghOtherForgeID := seed(7, "web", "prod", "net-gh", control.Ready, writAuthor, control.PlanMerge{
		Number: 9, Title: "Other forge PR", URL: ghe.URL + "/acme/web/pull/9",
		Display: "gh-alice", UserID: "1001", AuthorDisplay: "gh-alice", AuthorUserID: "1001", ForgeURL: ghe.URL,
	})

	alice := signInGroup(f, "1001", "alice", "acme/platform")
	carol := signInGroup(f, "2002", "carol", "acme/platform")
	bob := signInGroup(f, "3003", "bob", "acme/platform")

	pendingHrefs := func(doc *html.Node) []string {
		sec := first(doc, labelledBy("h-pending"))
		var out []string
		for _, a := range everyOf(sec, classed("row")) {
			href, _ := attr(a, "href")
			out = append(out, href)
		}
		return out
	}
	headingCount := func(doc *html.Node) string {
		h := first(doc, func(n *html.Node) bool { id, _ := attr(n, "id"); return n.Data == "h2" && id == "h-pending" })
		return folded(first(h, classed("n")))
	}
	rowText := func(doc *html.Node, id string) string {
		for _, a := range everyOf(first(doc, labelledBy("h-pending")), classed("row")) {
			if href, _ := attr(a, "href"); href == "/ui/plans/"+id {
				return folded(a)
			}
		}
		return ""
	}
	hasYoursChip := func(doc *html.Node, id string) bool {
		for _, a := range everyOf(first(doc, labelledBy("h-pending")), classed("row")) {
			if href, _ := attr(a, "href"); href == "/ui/plans/"+id {
				for _, ch := range everyOf(a, classed("chip")) {
					if folded(ch) == "yours" {
						return true
					}
				}
			}
		}
		return false
	}

	// Default view shows everyone's plans, renders opened-by only when author
	// differs from merger, marks Alice's rows with "yours", and puts no other
	// person's id in the page.
	all := alice.get("/ui/pending")
	if all.status != http.StatusOK || len(all.served) != 1 {
		t.Fatalf("GET /ui/pending: %d with %d API reads", all.status, len(all.served))
	}
	checkPage(t, all, "")
	checkWords(t, "/ui/pending", all.doc, all.served, nil, nil)
	if got := headingCount(all.doc); got != "7" {
		t.Errorf("heading count = %q, want 7", got)
	}
	if !strings.Contains(all.body, "<summary>Show <b>everyone</b></summary>") {
		t.Errorf("default show picker does not read everyone")
	}
	if got := rowText(all.doc, openedID); !strings.Contains(got, "opened by Alice 2, merged by Carol 3") {
		t.Errorf("opened-by row = %q, want opened by Alice 2, merged by Carol 3", got)
	}
	if got := rowText(all.doc, carolID); strings.Contains(got, "opened by") || !strings.Contains(got, "merged by Carol 3") {
		t.Errorf("same author/merger row = %q, should show merged by Carol 3 without opened by", got)
	}
	if got := rowText(all.doc, oldRowID); strings.Contains(got, "opened by") || !strings.Contains(got, "merged by Alice 2") {
		t.Errorf("old row = %q, should show merged by Alice 2 without opened by", got)
	}
	for id, wantYours := range map[string]bool{
		startedID: true, openedID: true, carolID: false, oldRowID: true, planningRef: false, applyingID: true, ghOtherForgeID: false,
	} {
		if got := hasYoursChip(all.doc, id); got != wantYours {
			t.Errorf("Alice yours chip for %s = %v, want %v", id, got, wantYours)
		}
	}
	for _, secretID := range []string{"gitlab/user/2002", "gitlab/user/3003", "ghe/user/1001", "2002", "3003"} {
		if strings.Contains(all.body, secretID) {
			t.Errorf("rendered /ui/pending leaks another person's id %q", secretID)
		}
	}

	// Each filter alone and combined for Alice, plus Carol and Bob views.
	for _, tc := range []struct {
		name string
		b    *browser
		path string
		want []string
	}{
		{"show=everyone", alice, "/ui/pending?show=everyone", []string{applyingID, planningRef, carolID, ghOtherForgeID, openedID, startedID, oldRowID}},
		{"Alice show=mine (started, opened, old merger; excludes other forge 1001)", alice, "/ui/pending?show=mine", []string{applyingID, openedID, startedID, oldRowID}},
		{"Carol show=mine (merged + opened-by-self)", carol, "/ui/pending?show=mine", []string{applyingID, planningRef, carolID, openedID}},
		{"Bob show=mine (opened planning)", bob, "/ui/pending?show=mine", []string{planningRef}},
		{"find partial case-insensitive", alice, "/ui/pending?find=NET", []string{ghOtherForgeID, openedID, startedID, oldRowID}},
		{"status=ready", alice, "/ui/pending?status=ready", []string{carolID, ghOtherForgeID, openedID, startedID, oldRowID}},
		{"status=planning", alice, "/ui/pending?status=planning", []string{planningRef}},
		{"status=applying", alice, "/ui/pending?status=applying", []string{applyingID}},
		{"combined env+show+find+status", alice, "/ui/pending?env=prod&show=mine&find=net&status=ready", []string{openedID, startedID}},
		{"combined show+status across envs", alice, "/ui/pending?show=mine&status=ready", []string{openedID, startedID, oldRowID}},
		{"env=staging with show=mine", alice, "/ui/pending?env=staging&show=mine", []string{oldRowID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.b.get(tc.path)
			if p.status != http.StatusOK {
				t.Fatalf("GET %s: %d", tc.path, p.status)
			}
			checkPage(t, p, "")
			checkWords(t, tc.path, p.doc, p.served, nil, nil)
			var wantHrefs []string
			for _, id := range tc.want {
				wantHrefs = append(wantHrefs, "/ui/plans/"+id)
			}
			if got := pendingHrefs(p.doc); !slices.Equal(got, wantHrefs) {
				t.Errorf("GET %s rows = %q, want %q", tc.path, got, wantHrefs)
			}
			if got, want := headingCount(p.doc), fmt.Sprintf("%d", len(tc.want)); got != want {
				t.Errorf("GET %s heading count = %q, want %q", tc.path, got, want)
			}
		})
	}

	// Filters survive changing environment tabs, pickers, and form submit.
	combined := alice.get("/ui/pending?env=prod&show=mine&find=net&status=ready")
	tabs := first(combined.doc, classed("tabs"))
	for _, wantTab := range []struct{ label, env string }{{"All", ""}, {"prod", "prod"}, {"staging", "staging"}} {
		found := false
		for _, a := range everyOf(tabs, isTag("a")) {
			if folded(a) != wantTab.label {
				continue
			}
			found = true
			href, _ := attr(a, "href")
			u, err := url.Parse(href)
			if err != nil {
				t.Fatalf("parse tab href %q: %v", href, err)
			}
			q := u.Query()
			if q.Get("env") != wantTab.env || q.Get("show") != "mine" || q.Get("find") != "net" || q.Get("status") != "ready" {
				t.Errorf("tab %s href = %q, lost filter params", wantTab.label, href)
			}
		}
		if !found {
			t.Errorf("missing environment tab %s", wantTab.label)
		}
	}
	for _, want := range []string{
		`<input type="hidden" name="env" value="prod">`,
		`<input type="hidden" name="show" value="mine">`,
		`<input type="hidden" name="status" value="ready">`,
		`value="net"`,
		`<summary>Show <b>mine</b></summary>`,
		`<summary>Status <b>ready</b></summary>`,
	} {
		if !strings.Contains(combined.body, want) {
			t.Errorf("combined page lacks %s", want)
		}
	}

	// Filtered empty state: must say no waiting plan matches and offer Clear
	// filters (keeping env), and must NOT say nothing waits to apply.
	for _, tc := range []struct {
		path      string
		clearHref string
	}{
		{"/ui/pending?show=mine&find=missing", "/ui/pending"},
		{"/ui/pending?env=prod&status=planning&show=mine", "/ui/pending?env=prod"},
		{"/ui/pending?env=staging&show=mine&status=applying", "/ui/pending?env=staging"},
	} {
		t.Run("filtered empty "+tc.path, func(t *testing.T) {
			p := alice.get(tc.path)
			if p.status != http.StatusOK {
				t.Fatalf("GET %s: %d", tc.path, p.status)
			}
			checkPage(t, p, "")
			checkWords(t, tc.path, p.doc, p.served, nil, func(key string, _ *html.Node) bool {
				return key == "no-pending"
			})
			if got := headingCount(p.doc); got != "0" {
				t.Errorf("heading count = %q, want 0", got)
			}
			mainText := folded(byID(t, p.doc, "main"))
			if !strings.Contains(mainText, ui.Nones["no-pending"]) {
				t.Errorf("filtered empty missing %q: %s", ui.Nones["no-pending"], mainText)
			}
			if strings.Contains(mainText, ui.Nones["no-apply"]) {
				t.Errorf("filtered empty falsely says %q", ui.Nones["no-apply"])
			}
			empty := first(p.doc, classed("empty"))
			clearLink := first(empty, isTag("a"))
			if clearLink == nil {
				t.Fatalf("filtered empty has no Clear filters link: %s", folded(empty))
			}
			if href, _ := attr(clearLink, "href"); href != tc.clearHref || folded(clearLink) != "Clear filters" {
				t.Errorf("clear link = %q (%q), want %q (Clear filters)", folded(clearLink), href, tc.clearHref)
			}
		})
	}

	// Unfiltered empty state (for a reader with no waiting plans in staging
	// or on a fresh fixture with zero waiting plans).
	emptyFix := newFixtureOn(t, controltest.SQLite, "")
	eb := emptyFix.browser()
	eb.signIn("/ui/")
	ep := eb.get("/ui/pending")
	if ep.status != http.StatusOK {
		t.Fatalf("GET /ui/pending on empty fixture: %d", ep.status)
	}
	checkPage(t, ep, "")
	if got := headingCount(ep.doc); got != "0" {
		t.Errorf("unfiltered empty heading count = %q, want 0", got)
	}
	emptyBox := first(ep.doc, classed("empty"))
	if folded(emptyBox) != ui.Nones["no-apply"] || strings.Contains(folded(emptyBox), "Clear filters") {
		t.Errorf("unfiltered empty = %q, want %q without Clear filters", folded(emptyBox), ui.Nones["no-apply"])
	}

	// Unknown filter values are rejected with 400.
	for _, bad := range []string{
		"/ui/pending?show=others",
		"/ui/pending?status=applied",
		"/ui/pending?status=bogus",
		"/ui/pending?env=nope",
	} {
		if p := alice.get(bad); p.status != http.StatusBadRequest {
			t.Errorf("GET %s = %d, want 400", bad, p.status)
		}
	}
}
