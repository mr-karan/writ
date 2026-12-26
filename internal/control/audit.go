package control

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/sqldb"
)

// AuditScan is the most audit rows one call of AuditRows reads. A caller
// that may see few rows gets a short page with next set, rather than a
// read of the whole log.
const AuditScan = 5000

// AuditLimit is the rows of a page when AuditFilter.Limit is 0 or less.
const AuditLimit = 50

// AuditFilter narrows AuditRows. Empty fields match every row.
type AuditFilter struct {
	// Plan matches the rows that name the plan by its id or its ref, and
	// the rows of its run, such as the run's state writes.
	Plan string
	Run  string
	// Env matches the rows of one environment, and Stack, with it, the
	// rows that name the stack there. Stack needs Env: a row of no
	// environment has no rows in audit_stacks, so Stack alone misses it.
	Env, Stack string
	Person     string
	Op         string
	// Result narrows rows by outcome: "" for all, "done" for allowed/none,
	// "refused" for denied, auth-failed, refused, and error.
	Result string
	// Changes leaves out the reads: the rows of op read and state-read,
	// and the requests of no op, by GET or HEAD, that were allowed or
	// needed no decision, such as GET /v1/whoami, a control UI page, or
	// its static files, and the sign-ins and sign-outs that succeeded. A
	// refused request of no op and a failed sign-in stay.
	Changes bool
	// FoldPlanActions omits a UI form row when its API row matches the query.
	FoldPlanActions bool
	OldestFirst     bool
	// Since keeps rows at or after it, Until rows before it.
	Since, Until time.Time
	// Limit is the most rows of a page; 0 or less means AuditLimit.
	Limit int
	// Cursor is the opaque value AuditRows returned as next.
	Cursor string
	// Keep, when set, drops each row it reports false for before the
	// limit, so a row it drops neither takes a place nor shows in the
	// page. It sees a row before its teams, addrs, risks, and grants are
	// read.
	Keep func(Entry) bool
}

