package ui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mr-karan/writ/internal/server"
)

// policyView is the part of writ.policy-decision/v1 the plan page shows.
type policyView struct {
	Outcome string
	Results []policyResult
	// Rules are the results, one entry for each rule, in the order of
	// the decision.
	Rules []policyRuleResults `json:"-"`
}

type policyResult struct {
	Set, Level, Rule, Outcome, Message string
}

// policyRuleResults is what one rule said about the plan. Title and
// Description are the rule's own words from its METADATA, and Known is
// set when writ serve still has the rule, so its page can be linked: a
// plan keeps its decision after the policy changes.
type policyRuleResults struct {
	Set, Level, Rule, Outcome string
	Title, Description        string
	Known                     bool
	Messages                  []policyMessage
}

// policyMessage is a rule's message. When it names a change of the plan,
// Addr is that address and Href its place in the plan's changes.
type policyMessage struct {
	Before, Addr, Href, After string
}

// Status words the outcome as the status its stamp shows.
func (p *policyView) Status() string {
	switch p.Outcome {
	case "pass":
		return "passed"
	case "warn":
		return "warned"
	}
	return "denied"
}

// explain groups the results by rule, adds what each rule says about
// itself in sets, and links each message to the change it names. changes
// maps an address to its link.
func (p *policyView) explain(sets []server.PolicySetInfo, changes map[string]string) {
	type key struct{ set, rule, outcome string }
	at := map[key]int{}
	for _, r := range p.Results {
		k := key{r.Set, r.Rule, r.Outcome}
		i, ok := at[k]
		if !ok {
			i = len(p.Rules)
			at[k] = i
			v := policyRuleResults{Set: r.Set, Level: r.Level, Rule: r.Rule, Outcome: r.Outcome}
			for _, s := range sets {
				if s.Name != r.Set {
					continue
				}
				for _, info := range s.Rules {
					if info.Name == r.Rule {
						v.Title, v.Description, v.Known = info.Title, info.Description, true
					}
				}
			}
			p.Rules = append(p.Rules, v)
		}
		p.Rules[i].Messages = append(p.Rules[i].Messages, linkMessage(r.Message, changes))
	}
}

// linkMessage finds the longest address of changes that msg names.
func linkMessage(msg string, changes map[string]string) policyMessage {
	m := policyMessage{Before: msg}
	for addr, href := range changes {
		if len(addr) < len(m.Addr) || len(addr) == len(m.Addr) && addr >= m.Addr {
			continue
		}
		if i := indexAddress(msg, addr); i >= 0 {
			m = policyMessage{Before: msg[:i], Addr: addr, Href: href, After: msg[i+len(addr):]}
		}
	}
	return m
}

// indexAddress is where msg names addr, -1 when it does not. The address
// must stand alone: aws_instance.web is not in aws_instance.web_old,
// module.a.aws_instance.web, or aws_instance.web["b"].
func indexAddress(msg, addr string) int {
	if addr == "" {
		return -1
	}
	for from := 0; ; {
		i := strings.Index(msg[from:], addr)
		if i < 0 {
			return -1
		}
		i += from
		end := i + len(addr)
		before, _ := utf8.DecodeLastRuneInString(msg[:i])
		after, n := utf8.DecodeRuneInString(msg[end:])
		next, _ := utf8.DecodeRuneInString(msg[end+n:])
		if !partOfAddress(before) && before != '.' && !partOfAddress(after) && after != '[' && !(after == '.' && partOfAddress(next)) {
			return i
		}
		from = end
	}
}

// partOfAddress reports whether r continues a name in an address. A
// string's end decodes to RuneError, which does not.
func partOfAddress(r rune) bool {
	return r == '_' || r == '-' || r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r))
}
