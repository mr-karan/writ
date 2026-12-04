package ui

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

// The views of the plans page.
const (
	viewStacks = ""      // one row a stack@env, its plans by source
	viewApply  = "apply" // the stacks whose default branch's plan needs an apply
	viewAll    = "all"   // every plan, newest first, a page at a time
)

type plansData struct {
	listEnvs
	// View is the page's view, and Views the control that picks one.
	View  string
	Views []viewTab
	// Stack and Status narrow every view. writ serve reads Stack, and the
	// status of the view of every plan.
	Stack, Status string
	// The view of every plan: its filter, its page's own cursor, "" on
	// the newest page, and its plans.
	StartedBy     string
	Cursor        string
	StatusPick    picker
	StartedByPick picker
	Plans         []server.PlanInfo
	Next          string
	// By is the two views by stack, nil on the view of every plan.
	By *plansByStack
}

// viewTab is one view of the plans page in its control, with the count
// beside it, nil for none.
type viewTab struct {
	Name, Href string
	Current    bool
	Count      *figure
}

// Kept are the fields of the page's URL that its search form keeps: the
// view, the stack, and each filter a picker set.
func (d plansData) Kept() map[string]string {
	kept := map[string]string{"view": d.View, "stack": d.Stack}
	if d.By != nil {
		fl := d.By.Filter
		kept["status"], kept["source"], kept["repo"], kept["author"], kept["made"] = fl.Status, fl.Source, fl.Repo, fl.Author, fl.Made
	}
	maps.DeleteFunc(kept, func(_, v string) bool { return v == "" })
	return kept
}

// EnvTabs are the environment tabs of the page, each of which keeps the
// view.
func (d plansData) EnvTabs() envFilter {
	e := d.Tabs("/ui/plans", "live plans")
	e.Keep = []string{"view", d.View}
	return e
}

// plans lists the plans of one environment, or of every one on the All
// tab: by stack and source, the stacks that need an apply, or every plan
// newest first, with filters in the URL.
func (u *UI) plans(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	q := r.URL.Query()
	d := plansData{View: q.Get("view"), Stack: q.Get("stack"), Status: q.Get("status"), StartedBy: q.Get("started_by"), Cursor: q.Get("cursor")}
	if !slices.Contains([]string{viewStacks, viewApply, viewAll}, d.View) {
		f.badRequest("view must be apply or all, or left out")
		return
	}
	// Only the view of every plan reads a cursor or what started a plan,
	// so a link that names one and no view is of that view.
	if d.View == viewStacks && (d.Cursor != "" || d.StartedBy != "") {
		d.View = viewAll
	}
	var ok bool
	if d.listEnvs, ok = f.listEnv(q.Get("env"), func(e server.OverviewEnv) []int { return []int{live(e.Plans)} }, func(e server.OverviewEnv) figure {
		return figure{live(e.Plans), e.PlansMore}
	}); !ok {
		return
	}
	p := &page{Title: "Plans", Section: "plans", Crumbs: []crumb{{Name: "Plans"}}}
	var listed []server.PlanInfo
	if d.View == viewAll {
		if !f.everyPlan(&d) {
			return
		}
		listed = d.Plans
	} else if listed, ok = f.plansByStack(&d); !ok {
		return
	}
	// The two views by stack share their filters, so a switch between
	// them keeps each. The view of every plan reads none of them.
	kept := []string{"env", d.Env, "stack", d.Stack}
	for _, v := range []struct{ key, name string }{{viewApply, "Needs apply"}, {viewStacks, "By stack"}, {viewAll, "All plans"}} {
		t := viewTab{Name: v.name, Href: link("/ui/plans", append(slices.Clone(kept), "view", v.key)...), Current: v.key == d.View}
		if d.By != nil && v.key != viewAll {
			t.Href = d.By.here("view", v.key)
		}
		if v.key == viewApply && d.By != nil {
			t.Count = countOf(d.By.NeedsApply)
		}
		d.Views = append(d.Views, t)
	}
	p.Data = d
	if slices.ContainsFunc(listed, func(p server.PlanInfo) bool { return p.Status == server.PlanPlanning }) {
		p.Refresh = 30
	}
	f.render("plans", p)
}

