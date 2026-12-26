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
)

// MaxWait bounds ?wait= on GET /v1/plans/{id} and its status.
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
	if err := s.store.CheckStateMoved(r.Context(), env, stack); err != nil {
		s.refuseStateMove(w, r, FormatRemotePlan, err)
		return
	}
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
	onDefault := onDefaultBranch(in.source, in.repo.DefaultBranch)
	skipGate := !onDefault && p.mergeRequestJob() && body.SkipMergeGate
	if skipGate {
		req.entry.Summary = "merge gate: skipped with --skip-merge-gate"
	} else if !onDefault && p.mergeRequestJob() && !s.mergeGate(w, r, &in, env, stack) {
		return
	}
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
		req.entry.Summary = "limit: concurrent plans"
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
	if skipGate {
		plan.Origin = withGateSkipped(plan.Origin)
	}
	req.entry.At, req.entry.Status, req.entry.Plan = req.start, http.StatusAccepted, ref
	req.entry.Elapsed = s.now().Sub(req.start)
	var existing control.Plan
	var err error
	if onDefault {
		if in.sources != nil {
			plan.SourceDigest = in.sources.Digest
		}
		existing, err = s.store.CreateOrReuseDefaultPlan(r.Context(), plan, p.planTokenUse(), req.entry, in.source.Ref, canStart)
	} else {
		err = s.store.CreatePlan(r.Context(), plan, p.planTokenUse(), req.entry)
	}
	if err != nil {
		if canStart {
			s.release(p.key())
		}
		req.entry.Plan = ""
		if _, ok := errors.AsType[*control.MovedStateError](err); ok {
			s.refuseStateMove(w, r, FormatRemotePlan, err)
			return
		}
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
			s.reply(w, http.StatusAccepted, s.remotePlan(existing, p.info.Person, nil))
		} else {
			s.reply(w, http.StatusAccepted, RemotePlan{Format: FormatRemotePlan, OK: true, Plan: &PlanInfo{Ref: existing.Ref}, Diagnostics: []Diagnostic{}})
		}
		return
	}
	s.startPlan(plan, in, p)
	s.log.Info("plan started", "request", req.id, "plan", ref, "env", env, "stack", stack, "author", p.info.Person, "repo", in.source.Repo, "commit", in.source.Commit)
	w.Header().Set("Location", "/v1/plans/"+ref)
	plan.Status = control.Planning
	s.reply(w, http.StatusAccepted, s.remotePlan(plan, p.info.Person, nil))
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
		s.wakePlanners()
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
		res.SourceDigest, res.Network, res.NoRefresh, res.PreviewEnv = text.SourceDigest, text.Network, text.NoRefresh, text.PreviewEnv
	} else {
		res = text
	}
	res.Merge = in.merge
	// A plan of the default branch that ran without its env's
	// provider_env, as planTofuSources decides, is a preview however it
	// ended.
	onDefault := onDefaultBranch(in.source, in.repo.DefaultBranch) && !res.Withheld()
	if p != defaultPlanPrincipal && onDefault {
		ctx, cancel := context.WithTimeout(s.ctx, forge.CallTimeout)
		res.Merge = s.mergeOfPlan(ctx, in, stack, res.SourceDigest)
		cancel()
	}
	res.MadeAt = s.now()
	if res.ID != "" && res.Status == control.Ready {
		res.ExpiresAt = res.MadeAt.Add(s.cfg.PlanTTL)
	}
	e := control.Entry{At: res.MadeAt, Request: ref, Kind: "plan-finished", Issuer: p.info.Issuer, Subject: p.info.Subject, Person: p.info.Person,
		Principal: p.info.Display, PrincipalKind: p.info.Kind, Via: p.via(), Teams: p.teams, Op: "plan", Env: env, Stacks: []string{stack},
		Plan: res.ID, Risks: res.Risks, Decision: control.NoDecision, Reason: string(res.Status), Summary: planAuditSummary(res), ConfigID: s.configID}
	if e.Plan == "" {
		e.Plan = ref
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.store.FinishPlan(ctx, ref, res, e); err != nil {
		s.log.Error("record the end of a plan", "plan", ref, "err", err)
		const msg = "the control database could not record the plan; the server's log has the error"
		failed := control.PlanResult{Status: control.Failed, MadeAt: res.MadeAt, SourceDigest: res.SourceDigest, Merge: res.Merge, NoRefresh: res.NoRefresh, PreviewEnv: res.PreviewEnv, Text: "writ: " + msg + "\n"}
		failed.Document, _ = json.Marshal(refusal{Format: "writ.plan.json/v2", Diagnostics: []Diagnostic{{"error", string(diag.StateIO), msg}}})
		e.Plan, e.Risks, e.Reason, e.Summary = ref, nil, string(control.Failed), planAuditSummary(failed)
		// The first write may have spent its deadline. If this one fails
		// too, the next start's FailPlanning ends the plan.
		failCtx, cancelFail := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelFail()
		if err := s.store.FinishPlan(failCtx, ref, failed, e); err != nil {
			s.log.Error("record the failure of a plan", "plan", ref, "err", err)
		} else {
			s.notifyPlan(ref, env, stack, failed, p, onDefault, nil)
			s.postPlan(ref)
		}
		return
	}
	s.log.Info("plan saved", "plan", ref, "id", res.ID, "status", res.Status, "env", env, "stack", stack, "author", p.info.Person, "changes", res.Changes, "risks", res.Risks)
	s.notifyPlan(ref, env, stack, res, p, onDefault, err)
	if onDefault && res.Status == control.Ready && s.wantReadyNotification(env, stack) {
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

// remotePlan is the API's document of a kept plan, with its masked output.
func (s *Server) remotePlan(p control.Plan, viewer string, diags []Diagnostic) RemotePlan {
	ok := p.Status != control.RefusedPlan && p.Status != control.Failed
	if diags == nil {
		diags = []Diagnostic{}
	}
	doc := RemotePlan{Format: FormatRemotePlan, OK: ok, Plan: s.planInfo(p, viewer), Document: p.Document, Text: p.Text, Policy: p.Policy, Network: p.Network, Diagnostics: diags}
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

func (s *Server) planInfo(p control.Plan, viewer string) *PlanInfo {
	var author Principal
	_ = json.Unmarshal(p.Author.Detail, &author)
	info := &PlanInfo{
		Ref: p.Ref, ID: p.ID, Status: string(p.Status), Env: p.Env,
		Stacks: []PlanStack{{Stack: p.Stack, Changes: p.Changes, SourceDigest: p.SourceDigest}},
		Author: author, StartedBy: control.StartedByOf(author.Kind),
		RequestedAt: stamp(p.RequestedAt), MadeAt: stamp(p.MadeAt), ExpiresAt: stamp(p.ExpiresAt),
		Risks: orEmpty(p.Risks), TeamsThatMayApply: []string{}, Origin: p.Origin, SupersededBy: p.SupersededBy, SupersededWhy: p.SupersededWhy,
		NoRefresh: p.NoRefresh, PreviewProviderEnv: p.PreviewEnv, Yours: s.planIsYours(p, viewer),
	}
	if p.Merge.Number > 0 {
		info.Merge = &PlanMergeInfo{
			Number:        p.Merge.Number,
			Title:         p.Merge.Title,
			URL:           p.Merge.URL,
			Display:       p.Merge.Display,
			AuthorDisplay: p.Merge.AuthorDisplay,
		}
		if info.StartedBy == StartedByWrit {
			info.Origin = fmt.Appendf(nil, `{"merged_request":%d}`, p.Merge.Number)
		}
	}
	if info.Origin == nil {
		info.Origin = json.RawMessage("{}")
	}
	if p.Source.Commit != "" {
		info.Source = PlanSourceInfo{Kind: SourceCommit, Repo: p.Source.Repo, Ref: p.Source.Ref, Commit: p.Source.Commit, RefCheck: string(p.Source.RefCheck)}
	}
	if p.Status.Live() {
		info.TeamsThatMayApply = s.cfg.Policy.TeamsWith(authz.Apply, p.Stack, p.Env, p.Risks)
	}
	return info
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
	p, ok := s.askedPlan(w, r, FormatRemotePlan, s.store.Plan)
	if !ok {
		return
	}
	doc, err := s.planDoc(r.Context(), p, reqOf(r).principal)
	if err != nil {
		s.dbFailed(w, r, FormatRemotePlan, err)
		return
	}
	s.reply(w, http.StatusOK, doc)
}

// getPlanStatus is GET /v1/plans/{id}/status: the two fields of getPlan's
// document that change under an open page. It takes the same keys, grant,
// and ?wait=, and names the same newer plan, from the control database
// alone: a page asks for it every few seconds, which must not cost a call
// to the Git host or a policy evaluation.
func (s *Server) getPlanStatus(w http.ResponseWriter, r *http.Request) {
	p, ok := s.askedPlan(w, r, FormatPlanStatus, s.store.PlanSummary)
	if !ok {
		return
	}
	doc := PlanStatus{Format: FormatPlanStatus, OK: true, Status: string(p.Status), Diagnostics: []Diagnostic{}}
	if p.Status.Live() {
		check, err := s.storedApplyGate(r.Context(), p, reqOf(r).principal, applyOptions{planDetails: true})
		if err != nil {
			s.dbFailed(w, r, FormatPlanStatus, err)
			return
		}
		doc.NewerPlan = check.newer
	}
	s.reply(w, http.StatusOK, doc)
}

// askedPlan is the plan a request names, by id or by ref, as read returns
// it. With ?wait=DURATION it holds a planning plan until it ends or the
// wait passes. It answers a refusal in format and reports false when the
// caller gets no plan.
func (s *Server) askedPlan(w http.ResponseWriter, r *http.Request, format string, read func(context.Context, string, time.Time) (control.Plan, error)) (control.Plan, bool) {
	key := r.PathValue("id")
	if !planIDRE.MatchString(key) && !planRefRE.MatchString(key) {
		s.refuse(w, r, format, diag.Usage, http.StatusNotFound, "%q is neither a plan id nor a plan ref", trunc(key))
		return control.Plan{}, false
	}
	var wait time.Duration
	if v := r.URL.Query().Get("wait"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			s.refuse(w, r, format, diag.Usage, http.StatusBadRequest, "wait must be a duration such as 60s")
			return control.Plan{}, false
		}
		wait = min(d, MaxWait)
	}
	p, err := read(r.Context(), key, s.now())
	if errors.Is(err, control.ErrNotFound) {
		s.refuse(w, r, format, diag.Usage, http.StatusNotFound, "no plan %s", key)
		return control.Plan{}, false
	}
	if err != nil {
		s.dbFailed(w, r, format, err)
		return control.Plan{}, false
	}
	reqOf(r).entry.Plan = p.Ref
	if p.ID != "" {
		reqOf(r).entry.Plan = p.ID
	}
	if !s.decide(w, r, format, authz.Read, p.Stack, p.Env) {
		return control.Plan{}, false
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
		// A caller that left while it waited needs no newer answer, and a
		// read under its ended context would look like a failed database.
		if r.Context().Err() != nil {
			return p, true
		}
		if p, err = read(r.Context(), key, s.now()); err != nil {
			s.dbFailed(w, r, format, err)
			return control.Plan{}, false
		}
	}
	return p, true
}

// planDoc is GET /v1/plans/{id}'s document: the plan, its
// history, and its run.
func (s *Server) planDoc(ctx context.Context, p control.Plan, viewer *principal) (RemotePlan, error) {
	var person string
	if viewer != nil {
		person = viewer.info.Person
	}
	doc := s.remotePlan(p, person, nil)
	if p.Tofu != nil {
		if plan, ok := readPlanGuidance(p.Document); ok {
			doc.Text += moveText(TofuMoves(plan))
			if p.Status == control.Ready || p.Status == control.Preview || p.Status == control.RefusedPlan {
				var err error
				if doc.Shared, err = s.sharedResources(ctx, viewer, p.Env, p.Stack, planObjects(plan)); err != nil {
					return RemotePlan{}, err
				}
			}
		}
	}
	var err error
	if doc.TofuText, doc.TofuTextNote, err = s.store.PlanTofuText(ctx, p.Ref); err != nil {
		return RemotePlan{}, err
	}
	if mr := mergeRequestOf(p.Origin); p.Source.Repo != "" && mr > 0 {
		merged, err := s.store.MergedPlanRef(ctx, p.Source.Repo, mr, p.Stack, p.Env)
		if err != nil {
			return RemotePlan{}, err
		}
		if merged != p.ID && merged != p.Ref {
			doc.Plan.MergedPlan = merged
		}
	}
	check, err := s.applyGate(ctx, p, viewer, applyOptions{planDetails: true})
	if err != nil {
		return RemotePlan{}, err
	}
	doc.Plan.ApplyVerdict = &check.ApplyVerdict
	// Older clients use apply_blocked before they check the no-op status.
	if p.Status != control.NoChanges {
		doc.Plan.ApplyBlocked = check.Text()
	}
	if p.Status.Live() {
		doc.Plan.NewerPlan = check.newer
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
			doc.Plan.Run, doc.Plan.Override = run.ID, run.Override
		case !errors.Is(err, control.ErrNotFound):
			return RemotePlan{}, err
		}
	}
	return doc, nil
}

// StackAccess holds the grant decisions that the control UI can act on.
type StackAccess struct {
	Plan string
}

// BrowserStackAccess returns the reasons each action is unavailable to
// this session. An empty reason means the action has the required grants.
func (s *Server) BrowserStackAccess(session *Session, stack, env string) StackAccess {
	why := func(op authz.Op) string {
		d := s.cfg.Policy.Decide(session.Teams, op, []string{stack}, env, nil)
		if d.Allowed {
			return ""
		}
		reason := "You need a grant to " + string(op) + " " + stack + "@" + env + "."
		if teams := s.cfg.Policy.TeamsWith(op, stack, env, nil); len(teams) > 0 {
			reason += " " + strings.Join(teams, ", ") + " can " + string(op) + " " + stack + "@" + env + "."
		}
		return reason
	}
	return StackAccess{Plan: why(authz.Plan)}
}

// listPlans is GET /v1/plans. It filters by environment, stack, status,
// initiator, source, policy set, and whether to hide the plans a newer
// plan made stale.
// It lists only the plans the principal may read, of env, or of every
// environment with no env. With policy_set it lists the plans that set
// denied or warned on at the plan point, each with the set's outcome.
func (s *Server) listPlans(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := control.PlanFilter{Env: q.Get("env"), Stack: q.Get("stack"), Status: q.Get("status"), StartedBy: q.Get("started_by"), Repo: q.Get("repo"), Commit: q.Get("commit"), Cursor: q.Get("cursor"), Limit: 50}
	switch f.Status {
	case "":
	default:
		if !slices.Contains(PlanStatuses, f.Status) {
			s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "unknown plan status %q. Use one of %s", trunc(f.Status), strings.Join(PlanStatuses, ", "))
			return
		}
	}
	if q.Has("pending") {
		s.listPendingApplies(w, r, f)
		return
	}
	set := q.Get("policy_set")
	if q.Has("policy_set") && (set == "" || f.Status != "" || f.StartedBy != "" || q.Has("repo") || q.Has("commit") || q.Has("merge_request") || q.Has("hide_stale") || q.Has("stack_contains") || q.Has("mine")) {
		s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "policy_set names a policy set and takes no status, started_by, repo, commit, merge_request, hide_stale, stack_contains, or mine")
		return
	}
	if q.Has("stack_contains") {
		sc := strings.TrimSpace(q.Get("stack_contains"))
		if len(sc) > 256 {
			s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "stack_contains is over 256 bytes")
			return
		}
		if f.Stack != "" && sc != "" {
			s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "stack and stack_contains cannot be used together")
			return
		}
		f.StackContains = sc
	}
	switch q.Get("mine") {
	case "", "false":
	case "true":
		f.Mine = s.planOwnerOf(reqOf(r).principal.info.Person)
	default:
		s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "mine must be true or false")
		return
	}
	switch q.Get("hide_stale") {
	case "", "false":
	case "true":
		f.HideStale = true
	default:
		s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "hide_stale must be true or false")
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
	newer, err := s.newerPlans(r.Context(), plans)
	if err != nil {
		s.refuse(w, r, FormatRemotePlans, diag.StateIO, http.StatusServiceUnavailable, "the control database failed; the request id is %s", reqOf(r).id)
		return
	}
	viewer := req.principal.info.Person
	for _, p := range plans {
		info := s.planInfo(p, viewer)
		info.PolicyOutcome, info.NewerPlan = outcomes[p.Ref], newer[p.Ref]
		doc.Plans = append(doc.Plans, *info)
	}
	s.reply(w, http.StatusOK, doc)
}

