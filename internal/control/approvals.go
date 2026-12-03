package control

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/sqldb"
)

// Approval is one person's approval of a plan.
type Approval struct {
	// ID is the approval's row, which a new approval of the same person
	// after a withdrawal does not share.
	ID      int64
	PlanID  string
	Person  string
	Display string
	Issuer  string
	Subject string
	// Via says how the person proved it: "gitlab job 9922140", "browser
	// session", "dev token".
	Via         string
	ApprovedAt  time.Time
	WithdrawnAt time.Time // zero while it counts
}

// ApprovalsDigest is the hex SHA-256 of the ids and approvers of as, in
// the order of their ids. Equal digests mean the same approvals.
func ApprovalsDigest(as []Approval) string {
	type key struct {
		ID                      int64
		Issuer, Subject, Person string
	}
	keys := make([]key, len(as))
	for i, a := range as {
		keys[i] = key{a.ID, a.Issuer, a.Subject, a.Person}
	}
	slices.SortFunc(keys, func(a, b key) int { return cmp.Compare(a.ID, b.ID) })
	b, _ := json.Marshal(keys)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Rules are the current config's approval rules. The store counts a
// plan's approvals with Tally in each place they count: an approval, a
// withdrawal, the choice of a merged plan, and the start of a run. The
// server reports a plan's status and approvals with it too.
type Rules struct {
	// Counts reports whether an approval by person counts. The server
	// counts a person of an identity its config defines. An approval kept
	// under an identity the config no longer defines may be by a person
	// who has since approved again under the identity's new name, so it
	// stops counting, and stays in the control database as history.
	Counts func(person string) bool
	// MergedBy reports whether the person merged the change a plan implements.
	MergedBy func(p Plan, person string) bool
	// Need is the approvals the current rules ask of a plan.
	Need func(Plan) int
	// Speculative is set on a dev server, which applies a speculative
	// plan, of files a client sent, that needs no approval; the server
	// takes no approval of one. A team's control plane never applies one,
	// so its status stays pending whatever its approvals.
	Speculative bool
}

// Approvable reports whether p may reach approved and apply under the
// rules: a plan of a commit always, a speculative plan only on a dev
// server.
func (r Rules) Approvable(p Plan) bool { return p.Source.Commit != "" || r.Speculative }

// Tally is what a plan's approvals give it under the current rules.
type Tally struct {
	// Approvals are the approvals that count, oldest first.
	Approvals []Approval
	// Need is the larger of what the plan's rules asked when it was made
	// and what the current rules ask.
	Need int
	// Status is the plan's status under the approvals that count. A live
	// plan is approved when it is approvable and the approvals that count
	// reach Need, and pending if not, whatever status is stored: a change
	// of config can make an approval count again, or stop counting, with
	// no write. Any other status is the stored one. Every decision to
	// apply asks this status, and the next approval, withdrawal, or run of
	// the plan settles the stored one to it.
	Status PlanStatus
}

// Enough reports whether the approvals that count reach Need.
func (t Tally) Enough() bool { return len(t.Approvals) >= t.Need }

// Tally counts approvals of p, the ones not withdrawn, under the rules.
func (r Rules) Tally(p Plan, approvals []Approval) Tally {
	t := Tally{Need: max(p.Need, r.Need(p)), Status: p.Status}
	for _, a := range approvals {
		if a.WithdrawnAt.IsZero() && r.Counts(a.Person) && (r.MergedBy == nil || !r.MergedBy(p, a.Person)) {
			t.Approvals = append(t.Approvals, a)
		}
	}
	if p.Status.Live() {
		t.Status = Pending
		if r.Approvable(p) && t.Enough() {
			t.Status = Approved
		}
	}
	return t
}

// settle moves a live plan's stored status to status, with ev's reason,
// when the two differ.
func settle(ctx context.Context, tx *sqldb.Tx, p *Plan, status PlanStatus, ev event) error {
	if !p.Status.Live() || p.Status == status {
		return nil
	}
	if err := move(ctx, tx, p.Ref, p.Status, status, ev); err != nil {
		return err
	}
	p.Status = status
	return nil
}

// ApprovalError is an approval the store refuses: the plan is not live,
// it expired, or the approver made it.
type ApprovalError struct {
	Plan   string
	Status PlanStatus
	// Self is set when the approver made the plan.
	Self bool
	Msg  string
}

func (e *ApprovalError) Error() string { return e.Msg }

// Approve records approver's approval of each plan in ids, in one
// transaction, with the token's use and the audit rows: all of them or
// none. rules count each plan's approvals. A plan whose tally is
// already approved is skipped, so a second approver's request still
// passes. Each plan's stored status moves to its tally's status. The
// author of a plan cannot approve it.
func (s *Store) Approve(ctx context.Context, approver Approval, ids []string, rules Rules, use TokenUse, es ...Entry) ([]Plan, error) {
	switch {
	case approver.Person == "":
		return nil, errors.New("an approval needs a person")
	case len(es) == 0:
		return nil, errors.New("an approval needs its audit row")
	}
	var out []Plan
	err := s.db.Write(ctx, func(tx *sqldb.Tx) error {
		if err := useToken(ctx, tx, use, es[0].At); err != nil {
			return err
		}
		now := approver.ApprovedAt
		for _, id := range ids {
			p, err := lockPlan(ctx, tx, id, now)
			if err != nil {
				return err
			}
			if why, _ := liveCheck(p); why != "" {
				return &ApprovalError{Plan: id, Status: p.Status, Msg: why}
			}
			stored, err := liveApprovals(ctx, tx, id)
			if err != nil {
				return err
			}
			t := rules.Tally(p, stored)
			ev := event{At: now, Person: approver.Person, Display: approver.Display, Reason: fmt.Sprintf("%d of %d approvals", len(t.Approvals), t.Need)}
			if t.Status == Approved {
				if err := settle(ctx, tx, &p, Approved, ev); err != nil {
					return err
				}
				out = append(out, p)
				continue
			}
			if p.Author.Person == approver.Person {
				return &ApprovalError{Plan: id, Status: p.Status, Self: true, Msg: fmt.Sprintf("%s made plan %s and cannot approve it: it needs %s from someone else", approver.Display, id, approvals(t.Need))}
			}
			if rules.MergedBy != nil && rules.MergedBy(p, approver.Person) {
				return &ApprovalError{Plan: id, Status: p.Status, Self: true, Msg: fmt.Sprintf("%s merged the change in plan %s and cannot approve it: it needs %s from someone else", approver.Display, id, approvals(t.Need))}
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO approvals (plan_id, person, display, issuer, subject, via, approved_at)
				VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
				id, approver.Person, approver.Display, approver.Issuer, approver.Subject, approver.Via, now.UnixMilli())
			if err != nil {
				return err
			}
			if added, err := res.RowsAffected(); err != nil {
				return err
			} else if added == 1 {
				stored = append(stored, approver)
			}
			t = rules.Tally(p, stored)
			ev.Reason = fmt.Sprintf("%d of %d approvals", len(t.Approvals), t.Need)
			if err := settle(ctx, tx, &p, t.Status, ev); err != nil {
				return err
			}
			out = append(out, p)
		}
		return insertAudits(ctx, tx, es)
	})
	return out, err
}

// Withdraw takes back person's approval of the plan with id. A plan that
// falls below what it needs, with its approvals counted under rules, moves
// back to pending. A plan that started applying keeps its approvals.
func (s *Store) Withdraw(ctx context.Context, id, person, display string, rules Rules, now time.Time, e Entry) (Plan, error) {
	var p Plan
	err := s.db.Write(ctx, func(tx *sqldb.Tx) error {
		var err error
		if p, err = lockPlan(ctx, tx, id, now); err != nil {
			return err
		}
		switch {
		case p.Status == Rejected:
			return &ApprovalError{Plan: id, Status: p.Status, Msg: rejectedReason(p)}
		case !p.Status.Live():
			return &ApprovalError{Plan: id, Status: p.Status, Msg: fmt.Sprintf("plan %s is %s: an approval can be withdrawn only until the plan starts applying", id, p.Status)}
		}
		res, err := tx.ExecContext(ctx, "UPDATE approvals SET withdrawn_at = ? WHERE plan_id = ? AND person = ? AND withdrawn_at IS NULL", now.UnixMilli(), id, person)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return cmpErr(err, &ApprovalError{Plan: id, Status: p.Status, Msg: fmt.Sprintf("%s has no approval of plan %s to withdraw", display, id)})
		}
		stored, err := liveApprovals(ctx, tx, id)
		if err != nil {
			return err
		}
		t := rules.Tally(p, stored)
		ev := event{At: now, Person: person, Display: display, Reason: fmt.Sprintf("approval withdrawn: %d of %d approvals", len(t.Approvals), t.Need)}
		if err := settle(ctx, tx, &p, t.Status, ev); err != nil {
			return err
		}
		return insertAudit(ctx, tx, e)
	})
	return p, err
}

