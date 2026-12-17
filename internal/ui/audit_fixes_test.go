package ui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
	"github.com/mr-karan/writ/internal/ui"
)

// Finding 1: Plans and Runs must never open on an untabbed idle environment,
// and when nothing is live anywhere they must open on the All tab.
func TestListEnvZeroScoreAndIdleFirst(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, `
env "alpha" {
  key = "staging.key"
}
grant {
  teams = ["platform"]
  stacks = ["**"]
  envs = ["alpha", "prod"]
  can = ["read", "plan", "apply"]
  risks = ["create", "update", "replace", "delete", "data-loss"]
}
`)
	// Give prod state so prod has a tab while alpha (alphabetically first) is idle
	// and has no tab. Neither env has any live plan or failed run.
	ctx := context.Background()
	if _, err := f.store.ReplaceIndex(ctx, control.IndexWrite{
		Env: "prod", Stack: "network", Backend: control.BackendHTTP, Version: 1, At: time.Now(),
		Rows: []control.IndexRow{{Address: "local_file.a", Type: "local_file", Provider: "registry.opentofu.org/hashicorp/local", ID: "a1"}},
	}); err != nil {
		t.Fatal(err)
	}
	b := f.browser()
	b.signIn("/ui/")
	for _, path := range []string{"/ui/plans", "/ui/runs"} {
		t.Run(path, func(t *testing.T) {
			p := b.get(path)
			if p.status != http.StatusOK {
				t.Fatalf("%s: status %d", path, p.status)
			}
			tabs := first(p.doc, classed("tabs"))
			if tabs == nil {
				t.Fatalf("%s: no tab strip", path)
			}
			var current string
			for _, a := range everyOf(tabs, isTag("a")) {
				if _, ok := attr(a, "aria-current"); ok {
					href, _ := attr(a, "href")
					u, _ := url.Parse(href)
					current = u.Query().Get("env")
				}
			}
			if current != "*" {
				t.Errorf("%s: current tab = %q, want %q (All) when all scores are zero", path, current, "*")
			}
		})
	}
}

// Finding 2: Overview and Stacks accept any readable environment (including an
// idle one) and show its tab, while refusing unreadable or nonexistent
// environments with the exact same message.
func TestOverviewAndStacksIdleEnv(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, `
env "secret" {
  key = "staging.key"
}
team "scoped" {
  issuer = "sso"
  match  = { groups = ["acme/scoped"] }
}
grant {
  teams = ["scoped"]
  stacks = ["**"]
  envs = ["prod", "staging"]
  can = ["read"]
}
`)
	// Give prod state so staging is idle (omitted from default tabs), while the
	// signed-in person (scoped) can read prod and staging, but NOT secret.
	ctx := context.Background()
	if _, err := f.store.ReplaceIndex(ctx, control.IndexWrite{
		Env: "prod", Stack: "network", Backend: control.BackendHTTP, Version: 1, At: time.Now(),
		Rows: []control.IndexRow{{Address: "local_file.a", Type: "local_file", Provider: "registry.opentofu.org/hashicorp/local", ID: "a1"}},
	}); err != nil {
		t.Fatal(err)
	}
	b := signInGroup(f, "7777", "carol", "acme/scoped")

	for _, base := range []string{"/ui/", "/ui/stacks"} {
		t.Run("idle readable "+base, func(t *testing.T) {
			p := b.get(base + "?env=staging")
			if p.status != http.StatusOK {
				t.Fatalf("%s?env=staging: status %d: %s", base, p.status, text(p.doc))
			}
			tabs := first(p.doc, classed("tabs"))
			found := false
			for _, a := range everyOf(tabs, isTag("a")) {
				if _, ok := attr(a, "aria-current"); ok && folded(a) == "staging" {
					found = true
				}
			}
			if !found {
				t.Errorf("%s?env=staging: staging tab not active", base)
			}
		})
		for _, env := range []string{"secret", "nonexistent"} {
			t.Run("unreadable "+base+" "+env, func(t *testing.T) {
				p := b.get(base + "?env=" + env)
				want := "Writ has no environment " + env + " that you may read"
				if p.status != http.StatusBadRequest || !strings.Contains(text(p.doc), want) {
					t.Errorf("%s?env=%s: status %d, want 400 with %q; got %s", base, env, p.status, want, text(p.doc))
				}
			})
		}
	}
}

