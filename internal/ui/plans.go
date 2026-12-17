package ui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

type plansData struct {
	listEnvs
	// Stack, Status, and StartedBy narrow the list, which writ serve
	// reads a page at a time: Cursor is the page's own cursor, "" on the
	// newest page, and Next the cursor of the older plans.
	Stack, Status, StartedBy string
	Cursor                   string
	// StaleChoice is the hide_stale query value of the person's own
	// choice, "true" or "false", "" for none. HideStale is what the page
	// does: the choice, or else what the status says.
	StaleChoice string
	HideStale   bool
	// StaleHidden is set when the page lists no plan only because it
	// hides the stale ones that match.
	StaleHidden   bool
	StatusPick    picker
	StartedByPick picker
	StalePick     picker
	Plans         []server.PlanInfo
	Next          string
}

// EnvTabs are the environment tabs of the page. Each keeps the filters,
// which stay when the person changes environment.
func (d plansData) EnvTabs() envFilter {
	e := d.Tabs("/ui/plans", "live plans")
	e.Keep = []string{"status", d.Status, "started_by", d.StartedBy, "hide_stale", d.StaleChoice}
	return e
}

// hidesStale reports whether a list of plans of status leaves out the
// stale plans when the person chose choice: the choice if they made one.
// With none, the ready view hides them, as its plans are the ones to act
// on and a stale plan can no longer apply; every other view lists the
// history as it was.
func hidesStale(status, choice string) bool {
	switch choice {
	case "true":
		return true
	case "false":
		return false
	}
	return status == server.PlanReady
}

// plans lists the plans of one environment, or of every one on the All
// tab, newest first, with filters in the URL. The overview lists the
// plans that wait for an apply, so a link to the view of them that this
// page had goes there.
func (u *UI) plans(w http.ResponseWriter, r *http.Request, s *server.Session) {
	q := r.URL.Query()
	if q.Get("view") == "apply" {
		http.Redirect(w, r, link("/ui/", "env", q.Get("env"))+"#h-pending", http.StatusSeeOther)
		return
	}
	f := u.fetcher(w, r, s)
	d := plansData{Stack: q.Get("stack"), Status: q.Get("status"), StartedBy: q.Get("started_by"), Cursor: q.Get("cursor")}
	if c := q.Get("hide_stale"); c == "true" || c == "false" {
		d.StaleChoice = c
	}
	d.HideStale = hidesStale(d.Status, d.StaleChoice)
	var ok bool
	if d.listEnvs, ok = f.listEnv(q.Get("env"), func(e server.OverviewEnv) []int { return []int{live(e.Plans)} }, func(e server.OverviewEnv) figure {
		return figure{live(e.Plans), e.PlansMore}
	}); !ok {
		return
	}
	p := &page{Title: "Plans", Section: "plans", Crumbs: []crumb{{Name: "Plans"}}}
	here := func(kv ...string) string {
		return link("/ui/plans", append([]string{"env", d.Env, "stack", d.Stack, "hide_stale", d.StaleChoice}, kv...)...)
	}
	d.StatusPick = newPicker("Status", d.Status, server.PlanStatuses, func(s string) string {
		return here("status", s, "started_by", d.StartedBy)
	})
	d.StartedByPick = newPicker("Started by", d.StartedBy, server.PlanStartedBy, func(by string) string {
		return here("status", d.Status, "started_by", by)
	})
	d.StalePick = picker{Label: "Stale plans", Value: "shown", Items: []pickItem{
		{Name: "shown", Href: here("status", d.Status, "started_by", d.StartedBy, "hide_stale", "false"), Current: !d.HideStale},
		{Name: "hidden", Href: here("status", d.Status, "started_by", d.StartedBy, "hide_stale", "true"), Current: d.HideStale},
	}}
	var doc server.RemotePlans
	hide := ""
	if d.HideStale {
		hide = "true"
	}
	if !f.main(link("/v1/plans", "env", d.APIEnv(), "stack", d.Stack, "status", d.Status, "started_by", d.StartedBy, "hide_stale", hide, "cursor", d.Cursor), &doc) {
		return
	}
	d.Plans, d.Next = doc.Plans, doc.Next
	if d.HideStale && len(d.Plans) == 0 && d.Cursor == "" {
		var all server.RemotePlans
		d.StaleHidden = f.also(link("/v1/plans", "env", d.APIEnv(), "stack", d.Stack, "status", d.Status, "started_by", d.StartedBy, "limit", "1"), &all) && len(all.Plans) > 0
	}
	p.Data = d
	if slices.ContainsFunc(d.Plans, func(p server.PlanInfo) bool { return p.Status == server.PlanPlanning }) {
		p.Refresh = 30
	}
	f.render("plans", p)
}

