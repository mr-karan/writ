package control

import (
	"context"
	"errors"
	"fmt"

	"github.com/mr-karan/writ/internal/sqldb"
)

// StateMove renames a stack's HTTP state within one environment.
type StateMove struct {
	Env, From, To string
	// Reseal binds the state and its optional secret set to the new stack
	// name. It runs inside the transaction that keeps both names stable.
	Reseal func(version int64, state, set []byte) (sealed, sealedSet []byte, err error)
	Audit  Entry
}

// StateMoveResult identifies the newest version moved.
type StateMoveResult struct {
	Version, Serial int64
	Lineage         string
}

var (
	ErrPlanRuns     = errors.New("a plan of the stack runs")
	ErrS3State      = errors.New("writ serve has read state of the stack on S3")
	ErrS3MoveSource = errors.New("writ serve has read state of the source on S3")
)

// StateMoveBusy identifies the stack that must be idle before a move.
type StateMoveBusy struct {
	Stack string
	Cause error
}

func (e *StateMoveBusy) Error() string { return fmt.Sprintf("%s: %v", e.Stack, e.Cause) }
func (e *StateMoveBusy) Unwrap() error { return e.Cause }

// MovedStateError points from a previous stack name to the current one.
type MovedStateError struct {
	Env, From, To string
}

func (e *MovedStateError) Error() string {
	return fmt.Sprintf("use %s@%s because writ state move relocated the state of %s@%s", e.To, e.Env, e.From, e.Env)
}

// CheckStateMoved refuses work on a stack whose state was moved away.
func (s *Store) CheckStateMoved(ctx context.Context, env, stack string) error {
	return checkStateMoved(ctx, s.db, env, stack)
}

func checkStateMoved(ctx context.Context, q rowQuerier, env, stack string) error {
	var to string
	err := q.QueryRowContext(ctx, "SELECT moved_to FROM state_moves WHERE env = ? AND stack = ?", env, stack).Scan(&to)
	switch {
	case errors.Is(err, sqldb.ErrNoRows):
		return nil
	case err != nil:
		return err
	default:
		return &MovedStateError{Env: env, From: stack, To: to}
	}
}

