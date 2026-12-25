package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/policy"
)

// ApplyReason is the reason a plan cannot start an apply. An empty reason
// allows an apply.
type ApplyReason string

const (
	ApplyStale             ApplyReason = "stale"
	ApplyStateMoved        ApplyReason = "state-moved"
	ApplyStackMoved        ApplyReason = "stack-moved"
	ApplyNotDefaultBranch  ApplyReason = "not-default-branch"
	ApplyPolicyDenied      ApplyReason = "policy-denied"
	ApplyPolicyError       ApplyReason = "policy-error"
	ApplyNoGrant           ApplyReason = "no-grant"
	ApplyExpired           ApplyReason = "expired"
	ApplySuperseded        ApplyReason = "superseded"
	ApplyNoChanges         ApplyReason = "no-changes"
	ApplyPlanStatus        ApplyReason = "plan-status"
	ApplyNoEnvironment     ApplyReason = "no-environment"
	ApplyNoSavedPlan       ApplyReason = "no-saved-plan"
	ApplySourceChanged     ApplyReason = "source-changed"
	ApplySourceUnavailable ApplyReason = "source-unavailable"
	ApplyPersonRequired    ApplyReason = "person-required"
	ApplyInvalidOverride   ApplyReason = "invalid-override"
	ApplyOverrideUnused    ApplyReason = "override-unused"
	ApplyBusy              ApplyReason = "busy"
)

// ApplyVerdict carries the same reason and next action to every surface.
type ApplyVerdict struct {
	Reason      ApplyReason     `json:"reason,omitempty"`
	Sentence    string          `json:"sentence,omitempty"`
	Fix         string          `json:"fix,omitempty"`
	FixPlan     string          `json:"fix_plan,omitempty"` // ID or ref of the plan linked by the control UI.
	Overridable bool            `json:"overridable,omitempty"`
	CanOverride bool            `json:"can_override,omitempty"`
	Diagnostics []Diagnostic    `json:"diagnostics,omitempty"`
	Policy      json.RawMessage `json:"policy,omitempty"`
}

func (v ApplyVerdict) Allowed() bool { return v.Reason == "" }

func (v ApplyVerdict) Text() string {
	text := strings.TrimSuffix(v.Sentence, ".") + "."
	if v.Fix == "" {
		return text
	}
	return text + " " + v.Fix
}

type applyCheck struct {
	ApplyVerdict
	class        diag.Class
	status       int
	repo         *repoError
	grants       []int
	policy       policy.Decision
	override     string
	staleRef     string
	newer        string
	auditSummary string
}

func blockApply(reason ApplyReason, class diag.Class, status int, sentence, fix string) applyCheck {
	return applyCheck{ApplyVerdict: ApplyVerdict{Reason: reason, Sentence: sentence, Fix: fix}, class: class, status: status}
}

func personApplyRequired() applyCheck {
	return blockApply(ApplyPersonRequired, diag.Denied, http.StatusForbidden, "A person applies merged plans in Writ",
		"Remove the CI apply job. Open the default-branch plan in Writ, or run writ apply --remote PLAN_ID from a signed-in session.")
}

type applyOptions struct {
	planDetails bool
	override    string
}

// A nil principal asks about the plan itself. Comments and notifications
// have no applicant whose grants or apply policy can be checked.
func (s *Server) applyGate(ctx context.Context, p control.Plan, pr *principal, opts applyOptions) (applyCheck, error) {
	check, err := s.storedApplyGate(ctx, p, pr, opts)
	if err != nil || !check.Allowed() {
		return check, err
	}
	source, err := s.applyDefaultBranch(ctx, p)
	if re, ok := errors.AsType[*repoError](err); ok {
		return sourceUnavailableVerdict(re), nil
	}
	if err != nil || !source.Allowed() {
		return source, err
	}
	// A preview says what a plan of the default branch would need, as a
	// ready plan of another ref does.
	if p.Status == control.Preview {
		return planStatusVerdict(p), nil
	}
	saved, err := s.store.HasSavedPlan(ctx, p.ID)
	if err != nil {
		return applyCheck{}, err
	}
	if !saved {
		return blockApply(ApplyNoSavedPlan, diag.SavedPlan, http.StatusConflict,
			"This plan has no saved plan", "Plan the commit again."), nil
	}
	return s.applyRequirements(ctx, p, pr, opts, check), nil
}

