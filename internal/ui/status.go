package ui

import (
	"slices"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

// tones sorts every status a page shows into the six looks a stamp has:
// run while something works, wait while it waits for a person, ok when it
// ended well, bad when it failed, void when it no longer applies, and
// none when it ended with nothing to do.
var tones = map[string]string{
	server.PlanPlanning: "run", server.PlanApplying: "run",
	server.PlanReady: "wait", server.DriftDrifted: "wait", server.DriftUnapplied: "wait", "warned": "wait",
	server.PlanApplied: "ok", server.DriftClean: "ok", "ok": "ok", "passed": "ok", "allowed": "ok",
	server.PlanRefused: "bad", server.PlanFailed: "bad", "failing": "bad", "denied": "bad", "auth-failed": "bad", "error": "bad",
	server.PlanSuperseded: "void", server.PlanExpired: "void", server.PlanRejected: "void", planStale: "void",
	server.PlanNoChanges: "none", server.PlanPreview: "none",
}

// tone is the look of a status, "" for one the table does not know.
func tone(status string) string { return tones[status] }

// valueClass marks a value the mask hid and a value OpenTofu knows only
// after the apply, so neither reads as a literal.
func valueClass(v string) string {
	switch v {
	case mask.Sensitive:
		return "masked"
	case "(known after apply)":
		return "unknown"
	}
	return ""
}

// step is a plan or apply stage.
type step struct {
	Name, State, Note string
}

func planSteps(p *server.PlanInfo) []step {
	plan := step{Name: "Plan", State: "done", Note: "made"}
	apply := step{Name: "Apply", State: "todo"}
	switch p.Status {
	case server.PlanPlanning:
		plan.State, plan.Note = "now", p.Status
	case server.PlanReady:
		apply.State = "next"
		if p.ApplyVerdict != nil && !p.ApplyVerdict.Allowed() {
			apply.State, apply.Note = "void", "blocked"
		}
	case server.PlanApplying:
		apply.State, apply.Note = "now", p.Status
	case server.PlanApplied:
		apply.State, apply.Note = "done", p.Status
	case server.PlanRefused, server.PlanFailed:
		if p.Run != "" {
			apply.State, apply.Note = "failed", server.PlanFailed
			break
		}
		plan.State, plan.Note, apply.State = "failed", p.Status, "void"
	case server.PlanExpired, server.PlanSuperseded, server.PlanRejected:
		apply.State, apply.Note = "void", p.Status
	case server.PlanNoChanges:
		apply.State, apply.Note = "void", "not needed"
	case server.PlanPreview:
		apply.State, apply.Note = "void", "after merge"
	}
	if server.PlanStale(p) {
		apply.State, apply.Note = "void", planStale
	}
	return []step{plan, apply}
}

// planStale is the status a plan page shows for a ready
// plan that server.PlanStale calls stale.
const planStale = "stale"

type offer struct {
	Live, Apply, ApplyOverride, Stale, PlanAgain bool
	Blocked, FixPlan                             string
	// Replaced names the plan that made a stale plan stale.
	Replaced string
}

func offerOf(p *server.PlanInfo) offer {
	o := offer{Live: server.PlanLive(p.Status)}
	var reason server.ApplyReason
	if p.ApplyVerdict != nil {
		reason, o.Blocked, o.Apply = p.ApplyVerdict.Reason, p.ApplyVerdict.Text(), p.ApplyVerdict.Allowed()
		o.ApplyOverride = p.ApplyVerdict.CanOverride
		if key := p.ApplyVerdict.FixPlan; key != "" {
			o.Blocked = p.ApplyVerdict.Sentence + "."
			if key != p.ID && key != p.Ref {
				o.FixPlan = key
			}
		}
	}
	if server.PlanStale(p) {
		o.Live, o.Stale, o.Apply, o.ApplyOverride = false, true, false, false
		o.Replaced = server.PlanReplacedBy(p)
	}
	ended := o.Stale || slices.Contains([]string{server.PlanFailed, server.PlanExpired, server.PlanSuperseded, server.PlanRejected}, p.Status)
	o.PlanAgain = len(p.Stacks) == 1 && p.Source.Kind == server.SourceCommit && (ended || reason == server.ApplySourceChanged || reason == server.ApplyStateMoved || reason == server.ApplyNoSavedPlan || reason == server.ApplyNotDefaultBranch && p.Source.Ref == "")
	return o
}

type planAgainAction struct{ Env, Stack, Label, Blocked string }

func planAgainOf(p *page, label string) planAgainAction {
	return planAgainAction{p.Here.Env, p.Here.Stack, label, p.Access.Plan}
}

// runLine says what a plan's run did, in the words of the plan's apply
// station, the last of steps.
func runLine(steps []step) string {
	switch steps[len(steps)-1].State {
	case "now":
		return "is applying this plan"
	case "done":
		return "applied this plan"
	case "failed":
		return "failed to apply this plan"
	}
	return ""
}

// runSteps draws where a run is on its plan's line.
func runSteps(r *server.RunInfo) []step {
	apply := step{Name: "Apply", State: "done", Note: r.Status}
	switch r.Status {
	case server.RunApplying:
		apply.State = "now"
	case server.RunApplied:
	default:
		apply.State = "failed"
	}
	return []step{{Name: "Plan", State: "done", Note: "made"}, apply}
}