// everyPlan reads a page of the view of every plan into d. It reports
// false when it answered the request itself.
func (f *fetch) everyPlan(d *plansData) bool {
	all := func(kv ...string) string {
		return link("/ui/plans", append([]string{"view", viewAll, "env", d.Env, "stack", d.Stack}, kv...)...)
	}
	d.StatusPick = newPicker("Status", d.Status, server.PlanStatuses, func(s string) string {
		return all("status", s, "started_by", d.StartedBy)
	})
	d.StartedByPick = newPicker("Started by", d.StartedBy, server.PlanStartedBy, func(by string) string {
		return all("status", d.Status, "started_by", by)
	})
	var doc server.RemotePlans
	if !f.main(link("/v1/plans", "env", d.APIEnv(), "stack", d.Stack, "status", d.Status, "started_by", d.StartedBy, "cursor", d.Cursor), &doc) {
		return false
	}
	d.Plans, d.Next = doc.Plans, doc.Next
	return true
}

// plansByStack is the two views by stack: the plans writ serve read, one
// group a stack@env.
type plansByStack struct {
	Filter planFilter
	Picks  []picker
	Groups []planGroup
	// Listed counts the plans the groups list. Cut is set when writ serve
	// holds plans older than the newest 200 it read, so the page lists and
	// counts only those, and Next is the cursor of the older ones.
	Listed int
	Cut    bool
	Next   string
	// Narrowed is set when a filter or the view leaves plans out.
	Narrowed bool
	// NeedsApply counts the stacks whose default branch's plan needs an
	// apply, of every plan read.
	NeedsApply figure
	// ReposFailed is set when the repositories' read failed, so the page
	// cannot tell which branch is a default branch.
	ReposFailed bool
	// Clear is the page with no filter, and here the page with its
	// filters and the pairs of a key and a value given.
	Clear string
	here  func(kv ...string) string
}

// plansRead is how many plans a view by stack reads: the most writ serve
// lists at once.
const plansRead = 200

// plansByStack reads the newest plans and the repositories into d.By,
// and returns the plans. It reports false when it answered the request
// itself.
func (f *fetch) plansByStack(d *plansData) ([]server.PlanInfo, bool) {
	q := f.r.URL.Query()
	by := &plansByStack{Filter: planFilter{Q: q.Get("q"), Status: d.Status, Source: q.Get("source"), Repo: q.Get("repo"), Author: q.Get("author"), Made: q.Get("made")}}
	switch fl := by.Filter; {
	case fl.Source != "" && !slices.Contains(planSources, fl.Source):
		f.badRequest("source must be one of " + strings.Join(planSources, ", "))
		return nil, false
	case fl.Made != "" && !slices.Contains(madeWindows, fl.Made):
		f.badRequest("made must be one of " + strings.Join(madeWindows, ", "))
		return nil, false
	case fl.Status != "" && fl.Status != planStale && !slices.Contains(server.PlanStatuses, fl.Status):
		f.badRequest("status must be stale or a status of a plan")
		return nil, false
	}
	var doc server.RemotePlans
	if !f.main(link("/v1/plans", "env", d.APIEnv(), "stack", d.Stack, "limit", strconv.Itoa(plansRead)), &doc) {
		return nil, false
	}
	var repos server.ReposDoc
	by.ReposFailed = !f.also("/v1/repos", &repos)
	defaults := map[string]string{}
	for _, rp := range repos.Repos {
		defaults[rp.Name] = rp.DefaultBranch
	}
	rows := planRows(doc.Plans, defaults)
	groups := groupPlans(rows)
	by.Cut, by.Next = doc.Next != "", doc.Next
	waits := func(g planGroup) bool { return g.Verdict == needsApply }
	by.NeedsApply.Floor = by.Cut
	for _, g := range groups {
		if waits(g) {
			by.NeedsApply.N++
		}
	}
	by.Narrowed = by.Filter.Active() || d.View == viewApply
	if d.View == viewApply {
		groups = slices.DeleteFunc(groups, func(g planGroup) bool { return !waits(g) })
	}
	now := f.u.now()
	by.Groups = narrow(groups, func(r *planRow) bool { return by.Filter.keep(r, now) })
	for i := range by.Groups {
		g := &by.Groups[i]
		g.Open = g.rank() < 4 || by.Filter.Active() || d.Stack != ""
		by.Listed += g.Plans()
	}
	here := func(kv ...string) string {
		fl := by.Filter
		return link("/ui/plans", append([]string{"env", d.Env, "view", d.View, "stack", d.Stack, "q", fl.Q, "status", fl.Status,
			"source", fl.Source, "repo", fl.Repo, "author", fl.Author, "made", fl.Made}, kv...)...)
	}
	by.here = here
	by.Clear = link("/ui/plans", "env", d.Env, "view", d.View, "stack", d.Stack)
	by.Picks = []picker{
		newPicker("Status", by.Filter.Status, append(slices.Clone(server.PlanStatuses), planStale), func(s string) string { return here("status", s) }),
		wordPicker("Source", by.Filter.Source, planSources, sourceWords, func(s string) string { return here("source", s) }),
	}
	if pick := repoPicker(rows, by.Filter.Repo, func(s string) string { return here("repo", s) }); len(pick.Items) > 1 {
		by.Picks = append(by.Picks, pick)
	}
	made := wordPicker("Made", by.Filter.Made, madeWindows, madeWords, func(s string) string { return here("made", s) })
	made.Items[0].Name = "any time"
	by.Picks = append(by.Picks, authorPicker(by.Groups, by.Filter.Author, func(s string) string { return here("author", s) }), made)
	d.By = by
	return doc.Plans, true
}

