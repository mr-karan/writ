package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control/controltest"
)

func TestPageComponents(t *testing.T) {
	f := newFixtureOn(t, controltest.SQLite, "")
	b := f.browser()
	b.signIn("/ui/")
	start := b.get("/ui/start")
	id := f.plan(nil)

	for _, tc := range []struct {
		path, api, cli string
		components     []string
	}{
		{"/ui/", "GET /v1/overview", "", []string{"stats", "rows", "tabs"}},
		{"/ui/stacks", "GET /v1/overview", "", []string{"list", "bar"}},
		{"/ui/plans?env=prod", "GET /v1/plans", "", []string{"pick", "pg", "seg"}},
		{"/ui/plans?env=*&view=all", "GET /v1/plans", "", []string{"list", "pick"}},
		{"/ui/plans/" + id, "GET /v1/plans/" + id, "", []string{"stamp", "steps", "kv", "tally", "change", "attrs"}},
		{"/ui/runs?env=*", "GET /v1/applies", "", []string{"empty"}},
		{"/ui/runs?env=prod", "GET /v1/applies?env=prod", "writ runs --remote --env prod", []string{"empty"}},
		{"/ui/settings", "GET /v1/server", "", []string{"seg"}},
		{"/ui/start", "GET /v1/repos", "", []string{"cmd"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			p := start
			if tc.path != "/ui/start" {
				p = b.get(tc.path)
			}
			if p.status != http.StatusOK || p.doc == nil {
				t.Fatalf("GET %s returned %d", tc.path, p.status)
			}
			main := first(p.doc, isTag("main"))
			for _, c := range tc.components {
				if first(main, classed(c)) == nil {
					t.Errorf("missing .%s", c)
				}
			}
			for _, n := range everyOf(p.doc, isTag("caption")) {
				if !hasClass(n, "sr-only") || visible(n) != "" || words(n) == "" {
					t.Errorf("table caption must name the table for screen readers: %q", words(n))
				}
			}
			for _, n := range everyOf(p.doc, classed("pick")) {
				menu := first(n, isTag("ul"))
				if n.Data != "details" || !hasChild(n, "summary") || len(everyOf(menu, isTag("a"))) == 0 || first(n, isTag("form")) != nil {
					t.Errorf("picker must disclose links without a form: %q", words(n))
				}
			}
			for _, c := range []string{"fold", "change", "v", "pg", "same", "res"} {
				for _, n := range everyOf(p.doc, classed(c)) {
					if n.Data != "details" || !hasChild(n, "summary") {
						t.Errorf(".%s must be a native disclosure with a summary", c)
					}
				}
			}
			for _, n := range everyOf(p.doc, classed("stamp")) {
				dot := first(n, classed("dot"))
				if dot == nil || componentAttr(dot, "aria-hidden") != "true" || visible(n) == "" {
					t.Errorf("status pill needs a text label and a decorative dot: %q", words(n))
				}
			}
			for _, tc := range []struct{ class, tag string }{
				{"list", "table"}, {"attrs", "table"}, {"rows", "ul"}, {"stats", "ul"},
				{"kv", "dl"}, {"steps", "ol"}, {"tally", "ul"}, {"diags", "ul"}, {"cmd", "code"},
			} {
				for _, n := range everyOf(main, classed(tc.class)) {
					if n.Data != tc.tag {
						t.Errorf(".%s is <%s>, want <%s>", tc.class, n.Data, tc.tag)
					}
				}
			}
			for _, n := range everyOf(main, classed("card-head")) {
				if up(n, classed("card")) == nil || first(n, isTag("h2")) == nil {
					t.Error("a card heading must be inside its card and contain an h2")
				}
			}

			sprites := everyOf(p.doc, classed("sprite"))
			if len(sprites) != 1 || sprites[0].Data != "svg" || sprites[0].Parent.Data != "body" {
				t.Fatalf("want one inline icon sprite at the top of the body, got %d .sprite elements", len(sprites))
			}
			symbols := map[string]bool{}
			for _, n := range everyOf(sprites[0], isTag("symbol")) {
				symbols["#"+componentAttr(n, "id")] = true
			}
			for _, n := range everyOf(p.doc, isTag("use")) {
				if href := componentAttr(n, "href"); !symbols[href] {
					t.Errorf("icon reference %q does not name a symbol in the sprite", href)
				}
			}

			foot := first(p.doc, isTag("footer"))
			if foot == nil || up(foot, isTag("main")) != nil || first(foot, isTag("time")) == nil {
				t.Fatal("want a page footer outside main with the load time")
			}
			api := first(foot, isTag("details"))
			if api == nil || hasAttr(api, "open") || folded(first(api, isTag("summary"))) != "API" || !strings.Contains(words(api), tc.api) {
				t.Errorf("want the API requests in a closed API disclosure, got %q", folded(api))
			}
			if (tc.cli != "" && !strings.Contains(folded(api), tc.cli)) || (tc.path == "/ui/runs?env=*" && strings.Contains(folded(api), "CLI ")) {
				t.Errorf("unexpected CLI command in API disclosure: %q", folded(api))
			}
			jsonLink := first(foot, func(n *html.Node) bool { return n.Data == "a" && words(n) == "JSON" })
			if jsonLink == nil {
				t.Fatal("missing JSON link in the footer")
			}
			want := *mustURL(tc.path)
			q := want.Query()
			q.Set("as", "json")
			want.RawQuery = q.Encode()
			got, err := url.Parse(componentAttr(jsonLink, "href"))
			if err != nil || got.String() != want.String() {
				t.Errorf("JSON link is %q, want %q", componentAttr(jsonLink, "href"), want.String())
			}
		})
	}
}

