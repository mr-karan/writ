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
		AND n.id IS NOT NULL AND n.seq > p.seq AND (? = '' OR n.repo = p.repo AND n.source_ref = ?) ORDER BY n.seq DESC LIMIT 1)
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

// PlansOfRef reports which of the plans with ids a request made from ref
// of repository repo, by id: the plans RefCommits finds a commit of.
func (s *Store) PlansOfRef(ctx context.Context, ids []string, repo, ref string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	args := []any{repo, ref}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT `+requestPlan+` FROM plans WHERE repo = ? AND source_ref = ? AND source_commit <> ''
		AND `+requestPlan+` IN (`+marks(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
