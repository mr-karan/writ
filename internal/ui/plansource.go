package ui

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/mr-karan/writ/internal/server"
)

// The sources of a plan: what it is a plan of.
const (
	sourceDefault = "default" // the default branch of its repository
	sourceMR      = "mr"      // a merge request or a pull request
	sourceBranch  = "branch"  // another branch, or another ref
	sourceCommit  = "commit"  // a commit that names no ref
)

// planSource is what a plan is a plan of.
type planSource struct {
	Kind string
	// Name is the branch, the ref, or the merge request as its forge
	// writes it, such as !42 or #42. A plan of a commit alone has none.
	Name string
	// Branch is the branch of a merge request, "" when the plan names
	// none.
	Branch string
}

// mergeRef is the ref of a GitLab merge request or a GitHub pull request.
var mergeRef = regexp.MustCompile(`^refs/(merge-requests|pull)/([0-9]+)/(head|merge)$`)

// sourceOf is the source of p. defaults names the default branch of each
// repository; a branch of a repository it lacks is not a default branch.
func sourceOf(p *server.PlanInfo, defaults map[string]string) planSource {
	var o struct {
		MergeRequest int64 `json:"merge_request"`
	}
	_ = json.Unmarshal(p.Origin, &o)
	ref := p.Source.Ref
	branch, onBranch := strings.CutPrefix(ref, "refs/heads/")
	switch m := mergeRef.FindStringSubmatch(ref); {
	case o.MergeRequest > 0 && p.StartedBy != "writ":
		s := planSource{Kind: sourceMR, Name: "!" + strconv.FormatInt(o.MergeRequest, 10)}
		if onBranch {
			s.Branch = branch
		}
		return s
	case m != nil && m[1] == "pull":
		return planSource{Kind: sourceMR, Name: "#" + m[2]}
	case m != nil:
		return planSource{Kind: sourceMR, Name: "!" + m[2]}
	case onBranch && defaults[p.Source.Repo] == branch:
		return planSource{Kind: sourceDefault, Name: branch}
	case onBranch:
		return planSource{Kind: sourceBranch, Name: branch}
	case ref != "":
		return planSource{Kind: sourceBranch, Name: ref}
	}
	return planSource{Kind: sourceCommit}
}

// planRow is a plan and its source, as a plan's page names the newer
// plan that replaced it.
type planRow struct {
	Plan   *server.PlanInfo
	Source planSource
}

// stale reports whether a newer plan replaced p while it could still
// apply. writ serve names that plan: any newer plan of the stack@env, or
// the newer plan of p's own merge request.
func stale(p *server.PlanInfo) bool {
	return server.PlanLive(p.Status) && replacedBy(p) != ""
}

// shownStatus is the status a list shows of p: stale for a ready plan a newer plan replaced, as the plan's own page shows it.
func shownStatus(p server.PlanInfo) string {
	if stale(&p) {
		return planStale
	}
	return p.Status
}

// replacedBy is the id of the plan that replaced p: the newer plan of its
// own merge request, which replaced it first, or else the newest plan of
// its stack@env.
func replacedBy(p *server.PlanInfo) string {
	if p.SupersededBy != "" && p.SupersededBy != p.ID {
		return p.SupersededBy
	}
	return p.NewerPlan
}
