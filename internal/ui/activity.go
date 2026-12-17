package ui

import (
	"net/http"
	"slices"
	"strings"

	"github.com/mr-karan/writ/internal/server"
)

var pendingStatuses = []string{server.PlanPlanning, server.PlanReady, server.PlanApplying}

func (f *fetch) activityList() (*server.OverviewDoc, envFilter) {
	var doc server.OverviewDoc
	if !f.main("/v1/overview", &doc) {
		return nil, envFilter{}
	}
	env := f.r.URL.Query().Get("env")
	envs := f.envsOf(&doc)
	if env != "" && !slices.Contains(envs, env) && !slices.ContainsFunc(doc.Envs, func(e server.OverviewEnv) bool { return e.Name == env }) {
		f.badRequest("Writ has no environment " + env + " that you may read")
		return nil, envFilter{}
	}
	return &doc, envFilter{Base: f.r.URL.Path, Env: env, Envs: withEnv(envs, env), All: true}
}

type pendingData struct {
	Filter     envFilter
	Mine       bool
	Find       string
	Status     string
	Filtered   bool
	ShowPick   picker
	StatusPick picker
	Rows       []pendingRow
}

func (u *UI) pending(w http.ResponseWriter, r *http.Request, s *server.Session) {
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
	status := q.Get("status")
	if status != "" && !slices.Contains(pendingStatuses, status) {
		f.badRequest("status must be planning, ready, or applying")
		return
	}
	find := strings.TrimSpace(q.Get("find"))
	doc, filter := f.activityList()
	if doc == nil {
		return
	}
	show := ""
	if mine {
		show = "mine"
	}
	filter.Keep = []string{"show", show, "find", find, "status", status}
	here := func(kv ...string) string {
		return link("/ui/pending", append([]string{"env", filter.Env, "find", find}, kv...)...)
	}
	findLower := strings.ToLower(find)
	rows := pendingRows(doc.Pending, func(p server.PlanInfo) bool {
		if filter.Env != "" && p.Env != filter.Env {
			return false
		}
		if mine && !p.Yours {
			return false
		}
		if status != "" && p.Status != status {
			return false
		}
		if findLower != "" && !slices.ContainsFunc(p.Stacks, func(st server.PlanStack) bool {
			return strings.Contains(strings.ToLower(st.Stack), findLower)
		}) {
			return false
		}
		return true
	})
	d := pendingData{
		Filter:   filter,
		Mine:     mine,
		Find:     find,
		Status:   status,
		Filtered: mine || find != "" || status != "",
		ShowPick: picker{Label: "Show", Value: "everyone", Items: []pickItem{
			{Name: "everyone", Href: here("show", "", "status", status), Current: !mine},
			{Name: "mine", Href: here("show", "mine", "status", status), Current: mine},
		}},
		StatusPick: newPicker("Status", status, pendingStatuses, func(st string) string {
			return here("show", show, "status", st)
		}),
		Rows: rows,
	}
	p := &page{Title: "Waiting to apply", Section: "pending", Data: d}
	if slices.ContainsFunc(d.Rows, func(r pendingRow) bool {
		return r.Plan.Status == server.PlanPlanning || r.Plan.Status == server.PlanApplying
	}) {
		p.Refresh = 30
	}
	f.render("pending-list", p)
}

var driftListStatuses = []string{"drifted", "outside", "code", "failed"}

type driftListData struct {
	Filter               envFilter
	Find, Status         string
	Filtered             bool
	StatusPick           picker
	Drifted, CheckFailed figure
	DriftRows, FailRows  []alert
}

func (u *UI) driftList(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	q := r.URL.Query()
	status := q.Get("status")
	if status != "" && !slices.Contains(driftListStatuses, status) {
		f.badRequest("status must be drifted, outside, code, or failed")
		return
	}
	find := strings.TrimSpace(q.Get("find"))
	doc, filter := f.activityList()
	if doc == nil {
		return
	}
	filter.Keep = []string{"find", find, "status", status}
	filtered := find != "" || status != ""
	findLower := strings.ToLower(find)
	d := driftListData{
		Filter:   filter,
		Find:     find,
		Status:   status,
		Filtered: filtered,
		StatusPick: newPicker("Status", status, driftListStatuses, func(st string) string {
			return link("/ui/drift", "env", filter.Env, "find", find, "status", st)
		}),
	}
	var alertsMore bool
	for _, e := range doc.Envs {
		if filter.Env == "" || filter.Env == e.Name {
			alertsMore = alertsMore || e.AlertsMore
		}
	}
	for _, a := range doc.Alerts {
		if filter.Env != "" && filter.Env != a.Env {
			continue
		}
		if findLower != "" && !strings.Contains(strings.ToLower(a.Stack), findLower) {
			continue
		}
		var rows *[]alert
		switch a.Kind {
		case server.AlertDrifted:
			if status == "failed" || status == "outside" && a.Outside == 0 || status == "code" && a.Code == 0 {
				continue
			}
			rows = &d.DriftRows
		case server.AlertDriftCheckFailed:
			if status != "" && status != "failed" {
				continue
			}
			rows = &d.FailRows
		default:
			continue
		}
		row := alertOf(a)
		row.Kind = ""
		*rows = append(*rows, row)
	}
	if filtered {
		if len(d.DriftRows) > 0 {
			d.Drifted = figure{len(d.DriftRows), alertsMore}
		}
		if len(d.FailRows) > 0 {
			d.CheckFailed = figure{len(d.FailRows), alertsMore}
		}
	} else {
		d.Drifted, d.CheckFailed = driftCounts(doc.Envs, filter.Env)
	}
	f.render("drift-list", &page{Title: "Drift", Section: "drift", Data: d})
}
