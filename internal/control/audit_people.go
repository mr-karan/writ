package control

import (
	"context"
	"strings"
)

// AuditPerson is a distinct person seen in visible audit rows.
type AuditPerson struct {
	Person  string
	Display string
}

// AuditPeople returns distinct people whose visible audit rows match
// query by display name (case-insensitive substring) or exact person ID,
// newest first, at most limit people. Rows that keep reports false for
// are never included.
func (s *Store) AuditPeople(ctx context.Context, query string, limit int, keep func(Entry) bool) ([]AuditPerson, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	pattern := likeContains(query)
	qLower := strings.ToLower(query)
	rows, err := s.db.QueryContext(ctx, `SELECT person, principal, principal_kind, env, stacks
		FROM audit
		WHERE person <> '' AND (lower(principal) LIKE ? ESCAPE '!' OR lower(person) = ?)
		ORDER BY at DESC, id DESC LIMIT ?`, pattern, qLower, AuditScan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]int{}
	var out []AuditPerson
	for rows.Next() {
		var e Entry
		var stacks string
		if err := rows.Scan(&e.Person, &e.Principal, &e.PrincipalKind, &e.Env, &stacks); err != nil {
			return nil, err
		}
		if e.Stacks, err = unlist[string](stacks); err != nil {
			return nil, err
		}
		if keep != nil && !keep(e) {
			continue
		}
		display := auditDisplayName(e.Principal, e.PrincipalKind)
		if !strings.EqualFold(e.Person, query) && !strings.Contains(strings.ToLower(display), qLower) {
			continue
		}
		if idx, ok := seen[e.Person]; ok {
			// Prefer a non-CI display name over a CI job's parenthesized login.
			if e.PrincipalKind != CIJob && display != "" && out[idx].Display != display {
				out[idx].Display = display
			}
			continue
		}
		if len(out) >= limit {
			continue
		}
		seen[e.Person] = len(out)
		out = append(out, AuditPerson{Person: e.Person, Display: display})
	}
	return out, rows.Err()
}

func auditDisplayName(principal, kind string) string {
	if kind == CIJob {
		if i := strings.LastIndex(principal, " ("); i >= 0 && strings.HasSuffix(principal, ")") {
			return principal[i+2 : len(principal)-1]
		}
		return ""
	}
	return principal
}
