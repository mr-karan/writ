package ui

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/mr-karan/writ/internal/server"
)

// appliesTable is the data of the applies-table template: the runs writ
// serve started. Stack shows the stack of each, which a list of one
// stack's runs leaves out.
type appliesTable struct {
	Caption string
	Runs    []server.RunInfo
	More    bool
	Stack   bool
	// Env shows the environment of each, which a list of one
	// environment's runs leaves out.
	Env bool
}

// applies gets the runs writ serve started in env, or in every
// environment when it is "", of stack when it is not "", as the page's
// main document.
func (f *fetch) applies(caption, env, stack string) (*appliesTable, bool) {
	var doc server.RemoteRuns
	if !f.main(link("/v1/applies", "env", env, "stack", stack), &doc) {
		return nil, false
	}
	return &appliesTable{Caption: caption, Runs: doc.Runs, More: doc.More}, true
}

type runsData struct {
	listEnvs
	Stack, Status string
	Mine          bool
	Override      bool
	Filtered      bool
	Cursor, Next  string
	More          bool
	ShowPick      picker
	StatusPick    picker
	OverridePick  picker
	Applies       *appliesTable
}

func (d runsData) Show() string {
	if d.Mine {
		return "mine"
	}
	return ""
}

func (d runsData) OverrideParam() string {
	if d.Override {
		return "true"
	}
	return ""
}

// EnvTabs are the environment tabs of the Runs page. Each keeps the
// active filters across environment changes.
func (d runsData) EnvTabs() envFilter {
	e := d.Tabs("/ui/runs", "")
	e.Keep = []string{"stack", d.Stack, "show", d.Show(), "status", d.Status, "override", d.OverrideParam()}
	return e
}

// runs lists the runs writ serve started in an environment, or in every
// one on the All tab, with stack, status, mine, and override filters.
func (u *UI) runs(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	q := r.URL.Query()
	var mine bool
	switch q.Get("show") {
	case "", "everyone":
	case "mine":
		mine = true
	default:
		f.badRequest("show must be everyone or mine")
		return
	}
	var override bool
	switch q.Get("override") {
	case "", "false":
	case "true":
		override = true
	default:
		f.badRequest("override must be true or false")
		return
	}
	d := runsData{
		Stack:    strings.TrimSpace(q.Get("stack")),
		Status:   q.Get("status"),
		Mine:     mine,
		Override: override,
		Cursor:   q.Get("cursor"),
	}
	d.Filtered = d.Stack != "" || d.Status != "" || d.Mine || d.Override
	var ok bool
	// Runs opens on the environment that applies the most, then the one
	// with the most failed runs, then the most live plans.
	if d.listEnvs, ok = f.listEnv(q.Get("env"), func(e server.OverviewEnv) []int { return []int{e.Plans.Applying, e.Failed, live(e.Plans)} }, nil); !ok {
		return
	}
	here := func(kv ...string) string {
		return link("/ui/runs", append([]string{"env", d.Env, "stack", d.Stack, "show", d.Show(), "status", d.Status, "override", d.OverrideParam()}, kv...)...)
	}
	d.ShowPick = picker{Label: "Show", Value: "everyone", Items: []pickItem{
		{Name: "everyone", Href: here("show", ""), Current: !d.Mine},
		{Name: "mine", Href: here("show", "mine"), Current: d.Mine},
	}}
	d.StatusPick = newPicker("Status", d.Status, server.RunStatuses, func(st string) string {
		return here("status", st)
	})
	d.OverridePick = picker{Label: "Override", Value: "all", Items: []pickItem{
		{Name: "all", Href: here("override", ""), Current: !d.Override},
		{Name: "only", Href: here("override", "true"), Current: d.Override},
	}}
	mineParam := ""
	if d.Mine {
		mineParam = "true"
	}
	var doc server.RemoteRuns
	if !f.main(link("/v1/applies", "env", d.APIEnv(), "stack_contains", d.Stack, "status", d.Status, "mine", mineParam, "override", d.OverrideParam(), "cursor", d.Cursor), &doc) {
		return
	}
	caption := "Runs in " + d.Where() + ", newest first"
	d.Next, d.More = doc.Next, doc.More
	// runs.html renders the cursor pagination footer itself, so leave
	// appliesTable.More false to avoid a duplicate "Older runs are left out."
	d.Applies = &appliesTable{Caption: caption, Runs: doc.Runs, Stack: true, Env: d.All()}
	p := &page{Title: "Runs", Section: "runs", Crumbs: []crumb{{Name: "Runs"}}, Data: d}
	if !d.All() && !d.Filtered && d.Cursor == "" {
		p.CLI = "writ runs --remote --env " + d.Env
	}
	if slices.ContainsFunc(doc.Runs, func(r server.RunInfo) bool { return r.Status == server.RunApplying }) {
		p.Refresh = 30
	}
	f.render("runs", p)
}