// plan is plan review: the dangerous changes first, each with its cause
// and the line of code behind it.
func (u *UI) plan(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	id := r.PathValue("id")
	if r.URL.Query().Get("as") != "json" {
		if status, _ := f.call("/v1/plans/" + url.PathEscape(id)); status == http.StatusNotFound {
			if ds, _ := f.call("/v1/drift/" + url.PathEscape(id)); ds == http.StatusOK {
				http.Redirect(w, r, "/ui/drift/"+url.PathEscape(id), http.StatusSeeOther)
				return
			}
		}
	}
	var doc server.RemotePlan
	if !f.main("/v1/plans/"+url.PathEscape(id), &doc) {
		return
	}
	q := r.URL.Query()
	pageNo, _ := strconv.Atoi(q.Get("page"))
	v := newPlanView(doc.Plan, doc.Text, pageNo)
	v.Filter.Action, v.Filter.Risk = q.Get("action"), q.Get("risk")
	var tofu *mask.Plan
	var docErr error
	if len(doc.Document) > 0 && string(doc.Document) != "null" {
		tofu, v.Diagnostics, v.Older, docErr = readPlanDoc(doc.Document)
	}
	if tofu != nil {
		v.Tofu, docErr = newTofuView(tofu, v)
		if doc.TofuText != "" && v.Tofu != nil {
			v.Tofu.ownText(doc.TofuText)
		} else {
			v.RawDiff, v.RawDiffCut = rawDiff(tofu)
			v.RawDiffWhy = server.WithoutOwnText(doc.TofuTextNote)
		}
		v.FullText = server.PlanAsText(doc.Text, doc.TofuText, doc.TofuTextNote, tofu)
		v.Removals = server.TofuRemovals(tofu)
		v.Moves = server.TofuMoves(tofu)
		changes := "/ui/plans/" + planName(doc.Plan)
		v.ActionPick = newPicker("Action", v.Filter.Action, v.Actions, func(a string) string {
			return link(changes, "action", a, "risk", v.Filter.Risk)
		})
		v.RiskPick = newPicker("Risk", v.Filter.Risk, v.Risks, func(r string) string {
			return link(changes, "action", v.Filter.Action, "risk", r)
		})
	}
	if docErr != nil {
		v.DocError = docErr.Error()
	}
	v.Shared = newSharedView(doc.Shared, v.changeLinks())
	if len(doc.Policy) > 0 && string(doc.Policy) != "null" {
		v.Policy = &policyView{}
		if err := json.Unmarshal(doc.Policy, v.Policy); err != nil {
			v.DocError = fmt.Sprintf("read the plan's policy decision: %v", err)
		}
		if len(v.Policy.Results) > 0 {
			var rules server.PolicyDoc
			f.also("/v1/policy", &rules)
			v.Policy.explain(rules.Sets, v.changeLinks())
		}
	}
	var netErr error
	if v.Network, netErr = readNetwork(doc.Network); netErr != nil {
		v.DocError = netErr.Error()
	}
	if len(doc.Plan.Stacks) == 1 {
		v.Adopt = f.adoptHint(v.Diagnostics, doc.Plan.Stacks[0].Stack, doc.Plan.Env)
	}
	// The page says what replaced a stale plan: the newer plan's source
	// and who made it. A plan names its source by its ref, so the read
	// needs no repository.
	var newer server.RemotePlan
	if id := server.PlanReplacedBy(doc.Plan); server.PlanStale(doc.Plan) && f.also("/v1/plans/"+url.PathEscape(id), &newer) && newer.Plan != nil {
		v.Newer = &planRow{Plan: newer.Plan, Source: sourceOf(newer.Plan, nil)}
	}
	var run server.RemoteRun
	if doc.Plan.Run != "" && f.also("/v1/runs/"+url.PathEscape(doc.Plan.Run), &run) {
		v.RunInfo = run.Run
	}
	_ = json.Unmarshal(doc.Plan.Origin, &v.Origin)
	name := doc.Plan.ID
	if name == "" {
		name = doc.Plan.Ref
	}
	p := &page{Title: "Plan " + short(name), Section: "plans", CLI: "writ show --remote " + name, Data: v}
	p.Crumbs = []crumb{{doc.Plan.Env, link("/ui/", "env", doc.Plan.Env)}}
	if len(doc.Plan.Stacks) == 1 {
		st := doc.Plan.Stacks[0].Stack
		p.Here.Env, p.Here.Stack = doc.Plan.Env, st
		p.Access = u.srv.BrowserStackAccess(s, st, doc.Plan.Env)
		p.Crumbs = append(p.Crumbs, crumb{st, link("/ui/stack", "stack", st, "env", doc.Plan.Env)})
	}
	p.Crumbs = append(p.Crumbs, crumb{Name: p.Title})
	if doc.Plan.Status == server.PlanPlanning {
		p.Refresh = 3
	}
	f.render("plan", p)
}

