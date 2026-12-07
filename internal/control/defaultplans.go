package control

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/sqldb"
)

// PlanMerge attributes a default-branch plan to the merge that changed its
// stack. UserID is the forge's stable ID. Display is for people to read.
type PlanMerge struct {
	Number   int64  `json:"number,omitempty"`
	Title    string `json:"title,omitempty"`
	URL      string `json:"url,omitempty"`
	Display  string `json:"display,omitempty"`
	UserID   string `json:"user_id,omitempty"`
	ForgeURL string `json:"forge_url,omitempty"`
}

// DefaultPlanTarget remembers the last head that changed a stack, even if
// the branch subsequently moves without changing that stack's sources.
type DefaultPlanTarget struct {
	Stack, Commit, Digest string
	Merge                 PlanMerge
}

// DefaultPlanChanges is the set of targets a new head changes or removes.
type DefaultPlanChanges struct {
	Changed []DefaultPlanTarget
	Removed []string
	// Replace drops targets for stacks outside Keep before storing Changed.
	Replace bool
	Keep    []string
}

func recordDefaultPlanChanges(ctx context.Context, tx *sqldb.Tx, repo string, changes *DefaultPlanChanges, now time.Time) error {
	if changes == nil {
		_, err := tx.ExecContext(ctx, "DELETE FROM default_plan_targets WHERE repo = ?", repo)
		return err
	}
	if changes.Replace {
		query := "DELETE FROM default_plan_targets WHERE repo = ?"
		args := []any{repo}
		if len(changes.Keep) > 0 {
			query += " AND stack NOT IN (" + marks(len(changes.Keep)) + ")"
			for _, stack := range changes.Keep {
				args = append(args, stack)
			}
		}
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	for _, stack := range changes.Removed {
		if _, err := tx.ExecContext(ctx, "DELETE FROM default_plan_targets WHERE repo = ? AND stack = ?", repo, stack); err != nil {
			return err
		}
	}
	for _, t := range changes.Changed {
		merge, err := json.Marshal(t.Merge)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO default_plan_targets (repo, stack, source_commit, source_digest, merge_info, changed_at)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (repo, stack) DO UPDATE SET source_commit = excluded.source_commit,
			source_digest = excluded.source_digest, merge_info = excluded.merge_info, changed_at = excluded.changed_at`,
			repo, t.Stack, t.Commit, t.Digest, string(merge), now.UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// DefaultPlanDigest prefers a target over a plan because the target can
// describe a source change Writ has yet to plan.
func (s *Store) DefaultPlanDigest(ctx context.Context, repo, stack, ref string) (string, error) {
	var digest string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(
		(SELECT NULLIF(source_digest, '') FROM default_plan_targets WHERE repo = ? AND stack = ?),
		(SELECT source_digest FROM plans WHERE repo = ? AND stack = ? AND source_ref = ?
			AND source_ref_check = 'on-ref' AND source_digest <> '' AND COALESCE(id, superseded_by) IS NOT NULL
			ORDER BY requested_at DESC, seq DESC, ref DESC LIMIT 1), '')`,
		repo, stack, repo, stack, ref).Scan(&digest)
	return digest, err
}

// DefaultPlanMerge finds the merge last seen changing these sources. A
// nonempty digest can match after a head that leaves the stack unchanged.
func (s *Store) DefaultPlanMerge(ctx context.Context, repo, stack, commit, digest string) (PlanMerge, bool, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT merge_info FROM default_plan_targets WHERE repo = ? AND stack = ?
		AND (source_commit = ? OR source_digest <> '' AND source_digest = ?)`, repo, stack, commit, digest).Scan(&raw)
	if errors.Is(err, sqldb.ErrNoRows) {
		return PlanMerge{}, false, nil
	}
	var merge PlanMerge
	if err == nil {
		err = json.Unmarshal([]byte(raw), &merge)
	}
	return merge, err == nil, err
}

// DefaultPlanWork is a stack and environment to plan at Head.
type DefaultPlanWork struct {
	Repo, Env, Stack, Head, Ref, Digest string
	Merge                               PlanMerge
}

// DefaultPlanPerson is the person the default branch planner plans as.
const DefaultPlanPerson = "writ-serve"

// A stack@env is planned only where writ serve holds its state, or where a
// plan of the stack in the env that a person or CI started succeeded: a
// served env the stack does not live in is never planned. A plan of
// unchanged sources can satisfy a target even after the head moves. A
// rejected plan stays rejected until the sources or state change. A
// refused plan is not retried at the same head, and a failed one is tried
// at most 3 times, each at least the retry delay after the last.
const defaultPlanDue = `
	AND NOT EXISTS (SELECT 1 FROM state_moves m WHERE m.env = e.env AND m.stack = d.stack)
	AND (EXISTS (SELECT 1 FROM state_index_stacks t WHERE t.env = e.env AND t.stack = d.stack)
		OR EXISTS (SELECT 1 FROM tfstate_versions t WHERE t.env = e.env AND t.stack = d.stack)
		OR EXISTS (SELECT 1 FROM state_s3_stacks t WHERE t.env = e.env AND t.stack = d.stack)
		OR EXISTS (SELECT 1 FROM plans k WHERE k.env = e.env AND k.stack = d.stack AND k.author_person <> '` + DefaultPlanPerson + `'
			AND k.status NOT IN ('planning', 'refused', 'failed')))
	AND NOT EXISTS (SELECT 1 FROM runs a WHERE a.env = e.env AND a.stack = d.stack AND a.status = 'applying')
	AND NOT EXISTS (SELECT 1 FROM plans q WHERE q.repo = d.repo AND q.env = e.env AND q.stack = d.stack
		AND q.source_ref = 'refs/heads/' || r.default_branch AND q.status = 'planning')
	AND NOT EXISTS (
		SELECT 1 FROM plans q
		JOIN plans p ON p.id = COALESCE(q.id, q.superseded_by)
		WHERE q.ref = (SELECT n.ref FROM plans n WHERE n.repo = d.repo AND n.env = e.env AND n.stack = d.stack
			AND n.source_ref = 'refs/heads/' || r.default_branch AND COALESCE(n.id, n.superseded_by) IS NOT NULL
			ORDER BY n.seq DESC LIMIT 1)
		AND p.repo = d.repo AND p.source_ref = q.source_ref AND p.source_ref_check = 'on-ref'
		AND (q.source_commit IN (r.head, d.source_commit) OR d.source_digest <> '' AND q.source_digest = d.source_digest AND q.requested_at >= d.changed_at)
		AND (p.status IN ('no-changes', 'rejected') OR p.status IN ('pending', 'approved') AND p.expires_at > ? AND
			(p.superseded_by IS NULL OR p.superseded_by = p.id))
		AND NOT EXISTS (SELECT 1 FROM runs a WHERE a.env = e.env AND a.stack = d.stack AND a.ended_at >= p.requested_at))
	AND NOT EXISTS (SELECT 1 FROM plans q WHERE q.repo = d.repo AND q.env = e.env AND q.stack = d.stack
		AND q.source_commit = r.head AND q.source_ref = 'refs/heads/' || r.default_branch
		AND (q.status = 'failed' AND q.id IS NULL AND q.made_at > ? OR q.status = 'refused'))
	AND (SELECT count(*) FROM plans q WHERE q.repo = d.repo AND q.env = e.env AND q.stack = d.stack
		AND q.source_commit = r.head AND q.source_ref = 'refs/heads/' || r.default_branch
		AND q.status = 'failed' AND q.id IS NULL) < 3`

const defaultPlanFrom = ` FROM default_plan_targets d JOIN repos r ON r.name = d.repo `

// DefaultPlansDue finds ready work for enabled repositories and served
// environments. Oldest targets run first, while failed attempts back off.
func (s *Store) DefaultPlansDue(ctx context.Context, repos, envs []string, now, retryBefore time.Time, limit int) ([]DefaultPlanWork, error) {
	if len(repos) == 0 || len(envs) == 0 {
		return nil, nil
	}
	var args []any
	for _, env := range envs {
		args = append(args, env)
	}
	for _, repo := range repos {
		args = append(args, repo)
	}
	args = append(args, now.UnixMilli(), retryBefore.UnixMilli(), limit)
	envQuery := "(SELECT CAST(? AS text) AS env" + strings.Repeat(" UNION ALL SELECT CAST(? AS text)", len(envs)-1) + ") e"
	rows, err := s.db.QueryContext(ctx, `SELECT d.repo, e.env, d.stack, r.head, 'refs/heads/' || r.default_branch, d.source_digest, d.merge_info`+
		defaultPlanFrom+" CROSS JOIN "+envQuery+" WHERE d.repo IN ("+marks(len(repos))+")"+defaultPlanDue+
		" ORDER BY d.changed_at, d.repo, d.stack, e.env LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DefaultPlanWork
	for rows.Next() {
		var w DefaultPlanWork
		var raw string
		if err := rows.Scan(&w.Repo, &w.Env, &w.Stack, &w.Head, &w.Ref, &w.Digest, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &w.Merge); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// ErrDefaultPlanNotDue means another request or a head move won the race
// to plan the stack.
var ErrDefaultPlanNotDue = errors.New("a default branch plan is no longer due")

// CreateDefaultPlan rechecks the work while holding the sequence lock
// shared with ordinary plan requests.
func (s *Store) CreateDefaultPlan(ctx context.Context, p Plan, retryBefore time.Time, e Entry) error {
	_, err := s.createPlan(ctx, p, TokenUse{}, e, func(tx *sqldb.Tx) (Plan, error) {
		var due int
		err := tx.QueryRowContext(ctx, "SELECT 1"+defaultPlanFrom+
			" CROSS JOIN (SELECT CAST(? AS text) AS env) e WHERE d.repo = ? AND d.stack = ? AND r.head = ? AND 'refs/heads/' || r.default_branch = ?"+defaultPlanDue,
			p.Env, p.Source.Repo, p.Stack, p.Source.Commit, p.Source.Ref, p.RequestedAt.UnixMilli(), retryBefore.UnixMilli()).Scan(&due)
		if errors.Is(err, sqldb.ErrNoRows) {
			return Plan{}, ErrDefaultPlanNotDue
		}
		return Plan{}, err
	})
	return err
}

// ErrNoPlanSlot means the caller had room to reuse a plan but not to start one.
var ErrNoPlanSlot = errors.New("no plan slot is available")

// CreateOrReuseDefaultPlan shares the planner's sequence lock. It records
// the request and consumes its token even when it reuses another plan.
func (s *Store) CreateOrReuseDefaultPlan(ctx context.Context, p Plan, use TokenUse, e Entry, staleRef string, canStart bool) (Plan, error) {
	return s.createPlan(ctx, p, use, e, func(tx *sqldb.Tx) (Plan, error) {
		plan, err := reusableDefaultPlan(ctx, tx, p, staleRef)
		if err == nil && plan.Ref == "" && !canStart {
			err = ErrNoPlanSlot
		}
		return plan, err
	})
}

func reusableDefaultPlan(ctx context.Context, tx *sqldb.Tx, request Plan, staleRef string) (Plan, error) {
	var ref string
	err := tx.QueryRowContext(ctx, `SELECT ref FROM plans WHERE env = ? AND stack = ? AND repo = ? AND source_ref = ?
		AND source_commit = ? AND (source_digest = ? OR status = 'planning' AND source_digest = '')
		AND (status = 'planning' OR id IS NOT NULL OR superseded_by IS NOT NULL)
		ORDER BY seq DESC LIMIT 1`, request.Env, request.Stack, request.Source.Repo, request.Source.Ref,
		request.Source.Commit, request.SourceDigest).Scan(&ref)
	if errors.Is(err, sqldb.ErrNoRows) {
		return Plan{}, nil
	}
	if err != nil {
		return Plan{}, err
	}
	p, err := readPlan(ctx, tx, ref, request.RequestedAt)
	if errors.Is(err, ErrNotFound) {
		return Plan{}, nil
	}
	if err != nil {
		return Plan{}, err
	}
	if p.Source.Repo != request.Source.Repo || p.Source.Ref != request.Source.Ref || p.Source.RefCheck != OnRef {
		return Plan{}, nil
	}
	if p.Status == Planning {
		return p, nil
	}
	if !p.Status.Live() || p.Tofu == nil || p.SourceDigest != request.SourceDigest {
		return Plan{}, nil
	}
	if newer, err := newerPlanID(ctx, tx, p, staleRef); newer != "" || err != nil {
		return Plan{}, err
	}
	if run, err := overlappingRun(ctx, tx, p.Env, p.Stack, p.ID, p.RequestedAt.UnixMilli()); run != "" || err != nil {
		return Plan{}, err
	}
	if why, err := stateVersionMoved(ctx, tx, p); why != "" || err != nil {
		return Plan{}, err
	}
	p.Ref = ref
	return p, nil
}

// DefaultPlanAt finds a plan or a plan in progress for the requested
// default branch head and stack sources.
func (s *Store) DefaultPlanAt(ctx context.Context, p Plan, head, digest string, now time.Time) (string, PlanStatus, error) {
	var id string
	var status PlanStatus
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(id, ref), status FROM plans
		WHERE repo = ? AND env = ? AND stack = ? AND source_ref = ? AND source_ref_check = 'on-ref' AND source_commit = ?
		AND (status = 'planning' OR source_digest = ? AND (status = 'no-changes'
			OR status IN ('pending', 'approved') AND expires_at > ? AND (superseded_by IS NULL OR superseded_by = id)))
		ORDER BY seq DESC LIMIT 1`,
		p.Source.Repo, p.Env, p.Stack, p.Source.Ref, head, digest, now.UnixMilli()).Scan(&id, &status)
	if errors.Is(err, sqldb.ErrNoRows) {
		return "", "", nil
	}
	return id, status, err
}