// listPendingApplies is GET /v1/plans?pending=true: the plans of the
// default branch that wait for a person to apply them, one for each
// stack@env the principal may read at most, of env and stack when set.
// The list has no page and no cursor.
func (s *Server) listPendingApplies(w http.ResponseWriter, r *http.Request, f control.PlanFilter) {
	q := r.URL.Query()
	if q.Get("pending") != "true" {
		s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "pending must be true")
		return
	}
	for _, key := range []string{"status", "started_by", "repo", "commit", "merge_request", "policy_set", "hide_stale", "stack_contains", "mine", "cursor", "limit"} {
		if q.Has(key) {
			s.refuse(w, r, FormatRemotePlans, diag.Usage, http.StatusBadRequest, "pending takes env and stack, not %s", key)
			return
		}
	}
	readable, ok := s.listScope(w, r, FormatRemotePlans, f.Env, f.Stack)
	if !ok {
		return
	}
	teams := reqOf(r).principal.teams
	reads := func(env, stack string) bool {
		return slices.ContainsFunc(readable.Envs, func(e control.ReadableEnv) bool { return e.Env == env }) &&
			s.cfg.Policy.Decide(teams, authz.Read, []string{stack}, env, nil).Allowed
	}
	req := reqOf(r)
	plans, err := s.pendingApplies(r.Context(), f.Env, f.Stack, req.principal.info.Person, reads)
	if err != nil {
		s.dbFailed(w, r, FormatRemotePlans, err)
		return
	}
	req.entry.Op, req.entry.Env, req.entry.Decision = string(authz.Read), f.Env, control.Allowed
	if f.Stack != "" {
		req.entry.Stacks = []string{f.Stack}
	}
	s.reply(w, http.StatusOK, RemotePlans{Format: FormatRemotePlans, OK: true, Plans: plans, Diagnostics: []Diagnostic{}})
}