func TestComponentStyles(t *testing.T) {
	css, err := os.ReadFile("static/writ.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		selector, declaration string
	}{
		{".card", "box-shadow: none"},
		{".num", "text-align: right"},
		{".num", "font-variant-numeric: tabular-nums"},
		{":focus-visible", `outline:\s*[1-9][\d.]*px\s+solid\s+var\(--ring\)`},
		{".row", `outline-offset:\s*-[1-9][\d.]*px`},
	} {
		t.Run(tc.selector+"/"+tc.declaration, func(t *testing.T) {
			rule := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(tc.selector) + `\s*\{[^{}]*\b` + tc.declaration + `\s*[;}]`)
			if !rule.Match(css) {
				t.Errorf("writ.css needs %q on %s", tc.declaration, tc.selector)
			}
		})
	}
}

func componentAttr(n *html.Node, key string) string {
	value, _ := attr(n, key)
	return value
}

func TestPageTimes(t *testing.T) {
	f := newFixtureOn(t, controltest.SQLite, "")
	plan := f.planEnded(nil)
	at, err := time.Parse(time.RFC3339, plan.MadeAt)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Add(10 * time.Minute)
	b := f.browser()
	b.signIn("/ui/")
	for _, tc := range []struct {
		path, want string
		scope      func(*html.Node) *html.Node
	}{
		{"/ui/", "10 min ago", func(doc *html.Node) *html.Node {
			return first(first(doc, labelledBy("h-waiting")), classed("row-time"))
		}},
		{"/ui/plans/" + plan.ID, at.UTC().Format("2006-01-02 15:04 UTC"), func(doc *html.Node) *html.Node {
			label := first(doc, func(n *html.Node) bool { return n.Data == "dt" && folded(n) == "Made" })
			if label == nil {
				return nil
			}
			return first(label.Parent, isTag("dd"))
		}},
		{"/ui/stacks", "", func(doc *html.Node) *html.Node {
			return first(first(doc, isTag("tbody")), classed("end"))
		}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			p := b.get(tc.path)
			node := tc.scope(p.doc)
			if p.status != http.StatusOK || node == nil {
				t.Fatalf("GET %s returned %d or omitted the time field", tc.path, p.status)
			}
			stamp := first(node, isTag("time"))
			if tc.want == "" {
				if stamp != nil || folded(node) != "" {
					t.Errorf("a missing time must leave a blank cell, got %q", folded(node))
				}
			} else if stamp == nil || componentAttr(stamp, "datetime") != plan.MadeAt || folded(stamp) != tc.want {
				t.Errorf("time reads %q, want %q with datetime %s", folded(stamp), tc.want, plan.MadeAt)
			}
		})
	}
}
