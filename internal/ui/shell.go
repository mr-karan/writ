package ui

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mr-karan/writ/internal/server"
)

// activity gets GET /v1/overview once per page: what writ serve does in
// every environment the signed-in person may read. The sidebar and the
// overview read it, so both count the same. It is nil when the document
// did not come. record lists it in the page's footer.
func (f *fetch) activity(record bool) *server.OverviewDoc {
	get := f.quiet
	if record {
		get = f.also
	}
	var doc server.OverviewDoc
	if !get("/v1/overview", &doc) {
		return nil
	}
	return &doc
}

// envsOf names the environments of doc, an overview that came, leaving
// out the idle ones unless every one is idle, or the dev environment on a
// dev control plane that holds none yet.
func (f *fetch) envsOf(doc *server.OverviewDoc) []string {
	var out []string
	for _, e := range doc.Envs {
		if !idle(e) {
			out = append(out, e.Name)
		}
	}
	if len(out) == 0 {
		for _, e := range doc.Envs {
			out = append(out, e.Name)
		}
	}
	if len(out) == 0 && f.u.srv.Dev() {
		out = []string{server.DevEnv}
	}
	return out
}

// withEnv adds env, the environment a page shows, to envs when its tab was
// left out, so the page's own tab is always there.
func withEnv(envs []string, env string) []string {
	if env == "" || env == allEnvs || slices.Contains(envs, env) {
		return envs
	}
	return append(envs, env)
}

// mayReadEnv reports whether env is an environment the signed-in person may
// read in doc, including the dev environment when a dev control plane has
// none yet.
func (f *fetch) mayReadEnv(doc *server.OverviewDoc, env string) bool {
	return slices.ContainsFunc(doc.Envs, func(e server.OverviewEnv) bool { return e.Name == env }) ||
		len(doc.Envs) == 0 && f.u.srv.Dev() && env == server.DevEnv
}

// idle reports whether an environment has nothing to show: no stack with
// state, no live plan, and no failed run. Its tab is left out; the All tab
// and a link with ?env= still show it.
func idle(e server.OverviewEnv) bool {
	return e.Stacks == 0 && live(e.Plans) == 0 && !e.PlansMore && e.Failed == 0
}

// figure is a number the sidebar or the overview shows: exact, or a floor
// that the page marks with a +, because writ serve read only some of the
// rows it counts. Every number of the two goes through template n.
type figure struct {
	N     int
	Floor bool
}

// None reports whether the figure is known to be 0, which a floor never is.
func (f figure) None() bool { return f.N == 0 && !f.Floor }

func exact(n int) figure { return figure{N: n} }

// noun is one or many, as f counts it: a floor of 1 is many.
func noun(f figure, one, many string) string {
	if f.N == 1 && !f.Floor {
		return one
	}
	return many
}

// nones are the sentences of the pages that say a thing is absent or that
// all is well. A template says one only through none, and the render
// checks hold each to what the reader may read.
var nones = map[string]string{
	"nothing":        "Nothing waits and Writ keeps no stack yet.",
	"calm":           "No drift, no failed run in the last 24 hours, no plan about to expire, and no failed repository poll.",
	"steady":         "No drift, no failed run in the last 24 hours, and no failed repository poll.",
	"applying":       "No plan is applying.",
	"stateless":      "Writ keeps the state of no OpenTofu stack yet. A stack appears here after its first apply.",
	"no-stack":       "No stack yet. A stack shows here once Writ keeps its state or a live plan names it.",
	"no-stack-match": "No stack matches.",
	"no-repo":        "No repository yet",
	"no-poll":        "No repository polled yet",

	"no-plan":        "No plan matches.",
	"no-apply":       "No plan of a default branch waits for an apply here.",
	"no-pending":     "No waiting plan matches.",
	"no-drift":       "No drift or failed drift check here.",
	"no-drift-match": "No drifted stack or failed check matches.",
	"no-run":         "Writ has started no run here.",
	"no-run-match":   "No run matches.",
	"no-stack-plan":  "No plan of this stack.",
	"no-state":       "Writ keeps or reads no state of this stack yet.",
	"unindexed":      "Writ has a state of this stack but has not indexed it yet, so it lists no resource.",
	"no-resource":    "The state index holds no resource of this stack.",
	"unchecked":      "No drift check of this stack has run.",
	"no-secret":      "No secret set. Writ keeps no detail of a plan of this state and applies none.",
	"no-found":       "The commit read holds no stack: no directory under the path has a committed .terraform.lock.hcl and .tf or .tofu files.",
	"no-team":        "None. No team's rule matches your claims, so you may read nothing.",
	"no-grant":       "No grant names one of your teams.",
	"no-plan-yet":    "No plan yet.",
	"no-audit":       "No audit entry matches.",
	"no-policy":      "No policy set yet.",
	"no-rule-hit":    "No hits yet.",
}

