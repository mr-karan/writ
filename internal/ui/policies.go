package ui

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

// docsURL is the website's documentation, which pages link to by path.
const docsURL = "https://writ.mrkaran.dev/docs/"

// foldLines is how many lines of a policy file show before the rest folds
// on the Source view.
const foldLines = 30

type policiesData struct {
	View          string // "" for rules, "source" for full .rego files
	Sets          []policySetView
	SetCount      int
	MandatorySets int
	AdvisorySets  int
	RuleCount     int
	BlockRules    int
	WarnRules     int
	FileCount     int
	Denies7d      int
	Warns7d       int
	HitsMore      bool
	HitsFailed    bool
	// Docs is the guide to writing a policy, which the empty state links.
	Docs string
}

// policySetView is one set of writ.policy/v0 with its rules and files.
type policySetView struct {
	Name, Level string
	Rules       []policyRuleView
	Files       []policyFileView
}

// policyRuleView is one rule row in a policy set.
type policyRuleView struct {
	Name        string
	Kind        string // "deny" or "warn"
	Action      string // "Block" or "Warn"
	Tone        string // "bad" or "wait"
	Title       string
	Description string
	Severity    string
	File        string
	Line        int
	Hits7d      int
	LastHit     *policyHitView
	Recent      []policyHitView
	Snippets    []policySnippetView
}

// policyHitView is one readable plan that a rule denied or warned on.
type policyHitView struct {
	PlanLink    string
	Env         string
	Stack       string
	Status      string
	Outcome     string
	RequestedAt string
}

// policySnippetView is one highlighted Rego clause of a rule.
type policySnippetView struct {
	File  string
	Lines []regoLine
}

// policyFileView is one .rego file, its lines highlighted: the lines
// that show, then, past foldLines, those that fold.
type policyFileView struct {
	Name  string
	Parts []regoPart
}

// regoPart is a run of a file's lines, folded when Fold is set.
type regoPart struct {
	Lines []regoLine
	Fold  bool
}

// regoLine is one line of a file: its 1-based number and its tokens.
type regoLine struct {
	N    int
	Toks []regoTok
}

// regoTok is a run of a line's text and the class that colors it, "" for
// plain text.
type regoTok struct{ Class, Text string }

// policies lists the policy sets and rules writ serve evaluates on every
// OpenTofu plan, with 7-day per-rule hit counts, expandable rule details,
// and a Source view for the full .rego files.
func (u *UI) policies(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	var doc server.PolicyDoc
	if !f.main("/v1/policy", &doc) {
		return
	}
	view := ""
	if r.URL.Query().Get("view") == "source" {
		view = "source"
	}
	d := policiesData{
		View:     view,
		SetCount: len(doc.Sets),
		Docs:     docsURL + "policies/write-a-policy/",
	}
	type ruleKey struct{ set, rule string }
	hitsByRule := map[ruleKey]server.PolicyRuleHits{}
	if len(doc.Sets) > 0 && view != "source" {
		var hits server.PolicyHitsDoc
		if f.also("/v1/policy/hits", &hits) {
			d.Denies7d, d.Warns7d, d.HitsMore = hits.Denies, hits.Warns, hits.More
			for _, rh := range hits.Rules {
				hitsByRule[ruleKey{rh.Set, rh.Rule}] = rh
			}
		} else {
			d.HitsFailed = true
		}
	}
	for _, set := range doc.Sets {
		if set.Level == "advisory" {
			d.AdvisorySets++
		} else {
			d.MandatorySets++
		}
		v := policySetView{Name: set.Name, Level: set.Level}
		d.FileCount += len(set.Files)
		d.RuleCount += len(set.Rules)
		for _, rule := range set.Rules {
			action, tone := "Warn", "wait"
			if set.Level != "advisory" && rule.Kind == "deny" {
				action, tone = "Block", "bad"
				d.BlockRules++
			} else {
				d.WarnRules++
			}
			rv := policyRuleView{
				Name:        rule.Name,
				Kind:        rule.Kind,
				Action:      action,
				Tone:        tone,
				Title:       rule.Title,
				Description: rule.Description,
				Severity:    rule.Severity,
				File:        rule.File,
				Line:        rule.Line,
			}
			if rh, ok := hitsByRule[ruleKey{set.Name, rule.Name}]; ok {
				rv.Hits7d = rh.Hits
				for _, h := range rh.Recent {
					link := h.PlanID
					if link == "" {
						link = h.PlanRef
					}
					hv := policyHitView{
						PlanLink:    link,
						Env:         h.Env,
						Stack:       h.Stack,
						Status:      h.Status,
						Outcome:     h.Outcome,
						RequestedAt: h.RequestedAt.UTC().Format(time.RFC3339),
					}
					rv.Recent = append(rv.Recent, hv)
				}
				if len(rv.Recent) > 0 {
					first := rv.Recent[0]
					rv.LastHit = &first
				}
			}
			if view != "source" {
				for _, sn := range rule.Snippets {
					start := sn.StartLine
					if start < 1 {
						start = 1
					}
					rv.Snippets = append(rv.Snippets, policySnippetView{
						File:  sn.File,
						Lines: highlightRegoAt(sn.Text, start),
					})
				}
			}
			v.Rules = append(v.Rules, rv)
		}
		if view != "source" {
			slices.SortStableFunc(v.Rules, func(a, b policyRuleView) int {
				if a.Hits7d != b.Hits7d {
					return b.Hits7d - a.Hits7d
				}
				return 0
			})
		}
		if view == "source" {
			for _, file := range set.Files {
				lines := highlightRego(file.Text)
				fv := policyFileView{Name: file.Name, Parts: []regoPart{{Lines: lines}}}
				// A fold of a line or two hides less than its summary takes.
				if len(lines) > foldLines+5 {
					fv.Parts = []regoPart{{Lines: lines[:foldLines]}, {Lines: lines[foldLines:], Fold: true}}
				}
				v.Files = append(v.Files, fv)
			}
		}
		d.Sets = append(d.Sets, v)
	}
	f.render("policies", &page{Title: "Policies", Section: "policies", CLI: "writ serve --check", Data: d, Crumbs: []crumb{{Name: "Policies"}}})
}

