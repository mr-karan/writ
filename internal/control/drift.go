package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/sqldb"
)

// keepDriftChecks is how many drift checks each stack@env keeps.
const keepDriftChecks = 20

// DriftRetryBackoff is how long a failed check waits for an early retry.
const DriftRetryBackoff = 15 * time.Minute

// DriftStatus is where a drift check is, or what it found.
type DriftStatus string

const (
	// DriftPlanning: the check's plan runs.
	DriftPlanning DriftStatus = "planning"
	// DriftClean: the plan changes nothing.
	DriftClean DriftStatus = "clean"
	// DriftDrifted: the plan found a resource changed outside OpenTofu, or
	// the code at the head of the default branch would change something.
	// A read gives it only to a check that found a change outside
	// OpenTofu.
	DriftDrifted DriftStatus = "drifted"
	// DriftUnapplied: a drifted check that found nothing changed outside
	// OpenTofu, only merged code not applied yet. Writ stores it as
	// drifted, and reads it as unapplied, which is not drift.
	DriftUnapplied DriftStatus = "unapplied"
	// DriftFailed: the check made no plan, or OpenTofu refused it.
	DriftFailed DriftStatus = "failed"
)

// The kinds of a drift check's change.
const (
	// DriftOutside is a resource that OpenTofu read changed outside
	// OpenTofu: its resource_drift.
	DriftOutside = "outside"
	// DriftCode is a change an apply of the code would make, from its
	// resource_changes, that is more than putting back a change outside
	// OpenTofu: the code differs from the state the last apply left, as
	// merged code not applied yet does.
	DriftCode = "code"
)

// DriftAttr is one changed attribute of a drift change, taken from the
// masked plan that internal/mask produced.
type DriftAttr struct {
	Name          string `json:"name"`
	HasBefore     bool   `json:"has_before,omitempty"`
	Before        any    `json:"before,omitempty"`
	HasAfter      bool   `json:"has_after,omitempty"`
	After         any    `json:"after,omitempty"`
	AfterUnknown  bool   `json:"after_unknown,omitempty"`
	AfterPartUnk  bool   `json:"after_part_unknown,omitempty"`
	Forces        bool   `json:"forces,omitempty"`
	SecretChanges bool   `json:"secret_changes,omitempty"`
}

// DriftChange is one resource a drift check found changed, from its
// masked plan. Values holds the masked before and after values of its
// changed attributes when stored; older checks leave it empty.
type DriftChange struct {
	Address string `json:"address"`
	// Kind is DriftOutside or DriftCode.
	Kind string `json:"kind"`
	// Action is what OpenTofu's plan does, as writ serve names it:
	// create, update, delete, replace, forget, or import.
	Action string `json:"action"`
	// Attributes names the top-level attributes whose values differ, or
	// are known only after apply, for an update or a replace.
	Attributes []string `json:"attributes,omitempty"`
	// Values holds the masked before and after values of changed
	// attributes, from internal/mask.
	Values []DriftAttr `json:"values,omitempty"`
}

// DriftCheck is one drift check of a stack@env.
type DriftCheck struct {
	Ref        string
	Env, Stack string
	Status     DriftStatus
	StartedAt  time.Time
	// MadeAt is when the check ended, zero while it plans.
	MadeAt time.Time
	// PlanID is the id of the masked plan the check made, "" when it
	// made none.
	PlanID string
	// Repo and Commit are the commit the check planned.
	Repo, Commit string
	// Outside counts the resources changed outside OpenTofu, Code the
	// changes an apply would make. Changes lists them, at most a bound
	// of them.
	Outside, Code int
	Changes       []DriftChange
	// Error says why a failed check made no plan, swept by the mask.
	Error string
	// Reason is the failure summary used for notifications. Older checks have none.
	Reason string
	// DriftedSince is when the first check of an unbroken run of drifted
	// checks ended, zero for a check that is not drifted. A run counts
	// only checks that found a change outside OpenTofu.
	DriftedSince time.Time
}

// ReadDriftStatus is how a read shows a check stored with status and
// counts outside and code: a drifted check that found only code changes
// is unapplied.
func ReadDriftStatus(status DriftStatus, outside, code int) DriftStatus {
	if status == DriftDrifted && outside == 0 && code > 0 {
		return DriftUnapplied
	}
	return status
}

// StackEnv names one stack@env.
type StackEnv struct{ Env, Stack string }

