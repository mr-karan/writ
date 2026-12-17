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
	var out []string
	for _, e := range a.Envs {
		out = append(out, e.Name)
	}
	if len(out) == 0 && f.u.srv.Dev() {
		out = []string{server.DevEnv}
	}
	return out, true
}

// allEnvs is the ?env= of a list page's All tab, which lists every
// environment the signed-in person may read. No environment has that
// name, and a grant's envs use it for every environment.
const allEnvs = "*"

// listEnvs is the environment a list page shows and the tabs over it.
type listEnvs struct {
	// Env is the environment shown, allEnvs on the All tab.
	Env  string
	Envs []string
	// Counts is the figure on each environment's tab, none when the page
	// counts nothing there.
	Counts map[string]figure
}

// All reports whether the page shows the All tab.
func (l listEnvs) All() bool { return l.Env == allEnvs }

// APIEnv is the env of the page's request to writ serve: "" on the All
// tab, which writ serve reads as every environment.
func (l listEnvs) APIEnv() string {
	if l.All() {
		return ""
	}
	return l.Env
}

// EnvColumn is "env" on the All tab, where a table of plans names each
// plan's environment, and "" otherwise.
func (l listEnvs) EnvColumn() string {
	if l.All() {
		return "env"
	}
	return ""
}

// Where is the environment shown, in words for a caption.
func (l listEnvs) Where() string {
	if l.All() {
		return "every environment"
	}
	return l.Env
}

// Tabs is the data of the env-filter template over a list at base: an
// All tab, then a tab for each environment, with what Counts counts.
// The All tab counts the sum of the tabs' figures.
func (l listEnvs) Tabs(base, what string) envFilter {
	e := envFilter{Base: base, Env: l.Env, Envs: l.Envs, All: true, AllEnv: allEnvs, Counts: l.Counts, What: what}
	if l.Counts != nil {
		var sum figure
		for _, env := range l.Envs {
			f := l.Counts[env]
			sum.N, sum.Floor = sum.N+f.N, sum.Floor || f.Floor
		}
		e.AllCount = countOf(sum)
	}
	return e
}

// listEnv is the environment a list page shows, env or else the busiest
// tabbed environment the signed-in person may read, and the environments
// of its tabs, from the overview document the sidebar reads too. busy
// scores an environment, compared field by field; with no env, the page
// opens on the highest non-zero score among tabbed environments (the first
// on a tie), or allEnvs when every score is zero. An env of allEnvs shows
// every environment. tab, when set, is the count on each tab. With no env
// and the overview failed, it renders the overview's refusal and reports
// false.
func (f *fetch) listEnv(env string, busy func(server.OverviewEnv) []int, tab func(server.OverviewEnv) figure) (listEnvs, bool) {
	a := f.activity(true)
	if a == nil {
		if env == "" && f.failed("/v1/overview") {
			return listEnvs{}, false
		}
		return listEnvs{Env: env}, true
	}
	l := listEnvs{Env: env, Envs: withEnv(f.envsOf(a), env)}
	if tab != nil {
		l.Counts = map[string]figure{}
		for _, e := range a.Envs {
			l.Counts[e.Name] = tab(e)
		}
	}
	if env != "" || len(l.Envs) == 0 {
		return l, true
	}
	l.Env = allEnvs
	var top []int
	for _, e := range a.Envs {
		if !slices.Contains(l.Envs, e.Name) {
			continue
		}
		score := busy(e)
		if !slices.ContainsFunc(score, func(n int) bool { return n > 0 }) {
			continue
		}
		if slices.Compare(score, top) > 0 {
			l.Env, top = e.Name, score
		}
	}
	return l, true
}

// live counts the plans of a live status.
func live(c server.LiveCounts) int { return c.Planning + c.Ready + c.Applying }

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
