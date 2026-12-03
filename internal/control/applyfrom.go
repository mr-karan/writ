package control

import "context"

// RefCommits are the commits of the requests of plan id made from ref of
// repository repo, oldest first. A plan has several when more than one
// request made the same plan.
func (s *Store) RefCommits(ctx context.Context, id, repo, ref string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT source_commit FROM plans WHERE (id = ? OR superseded_by = ? AND id IS NULL)
		AND repo = ? AND source_ref = ? AND source_commit <> '' ORDER BY seq`, id, id, repo, ref)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
