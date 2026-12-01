package authz_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/authz"
)

// joins lists every name of 1 to max parts drawn from parts.
func joins(parts []string, max int) []string {
	out := []string{}
	level := []string{""}
	for n := 1; n <= max; n++ {
		var next []string
		for _, prefix := range level {
			for _, p := range parts {
				name := p
				if prefix != "" {
					name = prefix + "/" + p
				}
				next = append(next, name)
			}
		}
		out = append(out, next...)
		level = next
	}
	return out
}

// TestPatternRegexpMatchesMatchStack holds the regular expression of
// every pattern of up to three parts to MatchStack over every name of up
// to three parts, both drawn from small sets with globs and punctuation.
func TestPatternRegexpMatchesMatchStack(t *testing.T) {
	patterns := joins([]string{"a", "b", "*", "?", "**", "a*", "*b", "a.b", "a-b", "a+b", "é"}, 3)
	names := joins([]string{"a", "b", "ab", "a.b", "aXb", "a-b", "a+b", "aab", "é", "x"}, 3)
	tried := 0
	for _, pat := range patterns {
		re, ok := authz.PatternRegexp(pat)
		if authz.ParsePattern(pat) != nil {
			if ok {
				t.Errorf("%q: ParsePattern refuses it, PatternRegexp gave %q", pat, re)
			}
			continue
		}
		if !ok {
			t.Errorf("%q: no regular expression", pat)
			continue
		}
		rx := regexp.MustCompile(re)
		for _, name := range names {
			tried++
			if got, want := rx.MatchString(name), authz.MatchStack(pat, name); got != want {
				t.Errorf("%q as %q on %q: %v, MatchStack %v", pat, re, name, got, want)
			}
		}
	}
	if tried < 100000 {
		t.Fatalf("tried only %d pairs", tried)
	}
}

func TestPatternRegexpLeavesClassesOut(t *testing.T) {
	for _, pat := range []string{"a[bc]", `a\*`, "a/**/[x]", "a/**/b/**"} {
		t.Run(strings.ReplaceAll(pat, "/", "_"), func(t *testing.T) {
			if re, ok := authz.PatternRegexp(pat); ok {
				t.Errorf("PatternRegexp(%q) = %q, want none", pat, re)
			}
		})
	}
}

// TestStacksInAgreesWithDecide holds StacksIn to Decide: a stack matches
// one of the patterns StacksIn gives exactly when Decide allows read on it.
func TestStacksInAgreesWithDecide(t *testing.T) {
	p := authz.Policy{Grants: []authz.Grant{
		{Teams: []string{"web"}, Stacks: []string{"apps/*"}, Envs: []string{"prod"}, Can: []authz.Op{authz.Read}},
		{Teams: []string{"web"}, Stacks: []string{"shared"}, Envs: []string{"*"}, Can: []authz.Op{authz.Read, authz.Plan}},
		{Teams: []string{"data"}, Stacks: []string{"data/**"}, Envs: []string{"prod", "staging"}, Can: []authz.Op{authz.Read}},
		{Teams: []string{"web"}, Stacks: []string{"**"}, Envs: []string{"staging"}, Can: []authz.Op{authz.Plan}},
	}}
	stacks := []string{"apps/api", "apps/api/v2", "shared", "data", "data/pg", "other"}
	for _, teams := range [][]string{{"web"}, {"data"}, {"web", "data"}, {"none"}} {
		for _, env := range []string{"prod", "staging", "dev"} {
			pats := p.StacksIn(teams, authz.Read, env)
			for _, st := range stacks {
				matched := false
				for _, pat := range pats {
					matched = matched || authz.MatchStack(pat, st)
				}
				if want := p.Decide(teams, authz.Read, []string{st}, env, nil).Allowed; matched != want {
					t.Errorf("%v %s@%s: StacksIn %v matches %v, Decide allows %v", teams, st, env, pats, matched, want)
				}
			}
		}
	}
}
