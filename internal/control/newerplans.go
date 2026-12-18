package control

import (
	"context"

	"github.com/mr-karan/writ/internal/sqldb"
)

// NewerPlans is NewerPlan of each plan of plans, for a list of plans: the
// id of the newest plan of a plan's stack@env made after it, by the
// plan's ref. refs gives the ref NewerPlan takes for a plan, by the
// plan's ref, "" for a plan it lacks. A plan that has no newer plan is
// left out. It reads the rule of newerPlanID once for each ref of refs,
// and TestNewerPlansAgree holds the two to the same answer.
func (s *Store) NewerPlans(ctx context.Context, plans []Plan, refs map[string]string) (map[string]string, error) {
	out := map[string]string{}
	of := map[string][]any{}
	for _, p := range plans {
		if p.Tofu != nil && p.ID != "" {
			of[refs[p.Ref]] = append(of[refs[p.Ref]], p.Ref)
		}
	}
	for ref, plans := range of {
		if err := s.newerPlans(ctx, ref, plans, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// newerPlans adds to out the newer plan of each plan of plans, which are
// refs, counting only the plans made from ref when ref is not "".
func (s *Store) newerPlans(ctx context.Context, ref string, plans []any, out map[string]string) error {
	rows, err := s.db.QueryContext(ctx, `SELECT p.ref, (SELECT n.id FROM plans n WHERE n.env = p.env AND n.stack = p.stack AND n.ref <> p.ref
		AND n.id IS NOT NULL AND n.seq > p.seq AND (? = '' OR n.repo = p.repo AND n.source_ref = ? AND n.no_refresh = 0 AND n.preview_env = 0 AND `+newerCommit+`) ORDER BY n.seq DESC LIMIT 1)
		FROM plans p WHERE p.ref IN (`+marks(len(plans))+`)`, append([]any{ref, ref}, plans...)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var plan string
		var newer sqldb.NullString
		if err := rows.Scan(&plan, &newer); err != nil {
			return err
		}
		if newer.Valid {
			out[plan] = newer.String
		}
	}
	return rows.Err()
}

// notStale is the SQL condition that a plan of the alias p is not stale,
// as server.PlanStale says: it is not ready and unexpired, or no newer
// plan replaced it. A plan of its own merge request replaced it when
// superseded_by names another plan. Otherwise a plan of an OpenTofu stack
// with an id is replaced when a later plan of its stack@env counts by the
// rule of newerPlans with the plan's own source ref. Its parameter is the
// time.
const notStale = `NOT (p.status = 'ready' AND p.expires_at > ? AND (p.superseded_by IS NOT NULL AND p.superseded_by <> COALESCE(p.id, '') OR
	p.tofu_state IS NOT NULL AND p.id IS NOT NULL AND EXISTS (
	SELECT 1 FROM plans n WHERE n.env = p.env AND n.stack = p.stack AND n.ref <> p.ref AND n.id IS NOT NULL AND n.seq > p.seq
	AND (p.source_ref = '' OR n.repo = p.repo AND n.source_ref = p.source_ref AND n.no_refresh = 0 AND n.preview_env = 0 AND ` + newerCommit + `))))`
