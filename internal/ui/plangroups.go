package ui

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

// The sources of a plan: what it is a plan of. The plans page sets one
// lane a source under each stack@env.
const (
	sourceDefault = "default" // the default branch of its repository
	sourceMR      = "mr"      // a merge request or a pull request
	sourceBranch  = "branch"  // another branch, or another ref
	sourceCommit  = "commit"  // a commit that names no ref
	// sourceCLI is the Source picker's name for the plans a person
	// started, whatever they are of. No lane has it.
	sourceCLI = "cli"
)

// planSources are the values of the Source picker, and their words.
var planSources = []string{sourceDefault, sourceMR, sourceBranch, sourceCLI}

var sourceWords = map[string]string{sourceDefault: "default branch", sourceMR: "merge request", sourceBranch: "branch", sourceCLI: "CLI"}

// needsApply is the verdict of a stack whose default branch's newest plan
// has its approvals and can still apply.
const needsApply = "needs apply"

// planSource is what a plan is a plan of.
type planSource struct {
	Kind string
	// Name is the branch, the ref, or the merge request as its forge
	// writes it, such as !42 or #42. A plan of a commit alone has none.
	Name string
	// Branch is the branch of a merge request, "" when the plan names
	// none.
	Branch string
}

func (s planSource) key() string { return s.Kind + " " + s.Name }

// mergeRef is the ref of a GitLab merge request or a GitHub pull request.
var mergeRef = regexp.MustCompile(`^refs/(merge-requests|pull)/([0-9]+)/(head|merge)$`)

// sourceOf is the source of p. defaults names the default branch of each
// repository; a branch of a repository it lacks is not a default branch.
func sourceOf(p *server.PlanInfo, defaults map[string]string) planSource {
	var o struct {
		MergeRequest int64 `json:"merge_request"`
	}
	_ = json.Unmarshal(p.Origin, &o)
	ref := p.Source.Ref
	branch, onBranch := strings.CutPrefix(ref, "refs/heads/")
	switch m := mergeRef.FindStringSubmatch(ref); {
	case o.MergeRequest > 0 && p.StartedBy != "writ":
		s := planSource{Kind: sourceMR, Name: "!" + strconv.FormatInt(o.MergeRequest, 10)}
		if onBranch {
			s.Branch = branch
		}
		return s
	case m != nil && m[1] == "pull":
		return planSource{Kind: sourceMR, Name: "#" + m[2]}
	case m != nil:
		return planSource{Kind: sourceMR, Name: "!" + m[2]}
	case onBranch && defaults[p.Source.Repo] == branch:
		return planSource{Kind: sourceDefault, Name: branch}
	case onBranch:
		return planSource{Kind: sourceBranch, Name: branch}
	case ref != "":
		return planSource{Kind: sourceBranch, Name: ref}
	}
	return planSource{Kind: sourceCommit}
}

// planRow is one plan of a lane.
type planRow struct {
	Plan   *server.PlanInfo
	Source planSource
	// Status is the status the row shows: stale for a pending or approved
	// plan that a newer plan replaced, as the plan's own page shows it.
	Status string
	// Why says what replaced the plan or ended it unapplied, nil for a
	// plan nothing did.
	Why *planWhy
}

// The kinds of a planWhy.
const (
	whyReplaced   = "replaced"   // a newer plan made it stale
	whySuperseded = "superseded" // writ serve superseded it, for the reason it gives
	whyExpired    = "expired"    // it expired before it was applied
	whySame       = "same"       // the request made a plan Writ already kept
)

// planWhy says why a plan can no longer apply.
type planWhy struct {
	Kind string
	// By is the id of the plan that replaced this one, and Newer that
	// plan when the page read it.
	By    string
	Newer *planRow
	// Same is set when the newer plan is of the same merge request or
	// branch, so the row need not name its source again.
	Same bool
}

// planLane is the plans of one source of a stack@env: the newest, and the
// older ones under it.
type planLane struct {
	Source planSource
	Head   planRow
	Older  []planRow
}

// planGroup is the plans of one stack@env.
type planGroup struct {
	Stack, Env string
	// Repo is the repository of the group's newest plan that names one.
	Repo string
	// Main is the newest plan of the default branch among the plans read,
	// nil when none is. Verdict says where it stands, needsApply or its
	// status, in the tone Tone.
	Main          *planRow
	Verdict, Tone string
	// Lanes are the group's sources, the default branch first, then by
	// their newest plan.
	Lanes []planLane
	// Newest is when the group's newest plan was asked for, and newest
	// the status that plan shows.
	Newest string
	newest string
	Open   bool
}

