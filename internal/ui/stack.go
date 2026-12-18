package ui

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

type stackData struct {
	Stack, Env, View string
	// Drift is the stack@env's drift, which the head, its meta line, and
	// the drift view show. DriftFailed is set when the drift read failed,
	// so a missing Drift says nothing of the stack's state. DriftCount is
	// the changes its last check found when it found drift, for the tab.
	Drift                 *server.DriftStack
	DriftFailed           bool
	DriftCount            figure
	DriftLabel, DriftTone string
	// DriftEvery is how often writ serve checks the stack for drift, as
	// GET /v1/drift says it; blank when it runs no drift checks.
	DriftEvery span
	// DriftChecks are the stack@env's kept drift checks, newest first.
	DriftChecks  []server.DriftCheckSummary
	DriftChanges driftChangesView
	// Adopt is the command that adopts the stack's state, when its drift
	// check says the state has no secret set.
	Adopt        string
	AdoptOutside bool
	// Resources is the resources view of the stack's state index, nil
	// when the index holds nothing of it, grouped by GroupBy and filtered
	// by Query.
	Resources *resourcesView
	// Shared are the resources of the index another stack manages too.
	Shared         sharedView
	Query, GroupBy string
	Applies        *appliesTable
	Plans          *server.RemotePlans
	// Cursor is the cursor of the page of Plans shown, "" on the newest.
	Cursor string
	// Pending is the plan of the stack@env's default branch that waits
	// for an apply, which the page shows above its tabs.
	Pending []pendingRow
}

// GroupParam is the group query parameter for links, omitting the default service view.
func (d stackData) GroupParam() string {
	if d.GroupBy == "service" {
		return ""
	}
	return d.GroupBy
}

// driftBox is the drift view of a stack: its drift and how often writ
// serve checks it.
type driftBox struct {
	Drift   *server.DriftStack
	Every   span
	Checks  []server.DriftCheckSummary
	Changes driftChangesView
}

// stack shows one stack@env: its resources, its drift, its runs, or its
// plans. It shows no state value, because the state index keeps none; each
// resource of a stack on the http backend links stackResource, which shows
// its attributes from writ serve's masked state.
func (u *UI) stack(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	q := r.URL.Query()
	d := stackData{Stack: q.Get("stack"), Env: q.Get("env"), View: q.Get("view"), Query: q.Get("q"), GroupBy: q.Get("group"), Cursor: q.Get("cursor")}
	if d.Stack == "" || d.Env == "" {
		f.badRequest("a stack's page needs ?stack= and ?env=")
		return
	}
	switch d.GroupBy {
	case "":
		d.GroupBy = "service"
	case "service", "module", "flat":
	default:
		f.badRequest("group must be service, module, or flat")
		return
	}
	switch d.View {
	case "drift", "runs", "plans":
	default:
		d.View = "resources"
	}
	p := &page{Title: d.Stack + " in " + d.Env, Section: "stacks"}
	p.Here.Env, p.Here.Stack = d.Env, d.Stack
	p.Access = u.srv.BrowserStackAccess(s, d.Stack, d.Env)
	p.Crumbs = []crumb{{d.Env, link("/ui/", "env", d.Env)}, {d.Stack, ""}}
	var drift server.DriftDoc
	driftAt := link("/v1/drift", "env", d.Env, "stack", d.Stack)
	if d.View == "drift" {
		if !f.main(driftAt, &drift) {
			return
		}
	} else {
		d.DriftFailed = !f.also(driftAt, &drift)
	}
	if !d.DriftFailed {
		d.DriftLabel, d.DriftTone = "not checked", "none"
	}
	var pending server.RemotePlans
	if f.also(link("/v1/plans", "pending", "true", "env", d.Env, "stack", d.Stack), &pending) {
		d.Pending = pendingRows(pending.Plans, nil)
	}
	if every, err := time.ParseDuration(drift.Every); err == nil && every > 0 {
		d.DriftEvery = span{drift.Every, fmt.Sprintf("PT%dS", int(every.Seconds()))}
	}
	if len(drift.Stacks) == 1 {
		d.Drift, d.DriftChecks = &drift.Stacks[0], drift.Checks
		if c := d.Drift.Check; c != nil {
			d.Adopt, _ = server.AdoptCommand(c.Error, d.Stack, d.Env, d.Drift.Backend)
			if o := d.Drift.OutsideWrite; o != nil && d.Adopt != "" {
				version, ok := server.UnadoptedStateVersion(c.Error)
				d.AdoptOutside = ok && version == o.Serial
			}
			d.DriftLabel, d.DriftTone = c.Status, tone(c.Status)
			if c.Status == server.DriftFailed {
				d.DriftLabel = "drift check failed"
			}
			if c.Status == server.DriftDrifted || c.Status == server.DriftUnapplied {
				d.DriftCount = exact(c.Outside + c.Code)
			}
		}
	}
	switch d.View {
	case "drift":
		if d.Drift != nil && d.Drift.Check != nil {
			d.DriftChanges = newDriftChangesView(d.Drift.Check, d.Stack, d.Env, f.indexedResources(d.Stack, d.Env, d.Drift.Backend))
		}
	case "runs":
		var ok bool
		if d.Applies, ok = f.applies("Runs of "+d.Stack+" in "+d.Env+", newest first", d.Env, d.Stack); !ok {
			return
		}
		p.CLI = "writ runs --remote --env " + d.Env + " --stack " + d.Stack
	case "plans":
		d.Plans = &server.RemotePlans{}
		if !f.main(link("/v1/plans", "env", d.Env, "stack", d.Stack, "cursor", d.Cursor), d.Plans) {
			return
		}
	case "resources":
		// GET /v1/index answers 404 to a person who may read the stack
		// when its index holds nothing: writ serve keeps no state of it,
		// or has a state it has not indexed, such as one with no secret
		// set. The page then shows what the drift record knows.
		target := link("/v1/index", "env", d.Env, "stack", d.Stack)
		if status, _ := f.call(target); status == http.StatusNotFound && q.Get("as") != "json" {
			f.api = append(f.api, target)
			break
		}
		var index server.StateIndexDoc
		if !f.main(target, &index) {
			return
		}
		var check *server.DriftCheckInfo
		if d.Drift != nil {
			check = d.Drift.Check
		}
		pageNo, _ := strconv.Atoi(q.Get("page"))
		v := groupResourcesPage(index.Resources, check, d.Query, d.GroupBy, pageNo)
		v.linkDrift(link("/ui/stack", "stack", d.Stack, "env", d.Env, "view", "drift"))
		if index.Backend == "http" {
			v.linkState(d.Stack, d.Env)
		}
		d.Resources, d.Shared = &v, newSharedView(index.Shared, nil)
	}
	p.Data = d
	f.render("stack", p)
}