// ClaimReadyNotification records the first ready notification for an
// ready plan's stack, environment, commit, and source digest.
func (s *Store) ClaimReadyNotification(ctx context.Context, id, ref string, now time.Time) (bool, error) {
	var claimed bool
	err := s.db.Write(ctx, func(tx *sqldb.Tx) error {
		p, err := lockPlan(ctx, tx, id, now)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if !p.Status.Live() || p.Tofu == nil || p.SupersededBy != "" && p.SupersededBy != p.ID {
			return nil
		}
		newer, err := newerPlanID(ctx, tx, p, ref)
		if err != nil || newer != "" {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO ready_notification_sources (env, stack, repo, source_commit, source_digest)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, p.Env, p.Stack, p.Source.Repo, p.Source.Commit, p.SourceDigest)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		claimed = n != 0
		return err
	})
	return claimed, err
}

// RepeatedDefaultPlanFailure reports whether the plan ref is a default
// branch planner's retry of a stack@env at a commit whose earlier planner
// plan already failed or was refused, so a retry does not alert again.
func (s *Store) RepeatedDefaultPlanFailure(ctx context.Context, ref string) (bool, error) {
	var repeated bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM plans p JOIN plans q ON q.repo = p.repo AND q.env = p.env
		AND q.stack = p.stack AND q.source_commit = p.source_commit AND q.seq < p.seq
		WHERE p.ref = ? AND p.author_person = ? AND q.author_person = ? AND q.status IN ('failed', 'refused'))`,
		ref, DefaultPlanPerson, DefaultPlanPerson).Scan(&repeated)
	return repeated, err
}
