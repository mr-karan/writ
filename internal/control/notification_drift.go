package control

import "context"

const readyClaim = `EXISTS (SELECT 1 FROM ready_notification_sources p WHERE p.env = d.env AND p.stack = d.stack
	AND p.repo = d.repo AND p.source_commit = d.source_commit)`

// DriftCoveredByReady reports whether the check's code changes already
// have a ready notification for their stack, environment, and commit.
func (s *Store) DriftCoveredByReady(ctx context.Context, c DriftCheck) (bool, error) {
	var covered bool
	err := s.db.QueryRowContext(ctx, "SELECT "+readyClaim+
		" FROM (SELECT CAST(? AS text) AS env, CAST(? AS text) AS stack, CAST(? AS text) AS repo, CAST(? AS text) AS source_commit) d",
		c.Env, c.Stack, c.Repo, c.Commit).Scan(&covered)
	return covered, err
}

// DriftNotificationTargets seeds the dispatcher from the last check on
// each stack that could have sent a drift notification: one that found a
// change outside OpenTofu. An unapplied check sends none.
func (s *Store) DriftNotificationTargets(ctx context.Context) ([]StackEnv, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.env, t.stack FROM (`+driftTargets+`) t
		WHERE 1 = (SELECT CASE WHEN d.status = 'drifted' AND d.outside > 0 THEN 1 ELSE 0 END FROM drift_checks d WHERE d.env = t.env AND d.stack = t.stack
		AND d.status IN ('clean', 'drifted') ORDER BY d.started_at DESC, d.ref DESC LIMIT 1)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StackEnv
	for rows.Next() {
		var st StackEnv
		if err := rows.Scan(&st.Env, &st.Stack); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}