// none is the sentence of nones under key when each figure of on is known
// to be 0, and "" when any is not, so the page says something else.
func none(key string, on ...figure) (string, error) {
	text, ok := nones[key]
	if !ok {
		return "", fmt.Errorf("no sentence %q in nones", key)
	}
	for _, f := range on {
		if !f.None() {
			return "", nil
		}
	}
	return text, nil
}

// shell is the sidebar: the sections with their counts, and when the
// repositories were last polled.
type shell struct {
	Counts map[string]count
	Repos  *repoHealth
	// Failed reports that the overview's read failed, so the sidebar
	// shows no count.
	Failed bool
}

// count is a number beside a section, and what it counts for a reader
// who does not see the layout.
type count struct {
	Fig  figure
	What string
}

// part is one piece of a stack's note: a count and what it counts, such
// as 2+ ready.
type part struct {
	N    *figure
	Word string
}

func counted(f figure, word string) part { return part{N: &f, Word: word} }

// repoHealth is the sidebar's footer: the newest poll of a repository, and
// how many polls failed.
type repoHealth struct {
	Count    figure
	PolledAt string
	Failed   figure
}

func (f *fetch) shell() *shell {
	a := f.activity(false)
	sh := &shell{Counts: map[string]count{}}
	if a == nil {
		sh.Failed = true
		return sh
	}
	more := plansMore(a, "")
	sh.Counts["pending"] = count{exact(len(a.Pending)), "plans"}
	drifted, failed := driftCounts(a.Envs, "")
	sh.Counts["drift"] = count{exact(drifted.N + failed.N), "stacks with drift or failed checks"}
	sh.Counts["runs"] = count{figure{len(a.Applying), more}, server.PlanApplying}
	// The stacks writ serve did not list, and those only a plan it did
	// not read names, may need action too.
	act := figure{Floor: a.StacksMore || more}
	for _, st := range a.Stacks {
		if newStackRow(st, plansMore(a, st.Env)).Acts() {
			act.N++
		}
	}
	sh.Counts["stacks"] = count{act, "need action"}
	if r := a.Repos; r != nil {
		sh.Repos = &repoHealth{Count: exact(r.Count), PolledAt: r.PolledAt, Failed: exact(len(r.Failed))}
		sh.Counts["repos"] = count{exact(r.Count), "repositories"}
	}
	return sh
}

func driftCounts(envs []server.OverviewEnv, env string) (drifted, failed figure) {
	for _, e := range envs {
		if env == "" || e.Name == env {
			drifted.N += e.Drifted
			failed.N += e.CheckFailed
		}
	}
	return drifted, failed
}

// plansMore reports whether writ serve read only some of the live plans
// of env, or of any environment when env is "", so their counts are
// floors.
func plansMore(a *server.OverviewDoc, env string) bool {
	return slices.ContainsFunc(a.Envs, func(e server.OverviewEnv) bool { return e.PlansMore && (env == "" || e.Name == env) })
}

