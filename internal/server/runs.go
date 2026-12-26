package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/awsrole"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
)

// ApplyOutput is a finished apply.
type ApplyOutput struct {
	Document []byte // writ.tofu-apply/v0
	Text     string // the apply as writ apply prints it
	// Network is the run's writ.network/v1, nil when it had no egress
	// proxy.
	Network json.RawMessage
}

var runIDRE = regexp.MustCompile(`^[A-Z2-7]{26}$`)

// createRun is POST /v1/runs: check the request, begin the run in the
// control database, and apply in the background. It answers 202 with the
// run. A plan applies at most once, so a request for a plan that has a
// run answers with that run and starts none: a client that got no answer
// sends the same request again.
func (s *Server) createRun(w http.ResponseWriter, r *http.Request) {
	req := reqOf(r)
	req.entry.Op = string(authz.Apply)
	pr := req.principal
	if !pr.isPerson() {
		s.refuseVerdict(w, r, personApplyRequired())
		return
	}
	var body RunRequest
	if err := s.readBody(r, &body); err != nil {
		s.refuseBody(w, r, FormatRemoteRun, err)
		return
	}
	if body.Format != FormatRunRequest {
		s.refuse(w, r, FormatRemoteRun, diag.Usage, http.StatusBadRequest, "the body's format is %q, not %s", trunc(body.Format), FormatRunRequest)
		return
	}
	if body.Plan == "" {
		s.refuse(w, r, FormatRemoteRun, diag.Usage, http.StatusBadRequest, "a run needs plan, the id of a default-branch plan")
		return
	}
	plan, ok := s.planByID(w, r, FormatRemoteRun, body.Plan)
	if !ok || s.answeredByRun(w, r, plan) {
		return
	}
	e := &req.entry
	e.Env, e.Stacks = plan.Env, []string{plan.Stack}
	e.Plan, e.Risks = plan.ID, plan.Risks
	env, _ := s.envOf(plan.Env)
	opts := applyOptions{override: body.Override}
	check, err := s.applyGate(r.Context(), plan, pr, opts)
	if err != nil {
		s.dbFailed(w, r, FormatRemoteRun, err)
		return
	}
	if !check.Allowed() {
		// Another request may have started the plan's run while this one
		// was checking the plan.
		if s.answeredByRun(w, r, plan) {
			return
		}
		switch check.Reason {
		case ApplyExpired, ApplyStale, ApplyStateMoved:
			actor := control.Principal{Person: pr.info.Person, Display: pr.info.Display}
			if err := s.store.SettleApplyConflict(r.Context(), plan.ID, check.staleRef, actor, s.now()); err != nil {
				s.dbFailed(w, r, FormatRemoteRun, err)
				return
			}
		}
		s.refuseVerdict(w, r, check)
		return
	}
	grants := check.grants
	var decision json.RawMessage
	if check.policy.Outcome != "" {
		decision, _ = json.Marshal(check.policy)
	}
	if !s.claimApply() {
		s.refuseVerdict(w, r, blockApply(ApplyBusy, diag.Usage, http.StatusTooManyRequests, fmt.Sprintf("Writ is running %d applies", s.cfg.Limits.Applies), "Try again when one ends."))
		return
	}
	runID := newID()
	now := s.now()
	e.Run, e.Decision, e.Grants, e.At, e.Status = runID, control.Allowed, grants, req.start, http.StatusAccepted
	e.Elapsed = now.Sub(req.start)
	if check.override != "" {
		e.Reason = "override: " + check.override
	}
	s.pend(runID)
	run, err := s.store.BeginApply(r.Context(), control.ApplyRequest{
		RunID: runID, PlanID: plan.ID, Via: pr.via(), Override: check.override, Now: now,
		Actor:       control.Principal{Issuer: pr.info.Issuer, Subject: pr.info.Subject, Person: pr.info.Person, Display: pr.info.Display, Detail: pr.detail()},
		Audit:       *e,
		RoleSession: s.roleSessionOf(plan.Env, plan.Stack, runID, pr),
		Owner:       s.boot, Commit: s.applyCommit, Policy: decision, StaleRef: check.staleRef,
	})
	work := func() { s.work(run, plan, env, pr) }
	switch {
	case errors.Is(err, control.ErrCommitUnknown):
		if !s.startCommitted(w, r, run) {
			return
		}
	case err != nil:
		s.releaseApply()
		s.unpend(runID)
		if !s.answeredByRun(w, r, plan) {
			s.refuseApply(w, r, plan, err)
		}
		return
	}
	req.audited = true
	work()
	attrs := []any{"request", req.id, "run", runID, "plan", plan.ID, "env", plan.Env, "stack", plan.Stack, "actor", pr.info.Person}
	if check.override != "" {
		s.log.Warn("apply started with an override", append(attrs, "reason", check.override)...)
	} else {
		s.log.Info("apply started", attrs...)
	}
	w.Header().Set("Location", "/v1/runs/"+runID)
	s.reply(w, http.StatusAccepted, s.remoteRun(run))
}

