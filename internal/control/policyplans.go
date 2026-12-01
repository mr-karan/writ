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

// PolicyRuleKey identifies one rule inside one policy set.
type PolicyRuleKey struct {
	Set, Rule string
}

// policyOutcomes reads a plan point decision, as writ.policy-decision/v1
// stores it, and returns each set and each (set, rule) that denied or
// warned with its worst outcome. A decision it cannot read gives none:
// the plan's own column keeps it whole.
func policyOutcomes(decision json.RawMessage) (map[string]string, map[PolicyRuleKey]string) {
	var d struct {
		Results []struct {
			Set     string `json:"set"`
			Rule    string `json:"rule"`
			Outcome string `json:"outcome"`
		} `json:"results"`
	}
	if len(decision) == 0 || json.Unmarshal(decision, &d) != nil {
		return nil, nil
	}
	sets := map[string]string{}
	rules := map[PolicyRuleKey]string{}
	for _, r := range d.Results {
		switch r.Outcome {
		case PolicyDeny:
			sets[r.Set] = PolicyDeny
			if r.Rule != "" {
				rules[PolicyRuleKey{r.Set, r.Rule}] = PolicyDeny
			}
		case PolicyWarn:
			if sets[r.Set] == "" {
				sets[r.Set] = PolicyWarn
			}
			if r.Rule != "" {
				k := PolicyRuleKey{r.Set, r.Rule}
				if rules[k] == "" {
					rules[k] = PolicyWarn
				}
			}
		}
	}
	return sets, rules
}

