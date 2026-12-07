package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/oidc"
	"github.com/mr-karan/writ/internal/policy"
)

// FormatAudit is GET /v1/audit.
const FormatAudit = "writ.audit/v0"

// AuditDoc is GET /v1/audit: a page of the audit log, only
// the rows the principal may see.
type AuditDoc struct {
	Format string     `json:"format"`
	OK     bool       `json:"ok"`
	Rows   []AuditRow `json:"rows"`
	// Next is the cursor of the following page, "" on the last.
	Next        string       `json:"next"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// AuditRow is one audit row as the API shows it, with the reason the reader may see.
type AuditRow struct {
	At            string `json:"at"`
	Request       string `json:"request"`
	ParentRequest string `json:"parent_request,omitempty"`
	Kind          string `json:"kind"`
	Method        string `json:"method"`
	Route         string `json:"route"`
	Status        int    `json:"status"`
	// Principal is the principal's display name.
	Principal     string   `json:"principal"`
	PrincipalKind string   `json:"principal_kind"`
	Person        string   `json:"person"`
	Issuer        string   `json:"issuer"`
	Subject       string   `json:"subject"`
	Via           string   `json:"via"`
	Teams         []string `json:"teams"`
	Op            string   `json:"op"`
	Env           string   `json:"env"`
	Stacks        []string `json:"stacks"`
	Plan          string   `json:"plan"`
	Run           string   `json:"run"`
	RunStatus     string   `json:"run_status,omitempty"`
	Risks         []string `json:"risks"`
	Decision      string   `json:"decision"`
	Check         string   `json:"check"`
	Reason        string   `json:"reason"`
	Summary       string   `json:"summary,omitempty"`
	// ReasonWithheld is true when the API has replaced the raw reason with the summary.
	ReasonWithheld bool  `json:"reason_withheld"`
	Grants         []int `json:"grants"`
	ElapsedMS      int64 `json:"elapsed_ms"`
}

// listAudit is GET /v1/audit?plan=&run=&env=&stack=&person=&op=&changes=&since=&until=&limit=&cursor=&order=&fold=.
// Every filter value it records on its own row is one it checked first,
// so the row quotes nothing else the request sent.
func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	bad := func(msg string) { s.refuse(w, r, FormatAudit, diag.Usage, http.StatusBadRequest, "%s", msg) }
	f := control.AuditFilter{Plan: q.Get("plan"), Run: q.Get("run"), Env: q.Get("env"), Stack: q.Get("stack"),
		Person: q.Get("person"), Op: q.Get("op"), Cursor: q.Get("cursor"), Limit: 50}
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > 200 {
			bad("limit must be 1 to 200")
			return
		}
		f.Limit = n
	}
	switch {
	case f.Stack != "" && f.Env == "":
		bad("stack needs env: a stack is named within an environment")
		return
	case f.Plan != "" && !planIDRE.MatchString(f.Plan) && !planRefRE.MatchString(f.Plan):
		bad("plan must be a plan id, 32 hex digits, or a plan ref, 26 letters A to Z and digits 2 to 7")
		return
	case f.Run != "" && !runIDRE.MatchString(f.Run):
		bad("run must be a run id, 26 letters A to Z and digits 2 to 7")
		return
	case len(f.Person) > 256:
		bad("person is over 256 bytes")
		return
	case f.Op != "" && !slices.Contains(AuditOps, f.Op):
		bad("op must be one of " + strings.Join(AuditOps, ", "))
		return
	}
	switch q.Get("changes") {
	case "", "false":
	case "true":
		if f.Op == string(authz.Read) || f.Op == "state-read" {
			bad("changes leaves out the rows of op read and state-read, so it takes neither as op")
			return
		}
		f.Changes = true
	default:
		bad("changes must be true or false")
		return
	}
	switch q.Get("order") {
	case "", "newest":
	case "oldest":
		f.OldestFirst = true
	default:
		bad("order must be newest or oldest")
		return
	}
	switch q.Get("fold") {
	case "", "false":
	case "true":
		f.FoldPlanActions = true
	default:
		bad("fold must be true or false")
		return
	}
	if f.Env != "" {
		if _, ok := s.target(w, r, FormatAudit, f.Env, cmpOr(f.Stack, "x")); !ok {
			return
		}
	}
	for _, t := range []struct {
		name string
		to   *time.Time
	}{{"since", &f.Since}, {"until", &f.Until}} {
		if v := q.Get(t.name); v != "" {
			at, err := time.Parse(time.RFC3339, v)
			if err != nil {
				bad(t.name + " must be an RFC 3339 time, such as 2026-11-19T09:30:00Z")
				return
			}
			*t.to = at
		}
	}
	if !f.Since.IsZero() && !f.Until.IsZero() && !f.Until.After(f.Since) {
		bad("until must be after since")
		return
	}
	if f.Cursor != "" {
		c, ok := s.openCursor(f.Cursor)
		if !ok {
			bad("the cursor is not one this server made since it started: read the first page again, with no cursor")
			return
		}
		f.Cursor = c
	}
	req := reqOf(r)
	teams := req.principal.teams
	every := s.cfg.Policy.DecideEvery(teams, authz.Admin, maxStackParts).Allowed
	// A filter of a stack@env the principal may not read, or of an
	// environment where it reads no stack, matches no row it may see, so
	// it reads none: a scan of hidden rows would set next, and next would
	// count them. Its own row names the stack only when the principal may
	// read it, so no read adds a row of a stack its principal may not read.
	readable := every || f.Env == "" ||
		f.Stack == "" && s.cfg.Policy.InEnv(teams, authz.Read, f.Env) ||
		f.Stack != "" && s.cfg.Policy.Decide(teams, authz.Read, []string{f.Stack}, f.Env, nil).Allowed
	var rows []control.Entry
	var next string
	if readable {
		// A hook row has no environment, so a filter of one leaves it out.
		var hooks map[string]string
		if !every && f.Env == "" {
			var err error
			if hooks, err = s.readableHookRepos(r.Context(), teams); err != nil {
				s.dbFailed(w, r, FormatAudit, err)
				return
			}
		}
		f.Keep = func(e control.Entry) bool { return s.auditVisible(teams, every, hooks, e) }
		var err error
		rows, next, err = s.store.AuditRows(r.Context(), f)
		if errors.Is(err, control.ErrBadCursor) {
			bad(err.Error())
			return
		}
		if err != nil {
			s.dbFailed(w, r, FormatAudit, err)
			return
		}
	}
	e := &req.entry
	e.Op, e.Env, e.Plan, e.Run, e.Decision = string(authz.Read), f.Env, f.Plan, f.Run, control.Allowed
	if f.Stack != "" && readable {
		e.Stacks = []string{f.Stack}
	}
	doc := AuditDoc{Format: FormatAudit, OK: true, Rows: []AuditRow{}, Next: s.sealCursor(next), Diagnostics: []Diagnostic{}}
	for _, row := range rows {
		doc.Rows = append(doc.Rows, s.auditRow(row, req.principal, every))
	}
	s.reply(w, http.StatusOK, doc)
}

// cursorSealed is the associated data of a sealed cursor.
var cursorSealed = []byte("writ audit cursor v1")

// newCursorKey makes the key that seals the cursors of GET /v1/audit:
// AES-256-GCM under 32 random bytes this process holds and never stores.
// A cursor holds the time and the id of the row its page read last, which
// can be a row its principal may not see, so it is sealed rather than
// signed: a client can neither read that time nor make a cursor of
// another. A cursor ends with the process that made it, and the server
// runs as one process on its control database.
func newCursorKey() (cipher.AEAD, error) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// sealCursor seals a cursor of control.AuditRows; "" stays "".
func (s *Server) sealCursor(c string) string {
	if c == "" {
		return ""
	}
	nonce := make([]byte, s.cursorKey.NonceSize())
	_, _ = rand.Read(nonce)
	return base64.RawURLEncoding.EncodeToString(s.cursorKey.Seal(nonce, nonce, []byte(c), cursorSealed))
}

// openCursor opens a cursor that sealCursor sealed, and reports whether
// it did.
func (s *Server) openCursor(sealed string) (string, bool) {
	b, err := base64.RawURLEncoding.DecodeString(sealed)
	n := s.cursorKey.NonceSize()
	if err != nil || len(b) < n {
		return "", false
	}
	c, err := s.cursorKey.Open(nil, b[:n], b[n:], cursorSealed)
	return string(c), err == nil
}

// auditVisible reports whether a principal in teams may see e. A row of a
// stack@env needs read on every stack it names there, and a row of an
// environment and no stack, read on some stack there, as an
// environment's other records do. A webhook delivery's row that names its
// repository needs read on some stack of that repository and the same
// project identity as the current repository in hooks. A row of no
// environment, or of every one, otherwise needs admin on every stack in
// every environment. The every decision also covers all other rows.
func (s *Server) auditVisible(teams []string, every bool, hooks map[string]string, e control.Entry) bool {
	if repo, ok := hookRepo(e); ok && !every {
		return e.HookProject != "" && hooks[repo] == e.HookProject
	}
	switch {
	case every:
		return true
	case e.Env == "" || e.Env == "*":
		return false
	case len(e.Stacks) == 0:
		return s.cfg.Policy.InEnv(teams, authz.Read, e.Env)
	}
	return s.cfg.Policy.Decide(teams, authz.Read, e.Stacks, e.Env, nil).Allowed
}

// AuditOps are the operations an audit row can record: those of the
// grants, those of the state backend's rows, which internal/tfstate
// writes, and hook, a forge's webhook delivery. GET /v1/audit takes only these, so no op filter reads the whole
// log for a value no row holds.
var AuditOps = auditOps()

func auditOps() []string {
	var ops []string
	for _, op := range authz.Ops {
		ops = append(ops, string(op))
	}
	// Older approval and rejection rows used this operation.
	return append(ops, "approve", "state-read", "state-write", "state-lock", "state-unlock", "hook")
}

func (s *Server) auditRow(e control.Entry, viewer *principal, every bool) AuditRow {
	reason, summary, withheld := e.Reason, e.Summary, false
	if e.Decision != control.Allowed && e.Decision != control.NoDecision {
		if summary == "" {
			summary = decisionSummary(e.Decision)
		}
		admin := e.Env != "" && e.Env != "*" && len(e.Stacks) != 0 &&
			(every || s.cfg.Policy.Decide(viewer.teams, authz.Admin, e.Stacks, e.Env, nil).Allowed)
		if !admin && !ownsAuditRow(viewer, e) {
			reason, withheld = summary, reason != ""
		}
		if reason == "" {
			reason = summary
		}
	}
	if e.Op == "state-write" {
		reason = stateHashRE.ReplaceAllString(reason, "")
	}
	return AuditRow{At: stamp(e.At), Request: e.Request, ParentRequest: e.ParentRequest, Kind: e.Kind, Method: e.Method, Route: e.Route, Status: e.Status,
		Principal: e.Principal, PrincipalKind: e.PrincipalKind, Person: e.Person, Issuer: e.Issuer, Subject: e.Subject, Via: e.Via,
		Teams: orEmpty(e.Teams), Op: e.Op, Env: e.Env, Stacks: orEmpty(e.Stacks), Plan: e.Plan, Run: e.Run, RunStatus: e.RunStatus, Risks: orEmpty(e.Risks),
		Decision: string(e.Decision), Check: e.Check, Reason: reason, Summary: summary, ReasonWithheld: withheld,
		Grants: orEmptyInts(e.Grants), ElapsedMS: e.Elapsed.Milliseconds()}
}

// A CI job can share the subject and person of other jobs in a pipeline.
func ownsAuditRow(viewer *principal, e control.Entry) bool {
	p := viewer.info
	if e.Issuer == "" || e.Subject == "" || e.Issuer != p.Issuer || e.Subject != p.Subject ||
		e.Person != p.Person || e.PrincipalKind != p.Kind {
		return false
	}
	if p.Kind != control.CIJob {
		return true
	}
	if viewer.tok == nil {
		return false
	}
	if viewer.tok.Kind == oidc.GitLabCI {
		return e.Via == viewer.via()
	}
	return subtle.ConstantTimeCompare([]byte(e.CITokenHash), []byte(auditTokenHash(viewer.tok))) == 1 && e.CITokenHash != ""
}

func auditTokenHash(tok *oidc.Token) string {
	// GitHub Actions proves a run ID, which all jobs in the run share.
	if tok.Kind == oidc.GitHubActions {
		return hex.EncodeToString(hashToken(tok.ID))
	}
	return ""
}

func applyGrantSummary(d authz.Decision) string {
	if slices.Contains(authz.Risks, d.MissingRisk) {
		return "no grant gives the " + d.MissingRisk + " risk"
	}
	return "no grant allows apply"
}

func planAuditSummary(res control.PlanResult) string {
	var judgment struct{ Outcome policy.Outcome }
	if len(res.Policy) > 0 && json.Unmarshal(res.Policy, &judgment) == nil {
		switch judgment.Outcome {
		case policy.Pass:
			return "policy passed"
		case policy.Warn:
			return "policy raised warnings"
		case policy.Deny:
			return "policy denied the plan"
		}
	}
	if res.Status != control.Failed && res.Status != control.RefusedPlan {
		return ""
	}
	var doc struct {
		Diagnostics []struct{ Class diag.Class }
	}
	if json.Unmarshal(res.Document, &doc) == nil && len(doc.Diagnostics) > 0 {
		class := doc.Diagnostics[0].Class
		// OpenTofu step refusals recorded usage before they had their own class.
		if class == diag.TofuError || class == diag.Usage && res.Status == control.RefusedPlan {
			return "OpenTofu could not plan"
		}
		return diagnosticSummary(class)
	}
	if res.Status == control.RefusedPlan {
		return "OpenTofu could not plan"
	}
	return diagnosticSummary(diag.Internal)
}

func decisionSummary(d control.Decision) string {
	switch d {
	case control.Denied:
		return "permission denied"
	case control.AuthFailed:
		return "sign-in could not be verified"
	case control.Errored:
		return "Writ could not complete the request"
	default:
		return "Writ refused the request"
	}
}

func diagnosticSummary(class diag.Class) string {
	switch class {
	case diag.Auth:
		return "sign-in could not be verified"
	case diag.Denied:
		return "permission denied"
	case diag.Policy:
		return "policy denied the change"
	case diag.Syntax:
		return "the configuration has a syntax error"
	case diag.Provider:
		return "a provider returned an error"
	case diag.TofuError:
		return "OpenTofu returned an error"
	case diag.SavedPlan:
		return "the saved plan cannot be used"
	case diag.State:
		return "the current state prevents this change"
	case diag.StateIO:
		return "Writ could not read or write state"
	case diag.Usage:
		return "the request could not be used"
	default:
		return "Writ could not complete the request"
	}
}

// stateHashRE is the hash in the reason of a state write's row, which
// control.Store.PutState writes.
var stateHashRE = regexp.MustCompile(`, sha256 [0-9a-f]{64}`)