// MoveState rekeys the retained HTTP state and its index, supersedes live
// plans that read either name, and records the move and its audit row.
func (s *Store) MoveState(ctx context.Context, m StateMove) (StateMoveResult, error) {
	if m.From == m.To || m.Reseal == nil {
		return StateMoveResult{}, errors.New("a move needs distinct stack names and a resealer")
	}
	first, second := m.From, m.To
	if second < first {
		first, second = second, first
	}
	var result StateMoveResult
	err := s.db.Write(ctx, func(tx *sqldb.Tx) error {
		for _, stack := range []string{first, second} {
			if err := takeTurn(ctx, tx, m.Env, stack); err != nil {
				return err
			}
		}
		if err := checkStateMoved(ctx, tx, m.Env, m.From); err != nil {
			return err
		}
		for _, stack := range []string{m.From, m.To} {
			if err := checkMoveIdle(ctx, tx, m.Env, stack); err != nil {
				return err
			}
		}
		var http, migrated, s3, moved, sourceS3 bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tfstate_versions WHERE env = ? AND stack = ?),
			EXISTS (SELECT 1 FROM state_migrations WHERE env = ? AND stack = ?),
			EXISTS (SELECT 1 FROM state_s3_stacks WHERE env = ? AND stack = ?),
			EXISTS (SELECT 1 FROM state_moves WHERE env = ? AND stack = ?),
			EXISTS (SELECT 1 FROM state_s3_stacks WHERE env = ? AND stack = ?)
				AND NOT EXISTS (SELECT 1 FROM state_migrations WHERE env = ? AND stack = ?)`,
			m.Env, m.To, m.Env, m.To, m.Env, m.To, m.Env, m.To, m.Env, m.From, m.Env, m.From).
			Scan(&http, &migrated, &s3, &moved, &sourceS3)
		switch {
		case err != nil:
			return err
		case sourceS3:
			return ErrS3MoveSource
		case http:
			return ErrHTTPState
		case s3 && !migrated:
			return ErrS3State
		case migrated && !moved:
			return ErrMigrated
		}
		result, err = moveStateVersions(ctx, tx, m)
		if err != nil {
			return err
		}
		// Keep the migration marker on both names so a reused name cannot
		// reopen its old S3 backend. A destination's own marker takes priority.
		if _, err := tx.ExecContext(ctx, `INSERT INTO state_migrations (env, stack, lineage, serial, person, migrated_at)
			SELECT env, ?, lineage, serial, person, migrated_at FROM state_migrations WHERE env = ? AND stack = ?
			ON CONFLICT (env, stack) DO NOTHING`, m.To, m.Env, m.From); err != nil {
			return err
		}
		for _, stmt := range []string{
			"DELETE FROM state_index WHERE env = ? AND stack = ?",
			"DELETE FROM state_index_stacks WHERE env = ? AND stack = ?",
			"DELETE FROM state_moves WHERE env = ? AND stack = ?",
		} {
			if _, err := tx.ExecContext(ctx, stmt, m.Env, m.To); err != nil {
				return err
			}
		}
		for _, stmt := range []string{
			"UPDATE state_index SET stack = ? WHERE env = ? AND stack = ?",
			"UPDATE state_index_stacks SET stack = ? WHERE env = ? AND stack = ?",
			"UPDATE state_moves SET moved_to = ? WHERE env = ? AND moved_to = ?",
		} {
			if _, err := tx.ExecContext(ctx, stmt, m.To, m.Env, m.From); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO state_moves (env, stack, moved_to) VALUES (?, ?, ?)", m.Env, m.From, m.To); err != nil {
			return err
		}
		why := (&MovedStateError{Env: m.Env, From: m.From, To: m.To}).Error()
		e := m.Audit
		ev := event{At: e.At, Person: e.Person, Display: e.Principal, Reason: why}
		for _, stack := range []string{m.From, m.To} {
			if _, err := supersedeLivePlans(ctx, tx, m.Env, stack, ev); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM tfstate_tokens WHERE env = ? AND stack IN (?, ?)", m.Env, m.From, m.To); err != nil {
			return err
		}
		e.Kind, e.Env, e.Stacks = "state-move", m.Env, []string{m.From, m.To}
		e.Reason = fmt.Sprintf("moved state version %d, serial %d of lineage %s, from %s@%s to %s@%s: %s",
			result.Version, result.Serial, result.Lineage, m.From, m.Env, m.To, m.Env, e.Reason)
		return insertAudit(ctx, tx, e)
	})
	if err != nil {
		return StateMoveResult{}, err
	}
	return result, nil
}

func checkMoveIdle(ctx context.Context, tx *sqldb.Tx, env, stack string) error {
	var locked, applying, planning bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tfstate_locks WHERE env = ? AND stack = ?),
		EXISTS (SELECT 1 FROM runs WHERE env = ? AND stack = ? AND ended_at IS NULL),
		EXISTS (SELECT 1 FROM plans WHERE env = ? AND stack = ? AND status = 'planning')
		OR EXISTS (SELECT 1 FROM drift_checks WHERE env = ? AND stack = ? AND status = 'planning')`,
		env, stack, env, stack, env, stack, env, stack).Scan(&locked, &applying, &planning)
	switch {
	case err != nil:
		return err
	case locked:
		return &StateMoveBusy{Stack: stack, Cause: ErrStateLocked}
	case applying:
		return &StateMoveBusy{Stack: stack, Cause: ErrApplyRuns}
	case planning:
		return &StateMoveBusy{Stack: stack, Cause: ErrPlanRuns}
	}
	return nil
}

func moveStateVersions(ctx context.Context, tx *sqldb.Tx, m StateMove) (StateMoveResult, error) {
	rows, err := tx.QueryContext(ctx, "SELECT version FROM tfstate_versions WHERE env = ? AND stack = ? ORDER BY version", m.Env, m.From)
	if err != nil {
		return StateMoveResult{}, err
	}
	var versions []int64
	for rows.Next() {
		var version int64
		if err := rows.Scan(&version); err != nil {
			rows.Close()
			return StateMoveResult{}, err
		}
		versions = append(versions, version)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return StateMoveResult{}, err
	}
	if len(versions) == 0 {
		return StateMoveResult{}, ErrNotFound
	}
	var result StateMoveResult
	// Read one version at a time so the move never loads the full history.
	for _, version := range versions {
		var state, set []byte
		result.Version = version
		if err := tx.QueryRowContext(ctx, "SELECT serial, lineage, sealed, index_secrets FROM tfstate_versions WHERE env = ? AND stack = ? AND version = ?",
			m.Env, m.From, version).Scan(&result.Serial, &result.Lineage, &state, &set); err != nil {
			return StateMoveResult{}, err
		}
		state, set, err = m.Reseal(version, state, set)
		if err != nil {
			return StateMoveResult{}, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tfstate_versions SET stack = ?, sealed = ?, index_secrets = ? WHERE env = ? AND stack = ? AND version = ?",
			m.To, state, set, m.Env, m.From, version); err != nil {
			return StateMoveResult{}, err
		}
	}
	return result, nil
}
