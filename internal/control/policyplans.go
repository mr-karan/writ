package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/mr-karan/writ/internal/sqldb"
)

// Outcomes of a set on a plan, as plan_policy keeps them: the set's worst
// result, deny before warn. A set that only passed has no row.
const (
	PolicyDeny = "deny"
	PolicyWarn = "warn"
)

// policySetOutcomes reads a plan point decision, as writ.policy-decision/v1
// stores it, and returns each set that denied or warned with its worst
// outcome. A decision it cannot read gives none: the plan's own column
// keeps it whole.
func policySetOutcomes(decision json.RawMessage) map[string]string {
	var d struct {
		Results []struct {
			Set     string `json:"set"`
			Outcome string `json:"outcome"`
		} `json:"results"`
	}
	if len(decision) == 0 || json.Unmarshal(decision, &d) != nil {
		return nil
	}
	out := map[string]string{}
	for _, r := range d.Results {
		switch r.Outcome {
		case PolicyDeny:
			out[r.Set] = PolicyDeny
		case PolicyWarn:
			if out[r.Set] == "" {
				out[r.Set] = PolicyWarn
			}
		}
	}
	return out
}

// recordPlanPolicy writes the plan_policy rows of plan ref from its plan
// point decision.
func recordPlanPolicy(ctx context.Context, tx *sqldb.Tx, ref, env, stack string, requested int64, decision json.RawMessage) error {
	sets := policySetOutcomes(decision)
	for _, set := range slices.Sorted(maps.Keys(sets)) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO plan_policy (plan_ref, set_name, outcome, env, stack, requested_at) VALUES (?, ?, ?, ?, ?, ?)`,
			ref, set, sets[set], env, stack, requested); err != nil {
			return err
		}
	}
	return nil
}

// PolicyPlanFilter picks the plans one policy set denied or warned on.
type PolicyPlanFilter struct {
	Set   string
	Env   string
	Stack string
	Limit int
	// Cursor is the opaque value PolicyPlans returned as next.
	Cursor string
	// Readable keeps only the plans of a stack@env it gives, in SQL, and
	// Keep checks each plan again, as for Plans.
	Readable *Readable
	Keep     func(env, stack string) bool
}

// PolicyPlan is a plan and what one set did to it.
type PolicyPlan struct {
	Plan
	// Outcome is the set's worst result on the plan: PolicyDeny or
	// PolicyWarn.
	Outcome string
}

// PolicyPlans lists the plans f.Set denied or warned on at the plan point,
// newest first, from the index plan_policy_set. It reads in passes of a
// bounded number, as keptPlans does, and past listScan rows read answers
// with what it kept and a cursor past the last it read. next is "" on the
// last page.
func (s *Store) PolicyPlans(ctx context.Context, f PolicyPlanFilter, now time.Time) ([]PolicyPlan, string, error) {
	if f.Limit < 1 {
		return nil, "", errors.New("a list of plans needs a limit")
	}
	where, args := "set_name = ?", []any{f.Set}
	if f.Env != "" {
		where, args = where+" AND env = ?", append(args, f.Env)
	}
	if f.Stack != "" {
		where, args = where+" AND stack = ?", append(args, f.Stack)
	}
	if f.Readable != nil {
		cond, v := s.readableWhere(f.Readable)
		where, args = where+" AND "+cond, append(args, v...)
	}
	var after *planKey
	if f.Cursor != "" {
		at, ref, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, "", err
		}
		after = &planKey{at, ref}
	}
	batch := max(f.Limit+1, listBatch)
	var refs []any
	outcomes := map[string]string{}
	var next string
	var last planKey
	for read := 0; ; {
		cond, condArgs := where, args
		if after != nil {
			cond, condArgs = where+" AND (requested_at < ? OR requested_at = ? AND plan_ref < ?)", append(slices.Clip(args), after.at, after.at, after.ref)
		}
		rows, err := s.db.QueryContext(ctx, "SELECT plan_ref, requested_at, env, stack, outcome FROM plan_policy WHERE "+cond+
			" ORDER BY requested_at DESC, plan_ref DESC LIMIT ?", append(slices.Clip(condArgs), batch)...)
		if err != nil {
			return nil, "", err
		}
		type row struct {
			key                 planKey
			env, stack, outcome string
		}
		var page []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.key.ref, &r.key.at, &r.env, &r.stack, &r.outcome); err != nil {
				rows.Close()
				return nil, "", s.db.Error(err)
			}
			page = append(page, r)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, "", err
		}
		for _, r := range page {
			if f.Keep != nil && !f.Keep(r.env, r.stack) {
				continue
			}
			if len(refs) == f.Limit {
				next = encodeCursor(fromMS(last.at), last.ref)
				return s.policyPlansByRef(ctx, refs, outcomes, next, now)
			}
			refs, last = append(refs, r.key.ref), r.key
			outcomes[r.key.ref] = r.outcome
		}
		read += len(page)
		if len(page) < batch {
			break
		}
		end := page[len(page)-1].key
		after = &end
		if read >= listScan {
			next = encodeCursor(fromMS(end.at), end.ref)
			break
		}
	}
	return s.policyPlansByRef(ctx, refs, outcomes, next, now)
}

func (s *Store) policyPlansByRef(ctx context.Context, refs []any, outcomes map[string]string, next string, now time.Time) ([]PolicyPlan, string, error) {
	plans, next, err := s.plansByRef(ctx, refs, next, now)
	if err != nil {
		return nil, "", err
	}
	out := make([]PolicyPlan, len(plans))
	for i, p := range plans {
		out[i] = PolicyPlan{Plan: p, Outcome: outcomes[p.Ref]}
	}
	return out, next, nil
}