// Plans counts the plans the group lists.
func (g planGroup) Plans() int {
	n := 0
	for _, l := range g.Lanes {
		n += 1 + len(l.Older)
	}
	return n
}

// rank orders the groups: the stacks that wait for a person first, then
// those at work, those whose plan failed, and the rest. A stack with no
// plan of its default branch ranks by its newest plan, which can wait or
// work but, being of another source, needs no apply.
func (g planGroup) rank() int {
	verdict := g.Verdict
	if g.Main == nil {
		verdict = g.newest
	}
	switch verdict {
	case needsApply:
		return 0
	case server.PlanPending:
		return 1
	case server.PlanPlanning, server.PlanApplying:
		return 2
	case server.PlanFailed, server.PlanRefused:
		return 3
	}
	return 4
}

// stale reports whether a newer plan replaced p while it could still
// apply. writ serve names that plan: any newer plan of the stack@env, or
// the newer plan of p's own merge request.
func stale(p *server.PlanInfo) bool {
	return server.PlanLive(p.Status) && replacedBy(p) != ""
}

// shownStatus is the status a list shows of p: stale for a pending or
// approved plan a newer plan replaced, as the plan's own page shows it.
func shownStatus(p server.PlanInfo) string {
	if stale(&p) {
		return planStale
	}
	return p.Status
}

// replacedBy is the id of the plan that replaced p: the newer plan of its
// own merge request, which replaced it first, or else the newest plan of
// its stack@env.
func replacedBy(p *server.PlanInfo) string {
	if p.SupersededBy != "" && p.SupersededBy != p.ID {
		return p.SupersededBy
	}
	return p.NewerPlan
}

// repeats reports whether p is a request that made a plan Writ already
// kept: it has no plan of its own, and names that plan.
func repeats(p *server.PlanInfo) bool { return p.ID == "" && p.SupersededBy != "" }

// planRows reads plans, newest first as writ serve lists them, into rows
// with each row's reason. A request that made a plan the list already
// holds is that plan, and gets no row of its own.
func planRows(plans []server.PlanInfo, defaults map[string]string) []*planRow {
	byID := map[string]*planRow{}
	var rows []*planRow
	for i := range plans {
		p := &plans[i]
		r := &planRow{Plan: p, Source: sourceOf(p, defaults), Status: shownStatus(*p)}
		if p.ID != "" {
			byID[p.ID] = r
		}
		rows = append(rows, r)
	}
	rows = slices.DeleteFunc(rows, func(r *planRow) bool { return repeats(r.Plan) && byID[r.Plan.SupersededBy] != nil })
	for _, r := range rows {
		p := r.Plan
		switch by := replacedBy(p); {
		case repeats(p):
			r.Why = &planWhy{Kind: whySame, By: p.SupersededBy}
		case r.Status == planStale:
			r.Why = &planWhy{Kind: whyReplaced, By: by, Newer: byID[by]}
			if n := r.Why.Newer; n != nil {
				r.Why.Same = n.Source.Kind != sourceCommit && n.Source.key() == r.Source.key()
			}
		case p.Status == server.PlanSuperseded && p.SupersededWhy != "":
			r.Why = &planWhy{Kind: whySuperseded}
		case p.Status == server.PlanExpired:
			r.Why = &planWhy{Kind: whyExpired}
		}
	}
	return rows
}