// Finding 3: Superseded plan notice is one readable sentence that links the
// replacing run and plan when readable, handles every form of superseded_why,
// and never links an ID the reader may not open.
func TestSupersededPlanNote(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, `
grant {
  teams = ["platform"]
  stacks = ["network"]
  envs = ["prod"]
  can = ["read", "plan", "apply"]
  risks = ["create", "update", "replace", "delete", "data-loss"]
}
`)
	b := f.browser()
	b.signIn("/ui/")

	// Create two plans on prod; apply the second (which fails in uiTofu,
	// superseding the first via finishRun).
	firstID := f.planMain()
	secondID := f.planMain()
	runID := f.apply(secondID)

	p := b.get("/ui/plans/" + firstID)
	if p.status != http.StatusOK {
		t.Fatalf("superseded plan: %d", p.status)
	}
	note := byID(t, p.doc, "ended-why")
	if note == nil {
		t.Fatalf("missing #ended-why note on superseded plan")
	}
	got := folded(note)
	if strings.Contains(got, "Plan again.") {
		t.Errorf("superseded note glues 'Plan again.' into prose: %q", got)
	}
	if strings.Contains(got, runID) || strings.Contains(got, secondID) {
		t.Errorf("superseded note prints full raw IDs instead of short linked IDs: %q", got)
	}
	var links []string
	for _, a := range everyOf(note, isTag("a")) {
		href, _ := attr(a, "href")
		links = append(links, href)
	}
	wantRun := "/ui/runs/" + runID + "?env=prod&stack=network"
	wantPlan := "/ui/plans/" + secondID
	hasRun, hasPlan := false, false
	for _, l := range links {
		if l == wantRun {
			hasRun = true
		}
		if l == wantPlan {
			hasPlan = true
		}
	}
	if !hasRun || !hasPlan {
		t.Errorf("superseded note links = %v, want %q and %q (text: %q)", links, wantRun, wantPlan, got)
	}
	checkPage(t, p, "")
}

// Finding 4: Getting started marks First apply done once any run has applied,
// removes the stray space before the full stop, and explains stack counts.
func TestGettingStartedAppliedAndCounts(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, "")
	b := f.browser()
	b.signIn("/ui/start")

	// Before any apply: First apply is not done, stack counts explain what they count.
	before := b.get("/ui/start")
	if before.status != http.StatusOK {
		t.Fatalf("start before apply: %d", before.status)
	}
	if body := text(before.doc); !strings.Contains(body, "in repositories") || !strings.Contains(body, "with state") {
		t.Errorf("start stack counts do not say what they count: %s", body)
	}

	// Verify CSS fixes stray space before full stop (margin-right only on step title).
	css, err := os.ReadFile("static/writ.css")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(css), ".checklist strong { font-weight: 600; margin-right:") {
		t.Errorf("writ.css still sets margin-right on every .checklist strong, causing 'Apply this plan .'")
	}

	// Mark a plan as applied directly in the store (simulating an applied run).
	id := f.planMain()
	raw := controltest.Raw(t, f.loc)
	if _, err := raw.ExecContext(context.Background(), "UPDATE plans SET status = 'applied' WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	after := b.get("/ui/start")
	if after.status != http.StatusOK {
		t.Fatalf("start after apply: %d", after.status)
	}
	var applyStep *html.Node
	for _, li := range everyOf(after.doc, isTag("li")) {
		if strings.HasPrefix(folded(li), "First apply") {
			applyStep = li
		}
	}
	if applyStep == nil {
		t.Fatal("missing First apply step")
	}
	if !hasClass(applyStep, "item-done") {
		t.Errorf("First apply step class = %q, want item-done once a run has applied", attrOfNode(applyStep, "class"))
	}
	checkPage(t, after, "")
}

