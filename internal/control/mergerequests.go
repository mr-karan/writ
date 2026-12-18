package control

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/mr-karan/writ/internal/sqldb"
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

// MergedPlanRef is the newest plan for stack@env linked to this merge,
// or "" when Writ has no such link.
func (s *Store) MergedPlanRef(ctx context.Context, repo string, number int64, stack, env string) (string, error) {
	linked := "ref IN (" + mergeRequestRefs + ")"
	var ref string
	err := s.db.QueryRowContext(ctx, `SELECT coalesce(id, ref) FROM plans
		WHERE repo = ? AND stack = ? AND env = ? AND ((`+linked+` AND `+requestPlan+` IS NULL)
		OR `+plansOfRequests(linked)+`) ORDER BY requested_at DESC, ref DESC LIMIT 1`,
		repo, stack, env, repo, number, string(MergeRequestMerged), repo, number, string(MergeRequestMerged)).Scan(&ref)
	if errors.Is(err, sqldb.ErrNoRows) {
		return "", nil
	}
	return ref, err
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

// MergeRequestPlanRow is one plan of a merge request or pull request,
// read without its document or text. Planned is set for plans of the
// request's own commits, and Merged for default-branch plans after merge.
type MergeRequestPlanRow struct {
	Plan    Plan
	Planned bool
	Merged  bool
}

type scanWithFlags struct {
	r       scanner
	planned *int
	merged  *int
}

func (w scanWithFlags) Scan(dest ...any) error {
	return w.r.Scan(append(dest, w.planned, w.merged)...)
}

// MergeRequestAllPlans returns every readable plan belonging to merge
// request or pull request number of repo, newest first, without plan
// documents or text. It finds plans linked through merge_request_plans as
// well as plans without a write token (by origin_merge_request, pull/MR
// refs, and default-branch merge_info).
func (s *Store) MergeRequestAllPlans(ctx context.Context, repo Repo, number int64, readable *Readable, now time.Time) ([]MergeRequestPlanRow, error) {
	if number < 1 {
		return nil, nil
	}
	if readable != nil && len(readable.Envs) == 0 {
		return nil, nil
	}
	nStr := strconv.FormatInt(number, 10)
	args := []any{
		repo.Name, number,
		repo.Name,
		"refs/pull/" + nStr + "/merge",
		"refs/pull/" + nStr + "/head",
		"refs/merge-requests/" + nStr + "/merge",
		"refs/merge-requests/" + nStr + "/head",
		repo.Name, number,
	}
	mergeBranch := ""
	if repo.DefaultBranch != "" {
		if s.db.Postgres() {
			mergeBranch = `
		UNION ALL
		SELECT q.ref, ` + requestPlan + ` AS plan_id, 1 AS merged
		FROM plans q
		WHERE q.repo = ? AND q.source_ref = ? AND q.merge_info <> '{}' AND q.merge_info::jsonb ->> 'number' = ?`
			args = append(args, repo.Name, "refs/heads/"+repo.DefaultBranch, nStr)
		} else {
			mergeBranch = `
		UNION ALL
		SELECT q.ref, ` + requestPlan + ` AS plan_id, 1 AS merged
		FROM plans q
		WHERE q.repo = ? AND q.source_ref = ? AND q.merge_info <> '{}' AND json_extract(q.merge_info, '$.number') = ?`
			args = append(args, repo.Name, "refs/heads/"+repo.DefaultBranch, number)
		}
	}
	args = append(args, now.UnixMilli(), repo.Name)
	where := "p.repo = ?"
	if readable != nil {
		cond, rArgs := s.readableWhere(readable)
		where += " AND " + cond
		args = append(args, rArgs...)
	}
	q := `WITH matched AS MATERIALIZED (
		SELECT q.ref, ` + requestPlan + ` AS plan_id, 0 AS merged
		FROM plans q
		WHERE q.repo = ? AND q.origin_merge_request = ?
		UNION ALL
		SELECT q.ref, ` + requestPlan + ` AS plan_id, 0 AS merged
		FROM plans q
		WHERE q.repo = ? AND q.source_ref IN (?, ?, ?, ?)
		UNION ALL
		SELECT q.ref, ` + requestPlan + ` AS plan_id, CASE WHEN m.kind = 'merged' THEN 1 ELSE 0 END AS merged
		FROM merge_request_plans m
		JOIN plans q ON q.ref = m.plan_ref
		WHERE m.repo = ? AND m.merge_request = ?` + mergeBranch + `
	),
	targets AS (
		SELECT target_ref, MAX(is_planned) AS is_planned, MAX(is_merged) AS is_merged
		FROM (
			SELECT p.ref AS target_ref, CASE WHEN m.merged = 0 THEN 1 ELSE 0 END AS is_planned, m.merged AS is_merged
			FROM matched m
			JOIN plans p ON p.ref = m.ref AND COALESCE(p.id, p.superseded_by) IS NULL
			UNION ALL
			SELECT p.ref AS target_ref, CASE WHEN m.merged = 0 THEN 1 ELSE 0 END AS is_planned, m.merged AS is_merged
			FROM matched m
			JOIN plans p ON p.id = m.plan_id
			WHERE m.plan_id IS NOT NULL
		) resolved
		GROUP BY target_ref
	)
	SELECT ` + planListColumns + `, t.is_planned, t.is_merged
	FROM targets t
	JOIN plans p ON p.ref = t.target_ref
	WHERE ` + where + `
	ORDER BY p.requested_at DESC, p.ref DESC`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MergeRequestPlanRow
	for rows.Next() {
		var planned, merged int
		p, err := scanPlan(scanWithFlags{r: rows, planned: &planned, merged: &merged})
		if err != nil {
			return nil, err
		}
		out = append(out, MergeRequestPlanRow{Plan: p, Planned: planned != 0, Merged: merged != 0})
	}
	return out, rows.Err()
}

// PlanDetail holds the document, text, and apply-eligibility facts of one
// plan, fetched in a single batch for a merge request's current plans.
type PlanDetail struct {
	Document     json.RawMessage
	Text         string
	HasSaved     bool
	MovedTo      string
	Newer        string
	OverlapRun   string
	StateVersion int64
}

// MergeRequestPlanDetails reads documents, text, and apply-conflict facts
// for refs in one query.
func (s *Store) MergeRequestPlanDetails(ctx context.Context, refs []string) (map[string]PlanDetail, error) {
	out := make(map[string]PlanDetail, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	args := make([]any, len(refs))
	for i, ref := range refs {
		args[i] = ref
	}
	q := `SELECT p.ref,
		COALESCE(p.document, 'null'),
		COALESCE(p.text, ''),
		COALESCE(length(p.saved), 0) > 0,
		COALESCE((SELECT m.moved_to FROM state_moves m WHERE m.env = p.env AND m.stack = p.stack), ''),
		COALESCE((SELECT n.id FROM plans n WHERE n.env = p.env AND n.stack = p.stack AND n.ref <> p.ref
			AND n.id IS NOT NULL AND n.seq > p.seq
			AND (p.source_ref = '' OR n.repo = p.repo AND n.source_ref = p.source_ref AND n.no_refresh = 0 AND n.preview_env = 0 AND ` + newerCommit + `)
			ORDER BY n.seq DESC LIMIT 1), ''),
		COALESCE((SELECT r.id FROM runs r WHERE r.env = p.env AND r.stack = p.stack AND r.plan_id <> COALESCE(p.id, '')
			AND (r.ended_at IS NULL OR r.ended_at >= p.requested_at)
			ORDER BY r.started_at DESC LIMIT 1), ''),
		COALESCE((SELECT v.version FROM tfstate_versions v WHERE v.env = p.env AND v.stack = p.stack ORDER BY v.version DESC LIMIT 1), 0)
	FROM plans p
	WHERE p.ref IN (` + marks(len(refs)) + `)`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref, doc string
		var d PlanDetail
		if err := rows.Scan(&ref, &doc, &d.Text, &d.HasSaved, &d.MovedTo, &d.Newer, &d.OverlapRun, &d.StateVersion); err != nil {
			return nil, err
		}
		if doc != "null" {
			d.Document = json.RawMessage(doc)
		}
		out[ref] = d
	}
	return out, rows.Err()
}