// recordPlanPolicy writes the plan_policy and plan_policy_rule rows of
// plan ref from its plan point decision.
func recordPlanPolicy(ctx context.Context, tx *sqldb.Tx, ref, env, stack string, requested int64, decision json.RawMessage) error {
	sets, rules := policyOutcomes(decision)
	for _, set := range slices.Sorted(maps.Keys(sets)) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO plan_policy (plan_ref, set_name, outcome, env, stack, requested_at) VALUES (?, ?, ?, ?, ?, ?)`,
			ref, set, sets[set], env, stack, requested); err != nil {
			return err
		}
	}
	keys := slices.Collect(maps.Keys(rules))
	slices.SortFunc(keys, func(a, b PolicyRuleKey) int {
		if a.Set != b.Set {
			if a.Set < b.Set {
				return -1
			}
			return 1
		}
		if a.Rule < b.Rule {
			return -1
		}
		if a.Rule > b.Rule {
			return 1
		}
		return 0
	})
	for _, k := range keys {
		if _, err := tx.ExecContext(ctx, `INSERT INTO plan_policy_rule (plan_ref, set_name, rule_name, outcome, env, stack, requested_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			ref, k.Set, k.Rule, rules[k], env, stack, requested); err != nil {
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

// PolicyRuleHitsFilter selects readable rule hits for PolicyRuleHits.
type PolicyRuleHitsFilter struct {
	// Since is the start of the counting window (inclusive).
	Since time.Time
	// RecentLimit is how many recent hits to keep per rule. Default 5.
	RecentLimit int
	Readable    *Readable
	Keep        func(env, stack string) bool
}

// PolicyRuleHit is one plan that a policy rule denied or warned on.
type PolicyRuleHit struct {
	PlanRef     string
	PlanID      string
	Env         string
	Stack       string
	Status      PlanStatus
	Outcome     string
	RequestedAt time.Time
}

// PolicyRuleStats is the hit count within the window and recent hits of
// one rule in one policy set.
type PolicyRuleStats struct {
	Set    string
	Rule   string
	Hits   int
	Recent []PolicyRuleHit
}

// PolicyRuleHitsResult is the readable rule hit summary from PolicyRuleHits.
type PolicyRuleHitsResult struct {
	Denies int
	Warns  int
	// More is true when scanning stopped at listScan while still inside
	// the Since window, so Denies, Warns, and each rule's Hits are floors.
	More  bool
	Rules []PolicyRuleStats
}

// PolicyRuleHits aggregates per-rule hit counts since f.Since and collects
// up to f.RecentLimit recent hits per rule, newest first, holding every
// count and row to f.Readable and f.Keep.
func (s *Store) PolicyRuleHits(ctx context.Context, f PolicyRuleHitsFilter, now time.Time) (PolicyRuleHitsResult, error) {
	recentLimit := f.RecentLimit
	if recentLimit <= 0 {
		recentLimit = 5
	}
	where, args := "1 = 1", []any{}
	if f.Readable != nil {
		cond, v := s.readableWhere(f.Readable)
		where, args = cond, append(args, v...)
	}
	sinceMS := f.Since.UnixMilli()
	var res PolicyRuleHitsResult
	byKey := map[PolicyRuleKey]*PolicyRuleStats{}
	needRefs := map[string]bool{}
	type cursor struct {
		at                 int64
		ref, setName, rule string
	}
	var after *cursor
	for read := 0; ; {
		cond, condArgs := where, args
		if after != nil {
			cond = where + " AND (requested_at < ? OR requested_at = ? AND (plan_ref < ? OR plan_ref = ? AND (set_name > ? OR set_name = ? AND rule_name > ?)))"
			condArgs = append(slices.Clip(args), after.at, after.at, after.ref, after.ref, after.setName, after.setName, after.rule)
		}
		rows, err := s.db.QueryContext(ctx,
			"SELECT plan_ref, set_name, rule_name, outcome, env, stack, requested_at FROM plan_policy_rule WHERE "+cond+
				" ORDER BY requested_at DESC, plan_ref DESC, set_name ASC, rule_name ASC LIMIT ?",
			append(slices.Clip(condArgs), listBatch)...)
		if err != nil {
			return PolicyRuleHitsResult{}, err
		}
		type row struct {
			ref, setName, rule, outcome, env, stack string
			at                                      int64
		}
		var page []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.ref, &r.setName, &r.rule, &r.outcome, &r.env, &r.stack, &r.at); err != nil {
				rows.Close()
				return PolicyRuleHitsResult{}, s.db.Error(err)
			}
			page = append(page, r)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return PolicyRuleHitsResult{}, err
		}
		for _, r := range page {
			if f.Keep != nil && !f.Keep(r.env, r.stack) {
				continue
			}
			k := PolicyRuleKey{r.setName, r.rule}
			st := byKey[k]
			if st == nil {
				st = &PolicyRuleStats{Set: r.setName, Rule: r.rule}
				byKey[k] = st
			}
			if r.at >= sinceMS {
				st.Hits++
				if r.outcome == PolicyDeny {
					res.Denies++
				} else {
					res.Warns++
				}
			}
			if len(st.Recent) < recentLimit {
				st.Recent = append(st.Recent, PolicyRuleHit{
					PlanRef:     r.ref,
					Env:         r.env,
					Stack:       r.stack,
					Outcome:     r.outcome,
					RequestedAt: fromMS(r.at),
				})
				needRefs[r.ref] = true
			}
		}
		read += len(page)
		if len(page) < listBatch {
			break
		}
		last := page[len(page)-1]
		if read >= listScan {
			if last.at >= sinceMS {
				res.More = true
			}
			break
		}
		after = &cursor{at: last.at, ref: last.ref, setName: last.setName, rule: last.rule}
	}
	if len(needRefs) > 0 {
		refs := make([]any, 0, len(needRefs))
		for ref := range needRefs {
			refs = append(refs, ref)
		}
		plans, _, err := s.plansByRef(ctx, refs, "", now)
		if err != nil {
			return PolicyRuleHitsResult{}, err
		}
		byRef := make(map[string]Plan, len(plans))
		for _, p := range plans {
			byRef[p.Ref] = p
		}
		for _, st := range byKey {
			for i := range st.Recent {
				if p, ok := byRef[st.Recent[i].PlanRef]; ok {
					st.Recent[i].PlanID = p.ID
					st.Recent[i].Status = p.Status
				}
			}
		}
	}
	keys := slices.Collect(maps.Keys(byKey))
	slices.SortFunc(keys, func(a, b PolicyRuleKey) int {
		if a.Set != b.Set {
			if a.Set < b.Set {
				return -1
			}
			return 1
		}
		if a.Rule < b.Rule {
			return -1
		}
		if a.Rule > b.Rule {
			return 1
		}
		return 0
	})
	res.Rules = make([]PolicyRuleStats, 0, len(keys))
	for _, k := range keys {
		res.Rules = append(res.Rules, *byKey[k])
	}
	return res, nil
}
