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
	ApplyApprovalsMissing  ApplyReason = "approvals-missing"
	ApplyPolicyDenied      ApplyReason = "policy-denied"
	ApplyPolicyError       ApplyReason = "policy-error"
	ApplyNoGrant           ApplyReason = "no-grant"
	ApplyExpired           ApplyReason = "expired"
	ApplySuperseded        ApplyReason = "superseded"
	ApplyNoChanges         ApplyReason = "no-changes"
	ApplyPlanStatus        ApplyReason = "plan-status"
	ApplyNoEnvironment     ApplyReason = "no-environment"
	ApplySpeculative       ApplyReason = "speculative"
	ApplyNoSavedPlan       ApplyReason = "no-saved-plan"
	ApplySourceChanged     ApplyReason = "source-changed"
	ApplySourceUnavailable ApplyReason = "source-unavailable"
	ApplyWrongPipeline     ApplyReason = "wrong-pipeline"
	ApplyInvalidOverride   ApplyReason = "invalid-override"
	ApplyOverrideUnused    ApplyReason = "override-unused"
	ApplyBusy              ApplyReason = "busy"
	ApplyApprovalsChanged  ApplyReason = "approvals-changed"
)

// ApplyVerdict carries the same reason and next action to every surface.
type ApplyVerdict struct {
	Reason      ApplyReason  `json:"reason,omitempty"`
	Sentence    string       `json:"sentence,omitempty"`
	Fix         string       `json:"fix,omitempty"`
	Overridable bool         `json:"overridable,omitempty"`
	CanOverride bool         `json:"can_override,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

func (v ApplyVerdict) Allowed() bool { return v.Reason == "" }

func (v ApplyVerdict) Text() string {
	if v.Fix == "" {
		return v.Sentence
	}
	return v.Sentence + ". " + v.Fix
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
	supersede    string
	auditSummary string
}

func blockApply(reason ApplyReason, class diag.Class, status int, sentence, fix string) applyCheck {
	return applyCheck{ApplyVerdict: ApplyVerdict{Reason: reason, Sentence: sentence, Fix: fix}, class: class, status: status}
}

type applyOptions struct {
	byMerged      bool
	defaultBranch bool
	planDetails   bool
	override      string
}

// A nil principal asks about the plan itself. Comments and notifications
// have no applicant whose grants, pipeline, or apply policy can be checked.
func (s *Server) applyGate(ctx context.Context, p control.Plan, pr *principal, approvals []control.Approval, opts applyOptions) (applyCheck, error) {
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
		case pr == nil || pr.tok != nil:
			return blockApply(ApplyInvalidOverride, diag.Denied, http.StatusForbidden, "an override is a person's: a CI job cannot give one", ""), nil
		case !control.ValidOverrideReason(opts.override):
			return blockApply(ApplyInvalidOverride, diag.Usage, http.StatusBadRequest,
				fmt.Sprintf("An override reason needs %d to %d characters", control.MinOverride, control.MaxReason), ""), nil
		}
		opts.override = strings.TrimSpace(opts.override)
	}
	if pr != nil && pr.tok != nil && !opts.byMerged {
		owns, err := s.ownsPlan(ctx, pr, p)
		if err != nil {
			return applyCheck{}, err
		}
		if !owns {
			return s.applyDetails(ctx, p, blockApply(ApplyWrongPipeline, diag.Denied, http.StatusForbidden,
				"A CI job applies by id only a plan of its own pipeline", "After a merge, apply with --merged."), opts)
		}
	}
	rules := s.rules()
	if !opts.byMerged && (p.Status.Live() || p.Status == control.NoChanges) && !rules.Approvable(p) {
		return blockApply(ApplySpeculative, diag.SavedPlan, http.StatusConflict,
			"This speculative plan is of files a client sent", "Push the commit and plan it."), nil
	}
	if p.Status == control.NoChanges {
		if opts.override != "" {
			return unusedOverrideVerdict(), nil
		}
		if opts.byMerged {
			why, err := s.store.StateMoved(ctx, p)
			if err != nil {
				return applyCheck{}, err
			}
			if why != "" {
				return stateMovedVerdict(p, why), nil
			}
		}
		c := planStatusVerdict(p)
		c.grants = check.grants
		return c, nil
	}
	if !p.Status.Live() {
		c := planStatusVerdict(p)
		if c.Reason == ApplySuperseded && c.newer == "" {
			ref, err := s.staleRef(ctx, p)
			if err != nil {
				return applyCheck{}, err
			}
			c.newer, err = s.store.NewerPlan(ctx, p, ref)
			return c, err
		}
		return c, nil
	}
	if p.ID == "" {
		return planStatusVerdict(p), nil
	}
	ref, err := s.staleRef(ctx, p)
	if err != nil {
		return applyCheck{}, err
	}
	check.staleRef = ref
	conflict, err := s.store.ApplyConflict(ctx, p, check.staleRef)
	if err != nil {
		return applyCheck{}, err
	}
	if conflict != (control.ApplyConflict{}) {
		c := conflictVerdict(p, conflict)
		c.staleRef = check.staleRef
		return c, nil
	}
	var source applyCheck
	switch {
	case s.defaultBranchOnly(p) || opts.defaultBranch:
		source, err = s.applyDefaultBranch(ctx, p)
	case !opts.byMerged && p.Source.Commit != "" && p.Source.Ref != "":
		source, err = s.applySource(ctx, p)
	}
	if re, ok := errors.AsType[*repoError](err); ok {
		return sourceUnavailableVerdict(re), nil
	}
	if err != nil || !source.Allowed() {
		return source, err
	}
	saved, err := s.store.HasSavedPlan(ctx, p.ID)
	if err != nil {
		return applyCheck{}, err
	}
	if !saved {
		return blockApply(ApplyNoSavedPlan, diag.SavedPlan, http.StatusConflict,
			"This plan has no saved plan", "Plan the commit again."), nil
	}
	return s.applyRequirements(ctx, p, pr, rules, approvals, opts, check), nil
}

func (s *Server) applyRequirements(ctx context.Context, p control.Plan, pr *principal, rules control.Rules, approvals []control.Approval, opts applyOptions, check applyCheck) applyCheck {
	var blocked applyCheck
	if pr != nil && s.policy != nil && p.Tofu != nil {
		d, err := s.applyPolicy(ctx, p, pr, approvals)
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
		if refused := rules.ApplyApproval(p, rules.Tally(p, approvals), false, false); refused != nil {
			blocked = approvalVerdict(refused)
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
	if !blocked.Overridable || pr == nil || pr.tok != nil || opts.byMerged {
		return blocked
	}
	grant := s.cfg.Policy.Decide(pr.teams, authz.Override, []string{p.Stack}, p.Env, p.Risks)
	blocked.CanOverride = grant.Allowed
	if opts.override == "" {
		return blocked
	}
	if !grant.Allowed {
		denied := blockApply(ApplyNoGrant, diag.Denied, http.StatusForbidden, "You need an override grant covering every risk class in this plan", "Ask an administrator to check your override grants.")
		denied.Diagnostics = []Diagnostic{{"error", string(diag.Denied), grant.Reason}}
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
	ref, err := s.staleRef(ctx, p)
	if err != nil {
		return applyCheck{}, err
	}
	check.newer, err = s.store.NewerPlan(ctx, p, ref)
	return check, err
}

func (s *Server) applyGrant(p control.Plan, pr *principal) applyCheck {
	d := s.cfg.Policy.Decide(pr.teams, authz.Apply, []string{p.Stack}, p.Env, p.Risks)
	if d.Allowed {
		return applyCheck{grants: oneBased(d.Grants)}
	}
	check := blockApply(ApplyNoGrant, diag.Denied, http.StatusForbidden,
		"You may not apply to "+p.Stack+"@"+p.Env, "Ask an administrator to check your apply grants and risk classes.")
	check.Diagnostics = []Diagnostic{{"error", string(diag.Denied), d.Reason}}
	check.auditSummary = applyGrantSummary(d)
	return check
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
		return blockApply(ApplyNoChanges, diag.State, http.StatusConflict, "This plan changes no resource", "")
	case control.Rejected:
		c := blockApply(ApplyPlanStatus, diag.State, http.StatusConflict, "This plan was rejected", "Plan again.")
		if p.Rejection != nil {
			c.Diagnostics = []Diagnostic{{"error", string(diag.State), "Rejected by " + p.Rejection.Display + ": " + p.Rejection.Reason}}
		}
		return c
	case control.RefusedPlan:
		var d policy.Decision
		if json.Unmarshal(p.Policy, &d) == nil && d.Outcome.Denies() {
			return policyVerdict(d, http.StatusConflict)
		}
	}
	return blockApply(ApplyPlanStatus, diag.State, http.StatusConflict, "This plan is "+string(p.Status), "")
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

func approvalVerdict(refused *control.NotApplicableError) applyCheck {
	if refused.Need <= refused.Have {
		return unusedOverrideVerdict()
	}
	c := blockApply(ApplyApprovalsMissing, diag.Denied, http.StatusForbidden,
		fmt.Sprintf("This plan has %d of the %s its rules need", refused.Have, approvalWords(refused.Need)), "Get the remaining approvals.")
	c.Overridable = true
	c.auditSummary = fmt.Sprintf("approvals missing: %d of %d", refused.Have, refused.Need)
	return c
}

func unusedOverrideVerdict() applyCheck {
	return blockApply(ApplyOverrideUnused, diag.Usage, http.StatusBadRequest, "This plan does not need an override", "Apply it without an override.")
}

func policyVerdict(d policy.Decision, status int) applyCheck {
	c := blockApply(ApplyPolicyDenied, diag.Policy, status, "A policy denies this apply", "Review the policy results and update the change.")
	c.Overridable = status == http.StatusForbidden && d.Overridable()
	if c.Overridable {
		c.Fix = "Review the policy results."
	}
	if d.EvaluationFailed() {
		c.Reason, c.Sentence, c.Fix = ApplyPolicyError, "Writ could not evaluate the policy", "Check the policy and plan again."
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
	case ApplyApprovalsChanged:
		return "approvals changed before the apply could start"
	case ApplyWrongPipeline:
		return "the plan belongs to another pipeline"
	}
	return ""
}