// storedApplyGate is the checks of applyGate that the config and the
// control database answer, which come first: they never call the Git host
// or evaluate a policy. No later check finds a newer plan. An allowed
// check says only that these passed, so applyGate alone allows an apply.
func (s *Server) storedApplyGate(ctx context.Context, p control.Plan, pr *principal, opts applyOptions) (applyCheck, error) {
	if pr != nil && !pr.isPerson() {
		return s.applyDetails(ctx, p, personApplyRequired(), opts)
	}
	var check applyCheck
	if _, ok := s.envOf(p.Env); !ok {
		return blockApply(ApplyNoEnvironment, diag.Usage, http.StatusConflict,
			"This plan's environment is no longer configured", "Ask an administrator to check the environment."), nil
	}
	if pr != nil {
		grant := s.applyGrant(p, pr)
		if !grant.Allowed() {
			return s.applyDetails(ctx, p, grant, opts)
		}
		check.grants = grant.grants
	}
	if err := s.store.CheckStateMoved(ctx, p.Env, p.Stack); err != nil {
		if moved, ok := errors.AsType[*control.MovedStateError](err); ok {
			return movedStateVerdict(moved), nil
		}
		return applyCheck{}, err
	}
	if opts.override != "" {
		switch {
		case pr == nil:
			return blockApply(ApplyInvalidOverride, diag.Denied, http.StatusForbidden, "A person must give the override reason", ""), nil
		case !control.ValidOverrideReason(opts.override):
			return blockApply(ApplyInvalidOverride, diag.Usage, http.StatusBadRequest,
				fmt.Sprintf("An override reason needs %d to %d characters", control.MinOverride, control.MaxReason), ""), nil
		}
		opts.override = strings.TrimSpace(opts.override)
	}
	if p.Status == control.NoChanges {
		if opts.override != "" {
			return unusedOverrideVerdict(), nil
		}
		c := planStatusVerdict(p)
		c.grants = check.grants
		return c, nil
	}
	if p.Status == control.Preview {
		return check, nil
	}
	if !p.Status.Live() {
		c := planStatusVerdict(p)
		if c.Reason == ApplySuperseded {
			if c.newer == "" {
				var err error
				c.newer, err = s.store.NewerPlan(ctx, p, p.Source.Ref)
				if err != nil {
					return c, err
				}
			}
			if c.newer != "" && (p.SupersededBy != "" || strings.HasPrefix(p.SupersededWhy, "plan ")) {
				c.FixPlan = c.newer
			}
		}
		return c, nil
	}
	if p.ID == "" {
		return planStatusVerdict(p), nil
	}
	check.staleRef = p.Source.Ref
	conflict, err := s.store.ApplyConflict(ctx, p, check.staleRef)
	if err != nil {
		return applyCheck{}, err
	}
	if conflict != (control.ApplyConflict{}) {
		c := conflictVerdict(p, conflict)
		c.staleRef = check.staleRef
		return c, nil
	}
	return check, nil
}

func (s *Server) applyRequirements(ctx context.Context, p control.Plan, pr *principal, opts applyOptions, check applyCheck) applyCheck {
	var blocked applyCheck
	if pr != nil && s.policy != nil && p.Tofu != nil {
		d, err := s.applyPolicy(ctx, p, pr)
		if err != nil {
			s.log.Warn("evaluate apply policy", "plan", p.ID, "err", err)
			return blockApply(ApplyPolicyError, diag.Policy, http.StatusConflict,
				"Writ could not evaluate the apply policy", "Check the policy and plan again.")
		}
		check.policy = d
		if d.Outcome.Denies() {
			blocked = policyVerdict(d, http.StatusForbidden)
		}
	}
	if blocked.Allowed() {
		if opts.override != "" {
			return unusedOverrideVerdict()
		}
		return check
	}
	if check.policy.EvaluationFailed() && blocked.Overridable {
		if opts.override != "" {
			return policyVerdict(check.policy, http.StatusForbidden)
		}
		blocked.Overridable = false
	}
	if !blocked.Overridable || pr == nil {
		return blocked
	}
	grant := s.cfg.Policy.Decide(pr.teams, authz.Override, []string{p.Stack}, p.Env, p.Risks)
	blocked.CanOverride = grant.Allowed
	if opts.override == "" {
		return blocked
	}
	if !grant.Allowed {
		denied := noGrantVerdict(authz.Override, p, grant)
		denied.auditSummary = "no grant covers this override"
		return denied
	}
	check.grants = append(check.grants, oneBased(grant.Grants)...)
	check.override = opts.override
	return check
}