// newerPlans names, for each ready plan of plans by its
// ref, the newer plan of its stack@env that makes it stale, as planDoc
// names it for one plan. Every list of plans carries it, so a plan reads
// the same in each.
func (s *Server) newerPlans(ctx context.Context, plans []control.Plan) (map[string]string, error) {
	live := slices.DeleteFunc(slices.Clone(plans), func(p control.Plan) bool { return !p.Status.Live() })
	refs := make(map[string]string, len(live))
	for _, p := range live {
		refs[p.Ref] = p.Source.Ref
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

// planByID reads a saved plan by its id for a change. A ref names a plan
// only while it plans, and it cannot apply then.
func (s *Server) planByID(w http.ResponseWriter, r *http.Request, format, id string) (control.Plan, bool) {
	if !planIDRE.MatchString(id) {
		s.refuse(w, r, format, diag.Usage, http.StatusNotFound, "%q is not a plan id, 32 hex digits", trunc(id))
		return control.Plan{}, false
	}
	p, err := s.store.Plan(r.Context(), id, s.now())
	if errors.Is(err, control.ErrNotFound) {
		if !s.driftRefusal(w, r, format, id) {
			s.refuse(w, r, format, diag.Usage, http.StatusNotFound, "no plan %s", id)
		}
		return control.Plan{}, false
	}
	if err != nil {
		s.dbFailed(w, r, format, err)
		return control.Plan{}, false
	}
	reqOf(r).entry.Plan = p.ID
	return p, true
}

func (s *Server) dbFailed(w http.ResponseWriter, r *http.Request, format string, err error) {
	s.log.Error("control database", "request", reqOf(r).id, "err", err)
	s.refuse(w, r, format, diag.StateIO, http.StatusServiceUnavailable, "the control database failed; the request id is %s", reqOf(r).id)
}