// AuditRows lists audit rows in the requested order. next is the cursor of the
// following page, "" on the last. A page holds fewer than f.Limit rows
// with next set when AuditScan rows were read before the page filled.
func (s *Store) AuditRows(ctx context.Context, f AuditFilter) (entries []Entry, next string, err error) {
	if f.Limit <= 0 {
		f.Limit = AuditLimit
	}
	where := []string{"1 = 1"}
	var args []any
	add := func(cond string, v ...any) {
		where, args = append(where, cond), append(args, v...)
	}
	if f.Plan != "" {
		keys, runOf, err := s.planKeys(ctx, f.Plan)
		if err != nil {
			return nil, "", err
		}
		cond := "plan IN (" + marks(len(keys)) + ")"
		v := make([]any, 0, len(keys)+1)
		for _, k := range keys {
			v = append(v, k)
		}
		if runOf != "" {
			cond += " OR run IN (SELECT id FROM runs WHERE plan_id = ?)"
			v = append(v, runOf)
		}
		add("("+cond+")", v...)
	}
	if f.Run != "" {
		add("run = ?", f.Run)
	}
	if f.Env != "" {
		add("env = ?", f.Env)
	}
	if f.Stack != "" {
		add("id IN (SELECT audit_id FROM audit_stacks WHERE stack = ?)", f.Stack)
	}
	if f.Person != "" {
		add("person = ?", f.Person)
	}
	if f.Op != "" {
		add("op = ?", f.Op)
	}
	switch f.Result {
	case "":
	case "done":
		add("decision IN ('allowed', 'none')")
	case "refused":
		add("decision NOT IN ('allowed', 'none')")
	}
	if f.Changes {
		add("NOT (op IN ('read', 'state-read') OR kind = 'request' AND op = '' AND method IN ('GET', 'HEAD') AND decision IN ('allowed', 'none') OR kind IN ('sign-in', 'sign-out') AND decision IN ('allowed', 'none'))")
	}
	if !f.Since.IsZero() {
		add("at >= ?", f.Since.UnixMilli())
	}
	if !f.Until.IsZero() {
		add("at < ?", f.Until.UnixMilli())
	}
	if f.FoldPlanActions {
		// Scope and filter fields must match, so a child that would be
		// filtered out or unreadable cannot hide a visible form row.
		child := `SELECT 1 FROM audit AS child
			WHERE child.parent_request <> '' AND child.parent_request = audit.request
			AND child.method = 'POST' AND child.op = audit.op
			AND child.route = '/v1/runs'
			AND child.plan = audit.plan AND child.run = audit.run
			AND child.env = audit.env AND child.stacks = audit.stacks AND child.person = audit.person
			AND child.decision = audit.decision`
		var bounds []any
		if !f.Since.IsZero() {
			child += " AND child.at >= ?"
			bounds = append(bounds, f.Since.UnixMilli())
		}
		if !f.Until.IsZero() {
			child += " AND child.at < ?"
			bounds = append(bounds, f.Until.UnixMilli())
		}
		add("(method <> 'POST' OR route <> '/ui/plans/{id}/apply' OR NOT EXISTS ("+child+"))", bounds...)
	}
	order, comparison := "DESC", "<"
	if f.OldestFirst {
		order, comparison = "ASC", ">"
	}
	if f.Cursor != "" {
		at, rest, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, "", err
		}
		id, err := strconv.ParseInt(rest, 10, 64)
		if err != nil {
			return nil, "", ErrBadCursor
		}
		add("(at "+comparison+" ? OR at = ? AND id "+comparison+" ?)", at, at, id)
	}
	scan := AuditScan
	if f.Keep == nil {
		scan = f.Limit + 1
	}
	q := `SELECT id, at, request, kind, method, route, status, remote, issuer, subject, person, principal, principal_kind, via, teams, op, env,
		stacks, plan, run, addrs, risks, decision, check_failed, reason, grants, coalesce(config_id, 0), elapsed_ms, parent_request, summary, ci_token_hash,
		CASE WHEN route = '/v1/runs' AND method = 'POST' AND status = 202 AND run <> ''
			THEN COALESCE((SELECT status FROM runs WHERE id = audit.run), '') ELSE '' END FROM audit WHERE ` +
		strings.Join(where, " AND ") + " ORDER BY at " + order + ", id " + order + " LIMIT ?"
	rows, err := s.db.QueryContext(ctx, q, append(args, scan)...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	// lastID and lastAt are of the row read last, keptID of the row the
	// page took last.
	var lastID, lastAt, keptID int64
	read := 0
	for rows.Next() {
		var e Entry
		var id, at, ms int64
		var d, teams, stacks, addrs, risks, grants string
		err := rows.Scan(&id, &at, &e.Request, &e.Kind, &e.Method, &e.Route, &e.Status, &e.Remote, &e.Issuer, &e.Subject, &e.Person, &e.Principal,
			&e.PrincipalKind, &e.Via, &teams, &e.Op, &e.Env, &stacks, &e.Plan, &e.Run, &addrs, &risks, &d, &e.Check, &e.Reason, &grants, &e.ConfigID, &ms, &e.ParentRequest, &e.Summary, &e.CITokenHash, &e.RunStatus)
		if err != nil {
			return nil, "", err
		}
		read++
		lastID, lastAt = id, at
		e.At, e.Decision, e.Elapsed = fromMS(at), Decision(d), time.Duration(ms)*time.Millisecond
		if e.Stacks, err = unlist[string](stacks); err != nil {
			return nil, "", err
		}
		if f.Keep != nil && !f.Keep(e) {
			continue
		}
		if len(entries) == f.Limit {
			return entries, encodeCursor(entries[len(entries)-1].At, strconv.FormatInt(keptID, 10)), rows.Close()
		}
		if e.Teams, err = unlist[string](teams); err != nil {
			return nil, "", err
		}
		if e.Addrs, err = unlist[string](addrs); err != nil {
			return nil, "", err
		}
		if e.Risks, err = unlist[string](risks); err != nil {
			return nil, "", err
		}
		if e.Grants, err = unlist[int](grants); err != nil {
			return nil, "", err
		}
		entries, keptID = append(entries, e), id
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	if read == scan && f.Keep != nil {
		next = encodeCursor(fromMS(lastAt), strconv.FormatInt(lastID, 10))
	}
	return entries, next, nil
}

// planKeys are the values an audit row's plan column holds for the plan
// key names, its id or its ref: both when the plan is kept, and key alone
// when it is not. runOf is the plan's id when it has one, for the rows of
// its run.
func (s *Store) planKeys(ctx context.Context, key string) (keys []string, runOf string, err error) {
	var ref string
	var id sqldb.NullString
	err = s.db.QueryRowContext(ctx, "SELECT ref, id FROM plans WHERE ref = ? OR id = ?", key, key).Scan(&ref, &id)
	switch {
	case errors.Is(err, sqldb.ErrNoRows):
		return []string{key}, "", nil
	case err != nil:
		return nil, "", err
	case id.String == "":
		return []string{ref}, "", nil
	}
	return []string{ref, id.String}, id.String, nil
}

// marks is n comma-separated placeholders.
func marks(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}