// The plan detail also describes newer plans for readers who cannot
// apply. This never calls the Git host on behalf of a refused principal.
func (s *Server) applyDetails(ctx context.Context, p control.Plan, check applyCheck, opts applyOptions) (applyCheck, error) {
	if !opts.planDetails || !p.Status.Live() {
		return check, nil
	}
	var err error
	check.newer, err = s.store.NewerPlan(ctx, p, p.Source.Ref)
	return check, err
}

func (s *Server) applyGrant(p control.Plan, pr *principal) applyCheck {
	d := s.cfg.Policy.Decide(pr.teams, authz.Apply, []string{p.Stack}, p.Env, p.Risks)
	if d.Allowed {
		return applyCheck{grants: oneBased(d.Grants)}
	}
	check := noGrantVerdict(authz.Apply, p, d)
	check.auditSummary = applyGrantSummary(d)
	return check
}

// noGrantVerdict says which permission of op a person lacks on p's stack,
// and what to ask an administrator for. d is the refusal.
func noGrantVerdict(op authz.Op, p control.Plan, d authz.Decision) applyCheck {
	at := p.Stack + "@" + p.Env
	sentence := "You may not " + string(op) + " on " + at
	if op == authz.Apply {
		sentence = "You may not apply to " + at
	}
	var fix string
	if len(d.MissingRisks) > 0 {
		words := authz.RiskWords(d.MissingRisks)
		sentence += ": your " + string(op) + " grants do not cover the " + words
		fix = "Ask an administrator to add the " + words + " to your " + string(op) + " grant on " + at + "."
	} else {
		sentence += ": no grant gives you " + string(op) + " there"
		fix = "Ask an administrator to grant one of your teams " + string(op) + " on " + at
		if len(p.Risks) > 0 {
			fix += " with the " + authz.RiskWords(p.Risks)
		}
		fix += "."
	}
	c := blockApply(ApplyNoGrant, diag.Denied, http.StatusForbidden, sentence, fix)
	c.Diagnostics = []Diagnostic{{"error", string(diag.Denied), d.Reason}}
	return c
}

func planStatusVerdict(p control.Plan) applyCheck {
	switch p.Status {
	case control.Expired:
		return blockApply(ApplyExpired, diag.State, http.StatusConflict, "This plan expired", "Plan again.")
	case control.Superseded:
		c := blockApply(ApplySuperseded, diag.State, http.StatusConflict, "This plan was superseded", "Plan again.")
		if p.SupersededBy != p.ID {
			c.newer = p.SupersededBy
		}
		return c
	case control.NoChanges:
		return blockApply(ApplyNoChanges, diag.State, http.StatusConflict, "This plan changes nothing", "")
	case control.Preview:
		return blockApply(ApplyNotDefaultBranch, diag.State, http.StatusConflict, "This plan is a preview of "+refWords(p.Source.Ref),
			"Merge the change, then apply the default-branch plan.")
	case control.RefusedPlan:
		var d policy.Decision
		if json.Unmarshal(p.Policy, &d) == nil && d.Outcome.Denies() {
			return policyVerdict(d, http.StatusConflict)
		}
	}
	return blockApply(ApplyPlanStatus, diag.State, http.StatusConflict, statusSentence(p.Status), "")
}

// statusSentence says why a plan of status, which no other verdict
// covers, can't apply. A plan is refused when OpenTofu reported an error,
// or a policy denied it, which policyVerdict says, and failed when Writ
// couldn't run OpenTofu or keep what it returned.
func statusSentence(status control.PlanStatus) string {
	switch status {
	case control.Planning:
		return "Writ is still creating this plan"
	case control.Applying:
		return "This plan is being applied"
	case control.Applied:
		return "This plan is already applied"
	case control.RefusedPlan:
		return "OpenTofu couldn't complete this plan"
	case control.Failed:
		return "This plan failed"
	case control.Rejected:
		return "This plan was rejected"
	}
	return "This plan's status is " + string(status)
}