const stateStacks = `SELECT env, stack FROM state_index_stacks UNION SELECT env, stack FROM tfstate_versions UNION SELECT env, stack FROM state_s3_stacks`

const driftTargets = `SELECT t.env, t.stack FROM (` + stateStacks + `) t
	WHERE NOT EXISTS (SELECT 1 FROM stack_turns s WHERE s.env = t.env AND s.stack = t.stack AND s.drift_retired_at > 0)`

// DriftDue returns up to limit stack@envs of envs, or of any environment
// when envs is nil, whose drift check is due, those checked longest ago
// first. A check is due on its regular interval, after a failure's retry
// backoff, or when an apply, outside write, adoption, or commit that may
// change the stack's sources makes the last check stale. A stack@env with a
// check planning or an apply running is skipped.
func (s *Store) DriftDue(ctx context.Context, now time.Time, every time.Duration, envs []string, limit int) ([]StackEnv, error) {
	// A check can read a live head ahead of the index. Only a later
	// successful poll can make the check due on a different head.
	q := `SELECT t.env, t.stack FROM (` + driftTargets + `) t
		LEFT JOIN drift_checks d ON d.ref = (SELECT e.ref FROM drift_checks e WHERE e.env = t.env AND e.stack = t.stack
			ORDER BY e.started_at DESC, e.ref DESC LIMIT 1)
		WHERE NOT EXISTS (SELECT 1 FROM state_moves m WHERE m.env = t.env AND m.stack = t.stack)
		AND NOT EXISTS (SELECT 1 FROM drift_checks p WHERE p.env = t.env AND p.stack = t.stack AND p.status = 'planning')
		AND NOT EXISTS (SELECT 1 FROM runs r WHERE r.env = t.env AND r.stack = t.stack AND r.ended_at IS NULL)
		AND (d.ref IS NULL OR d.started_at <= ?
			OR (d.status = 'failed' AND d.made_at <= ?)
			OR d.started_at < (SELECT max(r.ended_at) FROM runs r WHERE r.env = t.env AND r.stack = t.stack)
			OR d.started_at < (SELECT i.outside_at FROM state_index_stacks i WHERE i.env = t.env AND i.stack = t.stack)
			OR d.started_at < (SELECT i.adopted_at FROM state_index_stacks i WHERE i.env = t.env AND i.stack = t.stack)
			OR EXISTS (SELECT 1 FROM repos r WHERE r.name = d.repo AND r.polled_at > d.started_at AND r.error = ''
			  AND d.source_commit <> '' AND r.head <> '' AND r.head <> d.current_commit))`
	args := []any{now.Add(-every).UnixMilli(), now.Add(-DriftRetryBackoff).UnixMilli()}
	if envs != nil {
		if len(envs) == 0 {
			return nil, nil
		}
		q += " AND t.env IN (" + strings.TrimSuffix(strings.Repeat("?, ", len(envs)), ", ") + ")"
		for _, e := range envs {
			args = append(args, e)
		}
	}
	rows, err := s.db.QueryContext(ctx, q+" ORDER BY COALESCE(d.started_at, 0), t.env, t.stack LIMIT ?", append(args, limit)...)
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

// BeginDrift stores a drift check of stack@env in status planning. While
// it plans, its state token lives, and DriftDue skips the stack@env.
func (s *Store) BeginDrift(ctx context.Context, ref, env, stack string, at time.Time) error {
	return s.db.Write(ctx, func(tx *sqldb.Tx) error {
		if err := takeTurn(ctx, tx, env, stack); err != nil {
			return err
		}
		if err := checkStateMoved(ctx, tx, env, stack); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO drift_checks (ref, env, stack, status, started_at) VALUES (?, ?, ?, 'planning', ?)", ref, env, stack, at.UnixMilli())
		return err
	})
}

// PreviousDrift is the prior successful check for a finding or recovery,
// or the prior completed check and its reason for a failure. Its Status
// is as ReadDriftStatus shows it.
type PreviousDrift struct {
	Status DriftStatus
	Reason string
}

// FinishDrift records how a drift check ended, and keeps the newest
// checks of its stack@env. It ends the check's state tokens. A check
// during which an apply of the stack@env ran may have read a state that
// apply was changing, so it is deleted instead, and FinishDrift reports
// false: DriftDue finds the stack@env due again. For notification
// deduplication it returns the previous completed check for failures and the
// previous successful check for other results.
func (s *Store) FinishDrift(ctx context.Context, c DriftCheck) (bool, PreviousDrift, error) {
	switch c.Status {
	case DriftClean, DriftDrifted, DriftFailed:
	default:
		return false, PreviousDrift{}, fmt.Errorf("a drift check cannot end %s", c.Status)
	}
	changes, err := json.Marshal(orNone(c.Changes))
	if err != nil {
		return false, PreviousDrift{}, err
	}
	stored := false
	var prev PreviousDrift
	err = s.db.Write(ctx, func(tx *sqldb.Tx) error {
		var env, stack string
		var started int64
		err := tx.QueryRowContext(ctx, "SELECT env, stack, started_at FROM drift_checks WHERE ref = ? AND status = 'planning'"+forUpdate(tx), c.Ref).Scan(&env, &stack, &started)
		if errors.Is(err, sqldb.ErrNoRows) {
			return fmt.Errorf("drift check %s is not planning", c.Ref)
		}
		if err != nil {
			return err
		}
		var overlapped int
		err = tx.QueryRowContext(ctx, "SELECT count(*) FROM runs WHERE env = ? AND stack = ? AND (started_at >= ? OR ended_at IS NULL OR ended_at >= ?)",
			env, stack, started, started).Scan(&overlapped)
		if err != nil {
			return err
		}
		if overlapped > 0 {
			return discardDrift(ctx, tx, c.Ref, c.MadeAt)
		}
		if _, err := forceEndState(ctx, tx, "run_id = ?", []any{c.Ref}, c.MadeAt, endedWithLock); err != nil {
			return err
		}
		var last DriftStatus
		var lastSince int64
		var outside, code int
		err = tx.QueryRowContext(ctx, `SELECT status, outside, code, drifted_since, COALESCE(NULLIF(reason, ''), error) FROM drift_checks WHERE env = ? AND stack = ? AND status <> 'planning'
			ORDER BY started_at DESC, ref DESC LIMIT 1`, env, stack).Scan(&last, &outside, &code, &lastSince, &prev.Reason)
		if err != nil && !errors.Is(err, sqldb.ErrNoRows) {
			return err
		}
		last = ReadDriftStatus(last, outside, code)
		prev.Status = last
		if c.Status != DriftFailed && last == DriftFailed {
			prev = PreviousDrift{}
			err = tx.QueryRowContext(ctx, `SELECT status, outside, code FROM drift_checks WHERE env = ? AND stack = ? AND status IN ('clean', 'drifted')
				ORDER BY started_at DESC, ref DESC LIMIT 1`, env, stack).Scan(&prev.Status, &outside, &code)
			if err != nil && !errors.Is(err, sqldb.ErrNoRows) {
				return err
			}
			prev.Status = ReadDriftStatus(prev.Status, outside, code)
		}
		var since int64
		if ReadDriftStatus(c.Status, c.Outside, c.Code) == DriftDrifted {
			since = c.MadeAt.UnixMilli()
			if last == DriftDrifted && lastSince > 0 {
				since = lastSince
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE drift_checks SET status = ?, made_at = ?, plan_id = ?, repo = ?, source_commit = ?, current_commit = ?, outside = ?, code = ?,
				changes = ?, error = ?, reason = ?, drifted_since = ? WHERE ref = ?`,
			string(c.Status), c.MadeAt.UnixMilli(), c.PlanID, c.Repo, c.Commit, c.Commit, c.Outside, c.Code, string(changes), c.Error, c.Reason, since, c.Ref)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM drift_checks WHERE env = ? AND stack = ? AND status <> 'planning' AND ref NOT IN
			(SELECT ref FROM drift_checks WHERE env = ? AND stack = ? AND status <> 'planning' ORDER BY started_at DESC, ref DESC LIMIT ?)`,
			env, stack, env, stack, keepDriftChecks)
		stored = err == nil
		return err
	})
	return stored, prev, err
}

// keepDriftCurrent moves the newest drift check of each stack that changes
// lists as unchanged from the old head to the new one. Any other check stays
// behind the head, so DriftDue finds it due: one of a stack that changed or
// left the branch, and one of a commit other than the old head, such as a
// check that planned while the head moved.
func keepDriftCurrent(ctx context.Context, tx *sqldb.Tx, repo, head string, changes *DefaultPlanChanges) error {
	if changes == nil || len(changes.Unchanged) == 0 {
		return nil
	}
	args := []any{head, repo, changes.From}
	for _, stack := range changes.Unchanged {
		args = append(args, stack)
	}
	_, err := tx.ExecContext(ctx, `UPDATE drift_checks SET current_commit = ? WHERE repo = ? AND current_commit = ?
		AND stack IN (`+marks(len(changes.Unchanged))+`) AND started_at = (SELECT max(e.started_at) FROM drift_checks e
			WHERE e.env = drift_checks.env AND e.stack = drift_checks.stack AND e.status <> 'planning')`, args...)
	return err
}

func orNone(cs []DriftChange) []DriftChange {
	if cs == nil {
		return []DriftChange{}
	}
	return cs
}

// DiscardDrift drops an interrupted check and revokes its state access.
func (s *Store) DiscardDrift(ctx context.Context, ref string, at time.Time) error {
	return s.db.Write(ctx, func(tx *sqldb.Tx) error {
		return discardDrift(ctx, tx, ref, at)
	})
}

// unheldS3 holds for a stack@env c on S3 that nothing but reads of its
// state backs: no drift check found it at a default branch's head, no
// apply wrote a serial of it, no run, adoption, index read, state on the
// http backend, migration, or move names it, no default branch lists
// its stack as changed, and no plan of a default branch read it. A row
// of state_index_stacks that holds only an outside write's mark backs
// nothing: a read alone wrote it.
const unheldS3 = `NOT EXISTS (SELECT 1 FROM drift_checks d WHERE d.env = c.env AND d.stack = c.stack AND d.status IN ('clean', 'drifted'))
	AND NOT EXISTS (SELECT 1 FROM state_serials v WHERE v.env = c.env AND v.stack = c.stack AND v.run_id <> '')
	AND NOT EXISTS (SELECT 1 FROM runs r WHERE r.env = c.env AND r.stack = c.stack)
	AND NOT EXISTS (SELECT 1 FROM state_index_stacks i WHERE i.env = c.env AND i.stack = c.stack
		AND (i.version > 0 OR i.indexed_at > 0 OR i.adopted_at > 0))
	AND NOT EXISTS (SELECT 1 FROM tfstate_versions t WHERE t.env = c.env AND t.stack = c.stack)
	AND NOT EXISTS (SELECT 1 FROM state_migrations m WHERE m.env = c.env AND m.stack = c.stack)
	AND NOT EXISTS (SELECT 1 FROM state_moves m WHERE m.env = c.env AND m.stack = c.stack)
	AND NOT EXISTS (SELECT 1 FROM default_plan_targets h WHERE h.stack = c.stack)
	AND NOT EXISTS (SELECT 1 FROM plans p JOIN repos g ON g.name = p.repo
		WHERE p.env = c.env AND p.stack = c.stack AND p.source_ref = 'refs/heads/' || g.default_branch)`

// emptyDriftState requires an index of the newest known state, not just
// an absence of resource rows. A repeat S3 read of the same lineage and
// serial can be newer than the index without making the index stale.
const emptyDriftState = `SELECT EXISTS (
	SELECT 1 FROM state_index_stacks i WHERE i.env = ? AND i.stack = ? AND i.indexed_at > 0
	AND NOT EXISTS (SELECT 1 FROM state_index r WHERE r.env = i.env AND r.stack = i.stack)
	AND ((i.backend = 'http' AND i.version = (
		SELECT max(v.version) FROM tfstate_versions v WHERE v.env = i.env AND v.stack = i.stack
	) AND NOT EXISTS (
		SELECT 1 FROM state_serials s WHERE s.env = i.env AND s.stack = i.stack AND s.seen_at > i.indexed_at
	)) OR (i.backend = 's3' AND EXISTS (
		SELECT 1 FROM state_serials s JOIN state_s3_stacks c ON c.env = s.env AND c.stack = s.stack AND c.read_seq = s.read_seq
		WHERE s.env = i.env AND s.stack = i.stack AND s.lineage = i.lineage AND s.serial = i.version
	) AND NOT EXISTS (
		SELECT 1 FROM tfstate_versions v WHERE v.env = i.env AND v.stack = i.stack AND v.created_at > i.indexed_at
	)))
)`

// migratedDriftState finds a migration of the newest S3 read to another
// stack in the same environment. The destination must still have HTTP
// state of that lineage, even if it has applied since the migration.
const migratedDriftState = `SELECT m.stack FROM state_s3_stacks c
	JOIN state_serials s ON s.env = c.env AND s.stack = c.stack AND s.read_seq = c.read_seq
	JOIN state_migrations m ON m.env = s.env AND m.stack <> s.stack AND m.lineage = s.lineage AND m.serial = s.serial
	JOIN tfstate_versions v ON v.env = m.env AND v.stack = m.stack AND v.lineage = m.lineage AND v.serial >= m.serial
	WHERE c.env = ? AND c.stack = ?
	AND v.version = (SELECT max(h.version) FROM tfstate_versions h WHERE h.env = v.env AND h.stack = v.stack)
	AND NOT EXISTS (SELECT 1 FROM tfstate_versions h WHERE h.env = c.env AND h.stack = c.stack)
	ORDER BY m.stack LIMIT 1`

// DriftMissingAction is what UntrackMissing did with a stack that no
// default branch has.
type DriftMissingAction string

const (
	DriftRetired     DriftMissingAction = "retired"
	DriftMigrated    DriftMissingAction = "migrated"
	DriftBranchOnly  DriftMissingAction = "branch-only"
	DriftHeadChanged DriftMissingAction = "head-changed"
)

// UntrackMissing handles a planning drift check that found the stack
// at no default branch's head. An empty action leaves the check to
// finish as usual. A migrated action also names the destination.
func (s *Store) UntrackMissing(ctx context.Context, ref, env, stack string, at time.Time) (DriftMissingAction, string, error) {
	var action DriftMissingAction
	var destination string
	err := s.db.Write(ctx, func(tx *sqldb.Tx) error {
		if err := takeTurn(ctx, tx, env, stack); err != nil {
			return err
		}
		var started int64
		err := tx.QueryRowContext(ctx, "SELECT started_at FROM drift_checks WHERE ref = ? AND env = ? AND stack = ? AND status = 'planning'"+forUpdate(tx), ref, env, stack).Scan(&started)
		if errors.Is(err, sqldb.ErrNoRows) {
			return fmt.Errorf("drift check %s of %s@%s is not planning", ref, stack, env)
		}
		if err != nil {
			return err
		}
		// FinishDrift discards the result if an apply overlapped the check.
		if run, err := overlappingRun(ctx, tx, env, stack, "", started); err != nil || run != "" {
			return err
		}
		// The poll takes the same turn to resume drift. If it got here
		// first, the live-head lookup may predate the new default head.
		var headChanged bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM default_plan_targets WHERE stack = ? AND changed_at >= ?)`, stack, started).Scan(&headChanged); err != nil {
			return err
		}
		if headChanged {
			action = DriftHeadChanged
			return discardDrift(ctx, tx, ref, at)
		}
		var empty bool
		if err := tx.QueryRowContext(ctx, emptyDriftState, env, stack).Scan(&empty); err != nil {
			return err
		}
		if !empty {
			if err := tx.QueryRowContext(ctx, migratedDriftState, env, stack).Scan(&destination); err != nil && !errors.Is(err, sqldb.ErrNoRows) {
				return err
			}
		}
		if !empty && destination == "" {
			var unheld bool
			err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM state_s3_stacks c WHERE c.env = ? AND c.stack = ? AND "+unheldS3+")", env, stack).Scan(&unheld)
			if err != nil || !unheld {
				return err
			}
		}
		if err := discardDrift(ctx, tx, ref, at); err != nil {
			return err
		}
		e := Entry{At: at, Request: ref, Kind: "drift-untracked", Op: "drift", Env: env, Stacks: []string{stack},
			Person: "writ-serve-drift", Principal: "drift", PrincipalKind: StartedByDrift, Decision: NoDecision}
		if empty {
			if _, err := tx.ExecContext(ctx, "UPDATE stack_turns SET drift_retired_at = ? WHERE env = ? AND stack = ?", at.UnixMilli(), env, stack); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM drift_checks WHERE env = ? AND stack = ? AND status = 'failed'", env, stack); err != nil {
				return err
			}
			action, e.Kind = DriftRetired, "drift-retired"
			e.Reason = "no default branch has the stack and its newest state index has no resources"
		} else {
			for _, table := range []string{"drift_checks", "state_serials", "state_index", "state_index_stacks", "state_s3_stacks"} {
				if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE env = ? AND stack = ?", env, stack); err != nil {
					return err
				}
			}
			if destination == "" {
				action = DriftBranchOnly
				e.Reason = "only plans of other branches read the stack's S3 state"
			} else {
				action = DriftMigrated
				e.Stacks = append(e.Stacks, destination)
				e.Reason = "the stack's newest S3 state migrated to " + destination + "@" + env
			}
		}
		return insertAudit(ctx, tx, e)
	})
	if err != nil {
		return "", "", err
	}
	return action, destination, nil
}

// DriftRetiredAt identifies the current retirement of a stack, or 0.
func (s *Store) DriftRetiredAt(ctx context.Context, env, stack string) (int64, error) {
	var at int64
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE((SELECT drift_retired_at FROM stack_turns WHERE env = ? AND stack = ?), 0)", env, stack).Scan(&at)
	return at, err
}

// DriftRetirements lists stacks whose state Writ keeps out of the drift
// and stack lists.
func (s *Store) DriftRetirements(ctx context.Context) (map[StackEnv]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT env, stack FROM stack_turns WHERE drift_retired_at > 0")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[StackEnv]bool{}
	for rows.Next() {
		var st StackEnv
		if err := rows.Scan(&st.Env, &st.Stack); err != nil {
			return nil, err
		}
		out[st] = true
	}
	return out, rows.Err()
}

// ResumeDrift tracks the stack again once a plan finds it on a default
// branch. The timestamp protects a later retirement from an older plan.
func (s *Store) ResumeDrift(ctx context.Context, env, stack string, retiredAt int64) error {
	return s.db.Write(ctx, func(tx *sqldb.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE stack_turns SET drift_retired_at = 0 WHERE env = ? AND stack = ? AND drift_retired_at = ?", env, stack, retiredAt)
		return err
	})
}

func discardDrift(ctx context.Context, tx *sqldb.Tx, ref string, at time.Time) error {
	if _, err := forceEndState(ctx, tx, "run_id = ?", []any{ref}, at, endedWithLock); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM drift_checks WHERE ref = ? AND status = 'planning'", ref)
	return err
}

// DiscardPlanningDriftChecks drops checks left planning after a crash.
// The startup call to EndOrphanState revokes their state access.
func (s *Store) DiscardPlanningDriftChecks(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.Write(ctx, func(tx *sqldb.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM drift_checks WHERE status = 'planning'")
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

const driftColumns = `ref, env, stack, status, started_at, made_at, plan_id, repo, source_commit, outside, code, changes, error, reason, drifted_since`

// driftRow is a drift check's columns as the store keeps them.
type driftRow struct {
	ref, env, stack, status, plan, repo, commit, changes, errText, reason string
	started, made, outside, code, since                                   int64
}

func (r driftRow) check() (DriftCheck, error) {
	c := DriftCheck{Ref: r.ref, Env: r.env, Stack: r.stack, Status: ReadDriftStatus(DriftStatus(r.status), int(r.outside), int(r.code)), StartedAt: fromMS(r.started), PlanID: r.plan,
		Repo: r.repo, Commit: r.commit, Outside: int(r.outside), Code: int(r.code), Error: r.errText, Reason: r.reason}
	if r.made > 0 {
		c.MadeAt = fromMS(r.made)
	}
	if r.since > 0 && c.Status == DriftDrifted {
		c.DriftedSince = fromMS(r.since)
	}
	dec := json.NewDecoder(strings.NewReader(r.changes))
	dec.UseNumber()
	if err := dec.Decode(&c.Changes); err != nil {
		return c, fmt.Errorf("the changes of drift check %s: %w", r.ref, err)
	}
	return c, nil
}

func scanDrift(sc scanner) (DriftCheck, error) {
	var r driftRow
	if err := sc.Scan(&r.ref, &r.env, &r.stack, &r.status, &r.started, &r.made, &r.plan, &r.repo, &r.commit, &r.outside, &r.code, &r.changes, &r.errText, &r.reason, &r.since); err != nil {
		return DriftCheck{}, err
	}
	return r.check()
}

// DriftPlan returns the drift check that made the plan with id, or
// ErrNotFound when no kept check made it.
func (s *Store) DriftPlan(ctx context.Context, id string) (DriftCheck, error) {
	c, err := scanDrift(s.db.QueryRowContext(ctx, "SELECT "+driftColumns+" FROM drift_checks WHERE plan_id = ? AND plan_id <> '' ORDER BY started_at DESC LIMIT 1", id))
	if errors.Is(err, sqldb.ErrNoRows) {
		return DriftCheck{}, ErrNotFound
	}
	return c, s.db.Error(err)
}

// DriftCheck returns the drift check named by key, its ref or the id of
// the plan it made, or ErrNotFound when no kept check matches.
func (s *Store) DriftCheck(ctx context.Context, key string) (DriftCheck, error) {
	c, err := scanDrift(s.db.QueryRowContext(ctx, "SELECT "+driftColumns+" FROM drift_checks WHERE ref = ? OR (plan_id = ? AND plan_id <> '') ORDER BY started_at DESC, ref DESC LIMIT 1", key, key))
	if errors.Is(err, sqldb.ErrNoRows) {
		return DriftCheck{}, ErrNotFound
	}
	return c, s.db.Error(err)
}

// DriftHistory returns the kept drift checks of stack@env, newest first.
func (s *Store) DriftHistory(ctx context.Context, env, stack string) ([]DriftCheck, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+driftColumns+" FROM drift_checks WHERE env = ? AND stack = ? ORDER BY started_at DESC, ref DESC LIMIT ?", env, stack, keepDriftChecks)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DriftCheck
	for rows.Next() {
		c, err := scanDrift(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DriftStack is one stack@env that drift checks plan: what its state
// index holds, the drift writ serve read on S3, and its newest check.
type DriftStack struct {
	Env, Stack string
	// Backend is the stack's state backend, BackendHTTP or BackendS3.
	Backend string
	// Version is the state version or serial the index holds, 0 when it
	// holds none, and Resources how many resources it lists.
	Version   int64
	IndexedAt time.Time
	Resources int
	// AdoptedAt is when the stack's most recent adoption finished.
	AdoptedAt time.Time
	// OutsideSerial is the newest serial of a state on S3 that writ serve
	// read and no apply of it wrote, and OutsideAt when it read it. 0
	// when it read none.
	OutsideSerial int64
	OutsideAt     time.Time
	// Checking reports a drift check that plans now.
	Checking bool
	// Last is the newest drift check that ended, nil when none did.
	Last *DriftCheck
}

// DriftStacks returns the stack@envs that drift checks plan, of env and
// of stack when they are not "", by env and stack, keeping only those
// keep reports true, at most limit of them, and whether it left more out.
func (s *Store) DriftStacks(ctx context.Context, env, stack string, limit int, keep func(env, stack string) bool) ([]DriftStack, bool, error) {
	rows, err := s.db.QueryContext(ctx, driftStacksQuery, env, env, stack, stack)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out []DriftStack
	for len(out) <= limit && rows.Next() {
		st, last, checked, err := scanDriftStack(rows)
		if err != nil {
			return nil, false, err
		}
		if !keep(st.Env, st.Stack) {
			continue
		}
		if checked {
			c, err := last.row().check()
			if err != nil {
				return nil, false, err
			}
			st.Last = &c
		}
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(out) > limit {
		return out[:limit], true, nil
	}
	return out, false, nil
}

// DriftOverview is what GET /v1/overview reads of drift checks.
type DriftOverview struct {
	// Targets are every stack@env that drift checks plan, in no order,
	// each with the status of its newest check that ended.
	Targets []DriftTarget
	// Stacks are the first of them by env and stack, at most the limit,
	// and More whether that left some out.
	Stacks []DriftStack
	More   bool
	// Alerts are, by env, the stack@envs that need a person: the newest
	// check that ended drifted or failed, not unapplied, or writ serve read a state on
	// S3 that no apply of it wrote. Each env lists at most the limit, by
	// stack, and AlertsMore names the envs that left some out.
	Alerts     map[string][]DriftStack
	AlertsMore map[string]bool
}

// DriftTarget is one stack@env that drift checks plan, and the status of
// its newest check that ended, "" when none did.
type DriftTarget struct {
	Env, Stack string
	Last       DriftStatus
}

// DriftOverview reads the stack@envs that drift checks plan and keep
// reports true, in one pass. It decodes the changes of a check only for a
// stack@env it lists.
func (s *Store) DriftOverview(ctx context.Context, limit int, keep func(env, stack string) bool) (DriftOverview, error) {
	out := DriftOverview{Alerts: map[string][]DriftStack{}, AlertsMore: map[string]bool{}}
	rows, err := s.db.QueryContext(ctx, driftStacksQuery, "", "", "", "")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		st, last, checked, err := scanDriftStack(rows)
		if err != nil {
			return out, err
		}
		if !keep(st.Env, st.Stack) {
			continue
		}
		t := DriftTarget{Env: st.Env, Stack: st.Stack}
		if checked {
			t.Last = ReadDriftStatus(DriftStatus(last.status.String), int(last.outside.Int64), int(last.code.Int64))
		}
		out.Targets = append(out.Targets, t)
		listed := len(out.Stacks) < limit
		alert := t.Last == DriftDrifted || t.Last == DriftFailed || st.OutsideSerial > 0
		if alert && len(out.Alerts[st.Env]) == limit {
			out.AlertsMore[st.Env], alert = true, false
		}
		if !listed {
			out.More = true
		}
		if !listed && !alert {
			continue
		}
		if checked {
			c, err := last.row().check()
			if err != nil {
				return out, err
			}
			st.Last = &c
		}
		if listed {
			out.Stacks = append(out.Stacks, st)
		}
		if alert {
			out.Alerts[st.Env] = append(out.Alerts[st.Env], st)
		}
	}
	return out, rows.Err()
}

// driftStacksQuery reads a DriftStack for each stack@env that drift
// checks plan, by env and stack. Its parameters are an env and a stack,
// each given twice, that narrow the rows when not "".
var driftStacksQuery = `SELECT t.env, t.stack,
		COALESCE(i.backend, CASE WHEN EXISTS (SELECT 1 FROM state_s3_stacks c WHERE c.env = t.env AND c.stack = t.stack) THEN 's3' ELSE 'http' END),
		COALESCE(i.version, 0), COALESCE(i.indexed_at, 0), COALESCE(i.adopted_at, 0), COALESCE(i.outside_serial, 0), COALESCE(i.outside_at, 0),
		(SELECT count(*) FROM state_index x WHERE x.env = t.env AND x.stack = t.stack),
		EXISTS (SELECT 1 FROM drift_checks p WHERE p.env = t.env AND p.stack = t.stack AND p.status = 'planning'),
		d.ref IS NOT NULL, d.` + strings.ReplaceAll(driftColumns, ", ", ", d.") + `
	FROM (` + driftTargets + `) t LEFT JOIN state_index_stacks i ON i.env = t.env AND i.stack = t.stack
	LEFT JOIN drift_checks d ON d.ref = (SELECT e.ref FROM drift_checks e WHERE e.env = t.env AND e.stack = t.stack AND e.status <> 'planning'
		ORDER BY e.started_at DESC, e.ref DESC LIMIT 1)
	WHERE (? = '' OR t.env = ?) AND (? = '' OR t.stack = ?)
	ORDER BY t.env, t.stack`

// scanDriftStack reads a row of driftStacksQuery: the stack@env without
// its newest check, the columns of that check, and whether it has one.
func scanDriftStack(rows *sqldb.Rows) (st DriftStack, last nullDrift, checked bool, err error) {
	var indexed, adopted, outsideAt int64
	dest := []any{&st.Env, &st.Stack, &st.Backend, &st.Version, &indexed, &adopted, &st.OutsideSerial, &outsideAt, &st.Resources, &st.Checking, &checked}
	if err := rows.Scan(append(dest, last.dest()...)...); err != nil {
		return st, last, false, err
	}
	if indexed > 0 {
		st.IndexedAt = fromMS(indexed)
	}
	if adopted > 0 {
		st.AdoptedAt = fromMS(adopted)
	}
	if st.OutsideSerial > 0 {
		st.OutsideAt = fromMS(outsideAt)
	}
	return st, last, checked, nil
}

// nullDrift holds the columns of a drift check that a LEFT JOIN may leave
// NULL.
type nullDrift struct {
	ref, env, stack, status, plan, repo, commit, changes, errText, reason sqldb.NullString
	started, made, outside, code, since                                   sqldb.NullInt64
}

func (n *nullDrift) dest() []any {
	return []any{&n.ref, &n.env, &n.stack, &n.status, &n.started, &n.made, &n.plan, &n.repo, &n.commit, &n.outside, &n.code, &n.changes, &n.errText, &n.reason, &n.since}
}

func (n *nullDrift) row() driftRow {
	return driftRow{ref: n.ref.String, env: n.env.String, stack: n.stack.String, status: n.status.String, plan: n.plan.String, repo: n.repo.String,
		commit: n.commit.String, changes: n.changes.String, errText: n.errText.String, reason: n.reason.String, started: n.started.Int64, made: n.made.Int64,
		outside: n.outside.Int64, code: n.code.Int64, since: n.since.Int64}
}
