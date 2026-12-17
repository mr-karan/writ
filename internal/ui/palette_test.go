package ui_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
)

type paletteResp struct {
	Pages  []paletteEntry `json:"pages"`
	Stacks []paletteEntry `json:"stacks"`
	Plans  []paletteEntry `json:"plans"`
	Runs   []paletteEntry `json:"runs"`
}

type paletteEntry struct {
	Label string `json:"label"`
	Sub   string `json:"sub"`
	ID    string `json:"id"`
	Href  string `json:"href"`
}

func TestPaletteGrants(t *testing.T) {
	t.Parallel()
	extra := `
team "prod_only" {
  issuer = "sso"
  match  = { groups = ["acme/prod-only"] }
}

team "outsiders" {
  issuer = "sso"
  match  = { groups = ["acme/outsiders"] }
}

grant {
  teams  = ["prod_only"]
  stacks = ["network"]
  envs   = ["prod"]
  can    = ["read"]
}
`
	f := newFixtureOn(t, controltest.SQLite, extra)
	planID := f.planMain()
	runID := f.apply(planID)
	// Seal state for a stack in staging that prod_only and outsiders may not read.
	sealState(t, f.opts.Config, f.loc, "staging", "network", 1, `{"version":4,"serial":1,"lineage":"lin-stg","resources":[]}`, nil)

	// Unauthenticated request redirects to sign-in.
	anon := f.browser()
	anon.follow = false
	if p := anon.get("/ui/palette"); p.status != http.StatusSeeOther || !strings.HasPrefix(p.header.Get("Location"), "/ui/login") {
		t.Fatalf("unauthenticated /ui/palette: %d %q", p.status, p.header.Get("Location"))
	}

	readPalette := func(b *browser) paletteResp {
		t.Helper()
		p := b.get("/ui/palette")
		if p.status != http.StatusOK {
			t.Fatalf("GET /ui/palette returned %d: %s", p.status, p.body)
		}
		var doc paletteResp
		if err := json.Unmarshal([]byte(p.body), &doc); err != nil {
			t.Fatalf("decode palette: %v\n%s", err, p.body)
		}
		return doc
	}
	hasLabel := func(items []paletteEntry, label string) bool {
		for _, it := range items {
			if it.Label == label {
				return true
			}
		}
		return false
	}
	hasID := func(items []paletteEntry, id string) bool {
		for _, it := range items {
			if it.ID == id {
				return true
			}
		}
		return false
	}

	// Platform reader sees both prod and staging, plus recent plan and run.
	platform := f.browser()
	platform.signIn("/ui/")
	full := readPalette(platform)
	if want := []paletteEntry{{Label: "Overview", Href: "/ui/"}, {Label: "Waiting to apply", Href: "/ui/pending"}, {Label: "Drift", Href: "/ui/drift"}}; len(full.Pages) < len(want) || !slices.Equal(full.Pages[:len(want)], want) {
		t.Errorf("palette pages start with %+v, want %+v", full.Pages[:min(len(full.Pages), len(want))], want)
	}
	for _, page := range []string{"Overview", "Stacks", "Runs", "Plans", "Repositories", "Access", "Policies", "Audit", "Settings", "Who you are"} {
		if !hasLabel(full.Pages, page) {
			t.Errorf("palette pages missing %q", page)
		}
	}
	if !hasLabel(full.Stacks, "network@prod") || !hasLabel(full.Stacks, "network@staging") {
		t.Errorf("platform reader stacks = %+v, want network@prod and network@staging", full.Stacks)
	}
	if !hasID(full.Plans, planID) {
		t.Errorf("platform reader plans = %+v, want %s", full.Plans, planID)
	}
	if !hasID(full.Runs, runID) {
		t.Errorf("platform reader runs = %+v, want %s", full.Runs, runID)
	}

	// prod_only sees network@prod, its plan and run, and never network@staging.
	claims, info := oidctest.GitLabPerson()
	claims["sub"], claims["preferred_username"], claims["name"], info["sub"], info["groups"] = "2002", "cara", "Cara", "2002", []string{"acme/prod-only"}
	f.is.SetPerson(claims, info)
	prodOnly := f.browser()
	prodOnly.signIn("/ui/")
	scoped := readPalette(prodOnly)
	if !hasLabel(scoped.Stacks, "network@prod") {
		t.Errorf("prod_only reader missing network@prod: %+v", scoped.Stacks)
	}
	if hasLabel(scoped.Stacks, "network@staging") {
		t.Errorf("prod_only reader saw network@staging without a grant: %+v", scoped.Stacks)
	}
	if !hasID(scoped.Plans, planID) || !hasID(scoped.Runs, runID) {
		t.Errorf("prod_only reader missing readable plan or run: plans=%+v runs=%+v", scoped.Plans, scoped.Runs)
	}

	// Outsider with no read grant sees pages only: no stacks, plans, or runs.
	claims, info = oidctest.GitLabPerson()
	claims["sub"], claims["preferred_username"], claims["name"], info["sub"], info["groups"] = "3003", "dan", "Dan", "3003", []string{"acme/outsiders"}
	f.is.SetPerson(claims, info)
	outsider := f.browser()
	outsider.signIn("/ui/")
	none := readPalette(outsider)
	if len(none.Stacks) != 0 || len(none.Plans) != 0 || len(none.Runs) != 0 {
		t.Errorf("user without read grant saw stacks=%+v plans=%+v runs=%+v", none.Stacks, none.Plans, none.Runs)
	}

	if _, err := controltest.Raw(t, f.loc).ExecContext(t.Context(), "UPDATE stack_turns SET drift_retired_at = 1 WHERE env = 'prod' AND stack = 'network'"); err != nil {
		t.Fatal(err)
	}
	retired := readPalette(platform)
	if hasLabel(retired.Stacks, "network@prod") || !hasID(retired.Plans, planID) || !hasID(retired.Runs, runID) {
		t.Fatalf("retired stack in palette: stacks=%+v plans=%+v runs=%+v", retired.Stacks, retired.Plans, retired.Runs)
	}
}