// wordPicker is newPicker over values that the picker names by words.
func wordPicker(label, current string, values []string, words map[string]string, href func(string) string) picker {
	p := newPicker(label, current, values, href)
	for i, v := range values {
		p.Items[i+1].Name = words[v]
	}
	return p
}

// repoPicker picks one of the repositories rows name, set as the
// identifiers they are.
func repoPicker(rows []*planRow, current string, href func(string) string) picker {
	var names []string
	for _, r := range rows {
		if repo := r.Plan.Source.Repo; repo != "" && !slices.Contains(names, repo) {
			names = append(names, repo)
		}
	}
	if current != "" && !slices.Contains(names, current) {
		names = append(names, current)
	}
	slices.Sort(names)
	p := newPicker("Repo", current, names, href)
	for i := range names {
		p.Items[i+1].Mono = true
	}
	return p
}

// authorPicker picks one of the people behind the plans groups list,
// each named by the display of the newest plan they started themselves,
// or else of their newest plan, which names the CI job that made it for
// them. It names only people of plans the page lists, since a name is a
// field of a plan the page shows.
func authorPicker(groups []planGroup, current string, href func(string) string) picker {
	p := picker{Label: "Author", Value: current, Items: []pickItem{{Name: "all", Href: href(""), Current: current == ""}}}
	at, own := map[string]int{}, map[string]bool{}
	for _, g := range groups {
		for _, l := range g.Lanes {
			for _, r := range append([]planRow{l.Head}, l.Older...) {
				key, person := authorKey(r.Plan), r.Plan.StartedBy == server.StartedByPerson
				it := pickItem{Name: r.Plan.Author.Display, Href: href(key), Current: key == current, Record: planRecord(r.Plan), Field: "author.display"}
				if i, ok := at[key]; !ok {
					at[key] = len(p.Items)
					p.Items = append(p.Items, it)
				} else if person && !own[key] {
					p.Items[i] = it
				}
				own[key] = own[key] || person
			}
		}
	}
	if _, ok := at[current]; current != "" && !ok {
		p.Items = append(p.Items, pickItem{Name: current, Href: href(current), Current: true, Mono: true})
	}
	return p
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
	if len(doc.Policy) > 0 && string(doc.Policy) != "null" {
		v.Policy = &policyView{}
		if err := json.Unmarshal(doc.Policy, v.Policy); err != nil {
			v.DocError = fmt.Sprintf("read the plan's policy decision: %v", err)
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
	if id := doc.Plan.NewerPlan; id != "" && f.also("/v1/plans/"+url.PathEscape(id), &newer) && newer.Plan != nil {
		v.Newer = &planRow{Plan: newer.Plan, Source: sourceOf(newer.Plan, nil)}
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

// approve sends the signed-in person's approval of a plan to POST
// /v1/plans/{id}/approvals, which decides it as it decides a CI job's.
// Approved, the browser goes back to the plan's page; refused, the page
// says why.
func (u *UI) approve(w http.ResponseWriter, r *http.Request, s *server.Session) {
	id := r.PathValue("id")
	status, resp := u.api(r, s, http.MethodPost, "/v1/plans/"+url.PathEscape(id)+"/approvals", nil)
	if status == http.StatusOK {
		http.Redirect(w, r, "/ui/plans/"+url.PathEscape(id), http.StatusSeeOther)
		return
	}
	format, diags := refusalOf(resp)
	u.refusalPage(w, r, s, status, "approval refused", format, diags, []string{"POST /v1/plans/" + id + "/approvals"})
}

// reject sends the signed-in person's rejection of a plan, with the
// reason the form gives, to POST /v1/plans/{id}/reject, which decides who
// may reject. Rejected, the browser goes back to the plan's page; refused,
// the page says why.
func (u *UI) reject(w http.ResponseWriter, r *http.Request, s *server.Session) {
	id := r.PathValue("id")
	body, _ := json.Marshal(server.RejectRequest{Format: server.FormatRejectReq, Reason: strings.TrimSpace(r.PostFormValue("reason"))})
	status, resp := u.api(r, s, http.MethodPost, "/v1/plans/"+url.PathEscape(id)+"/reject", body)
	if status == http.StatusOK {
		http.Redirect(w, r, "/ui/plans/"+url.PathEscape(id), http.StatusSeeOther)
		return
	}
	format, diags := refusalOf(resp)
	u.refusalPage(w, r, s, status, "rejection refused", format, diags, []string{"POST /v1/plans/" + id + "/reject"})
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
	if (status == http.StatusAccepted || status == http.StatusOK) && json.Unmarshal(resp, &started) == nil {
		if started.Run != nil {
			http.Redirect(w, r, "/ui/runs/"+url.PathEscape(started.Run.ID)+"?"+url.Values{"env": {started.Run.Env}, "stack": {started.Run.Stack}}.Encode(), http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/ui/plans/"+url.PathEscape(id), http.StatusSeeOther)
		return
	}
	format, diags := refusalOf(resp)
	u.refusalPage(w, r, s, status, "apply refused", format, diags, []string{"POST /v1/runs"})
}

type approvalsData struct {
	listEnvs
	Mine   []server.PlanInfo
	Others []server.PlanInfo
	// Read counts the plans that wait writ serve read, and Next is the
	// cursor of those it left out, "" when it read every one. With Next
	// set, MineN and OthersN are floors.
	Read           int
	Next           string
	MineN, OthersN figure
}

// approvals lists the plans that wait, split by whether the signed-in
// person made them. Each plan's page has the approve button. It reads the
// newest 200, and says so and links the rest when more wait.
func (u *UI) approvals(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	var d approvalsData
	var ok bool
	waiting := func(e server.OverviewEnv) figure { return figure{e.Plans.Pending, e.PlansMore} }
	if d.listEnvs, ok = f.listEnv(r.URL.Query().Get("env"), func(e server.OverviewEnv) []int { return []int{e.Plans.Pending} }, waiting); !ok {
		return
	}
	var doc server.RemotePlans
	if !f.main(link("/v1/plans", "env", d.APIEnv(), "status", server.PlanPending, "limit", "200"), &doc) {
		return
	}
	for _, p := range doc.Plans {
		if p.Author.Person == s.Person {
			d.Mine = append(d.Mine, p)
		} else {
			d.Others = append(d.Others, p)
		}
	}
	d.Read, d.Next = len(doc.Plans), doc.Next
	d.MineN, d.OthersN = figure{len(d.Mine), d.Next != ""}, figure{len(d.Others), d.Next != ""}
	f.render("approvals", &page{Title: "Approvals", Section: "approvals", Data: d, Crumbs: []crumb{{Name: "Approvals"}}})
}
