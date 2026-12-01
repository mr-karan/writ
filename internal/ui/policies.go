package ui

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/mr-karan/writ/internal/server"
)

// docsURL is the website's documentation, which pages link to by path.
const docsURL = "https://writ.mrkaran.dev/docs/"

// recentPolicyPlans is how many of the plans a set denied or warned on
// the Policies page lists, newest first.
const recentPolicyPlans = 20

// foldLines is how many lines of a policy file show before the rest folds.
const foldLines = 30

type policiesData struct {
	Sets []policySetView
	// Docs is the guide to writing a policy, which the empty state links.
	Docs string
}

// policySetView is one set of writ.policy/v0 and the plans it denied or
// warned on that the reader may read.
type policySetView struct {
	Name, Level string
	Files       []policyFileView
	Plans       []server.PlanInfo
	// More is set when the set denied or warned on more readable plans
	// than Plans lists. Failed is set when writ serve did not answer the
	// read of them, so the page says nothing of how many there are.
	More, Failed bool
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

// policies lists the policy sets writ serve judges every plan of an
// OpenTofu stack with, each with its Rego and the plans it denied or warned
// on lately. It changes nothing: a set is code, loaded from the config.
func (u *UI) policies(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	var doc server.PolicyDoc
	if !f.main("/v1/policy", &doc) {
		return
	}
	d := policiesData{Docs: docsURL + "policies/write-a-policy/"}
	for _, set := range doc.Sets {
		v := policySetView{Name: set.Name, Level: set.Level}
		for _, file := range set.Files {
			lines := highlightRego(file.Text)
			fv := policyFileView{Name: file.Name, Parts: []regoPart{{Lines: lines}}}
			// A fold of a line or two hides less than its summary takes.
			if len(lines) > foldLines+5 {
				fv.Parts = []regoPart{{Lines: lines[:foldLines]}, {Lines: lines[foldLines:], Fold: true}}
			}
			v.Files = append(v.Files, fv)
		}
		var plans server.RemotePlans
		if f.also(link("/v1/plans", "policy_set", set.Name, "limit", strconv.Itoa(recentPolicyPlans)), &plans) {
			v.Plans, v.More = plans.Plans, plans.Next != ""
		} else {
			v.Failed = true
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

// highlightRego splits text into lines of tokens: comments, strings,
// numbers, and keywords each take a class, and the rest is plain. It reads
// Rego as far as coloring needs and never fails: text it does not know
// stays plain.
func highlightRego(text string) []regoLine {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var lines []regoLine
	cur := regoLine{N: 1}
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
