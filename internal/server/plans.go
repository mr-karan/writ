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
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/notify"
)

// MaxWait bounds ?wait= on GET /v1/plans/{id}.
const MaxWait = 120 * time.Second

var (
	planIDRE  = regexp.MustCompile(`^[0-9a-f]{32}$`)
	planRefRE = regexp.MustCompile(`^[A-Z2-7]{26}$`)
)

// createPlan is POST /v1/plans: check the request, keep a plan in status
// planning, and plan in the background. It answers 202 with the plan's
// ref; the plan's id is known when the plan ends.
func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) {
	req := reqOf(r)
	p := req.principal
	var body PlanRequest
	if err := s.readBody(r, &body); err != nil {
		s.refuseBody(w, r, FormatRemotePlan, err)
		return
	}
	if body.Format != FormatPlanRequest {
		s.refuse(w, r, FormatRemotePlan, diag.Usage, http.StatusBadRequest, "the body's format is %q, not %s", trunc(body.Format), FormatPlanRequest)
		return
	}
	if len(body.Stacks) != 1 {
		s.refuse(w, r, FormatRemotePlan, diag.Usage, http.StatusBadRequest, "a plan names exactly one stack; plans of several stacks wait for estates")
		return
	}
	stack := body.Stacks[0]
	e, ok := s.target(w, r, FormatRemotePlan, body.Env, stack)
	if !ok || !s.decide(w, r, FormatRemotePlan, authz.Plan, stack, e.Name) {
		return
	}
	env := e.Name
	if body.Source == nil {
		s.refuse(w, r, FormatRemotePlan, diag.Usage, http.StatusBadRequest, "a plan needs source, the commit to plan")
		return
	}
	in, rerr := s.planSource(r.Context(), p, body.Source, env, stack)
	if rerr != nil {
		rerr.retry(w)
		s.refuse(w, r, FormatRemotePlan, rerr.class, rerr.status, "%s", rerr.msg)
		return
	}
	onDefault := in.source.Ref == "refs/heads/"+in.repo.DefaultBranch
	if onDefault {
		ctx, cancel := context.WithTimeout(r.Context(), commitReadTimeout)
		sources, err := s.commitSources(ctx, in.repo, in.client, in.source.Commit, stack)
		cancel()
		if err == nil {
			in.sources = &sources
		}
	}
	canStart := s.claim(p.key())
	noSlot := func() {
		w.Header().Set(RetryHeader, RetrySlots)
		s.refuse(w, r, FormatRemotePlan, diag.Usage, http.StatusTooManyRequests,
			"writ serve is running %d plans for %s or %d in all; try again when one ends", s.cfg.Limits.PlansPerPrincipal, p.info.Display, s.cfg.Limits.Plans)
	}
	if !canStart && !onDefault {
		noSlot()
		return
	}
	ref := newID()
	now := s.now()
	plan := control.Plan{
		Ref: ref, Env: env, Stack: stack,
		Author: control.Principal{Issuer: p.info.Issuer, Subject: p.info.Subject, Person: p.info.Person, Display: p.info.Display, Detail: p.detail()},
		Teams:  p.teams, Origin: p.origin(body.Hints), RequestedAt: now, ConfigID: s.configID, Source: in.source,
	}
	req.entry.At, req.entry.Status, req.entry.Plan = req.start, http.StatusAccepted, ref
	req.entry.Elapsed = s.now().Sub(req.start)
	var existing control.Plan
	var err error
	if onDefault {
		if in.sources != nil {
			plan.SourceDigest = in.sources.Digest
		}
		var staleRef string
		if s.defaultBranchOnly(plan) {
			staleRef = in.source.Ref
		}
		existing, err = s.store.CreateOrReuseDefaultPlan(r.Context(), plan, p.use("plan"), req.entry, staleRef, canStart)
	} else {
		err = s.store.CreatePlan(r.Context(), plan, p.use("plan"), req.entry)
	}
	if err != nil {
		if canStart {
			s.release(p.key())
		}
		req.entry.Plan = ""
		if errors.Is(err, control.ErrNoPlanSlot) {
			noSlot()
			return
		}
		if errors.Is(err, control.ErrReplay) {
			s.authFail(w, r, FormatRemotePlan, "replay", "this token already made a plan; each CI token makes one")
			return
		}
		s.log.Error("create plan", "request", req.id, "err", err)
		s.refuse(w, r, FormatRemotePlan, diag.StateIO, http.StatusServiceUnavailable, "the control database failed; the request id is %s", req.id)
		return
	}
	req.audited = true
	if existing.Ref != "" {
		if canStart {
			s.release(p.key())
		}
		w.Header().Set("Location", "/v1/plans/"+existing.Ref)
		if s.cfg.Policy.Decide(p.teams, authz.Read, []string{stack}, env, nil).Allowed {
			var approvals []control.Approval
			if existing.ID != "" {
				byID, err := s.store.Approvals(r.Context(), []string{existing.ID})
				if err != nil {
					s.log.Error("read the reused plan's approvals", "plan", existing.Ref, "err", err)
					s.refuse(w, r, FormatRemotePlan, diag.StateIO, http.StatusServiceUnavailable, "the control database failed; the request id is %s", req.id)
					return
				}
				approvals = byID[existing.ID]
			}
			s.reply(w, http.StatusAccepted, s.remotePlan(existing, approvals, nil))
		} else {
			s.reply(w, http.StatusAccepted, RemotePlan{Format: FormatRemotePlan, OK: true, Plan: &PlanInfo{Ref: existing.Ref}, Diagnostics: []Diagnostic{}})
		}
		return
	}
	s.startPlan(plan, in, p)
	s.log.Info("plan started", "request", req.id, "plan", ref, "env", env, "stack", stack, "author", p.info.Person, "repo", in.source.Repo, "commit", in.source.Commit)
	w.Header().Set("Location", "/v1/plans/"+ref)
	plan.Status = control.Planning
	s.reply(w, http.StatusAccepted, s.remotePlan(plan, nil, nil))
}

