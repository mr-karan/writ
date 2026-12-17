package server

import (
	"context"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
)

// MinShortIDLen is the minimum prefix length accepted by UI short-id lookups.
const MinShortIDLen = control.MinShortIDLen

// IsFullPlanKey reports whether s is a full 32-hex plan id or 26-char plan ref.
func IsFullPlanKey(s string) bool {
	return planIDRE.MatchString(s) || planRefRE.MatchString(s)
}

// IsFullRunID reports whether s is a full 26-char run id.
func IsFullRunID(s string) bool {
	return runIDRE.MatchString(s)
}

func (s *Server) browserCanRead(sess *Session) func(env, stack string) bool {
	return func(env, stack string) bool {
		return s.cfg.Policy.Decide(sess.Teams, authz.Read, []string{stack}, env, nil).Allowed
	}
}

func (s *Server) browserCanAudit(sess *Session) func(env, stack string) bool {
	every := s.cfg.Policy.DecideEvery(sess.Teams, authz.Admin, maxStackParts).Allowed
	return func(env, stack string) bool {
		return every || s.cfg.Policy.Decide(sess.Teams, authz.Read, []string{stack}, env, nil).Allowed
	}
}

// BrowserResolvePlan resolves a short plan id or ref prefix for a browser
// read route when exactly one plan the session may read starts with prefix.
func (s *Server) BrowserResolvePlan(ctx context.Context, sess *Session, prefix string) (string, bool, error) {
	if sess == nil || len(prefix) < MinShortIDLen {
		return "", false, nil
	}
	return s.store.PlanByPrefix(ctx, prefix, s.browserCanRead(sess))
}

// BrowserResolveRun resolves a short run id prefix for a browser read route
// when exactly one run the session may read starts with prefix.
func (s *Server) BrowserResolveRun(ctx context.Context, sess *Session, prefix string) (string, bool, error) {
	if sess == nil || len(prefix) < MinShortIDLen {
		return "", false, nil
	}
	return s.store.RunByPrefix(ctx, prefix, s.browserCanRead(sess))
}

// BrowserResolveDrift resolves a short drift check ref or plan id prefix for
// a browser read route when exactly one drift check the session may read
// starts with prefix.
func (s *Server) BrowserResolveDrift(ctx context.Context, sess *Session, prefix string) (string, bool, error) {
	if sess == nil || len(prefix) < MinShortIDLen {
		return "", false, nil
	}
	return s.store.DriftByPrefix(ctx, prefix, s.browserCanRead(sess))
}

// BrowserAuditResolvePlan resolves a short plan id or ref prefix for the
// browser audit log filter, enforcing audit visibility.
func (s *Server) BrowserAuditResolvePlan(ctx context.Context, sess *Session, prefix string) (string, bool, error) {
	if sess == nil || len(prefix) < MinShortIDLen {
		return "", false, nil
	}
	return s.store.PlanByPrefix(ctx, prefix, s.browserCanAudit(sess))
}

// BrowserAuditResolveRun resolves a short run id prefix for the browser
// audit log filter, enforcing audit visibility.
func (s *Server) BrowserAuditResolveRun(ctx context.Context, sess *Session, prefix string) (string, bool, error) {
	if sess == nil || len(prefix) < MinShortIDLen {
		return "", false, nil
	}
	return s.store.RunByPrefix(ctx, prefix, s.browserCanAudit(sess))
}