// run shows one run writ serve started, from its writ.remote-run/v0, with
// its masked events and diagnostics.
func (u *UI) run(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	id := r.PathValue("run")
	if r.URL.Query().Get("as") != "json" && !server.IsFullRunID(id) {
		if len(id) >= server.MinShortIDLen {
			full, ok, err := u.srv.BrowserResolveRun(r.Context(), s, id)
			if err != nil {
				u.log.Error("resolve short run id", "err", err)
				u.errorPage(w, r, s, http.StatusServiceUnavailable, "unavailable", []server.Diagnostic{{Severity: "error", Class: "state-io", Message: "the control database failed"}}, nil)
				return
			}
			if ok {
				http.Redirect(w, r, redirectWithQuery("/ui/runs/"+url.PathEscape(full), r.URL.RawQuery), http.StatusSeeOther)
				return
			}
		}
		u.errorPage(w, r, s, http.StatusNotFound, "not found", []server.Diagnostic{{Severity: "error", Class: "usage", Message: "Writ started no run " + id + " of an OpenTofu plan"}}, f.api)
		return
	}
	if u.tofuRun(f, id) {
		return
	}
	u.errorPage(w, r, s, http.StatusNotFound, "not found", []server.Diagnostic{{Severity: "error", Class: "usage", Message: "Writ started no run " + id + " of an OpenTofu plan"}}, f.api)
}

// tofuRun renders the page of a run writ serve started of an OpenTofu
// plan, and reports whether id is one. Whether a run applied an OpenTofu
// plan is known from its plan's document, since a run that applies has no
// document of its own yet.
func (u *UI) tofuRun(f *fetch, id string) bool {
	target := "/v1/runs/" + url.PathEscape(id)
	var rr server.RemoteRun
	if !f.also(target, &rr) || rr.Run == nil {
		return f.failed(target)
	}
	var plan server.RemotePlan
	planTarget := "/v1/plans/" + url.PathEscape(rr.Run.Plan)
	if !f.also(planTarget, &plan) {
		return f.failed(planTarget)
	}
	if !isTofuPlan(plan.Document) {
		return false
	}
	if f.r.URL.Query().Get("as") == "json" {
		f.main(target, &rr)
		return true
	}
	p := &page{Title: "Run " + short(id), Section: "runs", CLI: "writ runs --remote --env " + rr.Run.Env + " --stack " + rr.Run.Stack}
	p.Here.Env, p.Here.Stack = rr.Run.Env, rr.Run.Stack
	p.Access = u.srv.BrowserStackAccess(f.sess, rr.Run.Stack, rr.Run.Env)
	p.Crumbs = []crumb{{rr.Run.Env, link("/ui/", "env", rr.Run.Env)}, {rr.Run.Stack, link("/ui/stack", "stack", rr.Run.Stack, "env", rr.Run.Env)}, {"Run " + short(id), ""}}
	d := newTofuRun(rr, plan.Plan)
	if rr.Run.Status == "failed" {
		masked, err := readTofuPlan(plan.Document)
		if err != nil {
			u.log.Warn("read the failed run's plan", "run", id, "err", err)
		}
		failure := failedRun(masked, d.Doc, d.Resources)
		d.Failure = &failure
	}
	// The log is the run's events so far while it applies, and all of
	// them once it ended. A failed read shows as one.
	var log server.RunLog
	if f.also(target+"/log", &log) {
		d.Log = &log
	}
	p.Data = d
	if rr.Run.Status == server.RunApplying {
		p.Refresh, p.Follows = 5, d.Log != nil
	}
	f.render("tofu-run", p)
	return true
}

// runLog answers the script of a run's page with the lines of the run's
// log past ?after=, as GET /v1/runs/{id}/log gives them. writ serve
// holds the answer until there is such a line, and half a second more, so the
// page shows the run as it goes with one request a batch of lines.
func (u *UI) runLog(w http.ResponseWriter, r *http.Request, s *server.Session) {
	target := link("/v1/runs/"+url.PathEscape(r.PathValue("run"))+"/log", "after", r.URL.Query().Get("after"), "wait", "20s")
	status, body := u.api(r, s, http.MethodGet, target, nil)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