// answeredByRun answers a request for a plan that has a run with that
// run, and says so when another person started it. It reports whether it
// answered: false when the plan has no run. The run is shown to a
// principal who may read the stack, as GET /v1/runs/{id} shows it.
func (s *Server) answeredByRun(w http.ResponseWriter, r *http.Request, plan control.Plan) bool {
	run, err := s.store.PlanRun(r.Context(), plan.ID)
	if errors.Is(err, control.ErrNotFound) {
		return false
	}
	if err != nil {
		s.dbFailed(w, r, FormatRemoteRun, err)
		return true
	}
	req := reqOf(r)
	pr := req.principal
	e := &req.entry
	e.Run, e.Env, e.Stacks = run.ID, run.Env, []string{run.Stack}
	if d := s.cfg.Policy.Decide(pr.teams, authz.Read, []string{run.Stack}, run.Env, nil); !d.Allowed {
		s.refuse(w, r, FormatRemoteRun, diag.Denied, http.StatusForbidden, "%s may not read %s@%s: %s", pr.info.Display, run.Stack, run.Env, d.Reason)
		return true
	}
	doc := s.remoteRun(run)
	e.Decision, e.Reason = control.Allowed, "plan "+plan.ID+" already has run "+run.ID+"; no run started"
	if run.Actor.Issuer != pr.info.Issuer || run.Actor.Subject != pr.info.Subject {
		doc.Diagnostics = append(doc.Diagnostics, Diagnostic{"warning", string(diag.State),
			fmt.Sprintf("%s started run %s of plan %s at %s; this request started no run", run.Actor.Display, run.ID, plan.ID, stamp(run.StartedAt))})
	}
	w.Header().Set("Location", "/v1/runs/"+run.ID)
	s.reply(w, http.StatusAccepted, doc)
	return true
}

// startCommitted handles a run's start whose commit returned an error: it
// reads whether the run began, and reports whether the run goes on. When
// it did not begin, or the read fails, it gives back the apply slot and
// answers 503. A run that began and is given up is failed by the next
// sweep, and a repeat of the request answers with it.
func (s *Server) startCommitted(w http.ResponseWriter, r *http.Request, run control.Run) bool {
	req := reqOf(r)
	ctx, cancel := context.WithTimeout(s.ctx, startReadTimeout)
	got, err := s.store.GetRun(ctx, run.ID)
	cancel()
	if err == nil && got.Status == control.RunApplying {
		s.log.Warn("the commit of a run's start returned an error, and the run began", "request", req.id, "run", run.ID)
		return true
	}
	s.releaseApply()
	s.unpend(run.ID)
	if errors.Is(err, control.ErrNotFound) {
		s.log.Error("the commit of a run's start failed, and no run began", "request", req.id, "run", run.ID)
		s.refuse(w, r, FormatRemoteRun, diag.StateIO, http.StatusServiceUnavailable, "the control database failed as run %s began, and no run started: run the command again; the request id is %s",
			run.ID, req.id)
		return false
	}
	s.log.Error("the commit of a run's start returned an error, and writ serve could not read whether the run began", "request", req.id, "run", run.ID, "err", err)
	s.refuse(w, r, FormatRemoteRun, diag.StateIO, http.StatusServiceUnavailable, "the control database failed as run %s began, and writ serve cannot tell whether it started: run the command again, which answers with the run if it started; the request id is %s",
		run.ID, req.id)
	return false
}

// startReadTimeout bounds the read of whether a run began after the
// commit of its start returned an error.
const startReadTimeout = 5 * time.Second