// liveNote counts plans by live status, such as 1 applying · 1 ready, or
// 1+ applying when more marks the counts as floors. It leaves a status of
// no plan read out.
func liveNote(n server.LiveCounts, more bool) []part {
	var parts []part
	for _, c := range []struct {
		n    int
		word string
	}{{n.Applying, server.PlanApplying}, {n.Planning, server.PlanPlanning}, {n.Ready, server.PlanReady}} {
		if c.n > 0 {
			parts = append(parts, counted(figure{c.n, more}, c.word))
		}
	}
	return parts
}

// overviewData is the overview: the counts of what waits and works, the
// alerts, and the lists behind them.
type overviewData struct {
	Env  string
	Envs []string
	// Stacks are the stacks of Env, or of every environment, whose state
	// writ serve keeps or reads, with their drift. StackCount is how many
	// have state, and StacksLeft how many of them writ serve did not list.
	Stacks                   []server.DriftStack
	StackCount               figure
	StacksLeft               figure
	Applying, Planning, Live figure
	PlansMore                bool
	// Failed counts the runs that failed in the last day, Drifted the
	// stacks whose last check found drift, of Checked.
	Failed  figure
	Drifted figure
	Checked figure
	// AlertsMore is set when writ serve listed only some of the drift
	// alerts or failed runs of the environments shown. AlertCount counts
	// the alerts, and Steady those that are not of a plan about to expire.
	Alerts     []alert
	AlertsMore bool
	AlertCount figure
	Steady     figure
	// The overview's lists, one row a plan.
	ApplyingRows, PlanningRows []listRow
	// Pending are the plans of the default branch that wait for an apply,
	// one a stack@env.
	Pending []pendingRow
}

// pendingRow is a plan of the default branch that waits for an apply: the
// plan, its stack@env, the merge request it stands for, and its page.
type pendingRow struct {
	Plan  server.PlanInfo
	Where string
	Merge string
	Href  string
}

func pendingRows(plans []server.PlanInfo, keep func(server.PlanInfo) bool) []pendingRow {
	var out []pendingRow
	for _, p := range plans {
		if keep != nil && !keep(p) {
			continue
		}
		row := pendingRow{Plan: p, Where: planWhere(p), Href: "/ui/plans/" + planName(&p)}
		if m := p.Merge; m != nil {
			row.Merge = "!" + strconv.FormatInt(m.Number, 10)
			if strings.Contains(m.URL, "/pull/") {
				row.Merge = "#" + strconv.FormatInt(m.Number, 10)
			}
		}
		out = append(out, row)
	}
	return out
}

// listRow is one row of a list on the overview: a dot, the stack@env, the
// commit and the author, and how long ago it began.
type listRow struct {
	Href, Tone, Title, Commit, Author string
	// Record names the record that holds the author, and Field the
	// author's field in it.
	Record, Field string
	At, AtWord    string
	Mine          bool
}

func (f *fetch) row(p server.PlanInfo, tone, href, at, atWord string) listRow {
	r := listRow{Href: href, Tone: tone, Title: planWhere(p), Author: p.Author.Display, Record: planRecord(&p), Field: "author.display", At: at, AtWord: atWord, Mine: p.Yours}
	if p.Source.Commit != "" {
		r.Commit = short(p.Source.Commit)
	}
	return r
}

// alert is one row of the overview's alerts: what happened, to what, and
// when writ serve saw it.
type alert struct {
	Tone, Kind, Subject, Detail, Href string
	// Record names the alert's record, whose message is Detail.
	Record string
	// At is an RFC 3339 time, and AtWord says what it is the time of.
	At, AtWord string
}

