package control

import (
	"context"
	"time"
)

// MergeRequestKind is why a merge request's comment lists a plan.
type MergeRequestKind string

const (
	// MergeRequestPlanned is a plan of one of the merge request's own
	// commits.
	MergeRequestPlanned MergeRequestKind = "planned"
	// MergeRequestMerged is a plan of the default branch's commit that the
	// merge request's merge made.
	MergeRequestMerged MergeRequestKind = "merged"
)

// MergeRequestPlan links the request with Ref to merge request or pull
// request Number of repository Repo.
type MergeRequestPlan struct {
	Repo   string
	Number int64
	Ref    string
	Kind   MergeRequestKind
	At     time.Time
}

// LinkMergeRequest keeps l. A link kept before stays as it was.
func (s *Store) LinkMergeRequest(ctx context.Context, l MergeRequestPlan) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO merge_request_plans (repo, merge_request, plan_ref, kind, at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING`, l.Repo, l.Number, l.Ref, string(l.Kind), l.At.UnixMilli())
	return err
}

// mergeRequestRefs is the SQL of the refs linked to one merge request as
// one kind.
const mergeRequestRefs = "SELECT plan_ref FROM merge_request_plans WHERE repo = ? AND merge_request = ? AND kind = ?"

// MergeRequestPlans returns the plans that the requests linked to merge
// request number of repo as kind stand for, newest first, at most limit.
// An empty commit matches every commit.
// A request still planning, or with no plan, reads as itself.
func (s *Store) MergeRequestPlans(ctx context.Context, repo string, number int64, kind MergeRequestKind, commit string, now time.Time, limit int) ([]Plan, error) {
	return s.scanPlans(ctx, `SELECT `+planColumns+` FROM plans WHERE (? = '' OR source_commit = ?) AND (ref IN (`+mergeRequestRefs+`) AND `+requestPlan+` IS NULL
		OR `+plansOfRequests("ref IN ("+mergeRequestRefs+")")+`) ORDER BY requested_at DESC, ref DESC LIMIT ?`,
		now.UnixMilli(), commit, commit, repo, number, string(kind), repo, number, string(kind), limit)
}

// MergeRequestRef identifies a plan's link to a merge request or pull request.
type MergeRequestRef struct {
	Repo   string
	Number int64
	Kind   MergeRequestKind
}

// MergeRequestsOf returns the merge requests linked to a request that
// stands for the plan with id.
func (s *Store) MergeRequestsOf(ctx context.Context, id string) ([]MergeRequestRef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT m.repo, m.merge_request, m.kind FROM merge_request_plans m JOIN plans p ON p.ref = m.plan_ref
		WHERE coalesce(p.id, p.superseded_by) = ? ORDER BY m.repo, m.merge_request, m.kind`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MergeRequestRef
	for rows.Next() {
		var r MergeRequestRef
		if err := rows.Scan(&r.Repo, &r.Number, &r.Kind); err != nil {
			return nil, s.db.Error(err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
