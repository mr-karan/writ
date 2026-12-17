package ui

import (
	"net/http"

	"github.com/mr-karan/writ/internal/server"
)

// overview answers what waits, what works, what went wrong, and what each
// stack@env holds.
func (u *UI) overview(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	env := r.URL.Query().Get("env")
	doc := &server.OverviewDoc{}
	if !f.main("/v1/overview", doc) {
		return
	}
	if env != "" && !f.mayReadEnv(doc, env) {
		f.badRequest("Writ has no environment " + env + " that you may read")
		return
	}
	d := f.newOverview(env, doc)
	p := &page{Title: "Overview", Section: "overview", Data: d}
	if d.Planning.N > 0 || d.Applying.N > 0 {
		p.Refresh = 30
	}
	f.render("overview", p)
}