func (s *Server) startPlan(plan control.Plan, in planInput, p *principal) {
	done := make(chan struct{})
	s.mu.Lock()
	s.done[plan.Ref] = done
	s.mu.Unlock()
	s.wg.Go(func() { s.runPlan(plan.Ref, plan.Env, plan.Stack, in, p, done) })
}

// claim counts a running plan for key, within the limits.
func (s *Server) claim(key string) bool {
	return s.claimSpare(key, 0)
}

// claimSpare claims a plan slot for key while spare slots stay free after
// it.
func (s *Server) claimSpare(key string, spare int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[key] >= s.cfg.Limits.PlansPerPrincipal || s.total+spare >= s.cfg.Limits.Plans {
		return false
	}
	s.running[key]++
	s.total++
	return true
}

func (s *Server) release(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.total--
	if s.running[key]--; s.running[key] <= 0 {
		delete(s.running, key)
	}
}

// runPlan runs one plan and records how it ended. It is the goroutine
// createPlan starts; Close waits for it.
func (s *Server) runPlan(ref, env, stack string, in planInput, p *principal, done chan struct{}) {
	defer func() {
		s.release(p.key())
		s.mu.Lock()
		delete(s.done, ref)
		s.mu.Unlock()
		close(done)
	}()
	res := control.PlanResult{Status: control.Failed}
	planCtx, cancelPlan := s.withLimit(s.ctx, "the plan", "limits.plan_timeout", s.cfg.Limits.PlanTimeout)
	defer cancelPlan()
	text, err := s.plan(planCtx, ref, env, stack, in, p)
	if te := timedOut(planCtx); te != nil && !errors.Is(err, te) {
		// A plan that ran out of time may still return a document, which
		// can read as a plan. It is not one: the plan fails.
		err = &classedError{diag.Usage, te}
	}
	if err != nil {
		s.log.Error("plan failed", "plan", ref, "err", err)
		class := diag.Internal
		if ce, ok := errors.AsType[*classedError](err); ok {
			class = ce.class
		}
		res.Document, _ = json.Marshal(refusal{Format: "writ.plan.json/v2", Diagnostics: []Diagnostic{{"error", string(class), err.Error()}}})
		res.Text = "writ: " + err.Error() + "\n"
		res.SourceDigest, res.Network = text.SourceDigest, text.Network
	} else {
		res = text
	}
	res.Merge = in.merge
	if p != defaultPlanPrincipal && in.source.Ref == "refs/heads/"+in.repo.DefaultBranch &&
		(s.cfg.planDefaultBranchOf(in.repo.Name) || s.wantsNotification(env, stack,
			notify.EventReadyToApply, notify.EventApprovalNeeded, notify.EventPlanFailed, notify.EventApplyFailed)) {
		ctx, cancel := context.WithTimeout(s.ctx, forge.CallTimeout)
		res.Merge = s.mergeOfPlan(ctx, in, stack, res.SourceDigest)
		cancel()
	}
	res.MadeAt = s.now()
	if res.ID != "" && res.Status == control.Pending {
		res.ExpiresAt = res.MadeAt.Add(s.cfg.PlanTTL)
		res.Need, res.NeedRules = s.cfg.Policy.Need(stack, env, res.Risks, res.Changes)
		res.NeedRules = oneBased(res.NeedRules)
		if res.Need == 0 {
			res.Status = control.Approved
		}
	}
	e := control.Entry{At: res.MadeAt, Request: ref, Kind: "plan-finished", Issuer: p.info.Issuer, Subject: p.info.Subject, Person: p.info.Person,
		Principal: p.info.Display, PrincipalKind: p.info.Kind, Via: p.via(), Teams: p.teams, Op: "plan", Env: env, Stacks: []string{stack},
		Plan: res.ID, Risks: res.Risks, Decision: control.NoDecision, Reason: string(res.Status), ConfigID: s.configID}
	if e.Plan == "" {
		e.Plan = ref
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.store.FinishPlan(ctx, ref, res, e); err != nil {
		s.log.Error("record the end of a plan", "plan", ref, "err", err)
		const msg = "the control database could not record the plan; the server's log has the error"
		failed := control.PlanResult{Status: control.Failed, MadeAt: res.MadeAt, SourceDigest: res.SourceDigest, Merge: res.Merge, Text: "writ: " + msg + "\n"}
		failed.Document, _ = json.Marshal(refusal{Format: "writ.plan.json/v2", Diagnostics: []Diagnostic{{"error", string(diag.StateIO), msg}}})
		e.Plan, e.Risks, e.Reason = ref, nil, string(control.Failed)
		// The first write may have spent its deadline. If this one fails
		// too, the next start's FailPlanning ends the plan.
		failCtx, cancelFail := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelFail()
		if err := s.store.FinishPlan(failCtx, ref, failed, e); err != nil {
			s.log.Error("record the failure of a plan", "plan", ref, "err", err)
		} else {
			s.notifyPlan(ref, env, stack, failed, p)
			s.postPlan(ref)
		}
		return
	}
	s.log.Info("plan saved", "plan", ref, "id", res.ID, "status", res.Status, "env", env, "stack", stack, "author", p.info.Person, "changes", res.Changes, "risks", res.Risks)
	s.notifyPlan(ref, env, stack, res, p)
	if res.Status == control.Approved && s.wantReadyNotification(env, stack) {
		s.notifyReadyPlan(res.ID)
	}
	s.postPlan(ref)
}

// plan reads the commit of the plan and plans the OpenTofu stack in it.
func (s *Server) plan(ctx context.Context, ref, env, stack string, in planInput, p *principal) (control.PlanResult, error) {
	if in.sources != nil {
		return s.planTofuSources(ctx, ref, env, stack, in, *in.sources, p)
	}
	snap, err := s.commitSnapshot(ctx, in.repo, in.client, in.source.Commit)
	if err != nil {
		return control.PlanResult{}, err
	}
	return s.planTofu(ctx, ref, env, stack, in, snap, p)
}

// remotePlan is the API's document of a kept plan, with its approvals.
func (s *Server) remotePlan(p control.Plan, approvals []control.Approval, diags []Diagnostic) RemotePlan {
	ok := p.Status != control.RefusedPlan && p.Status != control.Failed
	if diags == nil {
		diags = []Diagnostic{}
	}
	doc := RemotePlan{Format: FormatRemotePlan, OK: ok, Plan: s.planInfo(p, approvals), Document: p.Document, Text: p.Text, Policy: p.Policy, Network: p.Network, Diagnostics: diags}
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

func (s *Server) planInfo(p control.Plan, approvals []control.Approval) *PlanInfo {
	var author Principal
	_ = json.Unmarshal(p.Author.Detail, &author)
	t := s.rules().Tally(p, approvals)
	info := &PlanInfo{
		Ref: p.Ref, ID: p.ID, Status: string(t.Status), Env: p.Env,
		Stacks: []PlanStack{{Stack: p.Stack, Changes: p.Changes, SourceDigest: p.SourceDigest}},
		Author: author, StartedBy: control.StartedByOf(author.Kind),
		RequestedAt: stamp(p.RequestedAt), MadeAt: stamp(p.MadeAt), ExpiresAt: stamp(p.ExpiresAt),
		Risks: orEmpty(p.Risks), TeamsThatMayApply: []string{}, Origin: p.Origin, SupersededBy: p.SupersededBy, SupersededWhy: p.SupersededWhy,
		Approvals: PlanApprovals{Need: t.Need, Rules: orEmptyInts(p.NeedRules), ApprovedBy: approvalInfos(t.Approvals), TeamsThatMayApprove: []string{}},
	}
	if info.StartedBy == StartedByWrit && p.Merge.Number > 0 {
		info.Origin = fmt.Appendf(nil, `{"merged_request":%d}`, p.Merge.Number)
	}
	if info.Origin == nil {
		info.Origin = json.RawMessage("{}")
	}
	info.Source = PlanSourceInfo{Kind: SourceSpeculative}
	if p.Source.Commit != "" {
		info.Source = PlanSourceInfo{Kind: SourceCommit, Repo: p.Source.Repo, Ref: p.Source.Ref, Commit: p.Source.Commit, RefCheck: string(p.Source.RefCheck)}
	}
	if rj := p.Rejection; rj != nil {
		info.Rejection = &RejectionInfo{Person: rj.Person, Display: rj.Display, Reason: rj.Reason}
	}
	if p.Status.Live() {
		info.TeamsThatMayApply = s.cfg.Policy.TeamsWith(authz.Apply, p.Stack, p.Env, p.Risks)
		info.Approvals.TeamsThatMayApprove = s.cfg.Policy.TeamsWith(authz.Approve, p.Stack, p.Env, nil)
	}
	return info
}

func approvalInfos(as []control.Approval) []ApprovalInfo {
	out := make([]ApprovalInfo, len(as))
	for i, a := range as {
		out[i] = ApprovalInfo{Person: a.Person, Display: a.Display, Via: a.Via, At: stamp(a.ApprovedAt)}
	}
	return out
}

func orEmptyInts(xs []int) []int {
	if xs == nil {
		return []int{}
	}
	return xs
}

// getPlan is GET /v1/plans/{id}, by id or by ref. With ?wait=DURATION it
// holds a planning plan until it ends or the wait passes.
func (s *Server) getPlan(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("id")
	if !planIDRE.MatchString(key) && !planRefRE.MatchString(key) {
		s.refuse(w, r, FormatRemotePlan, diag.Usage, http.StatusNotFound, "%q is neither a plan id nor a plan ref", trunc(key))
		return
	}
	var wait time.Duration
	if v := r.URL.Query().Get("wait"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			s.refuse(w, r, FormatRemotePlan, diag.Usage, http.StatusBadRequest, "wait must be a duration such as 60s")
			return
		}
		wait = min(d, MaxWait)
	}
	p, err := s.store.Plan(r.Context(), key, s.now())
	if errors.Is(err, control.ErrNotFound) {
		s.refuse(w, r, FormatRemotePlan, diag.Usage, http.StatusNotFound, "no plan %s", key)
		return
	}
	if err != nil {
		s.refuse(w, r, FormatRemotePlan, diag.StateIO, http.StatusServiceUnavailable, "the control database failed; the request id is %s", reqOf(r).id)
		return
	}
	reqOf(r).entry.Plan = p.Ref
	if p.ID != "" {
		reqOf(r).entry.Plan = p.ID
	}
	if !s.decide(w, r, FormatRemotePlan, authz.Read, p.Stack, p.Env) {
		return
	}
	if p.Status == control.Planning && wait > 0 {
		s.mu.Lock()
		done := s.done[p.Ref]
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
		if p, err = s.store.Plan(r.Context(), key, s.now()); err != nil {
			s.refuse(w, r, FormatRemotePlan, diag.StateIO, http.StatusServiceUnavailable, "the control database failed; the request id is %s", reqOf(r).id)
			return
		}
	}
	doc, err := s.planDoc(r.Context(), p, reqOf(r).principal)
	if err != nil {
		s.refuse(w, r, FormatRemotePlan, diag.StateIO, http.StatusServiceUnavailable, "the control database failed; the request id is %s", reqOf(r).id)
		return
	}
	s.reply(w, http.StatusOK, doc)
}

// planDoc is GET /v1/plans/{id}'s document: the plan, its approvals, its
// history, and its run.
func (s *Server) planDoc(ctx context.Context, p control.Plan, viewer *principal) (RemotePlan, error) {
	var approvals []control.Approval
	if p.ID != "" {
		got, err := s.store.Approvals(ctx, []string{p.ID})
		if err != nil {
			return RemotePlan{}, err
		}
		approvals = got[p.ID]
	}
	doc := s.remotePlan(p, approvals, nil)
	if p.Tofu != nil {
		if plan, ok := readPlanGuidance(p.Document); ok {
			doc.Text += moveText(TofuMoves(plan))
		}
	}
	if mr := mergeRequestOf(p.Origin); s.defaultBranchOnly(p) && p.Source.Repo != "" && mr > 0 {
		merged, err := s.store.MergedPlanRef(ctx, p.Source.Repo, mr, p.Stack, p.Env)
		if err != nil {
			return RemotePlan{}, err
		}
		if merged != p.ID && merged != p.Ref {
			doc.Plan.MergedPlan = merged
		}
	}
	switch p.Status {
	case control.Expired:
		doc.Plan.ApplyBlocked = "this plan expired"
	case control.Superseded:
		doc.Plan.ApplyBlocked = cmpOr(p.SupersededWhy, "this plan was superseded")
	case control.RefusedPlan:
		if policyOutcome(p.Policy) == "denied" {
			doc.Plan.ApplyBlocked = "a policy denied this plan"
		}
	}
	if p.Status.Live() {
		ref, err := s.staleRef(ctx, p)
		if err != nil {
			return RemotePlan{}, err
		}
		newer, err := s.store.NewerPlan(ctx, p, ref)
		if err != nil {
			return RemotePlan{}, err
		}
		doc.Plan.NewerPlan = newer
		if newer != "" {
			doc.Plan.ApplyBlocked = "a newer plan replaced this one"
		} else if p.ID != "" && s.defaultBranchOnly(p) {
			why, applyingRef, err := s.applyFromRefusal(ctx, p)
			if re, ok := errors.AsType[*repoError](err); ok {
				// The apply asks again, and refuses if it still cannot
				// tell; the page says why it offers no apply.
				why, err = fmt.Sprintf("writ serve could not check that this plan is of its repository's default branch: %s", re.msg), nil
			}
			if err != nil {
				return RemotePlan{}, err
			}
			if why != "" && applyingRef == "" && doc.Plan.MergedPlan != "" {
				why = "this plan was made for review. Use the merged plan to apply"
			}
			doc.Plan.ApplyBlocked = why
			p.Source.Ref = applyingRef
		}
		if p.ID != "" && doc.Plan.ApplyBlocked == "" {
			why, err := s.store.StateMoved(ctx, p)
			if err != nil {
				return RemotePlan{}, err
			}
			doc.Plan.ApplyBlocked = why
		}
		if doc.Plan.ApplyBlocked == "" && doc.Plan.Status == string(control.Approved) && viewer != nil && viewer.sessionVia == viaBrowser &&
			s.cfg.Policy.Decide(viewer.teams, authz.Apply, []string{p.Stack}, p.Env, p.Risks).Allowed {
			doc.Plan.ApplyBlocked = s.browserApplyRefusal(ctx, p, viewer, approvals)
		}
	}
	evs, err := s.store.PlanEvents(ctx, p.Ref)
	if err != nil {
		return RemotePlan{}, err
	}
	for _, ev := range evs {
		doc.Plan.History = append(doc.Plan.History, PlanEvent{At: stamp(ev.At), From: string(ev.From), To: string(ev.To), Person: ev.Person, By: ev.Display, Run: ev.Run, Reason: ev.Reason})
	}
	if p.ID != "" {
		run, err := s.store.PlanRun(ctx, p.ID)
		switch {
		case err == nil:
			doc.Plan.Run = run.ID
		case !errors.Is(err, control.ErrNotFound):
			return RemotePlan{}, err
		}
	}
	return doc, nil
}

func (s *Server) browserApplyRefusal(ctx context.Context, p control.Plan, viewer *principal, approvals []control.Approval) string {
	if p.Source.Ref != "" {
		why, err := s.refMoved(ctx, p)
		if err != nil {
			return "Writ could not verify the plan's source. " + err.Error()
		}
		if why != "" {
			return why
		}
	}
	if s.policy != nil && p.Tofu != nil {
		d, err := s.applyPolicy(ctx, p, viewer, approvals)
		if err != nil {
			return "Writ could not evaluate the apply policy"
		}
		if d.Outcome.Denies() {
			for _, r := range d.Results {
				if r.Outcome.Denies() && r.Message != "" {
					return "A policy denies this apply. " + r.Message
				}
			}
			return "A policy denies this apply"
		}
	}
	return ""
}

// StackAccess holds the grant decisions that the control UI can act on.
type StackAccess struct {
	Plan, Approve, Apply string
}

// BrowserStackAccess returns the reasons each action is unavailable to
// this session. An empty reason means the action has the required grants.
func (s *Server) BrowserStackAccess(session *Session, stack, env string, risks []string) StackAccess {
	why := func(op authz.Op, risks []string) string {
		d := s.cfg.Policy.Decide(session.Teams, op, []string{stack}, env, risks)
		if d.Allowed {
			return ""
		}
		reason := "You need a grant to " + string(op) + " " + stack + "@" + env + "."
		if op == authz.Apply && len(risks) > 0 && s.cfg.Policy.Decide(session.Teams, op, []string{stack}, env, nil).Allowed {
			reason = "You need grants for every risk class in this plan."
		}
		if teams := s.cfg.Policy.TeamsWith(op, stack, env, risks); len(teams) > 0 {
			reason += " " + strings.Join(teams, ", ") + " can " + string(op) + " " + stack + "@" + env + "."
		}
		return reason
	}
	return StackAccess{Plan: why(authz.Plan, nil), Approve: why(authz.Approve, nil), Apply: why(authz.Apply, risks)}
}

// listPlans is GET /v1/plans. It filters by environment, stack, status,
// initiator, source, and policy set.
// It lists only the plans the principal may read, of env, or of every
// environment with no env. With policy_set it lists the plans that set
// denied or warned on at the plan point, each with the set's outcome.
func (s *Server) listPlans(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := control.PlanFilter{Env: q.Get("env"), Stack: q.Get("stack"), Status: q.Get("status"), StartedBy: q.Get("started_by"), Repo: q.Get("repo"), Commit: q.Get("commit"), Rules: s.rules(), Cursor: q.Get("cursor"), Limit: 50}
	set := q.Get("policy_set")
	if q.Has("policy_set") && (set == "" || f.Status != "" || f.StartedBy != "" || q.Has("repo") || q.Has("commit") || q.Has("merge_request")) {
		s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "policy_set names a policy set and takes no status, started_by, repo, commit, or merge_request")
		return
	}
	if q.Has("commit") && !forge.IsSHA(f.Commit) {
		s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "commit must be a full commit SHA")
		return
	}
	if q.Has("merge_request") {
		n, err := strconv.ParseInt(q.Get("merge_request"), 10, 64)
		if err != nil || n < 1 {
			s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "merge_request must be a positive number")
			return
		}
		f.MergeRequest = n
	}
	switch f.StartedBy {
	case "", StartedByPerson, StartedByCI, StartedByWrit:
	case StartedByDrift:
		s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "no plan is started by drift: GET /v1/drift lists the drift checks")
		return
	default:
		s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "started_by must be person, ci, or writ, not %q", trunc(f.StartedBy))
		return
	}
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > 200 {
			s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "limit must be 1 to 200")
			return
		}
		f.Limit = n
	}
	var ok bool
	if f.Readable, ok = s.listScope(w, r, FormatRemotePlans, f.Env, f.Stack); !ok {
		return
	}
	teams := reqOf(r).principal.teams
	// The page and its cursor hold only plans the caller may read, so a
	// plan of a stack it can't read neither fills a page nor sets next.
	// Readable drops them in SQL, and Keep checks each plan again.
	f.Keep = func(env, stack string) bool {
		return s.cfg.Policy.Decide(teams, authz.Read, []string{stack}, env, nil).Allowed
	}
	var plans []control.Plan
	var outcomes map[string]string
	var next string
	var err error
	if set != "" {
		var found []control.PolicyPlan
		found, next, err = s.store.PolicyPlans(r.Context(), control.PolicyPlanFilter{Set: set, Env: f.Env, Stack: f.Stack, Limit: f.Limit, Cursor: f.Cursor, Readable: f.Readable, Keep: f.Keep}, s.now())
		outcomes = map[string]string{}
		for _, p := range found {
			plans, outcomes[p.Ref] = append(plans, p.Plan), p.Outcome
		}
	} else {
		plans, next, err = s.store.Plans(r.Context(), f, s.now())
	}
	if errors.Is(err, control.ErrBadCursor) {
		s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "%v", err)
		return
	}
	if err != nil {
		s.refuse(w, r, FormatRemotePlans, diag.StateIO, http.StatusServiceUnavailable, "the control database failed; the request id is %s", reqOf(r).id)
		return
	}
	req := reqOf(r)
	req.entry.Op, req.entry.Env, req.entry.Decision = string(authz.Read), f.Env, control.Allowed
	if f.Stack != "" {
		req.entry.Stacks = []string{f.Stack}
	}
	doc := RemotePlans{Format: FormatRemotePlans, OK: true, Plans: []PlanInfo{}, Next: next, Diagnostics: []Diagnostic{}}
	var ids []string
	for _, p := range plans {
		if p.ID != "" {
			ids = append(ids, p.ID)
		}
	}
	approvals, err := s.store.Approvals(r.Context(), ids)
	if err != nil {
		s.refuse(w, r, FormatRemotePlans, diag.StateIO, http.StatusServiceUnavailable, "the control database failed; the request id is %s", reqOf(r).id)
		return
	}
	newer, err := s.newerPlans(r.Context(), plans)
	if err != nil {
		s.refuse(w, r, FormatRemotePlans, diag.StateIO, http.StatusServiceUnavailable, "the control database failed; the request id is %s", reqOf(r).id)
		return
	}
	for _, p := range plans {
		info := s.planInfo(p, approvals[p.ID])
		info.PolicyOutcome, info.NewerPlan = outcomes[p.Ref], newer[p.Ref]
		doc.Plans = append(doc.Plans, *info)
	}
	s.reply(w, http.StatusOK, doc)
}

