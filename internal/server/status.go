package server

import "github.com/mr-karan/writ/internal/control"

// The statuses of a plan, a run, and a drift check as the API's documents
// name them. The control UI branches on them and may not import control.
const (
	PlanPlanning   = string(control.Planning)
	PlanReady      = string(control.Ready)
	PlanPreview    = string(control.Preview)
	PlanApplying   = string(control.Applying)
	PlanApplied    = string(control.Applied)
	PlanNoChanges  = string(control.NoChanges)
	PlanRefused    = string(control.RefusedPlan)
	PlanFailed     = string(control.Failed)
	PlanExpired    = string(control.Expired)
	PlanSuperseded = string(control.Superseded)
	PlanRejected   = string(control.Rejected)

	RunApplying = string(control.RunApplying)
	RunApplied  = string(control.RunApplied)
	RunFailed   = string(control.RunFailed)

	DriftClean     = string(control.DriftClean)
	DriftDrifted   = string(control.DriftDrifted)
	DriftUnapplied = string(control.DriftUnapplied)
	DriftFailed    = string(control.DriftFailed)
)

// What started a plan or a drift check, as started_by names it: a
// person's session or the dev user, a CI job's token, or writ serve's
// own default branch planner or drift timer.
const (
	StartedByPerson = control.StartedByPerson
	StartedByCI     = control.StartedByCI
	StartedByWrit   = control.StartedByWrit
	StartedByDrift  = control.StartedByDrift
)

// PlanStartedBy are the values of a plan's started_by, which GET
// /v1/plans filters on.
var PlanStartedBy = []string{StartedByPerson, StartedByCI, StartedByWrit}

// PlanStatuses are the statuses of a plan in the order of its lifecycle.
var PlanStatuses = []string{PlanPlanning, PlanReady, PlanPreview, PlanApplying, PlanApplied, PlanNoChanges, PlanRefused, PlanFailed, PlanExpired, PlanSuperseded, PlanRejected}

// RunStatuses are the statuses of an apply run.
var RunStatuses = []string{RunApplying, RunApplied, RunFailed}

// PlanLive reports whether a plan of status is ready for the apply checks.
func PlanLive(status string) bool { return control.PlanStatus(status).Live() }

// PlanReplacedBy is the id of the plan that replaced p: the newer plan of
// its own merge request, which replaced it first, or else the newest plan
// of its stack@env. "" for a plan nothing replaced.
func PlanReplacedBy(p *PlanInfo) string {
	if p.SupersededBy != "" && p.SupersededBy != p.ID {
		return p.SupersededBy
	}
	return p.NewerPlan
}

// PlanStale reports whether a newer plan replaced p while it could still
// apply. Every list of plans, the overview, and the plans filter hide_stale
// use this rule; the store's notStale is its SQL.
func PlanStale(p *PlanInfo) bool { return PlanLive(p.Status) && PlanReplacedBy(p) != "" }
