package server

import (
	"context"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
)

// AuditPersonMatch is one person matched by display name in visible audit rows.
type AuditPersonMatch struct {
	Person  string
	Display string
}

// BrowserAuditPeople finds distinct people whose visible audit rows match
// query by display name or person ID, enforcing the same per-row visibility
// rules as GET /v1/audit.
func (s *Server) BrowserAuditPeople(ctx context.Context, sess *Session, query string) ([]AuditPersonMatch, error) {
	if sess == nil {
		return nil, nil
	}
	every := s.cfg.Policy.DecideEvery(sess.Teams, authz.Admin, maxStackParts).Allowed
	people, err := s.store.AuditPeople(ctx, query, 50, func(e control.Entry) bool {
		return s.auditVisible(sess.Teams, every, e)
	})
	if err != nil {
		return nil, err
	}
	out := make([]AuditPersonMatch, len(people))
	for i, p := range people {
		out[i] = AuditPersonMatch{Person: p.Person, Display: p.Display}
	}
	return out, nil
}