// newerPlans names, for each pending or approved plan of plans by its
// ref, the newer plan of its stack@env that makes it stale, as planDoc
// names it for one plan. Every list of plans carries it, so a plan reads
// the same in each.
func (s *Server) newerPlans(ctx context.Context, plans []control.Plan) (map[string]string, error) {
	live := slices.DeleteFunc(slices.Clone(plans), func(p control.Plan) bool { return !p.Status.Live() })
	refs, err := s.staleRefs(ctx, live)
	if err != nil {
		return nil, err
	}
	return s.store.NewerPlans(ctx, live, refs)
}

// listScope checks the env and stack of a list request and returns what
// the principal may read of it: of env, or of every environment writ serve
// serves when env is "". It refuses a bad env or stack and reports false.
func (s *Server) listScope(w http.ResponseWriter, r *http.Request, format, env, stack string) (*control.Readable, bool) {
	envs := []string{env}
	if env == "" {
		if err := CheckStackName(cmpOr(stack, "x")); err != nil {
			s.refuse(w, r, format, diag.Usage, http.StatusBadRequest, "%v", err)
			return nil, false
		}
		var err error
		if envs, err = s.environments(r.Context()); err != nil {
			s.dbFailed(w, r, format, err)
			return nil, false
		}
	} else if _, ok := s.target(w, r, format, env, cmpOr(stack, "x")); !ok {
		return nil, false
	}
	teams := reqOf(r).principal.teams
	out := &control.Readable{}
	for _, e := range envs {
		if stacks := s.cfg.Policy.StacksIn(teams, authz.Read, e); len(stacks) > 0 {
			out.Envs = append(out.Envs, control.ReadableEnv{Env: e, Stacks: stacks})
		}
	}
	return out, true
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