// refuseApply answers a BeginApply that did not begin.
func (s *Server) refuseApply(w http.ResponseWriter, r *http.Request, p control.Plan, err error) {
	var stale *control.StaleError
	var na *control.NotApplicableError
	var moved *control.MovedStateError
	switch {
	case errors.As(err, &moved):
		s.refuseVerdict(w, r, movedStateVerdict(moved))
	case errors.As(err, &stale) && stale.Status == control.Expired:
		p.Status = stale.Status
		s.refuseVerdict(w, r, planStatusVerdict(p))
	case errors.As(err, &stale):
		s.refuseVerdict(w, r, conflictVerdict(p, stale.Conflict))
	case errors.As(err, &na):
		p.Status = na.Status
		s.refuseVerdict(w, r, planStatusVerdict(p))
	case errors.Is(err, control.ErrBusy):
		s.refuseVerdict(w, r, blockApply(ApplyBusy, diag.State, http.StatusConflict, "Another run is applying to "+p.Stack+"@"+p.Env, "Try again when it ends."))
	default:
		s.dbFailed(w, r, FormatRemoteRun, err)
	}
}

// claimApply counts a running apply, within limits.applies.
func (s *Server) claimApply() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.applies >= s.cfg.Limits.Applies {
		return false
	}
	s.applies++
	return true
}

func (s *Server) releaseApply() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.applies--
}

// roleSessionOf is the role session name a run's providers get, "" when
// the stack in the environment has no apply role.
func (s *Server) roleSessionOf(env, stack, run string, p *principal) string {
	e, ok := s.cfg.Envs[env]
	if !ok || e.roleFor(stack, applyRole) == "" {
		return ""
	}
	return awsrole.SessionName(p.sessionName(), run)
}

// work starts the apply of a run that began, in the background.
func (s *Server) work(run control.Run, plan control.Plan, env Env, p *principal) {
	done := make(chan struct{})
	s.mu.Lock()
	s.runDone[run.ID] = done
	s.runLogs[run.ID] = newRunLog()
	delete(s.pending, run.ID)
	s.mu.Unlock()
	s.postRunStarted(run, plan)
	s.wg.Go(func() { s.runApply(run, plan, env, p, done) })
}

// runApply applies one run's saved plan and records how it ended. It is
// the goroutine createRun starts; Close waits for it. The end of
// s.applyCtx, or limits.apply_timeout, interrupts OpenTofu, which starts
// no more changes and writes the state it reached.
func (s *Server) runApply(run control.Run, plan control.Plan, env Env, p *principal, done chan struct{}) {
	defer func() {
		s.releaseApply()
		// The run's document, stored by now, keeps its log from here on.
		s.mu.Lock()
		delete(s.runDone, run.ID)
		delete(s.runLogs, run.ID)
		s.mu.Unlock()
		close(done)
	}()
	res := control.RunResult{Status: control.RunFailed}
	applyCtx, cancelApply := s.withLimit(s.applyCtx, "the apply", "limits.apply_timeout", s.cfg.Limits.ApplyTimeout)
	defer cancelApply()
	out, err := s.apply(applyCtx, run, plan, env, p)
	if err != nil {
		s.log.Error("apply failed", "run", run.ID, "err", err)
		class := diag.Internal
		if ce, ok := errors.AsType[*classedError](err); ok {
			class = ce.class
		}
		res.Document, _ = json.Marshal(applyRefusal{Format: "writ.apply/v0", Status: "apply-failed", Diagnostics: []Diagnostic{{"error", string(class), err.Error()}}})
		res.Text = "writ: " + err.Error() + "\n"
	} else {
		res.Document, res.Text, res.Network = out.Document, out.Text, out.Network
		var head struct {
			OK bool `json:"ok"`
		}
		if json.Unmarshal(out.Document, &head) == nil && head.OK {
			res.Status = control.RunApplied
		}
	}
	res.EndedAt = s.now()
	e := control.Entry{At: res.EndedAt, Request: run.ID, Kind: "apply-finished", Issuer: p.info.Issuer, Subject: p.info.Subject, Person: p.info.Person,
		Principal: p.info.Display, PrincipalKind: p.info.Kind, Via: p.via(), Teams: p.teams, Op: string(authz.Apply), Env: plan.Env, Stacks: []string{plan.Stack},
		Plan: plan.ID, Run: run.ID, Risks: plan.Risks, Decision: control.NoDecision, Reason: string(res.Status), ConfigID: s.configID}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	voided, ferr := s.store.FinishRun(ctx, run.ID, res, e)
	if ferr != nil {
		s.log.Error("record the end of a run", "run", run.ID, "err", ferr)
		return
	}
	s.log.Info("apply ended", "run", run.ID, "plan", plan.ID, "status", res.Status, "elapsed", res.EndedAt.Sub(run.StartedAt).String(), "superseded", voided)
	s.wakeDefaultPlans()
	s.notifyRun(run, plan, res, p, err)
	s.postRun(run, plan, res)
}

