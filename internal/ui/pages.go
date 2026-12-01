package ui

import (
	"net/http"
	"slices"

	"github.com/mr-karan/writ/internal/server"
)

func (f *fetch) badRequest(msg string) {
	f.u.errorPage(f.w, f.r, f.sess, http.StatusBadRequest, "bad request", []server.Diagnostic{{Severity: "error", Class: "usage", Message: msg}}, nil)
}

// envNames lists the environments the signed-in person may read, from the
// overview document the sidebar reads too, and reports whether it came.
func (f *fetch) envNames() ([]string, bool) {
	a := f.activity(true)
	if a == nil {
		return nil, false
	}
	return f.envsOf(a), true
}

// listEnvs is the environment a list page shows and the tabs over it.
type listEnvs struct {
	Env  string
	Envs []string
	// Counts is the figure on each environment's tab, none when the page
	// counts nothing there.
	Counts map[string]figure
}

// listEnv is the environment a list page shows, env or else the busiest
// the signed-in person may read, and the environments of its tabs, from
// the overview document the sidebar reads too. busy scores an
// environment, compared field by field; with no env, the page opens on
// the highest score, the first environment on a tie. tab, when set, is
// the count on each tab. With no env and the overview failed, it renders
// the overview's refusal and reports false.
func (f *fetch) listEnv(env string, busy func(server.OverviewEnv) []int, tab func(server.OverviewEnv) figure) (listEnvs, bool) {
	a := f.activity(true)
	if a == nil {
		if env == "" && f.failed("/v1/overview") {
			return listEnvs{}, false
		}
		return listEnvs{Env: env}, true
	}
	l := listEnvs{Env: env, Envs: f.envsOf(a)}
	if tab != nil {
		l.Counts = map[string]figure{}
		for _, e := range a.Envs {
			l.Counts[e.Name] = tab(e)
		}
	}
	if env != "" || len(l.Envs) == 0 {
		return l, true
	}
	l.Env = l.Envs[0]
	var top []int
	for _, e := range a.Envs {
		if score := busy(e); slices.Compare(score, top) > 0 {
			l.Env, top = e.Name, score
		}
	}
	return l, true
}

// live counts the plans of a live status.
func live(c server.LiveCounts) int { return c.Planning + c.Pending + c.Approved + c.Applying }

// failed renders the refusal of target's read and reports true, unless
// target came or answered 404, which the page reads as none.
func (f *fetch) failed(target string) bool {
	status, body := f.call(target)
	if status == http.StatusOK || status == http.StatusNotFound {
		return false
	}
	f.refused(status, body)
	return true
}