// Finding 7: Ready plan blocked by an apply-time policy rule says the block is
// at apply time and shows the blocking rule under its title, linked to Policies.
func TestApplyTimePolicyBlockedPlan(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "window.rego"), []byte(`package main

import rego.v1

# METADATA
# title: Weekday freeze window
# description: Applies are paused during the weekday freeze window.
deny_window contains "maintenance window active" if input.writ.decision == "apply"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFixtureOn(t, controltest.SQLite, fmt.Sprintf(`
policy {
  set "maintenance" {
    dir = %q
    level = "overridable"
  }
}
grant {
  teams = ["platform"]
  stacks = ["network"]
  envs = ["prod"]
  can = ["apply", "override"]
  risks = ["create", "replace"]
}
`, dir))
	id := f.planMain()
	b := f.browser()
	b.signIn("/ui/plans/" + id)
	p := b.get("/ui/plans/" + id)
	if p.status != http.StatusOK {
		t.Fatalf("plan page: %d", p.status)
	}
	body := text(p.doc)
	if !strings.Contains(body, "apply-time") {
		t.Errorf("apply-time policy block does not say the block is at apply time: %s", body)
	}
	if !strings.Contains(body, "Weekday freeze window") {
		t.Errorf("apply-time policy block does not show rule title: %s", body)
	}
	// The reason stands beside the override form and in the policy card.
	if why := first(p.doc, func(n *html.Node) bool { return n.Data == "ul" && classed("decide-why")(n) }); why == nil || !strings.Contains(text(why), "maintenance window active") {
		t.Errorf("the rule's message is not beside the override form: %s", body)
	}
	ruleLink := first(p.doc, func(n *html.Node) bool {
		href, _ := attr(n, "href")
		return n.Data == "a" && href == "/ui/policies#rule-maintenance-deny_window"
	})
	if ruleLink == nil {
		t.Errorf("apply-time policy block does not link rule to /ui/policies#rule-maintenance-deny_window")
	}
	checkPage(t, p, "")
}

// Finding 8: Relative <time> elements are marked with data-relative so writ.js
// updates them on the 30s timer, while absolute and duration <time> elements
// are never marked.
func TestRelativeTimeAttributesAndScript(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, "")
	id := f.planMain()
	b := f.browser()
	b.signIn("/ui/plans")

	list := b.get("/ui/plans?env=prod")
	if list.status != http.StatusOK {
		t.Fatalf("plans list: %d", list.status)
	}
	hasAgo, hasSince := false, false
	for _, tm := range everyOf(list.doc, isTag("time")) {
		rel, ok := attr(tm, "data-relative")
		if ok && rel == "ago" {
			hasAgo = true
		}
		if ok && rel == "since" {
			hasSince = true
		}
	}
	if !hasAgo || !hasSince {
		t.Errorf("plans list relative time markers: hasAgo=%t hasSince=%t, want both true", hasAgo, hasSince)
	}

	plan := b.get("/ui/plans/" + id)
	if plan.status != http.StatusOK {
		t.Fatalf("plan page: %d", plan.status)
	}
	// Absolute timestamps on the plan page (Made/Requested) must NOT carry data-relative.
	absCount := 0
	for _, tm := range everyOf(plan.doc, isTag("time")) {
		if strings.Contains(folded(tm), "UTC") {
			absCount++
			if _, ok := attr(tm, "data-relative"); ok {
				t.Errorf("absolute time %q must not have data-relative", folded(tm))
			}
		}
	}
	if absCount == 0 {
		t.Error("expected absolute UTC timestamps on plan page")
	}

	js, err := os.ReadFile("static/writ.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "time[data-relative]") {
		t.Errorf("writ.js does not update time[data-relative] elements")
	}
}

// Finding 9: Environment tabs show a CSS overflow cue without JS and writ.js
// scrolls the active tab into view without moving the page.
func TestEnvTabsOverflowCSSAndScrollJS(t *testing.T) {
	t.Parallel()
	css, err := os.ReadFile("static/writ.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), "no-repeat local") || !strings.Contains(string(css), "no-repeat scroll") {
		t.Errorf("writ.css lacks CSS local/scroll overflow shadow cues on .tabs")
	}
	js, err := os.ReadFile("static/writ.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), ".tabs") || !strings.Contains(string(js), "scrollLeft") {
		t.Errorf("writ.js does not scroll active tab into view via scrollLeft")
	}
}

// Finding 10: Stacks environment tabs preserve the name filter (?find=).
func TestStacksTabsKeepFindFilter(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, "")
	f.planMain()
	b := f.browser()
	b.signIn("/ui/stacks?find=net")
	p := b.get("/ui/stacks?find=net")
	if p.status != http.StatusOK {
		t.Fatalf("stacks: %d", p.status)
	}
	tabs := first(p.doc, classed("tabs"))
	if tabs == nil {
		t.Fatal("missing tabs on /ui/stacks")
	}
	for _, a := range everyOf(tabs, isTag("a")) {
		href, _ := attr(a, "href")
		u, err := url.Parse(href)
		if err != nil || u.Query().Get("find") != "net" {
			t.Errorf("tab %q href %q drops find=net", folded(a), href)
		}
	}
}

// Finding 16 selected items: CSP radio override, missing phone data-labels,
// Runs Env nowrap, diff copy button container constraint, Settings MiB/days,
// repo "by config config", Stacks empty text, repo "all N environments".
func TestSmallAuditFixes(t *testing.T) {
	t.Parallel()
	cssBytes, err := os.ReadFile("static/writ.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssBytes)

	t.Run("16a settings radio CSP mask-image reset", func(t *testing.T) {
		if !strings.Contains(css, ".seg input:checked::after") || !strings.Contains(css, "mask-image: none") {
			t.Errorf("writ.css does not clear Oat's data-URI mask-image on .seg input:checked::after")
		}
	})

	t.Run("16d diff copy button grid constraint", func(t *testing.T) {
		if !strings.Contains(css, ".change-body { display: grid; grid-template-columns: minmax(0, 1fr);") {
			t.Errorf("writ.css .change-body lacks grid-template-columns: minmax(0, 1fr)")
		}
	})

	t.Run("16g stacks empty text says live plan", func(t *testing.T) {
		if !strings.Contains(ui.Nones["no-stack"], "live plan") {
			t.Errorf("Nones[no-stack] = %q, want 'live plan'", ui.Nones["no-stack"])
		}
	})

	f := newFixtureOn(t, controltest.SQLite, `
grant {
  teams = ["platform"]
  stacks = ["**"]
  envs = ["*"]
  can = ["read", "plan", "apply", "admin"]
  risks = ["create", "update", "replace", "delete", "data-loss"]
}
`)
	id := f.planMain()
	_ = f.apply(id)
	b := f.browser()
	b.signIn("/ui/")

	t.Run("16b phone data-labels on plans and runs", func(t *testing.T) {
		plans := b.get("/ui/plans?env=*")
		if plans.status != http.StatusOK {
			t.Fatalf("plans: %d", plans.status)
		}
		hasChanges, hasBy := false, false
		for _, td := range everyOf(plans.doc, isTag("td")) {
			switch lbl, _ := attr(td, "data-label"); lbl {
			case "Changes":
				hasChanges = true
			case "By":
				hasBy = true
			}
		}
		if !hasChanges || !hasBy {
			t.Errorf("plans table missing phone data-labels: Changes=%t By=%t", hasChanges, hasBy)
		}

		runs := b.get("/ui/runs?env=*")
		if runs.status != http.StatusOK {
			t.Fatalf("runs: %d", runs.status)
		}
		hasAppliedBy, hasEnvToken := false, false
		for _, td := range everyOf(runs.doc, isTag("td")) {
			lbl, _ := attr(td, "data-label")
			if lbl == "Applied by" {
				hasAppliedBy = true
			}
			if lbl == "Env" && first(td, classed("env-token")) != nil {
				hasEnvToken = true
			}
		}
		if !hasAppliedBy {
			t.Errorf("runs table missing data-label='Applied by'")
		}
		if !hasEnvToken {
			t.Errorf("16c: runs table Env cell missing .env-token")
		}
	})

	t.Run("16e settings bytes as MiB and retention as days", func(t *testing.T) {
		s := b.get("/ui/settings")
		if s.status != http.StatusOK {
			t.Fatalf("settings: %d", s.status)
		}
		body := text(s.doc)
		if strings.Contains(body, "16777216 bytes") || !strings.Contains(body, "16 MiB") {
			t.Errorf("settings should show Request body as MiB: %s", body)
		}
		if strings.Contains(body, "2160h") || !strings.Contains(body, "90 days") {
			t.Errorf("settings should show retention hours as days: %s", body)
		}
		checkPage(t, s, "")
	})

	t.Run("16f and 16h repository page config origin and all environments", func(t *testing.T) {
		rp := b.get("/ui/repos/infra")
		if rp.status != http.StatusOK {
			t.Fatalf("repo: %d", rp.status)
		}
		body := text(rp.doc)
		if strings.Contains(body, "by config") {
			t.Errorf("repo page repeats 'by config' beside config chip: %s", body)
		}
		if !strings.Contains(body, "all 2 environments") {
			t.Errorf("repo page does not collapse Served in when served in all environments: %s", body)
		}
		checkPage(t, rp, "")
	})
}

func attrOfNode(n *html.Node, key string) string {
	v, _ := attr(n, key)
	return v
}

// Keep json import used if needed.
var _ = json.Valid
var _ = server.PlanReady