// Rejection is who rejected a plan and why.
type Rejection struct {
	Person, Display string
	Reason          string
}

// MaxReason is the longest reason a rejection takes. MinOverride is the
// shortest.
const MaxReason = 500

// RejectError is a rejection the store refuses: the plan is not pending
// or approved.
type RejectError struct {
	Plan   string
	Status PlanStatus
	Msg    string
}

func (e *RejectError) Error() string { return e.Msg }

// Reject ends the plan with id as rejected by person, for reason, in one
// transaction with the token's use and the audit rows: a rejected plan is
// never approved or applied. Only a pending or approved plan is rejected;
// one that started applying is not. The caller decides who may reject.
func (s *Store) Reject(ctx context.Context, id string, by Rejection, now time.Time, use TokenUse, es ...Entry) (Plan, error) {
	switch {
	case by.Person == "":
		return Plan{}, errors.New("a rejection needs a person")
	case len(by.Reason) < MinOverride || len(by.Reason) > MaxReason:
		return Plan{}, fmt.Errorf("a rejection's reason needs %d to %d characters", MinOverride, MaxReason)
	case len(es) == 0:
		return Plan{}, errors.New("a rejection needs its audit row")
	}
	var p Plan
	err := s.db.Write(ctx, func(tx *sqldb.Tx) error {
		if err := useToken(ctx, tx, use, es[0].At); err != nil {
			return err
		}
		var err error
		if p, err = lockPlan(ctx, tx, id, now); err != nil {
			return err
		}
		switch {
		case p.Status == Rejected:
			return &RejectError{Plan: id, Status: p.Status, Msg: rejectedReason(p)}
		case !p.Status.Live():
			return &RejectError{Plan: id, Status: p.Status, Msg: fmt.Sprintf("plan %s is %s, and only a pending or approved plan can be rejected", id, p.Status)}
		}
		if err := move(ctx, tx, p.Ref, p.Status, Rejected, event{At: now, Person: by.Person, Display: by.Display, Reason: by.Reason}); err != nil {
			return err
		}
		p.Status, p.Rejection = Rejected, &by
		return insertAudits(ctx, tx, es)
	})
	if err != nil {
		return Plan{}, err
	}
	return p, nil
}

