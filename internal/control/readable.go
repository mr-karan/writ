package control

import (
	"strings"

	"github.com/mr-karan/writ/internal/authz"
)

// Readable is what a caller may read of a list: the stacks of each
// environment it holds a read grant in. A list matches it in SQL, so a row
// the caller may not read is never read, takes no place in a page, and
// sets no cursor.
type Readable struct {
	Envs []ReadableEnv
}

// ReadableEnv is one environment of a Readable.
type ReadableEnv struct {
	Env string
	// Stacks are the patterns of the grants that give read in Env, as
	// authz.ParsePattern reads them. "**" is every stack.
	Stacks []string
}

// Scan bounds of a list that drops rows after SQL, such as plans whose
// status the approval rules tally. Tests lower them.
var (
	// listBatch is the fewest rows one pass of a list reads.
	listBatch = 100
	// listScan is the most rows one call of a list reads. A call that
	// reaches it answers with what it kept and a cursor past what it read,
	// so the next page goes on from there.
	listScan = 5000
)

// readableWhere is the SQL condition that a row's env and stack are ones
// r gives, with its arguments. A pattern with a character class or an
// escape, which authz.PatternRegexp does not translate, matches every
// stack of its environment here, so the caller must keep its own check
// after SQL.
func (s *Store) readableWhere(r *Readable) (string, []any) {
	if len(r.Envs) == 0 {
		return "1 = 0", nil
	}
	var envs []string
	var args []any
	for _, e := range r.Envs {
		var stacks []string
		var stackArgs []any
		every := false
		for _, p := range e.Stacks {
			if authz.ParsePattern(p) != nil {
				continue
			}
			if !strings.ContainsAny(p, `*?[\`) {
				stacks, stackArgs = append(stacks, "stack = ?"), append(stackArgs, p)
				continue
			}
			re, ok := authz.PatternRegexp(p)
			if !ok || re == "^.*$" {
				every = true
				break
			}
			stacks, stackArgs = append(stacks, s.db.Matches("stack")), append(stackArgs, re)
		}
		switch {
		case every:
			envs, args = append(envs, "env = ?"), append(args, e.Env)
		case len(stacks) > 0:
			envs = append(envs, "env = ? AND ("+strings.Join(stacks, " OR ")+")")
			args = append(append(args, e.Env), stackArgs...)
		}
	}
	if len(envs) == 0 {
		return "1 = 0", nil
	}
	return "(" + strings.Join(envs, " OR ") + ")", args
}