func TestPaletteMarkup(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, "")
	b := f.browser()
	b.signIn("/ui/")
	p := b.get("/ui/")
	if p.status != http.StatusOK || p.doc == nil {
		t.Fatalf("GET /ui/: %d", p.status)
	}
	if first(p.doc, classed("pal-open")) == nil {
		t.Error("missing .pal-open trigger button in sidebar")
	}
	dlg := first(p.doc, classed("pal"))
	if dlg == nil || componentAttr(dlg, "role") != "dialog" || componentAttr(dlg, "aria-modal") != "true" {
		t.Error("command palette dialog lacks role=dialog and aria-modal=true")
	}
	in := first(dlg, classed("pal-in"))
	if in == nil || componentAttr(in, "role") != "combobox" || componentAttr(in, "aria-controls") != "pal-list" {
		t.Error("command palette input lacks role=combobox and aria-controls=pal-list")
	}
	list := first(dlg, classed("pal-list"))
	if list == nil || componentAttr(list, "id") != "pal-list" || componentAttr(list, "role") != "listbox" {
		t.Error("command palette list lacks id=pal-list and role=listbox")
	}
	if first(p.doc, classed("menu-backdrop")) == nil {
		t.Error("missing .menu-backdrop for mobile sidebar overlay")
	}

	// Login page has no session and must not render the command palette.
	anon := f.browser()
	login := anon.get("/ui/login")
	if first(login.doc, classed("pal-open")) != nil || first(login.doc, classed("pal")) != nil {
		t.Error("login page should not render command palette markup")
	}
}

func TestSidebarHighlight(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, "")
	planID := f.planMain()
	runID := f.apply(planID)
	f.driftCheck()
	sealState(t, f.opts.Config, f.loc, "prod", "network", 1, `{"version":4,"serial":1,"lineage":"lin-1","resources":[{"mode":"managed","type":"tls_private_key","name":"ca_key","provider":"provider[\"registry.opentofu.org/hashicorp/tls\"]","instances":[{"attributes":{"id":"ca-key"}}]}]}`, nil)
	driftStacks, _, err := f.store.DriftStacks(t.Context(), "prod", "network", 1, func(string, string) bool { return true })
	if err != nil || len(driftStacks) != 1 || driftStacks[0].Last == nil {
		t.Fatalf("stored drift check: %+v %v", driftStacks, err)
	}
	driftRef := driftStacks[0].Last.Ref

	b := f.browser()
	b.signIn("/ui/")

	cases := []struct {
		path     string
		wantHref string
	}{
		{"/ui/", "/ui/"},
		{"/ui/pending", "/ui/pending"},
		{"/ui/drift", "/ui/drift"},
		{"/ui/stacks", "/ui/stacks"},
		{"/ui/stack?stack=network&env=prod", "/ui/stacks"},
		{"/ui/stack/resource?stack=network&env=prod&address=tls_private_key.ca_key", "/ui/stacks"},
		{"/ui/drift/" + driftRef, "/ui/drift"},
		{"/ui/plans", "/ui/plans"},
		{"/ui/plans/" + planID, "/ui/plans"},
		{"/ui/runs", "/ui/runs"},
		{"/ui/runs/" + runID, "/ui/runs"},
		{"/ui/repos", "/ui/repos"},
		{"/ui/repos/infra", "/ui/repos"},
		{"/ui/repos/new", "/ui/repos"},
		{"/ui/access", "/ui/access"},
		{"/ui/whoami", "/ui/access"},
		{"/ui/policies", "/ui/policies"},
		{"/ui/audit", "/ui/audit"},
		{"/ui/settings", "/ui/settings"},
	}

	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			p := b.get(tc.path)
			if p.status != http.StatusOK || p.doc == nil {
				t.Fatalf("GET %s: %d", tc.path, p.status)
			}
			nav := first(p.doc, classed("sections"))
			if nav == nil {
				t.Fatal("missing sidebar nav")
			}
			var current []string
			for _, a := range everyOf(nav, isTag("a")) {
				if componentAttr(a, "aria-current") == "page" {
					current = append(current, componentAttr(a, "href"))
				}
			}
			if len(current) != 1 || current[0] != tc.wantHref {
				t.Errorf("GET %s: active sidebar links = %q, want [%q]", tc.path, current, tc.wantHref)
			}
		})
	}
}

// Verify Overview renders three populated stat tiles with no empty cells.
func TestOverviewStatTiles(t *testing.T) {
	t.Parallel()
	f := newFixtureOn(t, controltest.SQLite, "")
	b := f.browser()
	b.signIn("/ui/")
	p := b.get("/ui/")
	if p.status != http.StatusOK || p.doc == nil {
		t.Fatalf("GET /ui/: %d", p.status)
	}
	stats := first(p.doc, classed("stats"))
	if stats == nil {
		t.Fatal("missing .stats on overview")
	}
	tiles := everyOf(stats, func(n *html.Node) bool { return n.Data == "li" })
	if len(tiles) != 3 {
		t.Fatalf("overview has %d stat tiles, want 3", len(tiles))
	}
	for i, tile := range tiles {
		if n := first(tile, classed("stat-n")); n == nil || strings.TrimSpace(words(n)) == "" {
			t.Errorf("tile %d has no numeric value: %q", i, words(tile))
		}
	}
}