// adoptHint is the command that adopts the state a failed plan of
// stack@env read, when it failed because that state has no secret set,
// and "" otherwise. It marks the diagnostic that says so as Adopted.
// The flag that names the state depends on the stack's backend, which
// the stack's drift record names.
func (f *fetch) adoptHint(diags []docDiag, stack, env string) string {
	for i, d := range diags {
		if _, ok := server.AdoptCommand(d.Message, stack, env, ""); !ok {
			continue
		}
		// The flag depends on the backend, so with no drift record read
		// the page offers no command rather than one that may be wrong.
		var drift server.DriftDoc
		if !f.also(link("/v1/drift", "env", env, "stack", stack), &drift) {
			return ""
		}
		backend := ""
		if len(drift.Stacks) == 1 {
			backend = drift.Stacks[0].Backend
		}
		cmd, _ := server.AdoptCommand(d.Message, stack, env, backend)
		diags[i].Adopted = true
		return cmd
	}
	return ""
}

// planAgain asks writ serve for a new plan of a stack, of the newest
// commit of its repository's default branch, for the signed-in person,
// as writ plan --remote does with a commit, through POST /v1/plans, which
// decides whether the person may plan the stack. Started, the browser
// goes to the new plan's page, where its apply is; refused, the page says
// why.
func (u *UI) planAgain(w http.ResponseWriter, r *http.Request, s *server.Session) {
	body, _ := json.Marshal(server.PlanRequest{Format: server.FormatPlanRequest, Env: r.PostFormValue("env"), Stacks: []string{r.PostFormValue("stack")},
		Source: &server.SourceRequest{DefaultBranch: true}})
	status, resp := u.api(r, s, http.MethodPost, "/v1/plans", body)
	var started server.RemotePlan
	if status == http.StatusAccepted && json.Unmarshal(resp, &started) == nil && started.Plan != nil {
		http.Redirect(w, r, "/ui/plans/"+url.PathEscape(started.Plan.Ref), http.StatusSeeOther)
		return
	}
	format, diags := refusalOf(resp)
	u.refusalPage(w, r, s, status, "plan refused", format, diags, []string{"POST /v1/plans"})
}

// apply asks writ serve to apply a plan for the signed-in person, as
// writ apply --remote does, through POST /v1/runs, which decides whether
// the person may and whether the plan still can. Started, the browser
// goes to the run's page; refused, the page says why.
func (u *UI) apply(w http.ResponseWriter, r *http.Request, s *server.Session) {
	id := r.PathValue("id")
	body, _ := json.Marshal(server.RunRequest{Format: server.FormatRunRequest, Plan: id, Override: r.PostFormValue("override")})
	status, resp := u.api(r, s, http.MethodPost, "/v1/runs", body)
	var started server.RemoteRun
	if status == http.StatusAccepted && json.Unmarshal(resp, &started) == nil && started.Run != nil {
		http.Redirect(w, r, "/ui/runs/"+url.PathEscape(started.Run.ID)+"?"+url.Values{"env": {started.Run.Env}, "stack": {started.Run.Stack}}.Encode(), http.StatusSeeOther)
		return
	}
	format, diags := refusalOf(resp)
	// The plan's page says what became of a plan that can no longer apply.
	u.render(w, r, status, "error", &page{Title: "apply refused", Session: s, API: []string{"POST /v1/runs"},
		Data: errorData{Status: status, Heading: "apply refused", Format: cmp.Or(format, server.FormatError), Diagnostics: diags, Plan: id}})
}
