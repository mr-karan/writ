package ui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
)

// policyUIFixture serves the policy sets examples, mandatory, from
// examples/policy, and advice, advisory, to a reader of network@prod, a
// reader of everything, and a person in no team that reads anything.
func policyUIFixture(t *testing.T) *fixture {
	t.Helper()
	examples, err := filepath.Abs("../../examples/policy")
	if err != nil {
		t.Fatal(err)
	}
	advice := t.TempDir()
	if err := os.WriteFile(filepath.Join(advice, "tags.rego"), []byte(`package main

import rego.v1

# Every resource should name its owner.
warn contains sprintf("%s has no owner tag", [rc.address]) if {
	some rc in input.resource_changes
	not rc.change.after.tags.owner
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	return newFixtureOn(t, controltest.SQLite, fmt.Sprintf(`
team "net_readers" {
  issuer = "sso"
  match  = { groups = ["acme/net-readers"] }
}

team "all_readers" {
  issuer = "sso"
  match  = { groups = ["acme/all-readers"] }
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

policy {
  set "examples" {
    dir = %q
  }

  set "advice" {
    dir   = %q
    level = "advisory"
  }
}
`, examples, advice))
}

// seedPolicyPlans stores three plans with plan point decisions: examples
// denied network@prod and network@staging, and warned on app@prod, which
// advice warned on too. It returns their ids by stack@env.
func seedPolicyPlans(t *testing.T, f *fixture) map[string]string {
	t.Helper()
	ctx := context.Background()
	now := f.clock.Now()
	cfg, err := f.store.RecordConfig(ctx, "{}", f.url, "test", &f.opts.Config.Policy, now)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for i, p := range []struct {
		env, stack string
		status     control.PlanStatus
		results    string
	}{
		{"prod", "network", control.RefusedPlan, `{"set":"examples","level":"mandatory","rule":"deny_delete","outcome":"deny","message":"m"}`},
		{"staging", "network", control.RefusedPlan, `{"set":"examples","level":"mandatory","rule":"deny_delete","outcome":"deny","message":"m"}`},
		{"prod", "app", control.Ready, `{"set":"examples","level":"mandatory","rule":"warn_replace","outcome":"warn","message":"m"},{"set":"advice","level":"advisory","rule":"warn","outcome":"warn","message":"m"}`},
	} {
		at := now.Add(time.Duration(i-10) * time.Minute)
		ref := fmt.Sprintf("POLICYUI%018d", i)
		id := fmt.Sprintf("%064d", i+1)
		en := control.Entry{At: at, Kind: "test", Decision: control.Allowed, ConfigID: cfg}
		pl := control.Plan{Ref: ref, Env: p.env, Stack: p.stack, ConfigID: cfg, RequestedAt: at, SourceDigest: "digest",
			Author: control.Principal{Issuer: "gitlab", Person: "gitlab/user/1001", Display: "alice", Detail: json.RawMessage(`{"kind":"person"}`)},
			Origin: json.RawMessage(`{}`)}
		if err := f.store.CreatePlan(ctx, pl, control.TokenUse{}, en); err != nil {
			t.Fatal(err)
		}
		res := control.PlanResult{ID: id, Status: p.status, MadeAt: at, ExpiresAt: now.Add(time.Hour), Changes: 1, Saved: []byte("saved"),
			Policy: json.RawMessage(`{"format":"writ.policy-decision/v1","point":"plan","outcome":"warn","results":[` + p.results + `]}`)}
		if err := f.store.FinishPlan(ctx, ref, res, en); err != nil {
			t.Fatal(err)
		}
		ids[p.stack+"@"+p.env] = id
	}
	return ids
}

// setSection is the words of the section of the set named name.
func setSection(t *testing.T, doc *html.Node, name string) *html.Node {
	t.Helper()
	var found *html.Node
	each(doc, func(n *html.Node) {
		if n.Data == "section" && hasClass(n, "policy-set") {
			if h := first(n, isTag("h2")); h != nil {
				if c := first(h, isTag("code")); c != nil && strings.TrimSpace(text(c)) == name {
					found = n
				}
			}
		}
	})
	if found == nil {
		t.Fatalf("the page has no section of the set %s", name)
	}
	return found
}

// planLinks are the plans a section links to, as ids.
func planLinks(n *html.Node) []string {
	var out []string
	each(n, func(a *html.Node) {
		if href, ok := attr(a, "href"); ok && a.Data == "a" && strings.HasPrefix(href, "/ui/plans/") {
			out = append(out, strings.TrimPrefix(href, "/ui/plans/"))
		}
	})
	return out
}

// /ui/policies shows a summary strip and a scannable table of rules per
// set with OPA METADATA titles/descriptions, Block/Warn actions, 7-day
// per-rule hit counts, last hit, expandable Rego and recent hits, and a
// Source tab with the full .rego files. A person who may read no stack
// is refused, as GET /v1/policy refuses them.
func TestPoliciesPage(t *testing.T) {
	t.Parallel()
	f := policyUIFixture(t)
	ids := seedPolicyPlans(t, f)
	nora := signInGroup(f, "7001", "nora", "acme/net-readers")
	rita := signInGroup(f, "7002", "rita", "acme/all-readers")
	zed := signInGroup(f, "7003", "zed", "acme/nobody")

	p := rita.get("/ui/policies")
	if p.status != http.StatusOK {
		t.Fatalf("GET /ui/policies: %d %s", p.status, text(p.doc))
	}
	checkPage(t, p, "")
	allWords := words(p.doc)
	for _, want := range []string{"Policy sets 2", "1 mandatory · 1 advisory", "Rules 31", "Denies 2 in the last 7 days", "Warnings 2 in the last 7 days"} {
		if !strings.Contains(allWords, want) {
			t.Errorf("summary strip lacks %q:\n%s", want, allWords)
		}
	}
	examples, advice := setSection(t, p.doc, "examples"), setSection(t, p.doc, "advice")
	ex, ad := words(examples), words(advice)
	for _, want := range []string{"mandatory Denies block", "Block resource deletions in prod", "Warn on resource replacements", "deny_delete", "deletes.rego:", "deny network@prod refused", "warn app@prod ready"} {
		if !strings.Contains(ex, want) {
			t.Errorf("the section of examples lacks %q:\n%s", want, ex)
		}
	}
	for _, want := range []string{"advisory Denies warn", "warn", "tags.rego:", "Warn", "warn app@prod ready"} {
		if !strings.Contains(ad, want) {
			t.Errorf("the section of advice lacks %q:\n%s", want, ad)
		}
	}
	if !strings.Contains(allWords, "Loaded from the policy block of the server config at startup.") {
		t.Error("the page does not say where the sets come from")
	}
	if strings.Contains(p.body, "<form") && strings.Contains(p.body, `action="/ui/policies"`) {
		t.Error("the page offers a form that changes a policy")
	}

	if !strings.Contains(p.body, `id="rule-examples-warn_replace"`) {
		t.Error("a plan's page has no rule to link to")
	}

	// Source view shows the full .rego files with syntax highlighting and folding.
	src := rita.get("/ui/policies?view=source")
	if src.status != http.StatusOK {
		t.Fatalf("GET /ui/policies?view=source: %d %s", src.status, text(src.doc))
	}
	checkPage(t, src, "")
	exSrc, adSrc := words(setSection(t, src.doc, "examples")), words(setSection(t, src.doc, "advice"))
	for _, want := range []string{"cookbook.rego", "deletes.rego", "more lines"} {
		if !strings.Contains(exSrc, want) {
			t.Errorf("source examples lacks %q:\n%s", want, exSrc)
		}
	}
	if strings.Contains(adSrc, "more lines") {
		t.Error("the short file of advice folds")
	}
	for _, want := range []string{`<span class="rg-k">package</span>`, `<span class="rg-c"># Every resource should name its owner.</span>`, `<span class="rg-s">&#34;%s has no owner tag&#34;</span>`} {
		if !strings.Contains(src.body, want) {
			t.Errorf("the source view lacks the colored Rego %s", want)
		}
	}

	// Grant filtering: nora can only read network@prod.
	p = nora.get("/ui/policies")
	if p.status != http.StatusOK {
		t.Fatalf("GET /ui/policies as nora: %d %s", p.status, text(p.doc))
	}
	checkPage(t, p, "")
	noraWords := words(p.doc)
	for _, want := range []string{"Denies 1 in the last 7 days", "Warnings 0 in the last 7 days"} {
		if !strings.Contains(noraWords, want) {
			t.Errorf("nora summary lacks %q:\n%s", want, noraWords)
		}
	}
	examples, advice = setSection(t, p.doc, "examples"), setSection(t, p.doc, "advice")
	for _, id := range planLinks(examples) {
		if id != ids["network@prod"] {
			t.Errorf("nora's examples links %s, want only %s", id, ids["network@prod"])
		}
	}
	if got := words(advice); !strings.Contains(got, "No hits yet.") || len(planLinks(advice)) != 0 {
		t.Errorf("nora's advice: %s", got)
	}

	if p := zed.get("/ui/policies"); p.status != http.StatusForbidden || strings.Contains(p.body, "cookbook.rego") {
		t.Errorf("GET /ui/policies as a person in no team: %d %s", p.status, text(p.doc))
	}

	var doc server.PolicyDoc
	if body := rita.read("/ui/policies?as=json"); json.Unmarshal(body, &doc) != nil || doc.Format != server.FormatPolicy || len(doc.Sets) != 2 || doc.Sets[0].Name != "examples" {
		t.Errorf("/ui/policies?as=json: %s", body)
	}
	if p := rita.get("/ui/"); !strings.Contains(p.body, `href="/ui/policies"`) {
		t.Error("the sidebar does not link the Policies page")
	}
}

// With no policy set configured, /ui/policies says so and links the guide
// to writing one.
func TestPoliciesPageEmpty(t *testing.T) {
	t.Parallel()
	f := auditUIFixture(t)
	rita := signInGroup(f, "7002", "rita", "acme/all-readers")
	p := rita.get("/ui/policies")
	if p.status != http.StatusOK {
		t.Fatalf("GET /ui/policies: %d %s", p.status, text(p.doc))
	}
	checkPage(t, p, "")
	if got := words(p.doc); !strings.Contains(got, "No policy set yet.") || !strings.Contains(got, "Write a policy") {
		t.Errorf("the empty page: %s", got)
	}
	if !strings.Contains(p.body, `href="https://writ.mrkaran.dev/docs/policies/write-a-policy/"`) {
		t.Error("the empty page does not link the guide to writing a policy")
	}
}

func TestPolicyHitAvailability(t *testing.T) {
	t.Parallel()
	f := policyUIFixture(t)
	seedPolicyPlans(t, f)
	b := signInGroup(f, "7002", "rita", "acme/all-readers")
	raw := controltest.Raw(t, f.loc)
	for _, tc := range []struct {
		name, setup string
		partial     bool
	}{
		{"partial read", `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 5001)
			INSERT INTO plan_policy_rule (plan_ref, set_name, rule_name, outcome, env, stack, requested_at)
			SELECT p.plan_ref, 'retired', 'warn_' || n.i, 'warn', p.env, p.stack, p.requested_at - 1000000
			FROM n CROSS JOIN (SELECT * FROM plan_policy_rule LIMIT 1) p`, true},
		{"failed read", "ALTER TABLE plan_policy_rule RENAME TO unavailable_policy_hits", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := raw.ExecContext(context.Background(), tc.setup); err != nil {
				t.Fatal(err)
			}
			p := b.get("/ui/policies")
			if p.status != http.StatusOK {
				t.Fatalf("GET /ui/policies returned %d", p.status)
			}
			if strings.Contains(words(p.doc), "No hits yet.") {
				t.Error("a partial or failed hit read reported no hits")
			}
			for _, label := range []string{"Denies", "Warnings"} {
				stat := first(p.doc, func(n *html.Node) bool {
					return hasClass(n, "stat-box") && folded(first(n, classed("stat-label"))) == label
				})
				if stat == nil {
					t.Fatalf("missing %s summary", label)
				}
				count := first(stat, classed("n"))
				if tc.partial {
					if got, ok := readFig(count); !ok || !got.floor || got.n == 0 {
						t.Errorf("%s has count %s, want a positive floor", label, got)
					}
				} else if count != nil || !strings.Contains(words(stat), "Unavailable") {
					t.Errorf("%s must report unavailable without a count: %q", label, words(stat))
				}
			}
			if tc.partial {
				hits := everyOf(p.doc, classed("rule-hits"))
				if len(hits) == 0 {
					t.Fatal("missing per-rule hit figures")
				}
				for _, hit := range hits {
					if got, ok := readFig(first(hit, classed("n"))); !ok || !got.floor {
						t.Errorf("per-rule count %q lacks a floor", words(hit))
					}
				}
			} else if !strings.Contains(words(p.doc), "Writ could not read recent policy hits.") {
				t.Error("the page lacks a note about the failed hit read")
			}
		})
	}
}