// applyRefusal is writ.apply/v0 for an apply that could not start.
type applyRefusal struct {
	Format      string       `json:"format"`
	OK          bool         `json:"ok"`
	Applied     bool         `json:"applied"`
	Status      string       `json:"status"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// apply applies the run's saved plan, with a start bounded by
// limits.apply_start_timeout.
func (s *Server) apply(ctx context.Context, run control.Run, plan control.Plan, env Env, p *principal) (ApplyOutput, error) {
	// No change starts before the start limit, so ending there leaves
	// state as it was.
	startCtx, cancelStart := s.withLimit(ctx, "the apply's start", "limits.apply_start_timeout", s.cfg.Limits.ApplyStartTimeout)
	defer cancelStart()
	out, err := s.startApply(startCtx, ctx, run, plan, env, p)
	if te := timedOut(startCtx); te != nil && err != nil && !errors.Is(err, te) {
		err = &classedError{diag.Usage, fmt.Errorf("%w: %w", te, err)}
	} else if err != nil && errors.Is(context.Cause(ctx), errStopped) && !errors.Is(err, errStopped) {
		err = &classedError{diag.Usage, fmt.Errorf("%w: %w", errStopped, err)}
	}
	return out, err
}

// startApply prepares the apply under startCtx and runs the saved plan
// under ctx.
func (s *Server) startApply(startCtx, ctx context.Context, run control.Run, plan control.Plan, env Env, p *principal) (ApplyOutput, error) {
	if plan.Tofu == nil {
		return ApplyOutput{}, &classedError{diag.Usage, fmt.Errorf("plan %s has no saved OpenTofu plan: plan the stack again", plan.ID)}
	}
	return s.applyTofu(startCtx, ctx, run, plan, p)
}

// remoteRun is writ.remote-run/v0 of a run.
func (s *Server) remoteRun(run control.Run) RemoteRun {
	doc := RemoteRun{Format: FormatRemoteRun, OK: run.Status != control.RunFailed, Document: run.Document, Text: run.Text, Policy: run.Policy, Network: run.Network, Diagnostics: []Diagnostic{}, Run: runInfo(run)}
	if doc.Document == nil {
		doc.Document = json.RawMessage("null")
	}
	if doc.Policy == nil {
		doc.Policy = json.RawMessage("null")
	}
	if doc.Network == nil {
		doc.Network = json.RawMessage("null")
	}
	return doc
}

func runInfo(run control.Run) *RunInfo {
	var actor Principal
	_ = json.Unmarshal(run.Actor.Detail, &actor)
	return &RunInfo{ID: run.ID, Plan: run.PlanID, Status: string(run.Status), Env: run.Env, Stack: run.Stack, Actor: actor,
		Override: run.Override, NamedBy: string(run.NamedBy), MergedCommit: run.MergedCommit,
		RoleSession: run.RoleSession, StartedAt: stamp(run.StartedAt), EndedAt: stamp(run.EndedAt)}
}

// listRuns is GET /v1/applies: the runs writ serve started in an
// environment, or in every environment with no env, or of one stack
// there, newest first, only those of the stacks the principal may read.
func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := control.RunFilter{Env: q.Get("env"), Stack: q.Get("stack"), Status: q.Get("status"), Cursor: q.Get("cursor"), Limit: 50}
	if q.Has("stack_contains") {
		sc := strings.TrimSpace(q.Get("stack_contains"))
		if len(sc) > 256 {
			s.refuse(w, r, FormatRemoteRuns, diag.Usage, http.StatusBadRequest, "stack_contains is over 256 bytes")
			return
		}
		if f.Stack != "" && sc != "" {
			s.refuse(w, r, FormatRemoteRuns, diag.Usage, http.StatusBadRequest, "stack and stack_contains cannot be used together")
			return
		}
		f.StackContains = sc
	}
	if f.Status != "" && !slices.Contains(RunStatuses, f.Status) {
		s.refuse(w, r, FormatRemoteRuns, diag.Usage, http.StatusBadRequest, "unknown run status %q. Use one of %s", trunc(f.Status), strings.Join(RunStatuses, ", "))
		return
	}
	var mine bool
	switch q.Get("mine") {
	case "", "false":
	case "true":
		mine = true
	default:
		s.refuse(w, r, FormatRemoteRuns, diag.Usage, http.StatusBadRequest, "mine must be true or false")
		return
	}
	switch q.Get("override") {
	case "", "false":
	case "true":
		f.Override = true
	default:
		s.refuse(w, r, FormatRemoteRuns, diag.Usage, http.StatusBadRequest, "override must be true or false")
		return
	}
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > 200 {
			s.refuse(w, r, FormatRemoteRuns, diag.Usage, http.StatusBadRequest, "limit must be 1 to 200")
			return
		}
		f.Limit = n
	}
	readable, ok := s.listScope(w, r, FormatRemoteRuns, f.Env, f.Stack)
	if !ok {
		return
	}
	req := reqOf(r)
	var runs []control.ListedRun
	var next string
	var err error
	if mine && req.principal.info.Person == "" {
		// A caller with no person ID started no run; still validate cursor if given.
		if f.Cursor != "" {
			if _, _, cerr := s.store.Runs(r.Context(), control.RunFilter{Cursor: f.Cursor, Limit: 1, Readable: &control.Readable{}}); errors.Is(cerr, control.ErrBadCursor) {
				s.refuse(w, r, FormatRemoteRuns, diag.Usage, http.StatusBadRequest, "%v", cerr)
				return
			}
		}
	} else {
		if mine {
			f.ActorPerson = req.principal.info.Person
		}
		f.Readable, f.Keep = readable, s.readable(req.principal)
		runs, next, err = s.store.Runs(r.Context(), f)
		if errors.Is(err, control.ErrBadCursor) {
			s.refuse(w, r, FormatRemoteRuns, diag.Usage, http.StatusBadRequest, "%v", err)
			return
		}
		if err != nil {
			s.dbFailed(w, r, FormatRemoteRuns, err)
			return
		}
	}
	req.entry.Op, req.entry.Env, req.entry.Decision = string(authz.Read), f.Env, control.Allowed
	if f.Stack != "" {
		req.entry.Stacks = []string{f.Stack}
	}
	doc := RemoteRuns{Format: FormatRemoteRuns, OK: true, Runs: []RunInfo{}, More: next != "", Next: next, Diagnostics: []Diagnostic{}}
	for _, run := range runs {
		info := runInfo(run.Run)
		info.Sources = run.Sources
		doc.Runs = append(doc.Runs, *info)
	}
	s.reply(w, http.StatusOK, doc)
}

// readable is the rule every list of runs keeps runs by: only those of a
// stack@env p may read.
func (s *Server) readable(p *principal) func(control.Run) bool {
	return func(run control.Run) bool {
		return s.cfg.Policy.Decide(p.teams, authz.Read, []string{run.Stack}, run.Env, nil).Allowed
	}
}

// getRun is GET /v1/runs/{id}. With ?wait=DURATION it holds a running
// run until it ends or the wait passes.
func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !runIDRE.MatchString(id) {
		s.refuse(w, r, FormatRemoteRun, diag.Usage, http.StatusNotFound, "%q is not a run id", trunc(id))
		return
	}
	var wait time.Duration
	if v := r.URL.Query().Get("wait"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			s.refuse(w, r, FormatRemoteRun, diag.Usage, http.StatusBadRequest, "wait must be a duration such as 60s")
			return
		}
		wait = min(d, MaxWait)
	}
	run, err := s.store.GetRun(r.Context(), id)
	if errors.Is(err, control.ErrNotFound) {
		s.refuse(w, r, FormatRemoteRun, diag.Usage, http.StatusNotFound, "no run %s", id)
		return
	}
	if err != nil {
		s.dbFailed(w, r, FormatRemoteRun, err)
		return
	}
	reqOf(r).entry.Run, reqOf(r).entry.Plan = run.ID, run.PlanID
	if !s.decide(w, r, FormatRemoteRun, authz.Read, run.Stack, run.Env) {
		return
	}
	if run.Status == control.RunApplying && wait > 0 {
		s.mu.Lock()
		done := s.runDone[run.ID]
		s.mu.Unlock()
		if done != nil {
			t := time.NewTimer(wait)
			select {
			case <-done:
			case <-t.C:
			case <-r.Context().Done():
			}
			t.Stop()
		}
		if run, err = s.store.GetRun(r.Context(), id); err != nil {
			s.dbFailed(w, r, FormatRemoteRun, err)
			return
		}
	}
	s.reply(w, http.StatusOK, s.remoteRun(run))
}