func conflictVerdict(p control.Plan, conflict control.ApplyConflict) applyCheck {
	if conflict.Newer != "" {
		c := blockApply(ApplyStale, diag.State, http.StatusConflict, "A newer plan replaced this one", "Open the newer plan.")
		c.newer = conflict.Newer
		c.Diagnostics = []Diagnostic{{"error", string(diag.State), "plan " + conflict.Newer + " of " + p.Stack + "@" + p.Env + " is newer"}}
		return c
	}
	return stateMovedVerdict(p, conflict.State)
}

func stateMovedVerdict(p control.Plan, why string) applyCheck {
	c := blockApply(ApplyStateMoved, diag.State, http.StatusConflict, "Writ could not verify that plan "+p.ID+" still matches state", "Plan again.")
	c.Diagnostics = []Diagnostic{{"error", string(diag.State), why + "."}}
	return c
}

func sourceUnavailableVerdict(re *repoError) applyCheck {
	c := blockApply(ApplySourceUnavailable, re.class, re.status, "Writ could not verify this plan's source", "Check the Git host and try again.")
	c.repo = re
	c.Diagnostics = []Diagnostic{{"error", string(re.class), re.msg}}
	return c
}

func unusedOverrideVerdict() applyCheck {
	return blockApply(ApplyOverrideUnused, diag.Usage, http.StatusBadRequest, "This plan does not need an override", "Apply it without an override.")
}

func policyVerdict(d policy.Decision, status int) applyCheck {
	sentence, fix := "A policy denies this apply", "Review the policy results and update the change."
	if status == http.StatusForbidden {
		sentence = "An apply-time policy denies this apply"
		fix = "Review the apply-time policy results and update the change."
	}
	c := blockApply(ApplyPolicyDenied, diag.Policy, status, sentence, fix)
	c.Overridable = status == http.StatusForbidden && d.Overridable()
	if c.Overridable {
		c.Fix = "Review the apply-time policy results."
	}
	if d.EvaluationFailed() {
		c.Reason, c.Sentence, c.Fix = ApplyPolicyError, "Writ could not evaluate the policy", "Check the policy and plan again."
	}
	if status == http.StatusForbidden && len(d.Results) > 0 {
		c.Policy, _ = json.Marshal(d)
	}
	for _, res := range d.Results {
		severity := "warning"
		if res.Outcome.Denies() {
			severity = "error"
		}
		c.Diagnostics = append(c.Diagnostics, Diagnostic{severity, string(diag.Policy), resultText(res)})
	}
	return c
}

func (s *Server) refuseVerdict(w http.ResponseWriter, r *http.Request, c applyCheck) {
	if c.repo != nil {
		c.repo.retry(w)
	}
	req := reqOf(r)
	req.applyVerdict = &c.ApplyVerdict
	req.entry.Summary = c.refusalSummary()
	s.refuse(w, r, FormatRemoteRun, c.class, c.status, "%s", c.Text())
	if len(c.Diagnostics) > 0 {
		var reason strings.Builder
		reason.WriteString(req.entry.Reason)
		for _, d := range c.Diagnostics {
			if d.Severity == "error" {
				reason.WriteByte('\n')
				reason.WriteString(d.Message)
			}
		}
		req.entry.Reason = reason.String()
	}
}

func (c applyCheck) refusalSummary() string {
	if c.auditSummary != "" {
		return c.auditSummary
	}
	switch c.Reason {
	case ApplyStale, ApplySuperseded, ApplySourceChanged:
		return "plan is stale"
	case ApplyStateMoved:
		return "Writ could not verify that the plan matches state"
	case ApplyStackMoved:
		return "the stack's state moved to another name"
	case ApplyNotDefaultBranch:
		return "the plan must come from the default branch"
	case ApplyPolicyDenied:
		return "policy denied the apply"
	case ApplyPolicyError:
		return "Writ could not evaluate the policy"
	case ApplyExpired:
		return "plan expired"
	case ApplyBusy:
		if c.status == http.StatusTooManyRequests {
			return "limit: concurrent applies"
		}
		return "another run is applying to this stack"
	}
	return ""
}