// alertOf is the row of one alert of writ.overview/v0.
func alertOf(a server.Alert) alert {
	r := alert{Subject: a.Stack + "@" + a.Env, Href: link("/ui/stack", "stack", a.Stack, "env", a.Env), Detail: a.Message, At: a.At,
		Record: record("kind", a.Kind, "env", a.Env, "stack", a.Stack)}
	switch a.Kind {
	case server.AlertDrifted:
		r.Tone, r.Kind, r.AtWord = "wait", "Drift found", "first found"
		if a.Drift != "" {
			r.Href = "/ui/drift/" + url.PathEscape(a.Drift)
		}
	case server.AlertDriftCheckFailed:
		r.Tone, r.Kind, r.AtWord = "bad", "Drift check failed", "checked"
		if a.Drift != "" {
			r.Href = "/ui/drift/" + url.PathEscape(a.Drift)
		}
	case server.AlertOutsideWrite:
		r.Tone, r.Kind, r.AtWord = "wait", "State written outside Writ", "seen"
	case server.AlertRunFailed:
		r.Tone, r.Kind, r.AtWord, r.Href, r.Record = "bad", "Run failed", "ended", "/ui/runs/"+a.Run, record("kind", a.Kind, "run", a.Run)
	case server.AlertPlanExpiring:
		r.Tone, r.Kind, r.AtWord, r.Href, r.Record = "wait", "Plan expires soon", "expires", "/ui/plans/"+a.Plan, record("kind", a.Kind, "plan", a.Plan)
	case server.AlertRepoPollFailed:
		r.Tone, r.Kind, r.AtWord, r.Subject, r.Href, r.Record = "bad", "Repository poll failed", "failed", a.Repo, "/ui/repos/"+a.Repo, record("kind", a.Kind, "repo", a.Repo)
	}
	return r
}

// newOverview sorts the activity of env, or of every environment when env
// is "", into the overview.
func (f *fetch) newOverview(env string, a *server.OverviewDoc) overviewData {
	in := func(e string) bool { return env == "" || e == env }
	more := plansMore(a, env)
	d := overviewData{Env: env, Envs: withEnv(f.envsOf(a), env), PlansMore: more}
	for _, fig := range []*figure{&d.Applying, &d.Planning, &d.Live} {
		fig.Floor = more
	}
	for _, e := range a.Envs {
		if in(e.Name) {
			d.Failed.N += e.Failed
			d.StackCount.N += e.Stacks
			d.Drifted.N += e.Drifted
			d.Checked.N += e.Checked
			d.AlertsMore = d.AlertsMore || e.AlertsMore
			d.Live.N += e.Plans.Planning + e.Plans.Ready + e.Plans.Applying
		}
	}
	for _, st := range a.Stacks {
		if st.Drift != nil && in(st.Env) {
			d.Stacks = append(d.Stacks, *st.Drift)
		}
	}
	d.StacksLeft = exact(d.StackCount.N - len(d.Stacks))
	for _, lp := range a.Applying {
		if p := lp.Plan; in(p.Env) {
			d.Applying.N++
			row := f.row(p, "run", "/ui/plans/"+planName(&p), "", "started")
			// The row links the run, so it names the plan by its run.
			if r := lp.Run; r != nil && r.Status == server.RunApplying {
				row.Href, row.At = "/ui/runs/"+r.ID, r.StartedAt
				row.Record, row.Field = record("run.id", r.ID), "plan.author.display"
			}
			d.ApplyingRows = append(d.ApplyingRows, row)
		}
	}
	for _, lp := range a.Planning {
		if p := lp.Plan; in(p.Env) {
			d.Planning.N++
			d.PlanningRows = append(d.PlanningRows, f.row(p, "run", "/ui/plans/"+planName(&p), p.RequestedAt, "asked"))
		}
	}
	for _, al := range a.Alerts {
		if al.Repo != "" || in(al.Env) {
			d.Alerts = append(d.Alerts, alertOf(al))
			if al.Kind != server.AlertPlanExpiring {
				d.Steady.N++
			}
		}
	}
	d.Pending = pendingRows(a.Pending, func(p server.PlanInfo) bool { return in(p.Env) })
	d.AlertCount = figure{len(d.Alerts), d.AlertsMore || more}
	d.Steady.Floor = d.AlertsMore
	return d
}

// planWhere names the stacks of a plan in its environment, such as
// "app@prod".
func planWhere(p server.PlanInfo) string {
	var names []string
	for _, s := range p.Stacks {
		names = append(names, s.Stack)
	}
	if len(names) == 0 {
		return p.Env
	}
	return strings.Join(names, ", ") + "@" + p.Env
}