// groupPlans sets rows, newest first, into one group a stack@env and one
// lane a source, and judges each group by its default branch's newest
// plan. A request that repeats a plan the page did not read judges none:
// its plan may stand anywhere. Groups come in the order of rank, then
// newest first.
func groupPlans(rows []*planRow) []planGroup {
	type key struct{ env, stack string }
	at := map[key]int{}
	var groups []planGroup
	for _, r := range rows {
		p := r.Plan
		for _, st := range p.Stacks {
			k := key{p.Env, st.Stack}
			i, ok := at[k]
			if !ok {
				i = len(groups)
				at[k] = i
				groups = append(groups, planGroup{Stack: st.Stack, Env: p.Env, Newest: p.RequestedAt, newest: r.Status})
			}
			g := &groups[i]
			if g.Repo == "" {
				g.Repo = p.Source.Repo
			}
			if r.Source.Kind == sourceDefault && g.Main == nil && !repeats(p) {
				g.Main = r
			}
			l := slices.IndexFunc(g.Lanes, func(l planLane) bool { return l.Source.key() == r.Source.key() })
			if l < 0 {
				g.Lanes = append(g.Lanes, planLane{Source: r.Source, Head: *r})
				continue
			}
			g.Lanes[l].Older = append(g.Lanes[l].Older, *r)
		}
	}
	for i := range groups {
		g := &groups[i]
		slices.SortStableFunc(g.Lanes, func(a, b planLane) int {
			return cmp.Compare(btoi(a.Source.Kind != sourceDefault), btoi(b.Source.Kind != sourceDefault))
		})
		if g.Main != nil {
			g.Verdict, g.Tone = g.Main.Status, tone(g.Main.Status)
			if g.Verdict == server.PlanApproved {
				g.Verdict, g.Tone = needsApply, "wait"
			}
		}
	}
	slices.SortStableFunc(groups, func(a, b planGroup) int { return cmp.Compare(a.rank(), b.rank()) })
	return groups
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// The windows of the Made picker, and their words.
var madeWindows = []string{"hour", "day", "week"}

var madeWords = map[string]string{"hour": "the last hour", "day": "the last 24 hours", "week": "the last 7 days"}

var madeSpans = map[string]time.Duration{"hour": time.Hour, "day": 24 * time.Hour, "week": 7 * 24 * time.Hour}

// planFilter narrows the plans a grouped view lists. Empty fields match
// every plan.
type planFilter struct {
	// Q is text a plan's stack, id, source, author, commit, or repository
	// holds, whatever its case.
	Q string
	// Status is the status a row shows, stale included.
	Status string
	// Source is a kind of planSources.
	Source string
	Repo   string
	// Author is the person behind a plan, by authorKey.
	Author string
	// Made is a window of madeWindows.
	Made string
}

// Active reports whether the filter leaves any plan out.
func (f planFilter) Active() bool { return f != planFilter{} }

// authorKey names the person behind a plan: the stable id of the person,
// or the display of a principal that names none.
func authorKey(p *server.PlanInfo) string { return cmp.Or(p.Author.Person, p.Author.Display) }

// keep reports whether r passes the filter at now.
func (f planFilter) keep(r *planRow, now time.Time) bool {
	p := r.Plan
	switch {
	case f.Status != "" && r.Status != f.Status,
		f.Source == sourceCLI && p.StartedBy != server.StartedByPerson,
		f.Source != "" && f.Source != sourceCLI && r.Source.Kind != f.Source,
		f.Repo != "" && p.Source.Repo != f.Repo,
		f.Author != "" && authorKey(p) != f.Author:
		return false
	}
	if span, ok := madeSpans[f.Made]; ok {
		at, err := time.Parse(time.RFC3339, p.RequestedAt)
		if err != nil || at.Before(now.Add(-span)) {
			return false
		}
	}
	if q := strings.ToLower(strings.TrimSpace(f.Q)); q != "" {
		texts := []string{p.ID, p.Ref, r.Source.Name, r.Source.Branch, p.Author.Display, p.Source.Commit, p.Source.Repo}
		for _, st := range p.Stacks {
			texts = append(texts, st.Stack)
		}
		if !slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(strings.ToLower(s), q) }) {
			return false
		}
	}
	return true
}

// narrow keeps the rows of groups that keep reports true for: a lane's
// newest row that passes heads it, a lane with none goes, and so does a
// group with no lane. A group keeps its verdict, which is the stack's.
func narrow(groups []planGroup, keep func(*planRow) bool) []planGroup {
	var out []planGroup
	for _, g := range groups {
		var lanes []planLane
		for _, l := range g.Lanes {
			var rows []planRow
			for _, r := range append([]planRow{l.Head}, l.Older...) {
				if keep(&r) {
					rows = append(rows, r)
				}
			}
			if len(rows) > 0 {
				lanes = append(lanes, planLane{Source: l.Source, Head: rows[0], Older: rows[1:]})
			}
		}
		if len(lanes) > 0 {
			g.Lanes = lanes
			out = append(out, g)
		}
	}
	return out
}
