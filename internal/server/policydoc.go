package server

import (
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
)

// FormatPolicy is GET /v1/policy.
const FormatPolicy = "writ.policy/v0"

// FormatPolicyHits is GET /v1/policy/hits.
const FormatPolicyHits = "writ.policy-hits/v0"

// policyHitsWindowDays is the rolling window for per-rule hit counts.
const policyHitsWindowDays = 7

// PolicyDoc is GET /v1/policy: the policy sets writ serve judges every
// plan of an OpenTofu stack with, in config order, each with its parsed
// rules and the text of its .rego files. It holds no path.
type PolicyDoc struct {
	Format      string          `json:"format"`
	OK          bool            `json:"ok"`
	Sets        []PolicySetInfo `json:"sets"`
	Diagnostics []Diagnostic    `json:"diagnostics"`
}

// PolicySetInfo is one policy set, its rules, and its files, by name.
type PolicySetInfo struct {
	Name  string           `json:"name"`
	Level string           `json:"level"`
	Rules []PolicyRuleInfo `json:"rules,omitempty"`
	Files []PolicyFileInfo `json:"files"`
}

// PolicyRuleInfo is one deny, violation, or warn rule in package main of a
// policy set, with its OPA METADATA annotations and source snippets.
type PolicyRuleInfo struct {
	Name        string              `json:"name"`
	Kind        string              `json:"kind"`
	Title       string              `json:"title,omitempty"`
	Description string              `json:"description,omitempty"`
	Severity    string              `json:"severity,omitempty"`
	File        string              `json:"file"`
	Line        int                 `json:"line"`
	Snippets    []PolicyRuleSnippet `json:"snippets,omitempty"`
}

// PolicyRuleSnippet is one definition of a rule in a .rego file.
type PolicyRuleSnippet struct {
	File      string `json:"file"`
	StartLine int    `json:"start_line"`
	Text      string `json:"text"`
}

// PolicyFileInfo is one .rego file of a set, named relative to the set's
// directory.
type PolicyFileInfo struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// PolicyHitsDoc is GET /v1/policy/hits: readable per-rule hit counts in
// the last 7 days and up to 5 recent hits per rule.
type PolicyHitsDoc struct {
	Format      string           `json:"format"`
	OK          bool             `json:"ok"`
	WindowDays  int              `json:"window_days"`
	Denies      int              `json:"denies"`
	Warns       int              `json:"warns"`
	More        bool             `json:"more,omitempty"`
	Rules       []PolicyRuleHits `json:"rules"`
	Diagnostics []Diagnostic     `json:"diagnostics"`
}

// PolicyRuleHits is the 7-day hit count and recent hits for one rule.
type PolicyRuleHits struct {
	Set    string          `json:"set"`
	Rule   string          `json:"rule"`
	Hits   int             `json:"hits"`
	Recent []PolicyRuleHit `json:"recent,omitempty"`
}

// PolicyRuleHit is one readable plan that a rule denied or warned on.
type PolicyRuleHit struct {
	PlanID      string    `json:"plan_id,omitempty"`
	PlanRef     string    `json:"plan_ref"`
	Env         string    `json:"env"`
	Stack       string    `json:"stack"`
	Status      string    `json:"status"`
	Outcome     string    `json:"outcome"`
	RequestedAt time.Time `json:"requested_at"`
}

