package ui

import (
	"net/http"
	"slices"

	"github.com/mr-karan/writ/internal/server"
)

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
	Filter envFilter
	Rows   []pendingRow
}

func (u *UI) pending(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	doc, filter := f.activityList()
	if doc == nil {
		return
	}
	d := pendingData{Filter: filter, Rows: pendingRows(doc.Pending, func(env string) bool { return filter.Env == "" || filter.Env == env })}
	p := &page{Title: "Waiting to apply", Section: "pending", Data: d}
	if slices.ContainsFunc(d.Rows, func(r pendingRow) bool {
		return r.Plan.Status == server.PlanPlanning || r.Plan.Status == server.PlanApplying
	}) {
		p.Refresh = 30
	}
	f.render("pending-list", p)
}

type driftListData struct {
	Filter               envFilter
	Drifted, CheckFailed figure
	DriftRows, FailRows  []alert
}

func (u *UI) driftList(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	doc, filter := f.activityList()
	if doc == nil {
		return
	}
	drifted, failed := driftCounts(doc.Envs, filter.Env)
	d := driftListData{Filter: filter, Drifted: drifted, CheckFailed: failed}
	for _, a := range doc.Alerts {
		if filter.Env != "" && filter.Env != a.Env {
			continue
		}
		var rows *[]alert
		switch a.Kind {
		case server.AlertDrifted:
			rows = &d.DriftRows
		case server.AlertDriftCheckFailed:
			rows = &d.FailRows
		default:
			continue
		}
		row := alertOf(a)
		row.Kind = ""
		*rows = append(*rows, row)
	}
	f.render("drift-list", &page{Title: "Drift", Section: "drift", Data: d})
}