// regoKeywords are Rego's keywords and the constants it reserves.
var regoKeywords = map[string]bool{
	"package": true, "import": true, "default": true, "if": true, "else": true, "not": true, "some": true, "every": true,
	"in": true, "contains": true, "with": true, "as": true, "true": true, "false": true, "null": true,
}

// highlightRego splits text into lines of tokens starting at line 1.
func highlightRego(text string) []regoLine {
	return highlightRegoAt(text, 1)
}

// highlightRegoAt splits text into lines of tokens starting at start:
// comments, strings, numbers, and keywords each take a class, and the
// rest is plain. It reads Rego as far as coloring needs and never fails:
// text it does not know stays plain.
func highlightRegoAt(text string, start int) []regoLine {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var lines []regoLine
	cur := regoLine{N: start}
	add := func(class, s string) {
		if s == "" {
			return
		}
		if n := len(cur.Toks); n > 0 && cur.Toks[n-1].Class == class {
			cur.Toks[n-1].Text += s
			return
		}
		cur.Toks = append(cur.Toks, regoTok{class, s})
	}
	// addLines adds s, which may span lines, as a raw string can.
	addLines := func(class, s string) {
		for {
			part, rest, more := strings.Cut(s, "\n")
			add(class, part)
			if !more {
				return
			}
			lines = append(lines, cur)
			cur = regoLine{N: cur.N + 1}
			s = rest
		}
	}
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case c == '\n':
			lines = append(lines, cur)
			cur = regoLine{N: cur.N + 1}
			i++
		case c == '#':
			end := strings.IndexByte(text[i:], '\n')
			if end < 0 {
				end = len(text) - i
			}
			add("rg-c", text[i:i+end])
			i += end
		case c == '"':
			j := i + 1
			for j < len(text) && text[j] != '"' && text[j] != '\n' {
				if text[j] == '\\' && j+1 < len(text) && text[j+1] != '\n' {
					j++
				}
				j++
			}
			if j < len(text) && text[j] == '"' {
				j++
			}
			add("rg-s", text[i:j])
			i = j
		case c == '`':
			j := strings.IndexByte(text[i+1:], '`')
			end := len(text)
			if j >= 0 {
				end = i + 1 + j + 1
			}
			addLines("rg-s", text[i:end])
			i = end
		case c >= '0' && c <= '9':
			j := i
			for j < len(text) && (isWordByte(text[j]) || text[j] == '.') {
				j++
			}
			add("rg-n", text[i:j])
			i = j
		case isWordByte(c):
			j := i
			for j < len(text) && isWordByte(text[j]) {
				j++
			}
			word := text[i:j]
			if regoKeywords[word] {
				add("rg-k", word)
			} else {
				add("", word)
			}
			i = j
		default:
			add("", text[i:i+1])
			i++
		}
	}
	return append(lines, cur)
}

func isWordByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}