// policyDoc is GET /v1/policy. Every set judges every plan, so a
// principal that may read any stack@env, whose plans show the sets'
// messages, may read every set, as it may read the config.
func (s *Server) policyDoc(w http.ResponseWriter, r *http.Request) {
	req := reqOf(r)
	var grants []int
	for _, row := range s.cfg.Policy.Table(req.principal.teams) {
		if slices.Contains(row.Can, authz.Read) || slices.Contains(row.Can, authz.Admin) {
			grants = append(grants, row.Grant)
		}
	}
	req.entry.Op = string(authz.Read)
	if len(grants) == 0 {
		s.refuse(w, r, FormatPolicy, diag.Denied, http.StatusForbidden, "%s may not read the policy: no grant gives %s read on any stack", req.principal.info.Display, teamWords(req.principal.teams))
		return
	}
	req.entry.Decision, req.entry.Grants = control.Allowed, oneBased(grants)
	doc := PolicyDoc{Format: FormatPolicy, OK: true, Sets: []PolicySetInfo{}, Diagnostics: []Diagnostic{}}
	if p := s.cfg.Policies; p != nil {
		for _, set := range p.Sets {
			info := PolicySetInfo{Name: set.Name, Level: string(set.Level), Files: []PolicyFileInfo{}}
			if s.policy != nil {
				for _, rule := range s.policy.SetRules(set.Name) {
					ri := PolicyRuleInfo{
						Name:        rule.Name,
						Kind:        string(rule.Kind),
						Title:       rule.Title,
						Description: rule.Description,
						Severity:    rule.Severity,
						File:        rule.File,
						Line:        rule.Line,
					}
					for _, sn := range rule.Snippets {
						ri.Snippets = append(ri.Snippets, PolicyRuleSnippet{
							File:      sn.File,
							StartLine: sn.StartLine,
							Text:      sn.Text,
						})
					}
					info.Rules = append(info.Rules, ri)
				}
			}
			for _, name := range slices.Sorted(maps.Keys(set.Files)) {
				info.Files = append(info.Files, PolicyFileInfo{Name: name, Text: set.Files[name]})
			}
			doc.Sets = append(doc.Sets, info)
		}
	}
	s.reply(w, http.StatusOK, doc)
}

// policyHits is GET /v1/policy/hits. It counts readable rule hits in the
// last 7 days and returns up to 5 recent readable hits per rule.
func (s *Server) policyHits(w http.ResponseWriter, r *http.Request) {
	req := reqOf(r)
	var grants []int
	for _, row := range s.cfg.Policy.Table(req.principal.teams) {
		if slices.Contains(row.Can, authz.Read) || slices.Contains(row.Can, authz.Admin) {
			grants = append(grants, row.Grant)
		}
	}
	req.entry.Op = string(authz.Read)
	if len(grants) == 0 {
		s.refuse(w, r, FormatPolicyHits, diag.Denied, http.StatusForbidden, "%s may not read policy hits: no grant gives %s read on any stack", req.principal.info.Display, teamWords(req.principal.teams))
		return
	}
	readable, ok := s.listScope(w, r, FormatPolicyHits, "", "")
	if !ok {
		return
	}
	teams := req.principal.teams
	keep := func(env, stack string) bool {
		return s.cfg.Policy.Decide(teams, authz.Read, []string{stack}, env, nil).Allowed
	}
	now := s.now()
	res, err := s.store.PolicyRuleHits(r.Context(), control.PolicyRuleHitsFilter{
		Since:       now.Add(-policyHitsWindowDays * 24 * time.Hour),
		RecentLimit: 5,
		Readable:    readable,
		Keep:        keep,
	}, now)
	if err != nil {
		s.refuse(w, r, FormatPolicyHits, diag.StateIO, http.StatusServiceUnavailable, "the control database failed; the request id is %s", req.id)
		return
	}
	req.entry.Op, req.entry.Decision = string(authz.Read), control.Allowed
	doc := PolicyHitsDoc{
		Format:      FormatPolicyHits,
		OK:          true,
		WindowDays:  policyHitsWindowDays,
		Denies:      res.Denies,
		Warns:       res.Warns,
		More:        res.More,
		Rules:       make([]PolicyRuleHits, 0, len(res.Rules)),
		Diagnostics: []Diagnostic{},
	}
	for _, st := range res.Rules {
		rh := PolicyRuleHits{
			Set:    st.Set,
			Rule:   st.Rule,
			Hits:   st.Hits,
			Recent: make([]PolicyRuleHit, 0, len(st.Recent)),
		}
		for _, h := range st.Recent {
			rh.Recent = append(rh.Recent, PolicyRuleHit{
				PlanID:      h.PlanID,
				PlanRef:     h.PlanRef,
				Env:         h.Env,
				Stack:       h.Stack,
				Status:      string(h.Status),
				Outcome:     h.Outcome,
				RequestedAt: h.RequestedAt,
			})
		}
		doc.Rules = append(doc.Rules, rh)
	}
	s.reply(w, http.StatusOK, doc)
}
