package server

import (
	"context"
	"slices"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/forge"
)

// With merge_request_labels, a merge request's or pull request's labels
// that start with labelPrefix sum up the newest plan of each stack@env of
// the commit Writ planned last for it. Writ adds and removes only labels
// with the prefix, so a person's labels, such as writ-merge-anyway, stay.

// labelPrefix starts every label Writ sets.
const labelPrefix = "writ: "

// The labels Writ sets, in the order it sends them.
var (
	labelNoChanges = forge.Label{Name: labelPrefix + "no-changes", Color: "0e8a16", Description: "Writ: every stack's plan changes nothing"}
	labelChanges   = forge.Label{Name: labelPrefix + "changes", Color: "1d76db", Description: "Writ: a plan creates, updates, or replaces a resource"}
	labelImport    = forge.Label{Name: labelPrefix + "import", Color: "5319e7", Description: "Writ: a plan imports a resource"}
	labelDestroy   = forge.Label{Name: labelPrefix + "destroy", Color: "d93f0b", Description: "Writ: a plan destroys or replaces a resource"}
	labelForget    = forge.Label{Name: labelPrefix + "forget", Color: "006b75", Description: "Writ: a plan removes a resource from state and leaves its object"}
	labelDataLoss  = forge.Label{Name: labelPrefix + "data-loss", Color: "b60205", Description: "Writ: a plan has the data-loss risk class"}
	labelDenied    = forge.Label{Name: labelPrefix + "policy-denied", Color: "fbca04", Description: "Writ: a policy denies a plan"}
	labelFailed    = forge.Label{Name: labelPrefix + "plan-failed", Color: "6a737d", Description: "Writ: a stack's plan failed"}
	mrLabelOrder   = []forge.Label{labelNoChanges, labelChanges, labelImport, labelDestroy, labelForget, labelDataLoss, labelDenied, labelFailed}
)

// mrLabels is the labels that sum up plans, which are one commit's,
// newest first: the newest plan of each stack@env counts. ok is false
// while one of those plans is still planning, or when there is none.
func mrLabels(plans []control.Plan) (labels []forge.Label, ok bool) {
	on := map[string]bool{}
	seen := map[[2]string]bool{}
	noChanges := true
	for _, p := range plans {
		k := [2]string{p.Stack, p.Env}
		if seen[k] {
			continue
		}
		seen[k] = true
		if p.Status == control.Planning {
			return nil, false
		}
		noChanges = noChanges && p.Status == control.NoChanges
		denied := policyOutcome(p.Policy) == "denied"
		on[labelDenied.Name] = on[labelDenied.Name] || denied
		if p.Status == control.Failed || p.Status == control.RefusedPlan && !denied {
			on[labelFailed.Name] = true
		}
		on[labelDataLoss.Name] = on[labelDataLoss.Name] || slices.Contains(p.Risks, authz.RiskDataLoss)
		if p.Tofu == nil {
			continue
		}
		if r := planResources(p.Document); r != nil {
			on[labelChanges.Name] = on[labelChanges.Name] || r.Create+r.Update+r.Replace > 0
			on[labelImport.Name] = on[labelImport.Name] || r.Import > 0
			on[labelDestroy.Name] = on[labelDestroy.Name] || r.Delete+r.Replace > 0
			on[labelForget.Name] = on[labelForget.Name] || r.Forget > 0
		}
	}
	if len(seen) == 0 {
		return nil, false
	}
	on[labelNoChanges.Name] = noChanges
	for _, l := range mrLabelOrder {
		if on[l.Name] {
			labels = append(labels, l)
		}
	}
	return labels, true
}

// labels reports whether writ serve labels the merge requests of repo.
func (s *Server) labels(repo control.Repo) bool {
	f, ok := s.forges[repo.Forge]
	return ok && f.cfg.MergeRequestLabels
}

// setLabels makes merge request n's Writ labels sum up the ended plans of
// the commit Writ planned last for it. It sets none while a plan of that
// commit for n is still planning: the plan's end queues labels again.
func (s *Server) setLabels(ctx context.Context, w *writer, repo control.Repo, n int64) error {
	now := s.now()
	newest, err := s.store.MergeRequestPlans(ctx, repo.Name, n, control.MergeRequestPlanned, "", now, 1)
	if err != nil || len(newest) == 0 || newest[0].Source.Commit == "" {
		return err
	}
	commit := newest[0].Source.Commit
	if busy, err := s.planning(ctx, repo, commit, n, now); err != nil || busy {
		return err
	}
	plans, err := s.store.MergeRequestPlans(ctx, repo.Name, n, control.MergeRequestPlanned, commit, now, maxCommentPlans)
	if err != nil {
		return err
	}
	labels, ok := mrLabels(plans)
	if !ok {
		return nil
	}
	return w.client.SetLabels(ctx, repo.ProjectID, n, labelPrefix, labels)
}

// planning reports whether a plan of repo's commit for merge request n is
// still planning. Such a plan is linked to n only when it ends, so
// MergeRequestPlans does not list it.
func (s *Server) planning(ctx context.Context, repo control.Repo, commit string, n int64, now time.Time) (bool, error) {
	f := control.PlanFilter{Repo: repo.Name, Commit: commit, Status: string(control.Planning), Limit: maxCommentPlans}
	for {
		plans, next, err := s.store.Plans(ctx, f, now)
		if err != nil {
			return false, err
		}
		for _, p := range plans {
			if mergeRequestOf(p.Origin) == n {
				return true, nil
			}
		}
		if next == "" {
			return false, nil
		}
		f.Cursor = next
	}
}