// rejectedReason is the refusal of an approval, a withdrawal, an apply,
// or a rejection of the rejected plan p.
func rejectedReason(p Plan) string {
	var by, why string
	if p.Rejection != nil {
		by, why = p.Rejection.Display, p.Rejection.Reason
	}
	return fmt.Sprintf("plan %s was rejected by %s: %s: plan again", p.ID, by, why)
}

// liveApprovals are the approvals of a plan that were not withdrawn,
// oldest first.
func liveApprovals(ctx context.Context, tx *sqldb.Tx, id string) ([]Approval, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+approvalColumns+` FROM approvals
		WHERE plan_id = ? AND withdrawn_at IS NULL ORDER BY approved_at, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Approval
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// approvalColumns are the columns scanApproval reads, in its order.
const approvalColumns = "id, plan_id, person, display, issuer, subject, via, approved_at"

func scanApproval(rows *sqldb.Rows) (Approval, error) {
	var a Approval
	var at int64
	err := rows.Scan(&a.ID, &a.PlanID, &a.Person, &a.Display, &a.Issuer, &a.Subject, &a.Via, &at)
	a.ApprovedAt = fromMS(at)
	return a, err
}

// Approvals returns the approvals not withdrawn of each plan in ids, keyed
// by plan id, in one query. Rules.Tally says which of them count.
func (s *Store) Approvals(ctx context.Context, ids []string) (map[string][]Approval, error) {
	out := map[string][]Approval{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+approvalColumns+` FROM approvals
		WHERE withdrawn_at IS NULL AND plan_id IN (?`+strings.Repeat(", ?", len(ids)-1)+`) ORDER BY approved_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		out[a.PlanID] = append(out[a.PlanID], a)
	}
	return out, rows.Err()
}
