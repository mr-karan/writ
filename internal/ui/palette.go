package ui

import (
	"cmp"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"

	"github.com/mr-karan/writ/internal/server"
)

type paletteDoc struct {
	Pages  []paletteItem `json:"pages"`
	Stacks []paletteItem `json:"stacks"`
	// StacksMore is set when the overview listed only some stacks.
	StacksMore    bool          `json:"stacks_more"`
	MergeRequests []paletteItem `json:"merge_requests"`
	Plans         []paletteItem `json:"plans"`
	Runs          []paletteItem `json:"runs"`
}

type paletteItem struct {
	Label string `json:"label"`
	Sub   string `json:"sub,omitempty"`
	ID    string `json:"id,omitempty"`
	Href  string `json:"href"`
}

// palette lists pages, stacks, and recent plans and runs for the signed-in
// person. Its /v1 reads use the browser session and the HTML pages' grants.
func (u *UI) palette(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	doc := paletteDoc{
		Pages:         make([]paletteItem, 0, len(sections)+1),
		Stacks:        []paletteItem{},
		MergeRequests: []paletteItem{},
		Plans:         []paletteItem{},
		Runs:          []paletteItem{},
	}
	for _, sec := range sections {
		doc.Pages = append(doc.Pages, paletteItem{Label: sec.Name, Href: sec.Href})
	}
	doc.Pages = append(doc.Pages, paletteItem{Label: "Who you are", Sub: "Access", Href: "/ui/whoami"})

	seenStack := map[string]bool{}
	isRetired, err := u.srv.BrowserDriftRetirements(r.Context())
	if err != nil {
		u.log.Warn("read drift retirements for the command palette", "err", err)
	}
	addStack := func(stack, env, sub string) {
		if stack == "" || env == "" || isRetired(env, stack) {
			return
		}
		key := stack + "@" + env
		if seenStack[key] {
			return
		}
		seenStack[key] = true
		doc.Stacks = append(doc.Stacks, paletteItem{
			Label: key,
			Sub:   sub,
			Href:  link("/ui/stack", "stack", stack, "env", env),
		})
	}

	seenMR := map[string]int{}
	addMR := func(p *server.PlanInfo) {
		mr := planMRLink(p)
		if mr == nil {
			return
		}
		label := mr.Repo + " " + mr.Label
		if p.Merge != nil && p.Merge.Title != "" {
			label += " " + p.Merge.Title
		}
		if idx, exists := seenMR[mr.Href]; exists {
			if p.Merge != nil && p.Merge.Title != "" && len(label) > len(doc.MergeRequests[idx].Label) {
				doc.MergeRequests[idx].Label = label
			}
			return
		}
		seenMR[mr.Href] = len(doc.MergeRequests)
		doc.MergeRequests = append(doc.MergeRequests, paletteItem{
			Label: label,
			Sub:   mr.Kind,
			Href:  mr.Href,
		})
	}

	var ov server.OverviewDoc
	if f.quiet("/v1/overview", &ov) {
		doc.StacksMore = ov.StacksMore
		for _, st := range ov.Stacks {
			row := newStackRow(st, plansMore(&ov, st.Env))
			sub := row.Status
			if sub == "clean" {
				sub = ""
			}
			addStack(st.Stack, st.Env, sub)
		}
		for i := range ov.Pending {
			addMR(&ov.Pending[i])
		}
	}

	var plans server.RemotePlans
	if f.quiet("/v1/plans?limit=30", &plans) {
		for i, p := range plans.Plans {
			name := planName(&p)
			doc.Plans = append(doc.Plans, paletteItem{
				ID:    name,
				Label: planWhere(p),
				Sub:   shownStatus(p),
				Href:  "/ui/plans/" + url.PathEscape(name),
			})
			addMR(&plans.Plans[i])
			for _, st := range p.Stacks {
				addStack(st.Stack, p.Env, "")
			}
		}
	}

	var runs server.RemoteRuns
	if f.quiet("/v1/applies?limit=30", &runs) {
		for _, rn := range runs.Runs {
			doc.Runs = append(doc.Runs, paletteItem{
				ID:    rn.ID,
				Label: rn.Stack + "@" + rn.Env,
				Sub:   rn.Status,
				Href:  link("/ui/runs/"+url.PathEscape(rn.ID), "stack", rn.Stack, "env", rn.Env),
			})
			addStack(rn.Stack, rn.Env, "")
		}
	}

	slices.SortFunc(doc.Stacks, func(a, b paletteItem) int {
		return cmp.Compare(a.Label, b.Label)
	})

	body, _ := json.Marshal(doc)
	w.Header().Set("Content-Type", "application/json")
	send(w, r, http.StatusOK, body)
}
