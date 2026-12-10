package control

import (
	"fmt"
	"slices"
)

// PlanStatus is where a kept plan is in its lifecycle.
type PlanStatus string

const (
	// Planning: the control plane is making the plan.
	Planning PlanStatus = "planning"
	// Ready: a default-branch plan with changes is saved. Apply checks its
	// source and policy.
	Ready PlanStatus = "ready"
	// Preview: a plan with changes of any ref but the repository's default
	// branch, or of no ref. It shows what a change would do and is never
	// saved, so it never applies.
	Preview PlanStatus = "preview"
	// Applying: a run applies the plan.
	Applying PlanStatus = "applying"
	// Applied: the run finished with every change applied.
	Applied PlanStatus = "applied"
	// NoChanges: the plan changes no resource, no output, and no state, so
	// there is nothing to apply.
	NoChanges PlanStatus = "no-changes"
	// RefusedPlan: the plan ended with errors, so it was never saved.
	RefusedPlan PlanStatus = "refused"
	// Failed: the plan could not run, or its apply failed.
	Failed PlanStatus = "failed"
	// Expired: plan_ttl passed before the plan was applied.
	Expired PlanStatus = "expired"
	// Superseded: state, or the ref the plan was made from, moved after
	// the plan, so what it would change is no longer what it showed.
	Superseded PlanStatus = "superseded"
	// Rejected is a historical terminal status.
	Rejected PlanStatus = "rejected"
)

// transitions are the legal moves of a plan's status, and the only ones:
// every write of a status goes through move, which refuses any other. A
// status with no entry is final.
var transitions = map[PlanStatus][]PlanStatus{
	Planning: {Ready, Preview, NoChanges, RefusedPlan, Failed, Superseded},
	Ready:    {Applying, Expired, Superseded},
	Applying: {Applied, Failed},
}

func (s PlanStatus) Live() bool { return s == Ready }

// storedLive is the SQL condition that a plan is ready, expired or not.
const storedLive = "status = 'ready'"

// TransitionError is a status change the lifecycle refuses, or one that
// lost a race: the plan is no longer in a status it may move from.
type TransitionError struct {
	Plan     string
	From, To PlanStatus
}

func (e *TransitionError) Error() string {
	if e.From == "" {
		return fmt.Sprintf("plan %s cannot become %s from where it is", e.Plan, e.To)
	}
	return fmt.Sprintf("plan %s is %s, and a %s plan cannot become %s", e.Plan, e.From, e.From, e.To)
}

// mustMoves checks that every move from a status in from to to is legal.
// A caller that asks for another move is a bug, so it is an error before
// any row is touched.
func mustMoves(from []PlanStatus, to PlanStatus) error {
	for _, f := range from {
		if !slices.Contains(transitions[f], to) {
			return fmt.Errorf("the lifecycle has no move from %s to %s", f, to)
		}
	}
	return nil
}
