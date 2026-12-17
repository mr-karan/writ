package ui

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mr-karan/writ/internal/server"
)

// mrRef identifies a merge request or pull request page in the control UI.
type mrRef struct {
	Repo    string
	Number  int64
	Symbol  string // "!" on GitLab, "#" on GitHub
	Label   string // "!42" or "#42"
	Kind    string // "merge request" or "pull request"
	KindCap string // "Merge request" or "Pull request"
	Href    string
}

// planMRLink returns the control UI merge request link for p, or nil when p
// does not belong to a merge request or pull request of a named repository.
func planMRLink(p *server.PlanInfo) *mrRef {
	if p == nil || p.Source.Repo == "" {
		return nil
	}
	var num int64
	github := false
	if p.Merge != nil && p.Merge.Number > 0 {
		num = p.Merge.Number
		github = strings.Contains(p.Merge.URL, "/pull/")
	}
	if num == 0 {
		var o struct {
			Kind          string `json:"kind"`
			MergeRequest  int64  `json:"merge_request"`
			MergedRequest int64  `json:"merged_request"`
			Ref           string `json:"ref"`
		}
		if json.Unmarshal(p.Origin, &o) == nil {
			switch {
			case o.MergeRequest > 0:
				num = o.MergeRequest
			case o.MergedRequest > 0:
				num = o.MergedRequest
			case o.Kind == "github-run":
				if m := mergeRef.FindStringSubmatch(o.Ref); m != nil && m[1] == "pull" {
					num, _ = strconv.ParseInt(m[2], 10, 64)
					github = true
				}
			}
		}
	}
	if num == 0 {
		if m := mergeRef.FindStringSubmatch(p.Source.Ref); m != nil {
			num, _ = strconv.ParseInt(m[2], 10, 64)
			github = m[1] == "pull"
		}
	}
	if num < 1 {
		return nil
	}
	return newMRRef(p.Source.Repo, num, github)
}

func newMRRef(repo string, num int64, github bool) *mrRef {
	n := strconv.FormatInt(num, 10)
	ref := &mrRef{
		Repo:    repo,
		Number:  num,
		Symbol:  "!",
		Label:   "!" + n,
		Kind:    "merge request",
		KindCap: "Merge request",
		Href:    "/ui/repos/" + url.PathEscape(repo) + "/merge-requests/" + n,
	}
	if github {
		ref.Symbol = "#"
		ref.Label = "#" + n
		ref.Kind = "pull request"
		ref.KindCap = "Pull request"
	}
	return ref
}

type mergeRequestData struct {
	Doc         server.MergeRequestDoc
	Ref         *mrRef
	HostLabel   string
	ExternalURL string
	TotalStacks int
	// Commits are the newest commits of Doc, and Older counts the ones the
	// page leaves out until a reader asks for all of them.
	Commits []server.MergeRequestCommit
	Older   int
}

// mrCommitsShown bounds the commits the page lists at first: each holds a
// row for every stack it planned, and a merge request can have many pushes.
const mrCommitsShown = 10

// mergeRequest serves GET /ui/repos/{name}/merge-requests/{number}.
func (u *UI) mergeRequest(w http.ResponseWriter, r *http.Request, s *server.Session) {
	f := u.fetcher(w, r, s)
	name := r.PathValue("name")
	number := r.PathValue("number")
	all := r.URL.Query().Get("commits")
	if all != "" && all != "all" {
		f.badRequest("commits must be all")
		return
	}
	var doc server.MergeRequestDoc
	target := "/v1/repos/" + url.PathEscape(name) + "/merge-requests/" + url.PathEscape(number)
	if !f.main(target, &doc) {
		return
	}
	github := doc.Kind == "github"
	ref := newMRRef(doc.Repo, doc.Number, github)
	hostLabel := "Open on Git host"
	switch doc.Kind {
	case "gitlab":
		hostLabel = "Open on GitLab"
	case "github":
		hostLabel = "Open on GitHub"
	}
	d := mergeRequestData{
		Doc:         doc,
		Ref:         ref,
		HostLabel:   hostLabel,
		ExternalURL: safeExternalURL(doc.URL),
		TotalStacks: len(doc.Current) + len(doc.Unchanged),
		Commits:     doc.Commits,
	}
	if all == "" && len(doc.Commits) > mrCommitsShown {
		d.Commits, d.Older = doc.Commits[:mrCommitsShown], len(doc.Commits)-mrCommitsShown
	}
	title := ref.KindCap + " " + ref.Label
	p := &page{
		Title:   title,
		Section: "plans",
		Crumbs: []crumb{
			{"Repositories", "/ui/repos"},
			{doc.Repo, "/ui/repos/" + url.PathEscape(doc.Repo)},
			{title, ""},
		},
		Data: d,
	}
	if mrHasActive(doc) {
		p.Refresh = 30
	}
	f.render("merge-request", p)
}

func mrHasActive(doc server.MergeRequestDoc) bool {
	activeStack := func(s server.MergeRequestStack) bool {
		return s.Status == server.PlanPlanning || s.Status == server.PlanApplying || (s.Run != nil && s.Run.Status == "applying")
	}
	if slices.ContainsFunc(doc.Current, activeStack) || slices.ContainsFunc(doc.Unchanged, activeStack) {
		return true
	}
	for _, c := range doc.Commits {
		for _, pl := range c.Plans {
			if pl.Status == server.PlanPlanning || pl.Status == server.PlanApplying || (pl.Run != nil && pl.Run.Status == "applying") {
				return true
			}
		}
	}
	return false
}

func safeExternalURL(raw string) string {
	if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
		return raw
	}
	return ""
}

func mrStackPlanName(s server.MergeRequestStack) string {
	if s.ID != "" {
		return s.ID
	}
	return s.Ref
}

func mrStackStatus(s server.MergeRequestStack) string {
	if s.Run != nil {
		return s.Run.Status
	}
	if s.Stale {
		return planStale
	}
	return s.Status
}

func mrHistPlanName(p server.MergeRequestPlan) string {
	if p.ID != "" {
		return p.ID
	}
	return p.Ref
}

func mrHistStatus(p server.MergeRequestPlan) string {
	if p.Run != nil {
		return p.Run.Status
	}
	if p.Stale {
		return planStale
	}
	return p.Status
}

func mrReadyToApply(s server.MergeRequestStack) bool {
	return s.Merged && s.Status == server.PlanReady && !s.Stale && s.Run == nil && strings.HasPrefix(s.Next, "Ready to apply")
}
