package ui

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"github.com/mr-karan/writ/internal/server"
)

var stackListStatuses = []string{"waiting", "drifted", "failed", "clean"}

// stacksData is the Stacks page: each stack@env the reader may read that
// has state or that a live plan names, those that need action first.
type stacksData struct {
	// Env is the environment shown, "" for all of them.
	Env  string
	Envs []string
	// Find filters the stacks by name, Status by status, and Matches
	// counts the rows that match, a floor when writ serve listed only
	// some stacks.
	Find       string
	Status     string
	Filtered   bool
	StatusPick picker
	Matches    figure
	Rows       []stackRow
	// Count counts the stacks of the environments shown, a floor when
	// writ serve read only some of their plans.
	Count figure
	// Left are the environments shown with stacks with state that writ
	// serve did not list, and Cut those of which it read only some plans.
	Left []envLeft
	Cut  []string
}

// EnvTabs are the environment tabs of the Stacks page, preserving active
// name and status filters across tab switches.
func (d stacksData) EnvTabs() envFilter {
	return envFilter{Base: "/ui/stacks", Env: d.Env, Envs: d.Envs, All: true, Keep: []string{"find", d.Find, "status", d.Status}}
}

// envLeft counts the stacks with state of an environment that writ serve
// left out of the list.
type envLeft struct {
	Env  string
	More figure
}

// stackRow is one stack@env of the Stacks page. Status says in a word
// what its dot says, so the dot is never the only sign. Live counts its
// plans by status, and Drift is what its last drift check found.
type stackRow struct {
	Stack, Env, Tone, Status string
	Live                     []part
	Drift, CheckedAt         string
	rank                     int
}

// The ranks of a stack, in the order the Stacks page lists them: work in
// progress, a failed drift check, a plan or merged code that waits on a
// person to apply it, drift, then the rest.
const (
	rankRunning = iota
	rankCheckFailed
	rankWaiting
	rankDrifted
	rankRest
)

// Acts reports whether the stack needs action or is at work.
func (r stackRow) Acts() bool { return r.rank < rankRest }

// newStackRow is the row of st. more marks its plan counts as floors, so
// a stack none of whose plans was read is never all clear and says so.
func newStackRow(st server.OverviewStack, more bool) stackRow {
	r := stackRow{Stack: st.Stack, Env: st.Env, Live: liveNote(st.Plans, more)}
	if len(r.Live) == 0 && more {
		r.Live = []part{counted(figure{0, true}, "plans")}
	}
	var check *server.DriftCheckInfo
	if st.Drift != nil {
		check = st.Drift.Check
	}
	switch {
	case st.Drift == nil:
		r.Drift = "no state yet"
	case check == nil:
		r.Drift = "not checked"
	case check.Status == server.DriftFailed:
		r.Drift, r.CheckedAt = "check failed", check.CheckedAt
	default:
		r.Drift, r.CheckedAt = check.Status, check.CheckedAt
	}
	p := st.Plans
	switch {
	case p.Applying > 0:
		r.rank, r.Tone, r.Status = rankRunning, "run", server.PlanApplying
	case p.Planning > 0:
		r.rank, r.Tone, r.Status = rankRunning, "run", server.PlanPlanning
	case check != nil && check.Status == server.DriftFailed:
		r.rank, r.Tone, r.Status = rankCheckFailed, "bad", "check failed"
	case p.Ready > 0 || unapplied(check):
		r.rank, r.Tone, r.Status = rankWaiting, "wait", "waiting"
	case check != nil && check.Status == server.DriftDrifted:
		r.rank, r.Tone, r.Status = rankDrifted, "wait", server.DriftDrifted
	case more:
		r.rank, r.Tone, r.Status = rankRest, "none", "plans not read"
	case check != nil:
		r.rank, r.Tone, r.Status = rankRest, "ok", check.Status
	default:
		r.rank, r.Tone, r.Status = rankRest, "none", r.Drift
	}
	return r
}

// unapplied reports whether check found merged code not applied yet and
// no change outside OpenTofu.
func unapplied(check *server.DriftCheckInfo) bool {
	return check != nil && check.Status == server.DriftUnapplied
}

func stackMatchesStatus(st server.OverviewStack, row stackRow, status string) bool {
	switch status {
	case "":
		return true
	case "waiting":
		return st.Plans.Ready > 0 || st.Drift != nil && unapplied(st.Drift.Check)
	case "drifted":
		return st.Drift != nil && st.Drift.Check != nil && st.Drift.Check.Status == server.DriftDrifted
	case "failed":
		return st.Drift != nil && st.Drift.Check != nil && st.Drift.Check.Status == server.DriftFailed
	case "clean":
		return row.Status == server.DriftClean
	default:
		return false
	}
}

// stacks lists each stack@env from GET /v1/overview, the read the sidebar
// shares, of every environment or of ?env=, filtered by ?find= and ?status=.
func (u *UI) stacks(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	q := r.URL.Query()
	status := q.Get("status")
	if status != "" && !slices.Contains(stackListStatuses, status) {
		f.badRequest("status must be waiting, drifted, failed, or clean")
		return
	}
	a := &server.OverviewDoc{}
	if !f.main("/v1/overview", a) {
		return
	}
	env := q.Get("env")
	if env != "" && !f.mayReadEnv(a, env) {
		f.badRequest("Writ has no environment " + env + " that you may read")
		return
	}
	d := stacksData{Env: env, Envs: withEnv(f.envsOf(a), env), Find: strings.TrimSpace(q.Get("find")), Status: status}
	d.Filtered = d.Find != "" || d.Status != ""
	d.StatusPick = newPicker("Status", d.Status, stackListStatuses, func(st string) string {
		return link("/ui/stacks", "env", d.Env, "find", d.Find, "status", st)
	})
	in := func(env string) bool { return d.Env == "" || env == d.Env }
	find := strings.ToLower(d.Find)
	for _, e := range a.Envs {
		if !in(e.Name) {
			continue
		}
		left := exact(e.Stacks)
		d.Count.N += e.Stacks
		d.Count.Floor = d.Count.Floor || e.PlansMore
		for _, st := range a.Stacks {
			if st.Env != e.Name {
				continue
			}
			if st.Drift != nil {
				left.N--
			} else {
				d.Count.N++
			}
			if find == "" || strings.Contains(strings.ToLower(st.Stack), find) {
				row := newStackRow(st, e.PlansMore)
				if stackMatchesStatus(st, row, d.Status) {
					d.Rows = append(d.Rows, row)
				}
			}
		}
		if left.N > 0 {
			d.Left = append(d.Left, envLeft{e.Name, left})
		}
		if e.PlansMore {
			d.Cut = append(d.Cut, e.Name)
		}
	}
	slices.SortFunc(d.Rows, func(x, y stackRow) int {
		return cmp.Or(cmp.Compare(x.rank, y.rank), strings.Compare(x.Stack, y.Stack), strings.Compare(x.Env, y.Env))
	})
	// A stack a plan names before its first apply is listed only when
	// writ serve read that plan.
	d.Matches = figure{len(d.Rows), a.StacksMore || len(d.Cut) > 0}
	p := &page{Title: "Stacks", Section: "stacks", Data: d, Crumbs: []crumb{{Name: "Stacks"}}}
	if slices.ContainsFunc(d.Rows, func(r stackRow) bool { return r.rank == rankRunning }) {
		p.Refresh = 30
	}
	f.render("stacks", p)
}
