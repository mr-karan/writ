package control

import (
	"context"
	"strings"
)

// MinShortIDLen is the minimum prefix length accepted by short-id lookups.
const MinShortIDLen = 8

func likePrefix(s string) string {
	r := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	return r.Replace(s) + "%"
}

// PlanByPrefix resolves a plan id or ref prefix of at least MinShortIDLen
// characters to its canonical key (id when set, else ref) when exactly one
// plan accepted by keep starts with prefix. It returns ("", false, nil) when
// zero, unreadable, or two or more readable plans match.
func (s *Store) PlanByPrefix(ctx context.Context, prefix string, keep func(env, stack string) bool) (string, bool, error) {
	if len(prefix) < MinShortIDLen {
		return "", false, nil
	}
	pat := likePrefix(prefix)
	rows, err := s.db.QueryContext(ctx,
		`SELECT ref, COALESCE(id, ''), env, stack FROM plans
		 WHERE (id IS NOT NULL AND id LIKE ? ESCAPE '!') OR ref LIKE ? ESCAPE '!'`,
		pat, pat)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	found := ""
	for rows.Next() {
		var ref, id, env, stack string
		if err := rows.Scan(&ref, &id, &env, &stack); err != nil {
			return "", false, err
		}
		if !(id != "" && strings.HasPrefix(id, prefix)) && !strings.HasPrefix(ref, prefix) {
			continue
		}
		if keep != nil && !keep(env, stack) {
			continue
		}
		key := id
		if key == "" {
			key = ref
		}
		if found != "" && found != key {
			return "", false, nil
		}
		found = key
	}
	if err := rows.Err(); err != nil {
		return "", false, err
	}
	if found == "" {
		return "", false, nil
	}
	return found, true, nil
}

// RunByPrefix resolves a run id prefix of at least MinShortIDLen characters to
// its full run id when exactly one run accepted by keep starts with prefix.
func (s *Store) RunByPrefix(ctx context.Context, prefix string, keep func(env, stack string) bool) (string, bool, error) {
	if len(prefix) < MinShortIDLen {
		return "", false, nil
	}
	pat := likePrefix(prefix)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, env, stack FROM runs WHERE id LIKE ? ESCAPE '!'`, pat)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	found := ""
	for rows.Next() {
		var id, env, stack string
		if err := rows.Scan(&id, &env, &stack); err != nil {
			return "", false, err
		}
		if !strings.HasPrefix(id, prefix) {
			continue
		}
		if keep != nil && !keep(env, stack) {
			continue
		}
		if found != "" && found != id {
			return "", false, nil
		}
		found = id
	}
	if err := rows.Err(); err != nil {
		return "", false, err
	}
	if found == "" {
		return "", false, nil
	}
	return found, true, nil
}

// DriftByPrefix resolves a drift check ref or plan_id prefix of at least
// MinShortIDLen characters to the check's ref when exactly one drift check
// accepted by keep starts with prefix.
func (s *Store) DriftByPrefix(ctx context.Context, prefix string, keep func(env, stack string) bool) (string, bool, error) {
	if len(prefix) < MinShortIDLen {
		return "", false, nil
	}
	pat := likePrefix(prefix)
	rows, err := s.db.QueryContext(ctx,
		`SELECT ref, plan_id, env, stack FROM drift_checks
		 WHERE ref LIKE ? ESCAPE '!' OR (plan_id <> '' AND plan_id LIKE ? ESCAPE '!')`,
		pat, pat)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	found := ""
	for rows.Next() {
		var ref, planID, env, stack string
		if err := rows.Scan(&ref, &planID, &env, &stack); err != nil {
			return "", false, err
		}
		if !strings.HasPrefix(ref, prefix) && !(planID != "" && strings.HasPrefix(planID, prefix)) {
			continue
		}
		if keep != nil && !keep(env, stack) {
			continue
		}
		if found != "" && found != ref {
			return "", false, nil
		}
		found = ref
	}
	if err := rows.Err(); err != nil {
		return "", false, err
	}
	if found == "" {
		return "", false, nil
	}
	return found, true, nil
}
