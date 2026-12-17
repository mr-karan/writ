package ui

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/mr-karan/writ/internal/mask"
	"github.com/mr-karan/writ/internal/server"
)

// changesPerPage bounds the changes one plan page lists. The summary
// covers the whole plan.
const changesPerPage = 200

type planView struct {
	Plan *server.PlanInfo
	Text string
	// Shown counts the changes that pass the filters; the page lists at
	// most changesPerPage of them.
	Shown, Page, Pages int
	Filter             struct{ Action, Risk, Query string }
	Actions, Risks     []string
	// ActionPick and RiskPick narrow the changes to one action or one
	// risk class.
	ActionPick, RiskPick picker
	Origin               map[string]any
	// Tofu is the plan of an OpenTofu stack.
	Tofu *tofuView
	// RawDiff is the plan as Writ writes it from the masked plan, in the
	// form of tofu show, for a plan that keeps no text of OpenTofu's own:
	// nil when the plan keeps one, or changes nothing. RawDiffCut is set
	// when the page shows only its first rawDiffBytes, and RawDiffWhy
	// says whose diff it is and why the plan keeps no text of OpenTofu's.
	RawDiff    []server.DiffLine
	RawDiffCut bool
	RawDiffWhy string
	// FullText is the plan as text, whole: what writ show prints.
	FullText []server.DiffLine
	Removals server.PlanRemovals
	Moves    []server.PlanMove
	// Diagnostics are the refusal of a plan that could not be made.
	Diagnostics []docDiag
	// Older is set for a plan an older Writ made of a stack of the Writ
	// language, whose document this version does not read.
	Older bool
	// DocError says why the plan's document could not be read.
	DocError string
	// Policy is the decision of the plan point, nil when no policy judged
	// the plan. ApplyPolicy is the apply-time policy decision that blocks
	// applying this ready plan, nil when none blocks it.
	Policy      *policyView
	ApplyPolicy *policyView
	// Superseded describes why a superseded plan ended, with verified links
	// to the replacing run and plan when the reader may open them.
	Superseded *supersededView
	// Adopt is the command that adopts the state the plan read, when the
	// plan failed because that state has no secret set.
	Adopt string
	// Steps are where the plan is on its line: plan and apply.
	Steps []step
	// RunLine says what the plan's run did, "" when no run began.
	RunLine string
	// RunInfo is that run, for who started it and when, nil when no run
	// began or its read failed.
	RunInfo *server.RunInfo
	// Shared are the resources of the plan another stack manages too.
	Shared sharedView
	// Network is what the plan's run asked writ's egress proxy for, nil
	// when it had none.
	Network *networkView
	// Newer is the newer plan that replaced this one, with its source,
	// nil when none did or its read failed.
	Newer *planRow
}

// supersededView describes why a superseded plan ended in one readable
// sentence, linking only IDs the reader is allowed to open.
type supersededView struct {
	Kind      string
	RunID     string
	RunHref   string
	RunFailed bool
	PlanID    string
	Raw       string
	RawDot    bool
}

func newSupersededView(p *server.PlanInfo, run *server.RunInfo, planID string) *supersededView {
	if p.Status != server.PlanSuperseded {
		return nil
	}
	why := p.SupersededWhy
	v := &supersededView{
		PlanID: planID,
		Raw:    why,
		RawDot: why != "" && !strings.HasSuffix(why, "."),
	}
	if run != nil {
		v.RunID = run.ID
		v.RunHref = link("/ui/runs/"+run.ID, "stack", run.Stack, "env", run.Env)
		v.RunFailed = run.Status == server.PlanFailed
	}
	switch {
	case strings.HasSuffix(why, "while the plan was made"):
		v.Kind = "run-while"
	case strings.HasSuffix(why, "after the plan was requested"):
		v.Kind = "run-after"
	case run != nil || (strings.HasPrefix(why, "run ") && (strings.Contains(why, " applied plan ") || strings.Contains(why, " failed plan "))):
		v.Kind = "run"
		if run == nil && strings.Contains(why, " failed plan ") {
			v.RunFailed = true
		}
	case strings.HasPrefix(why, "the same plan as "):
		v.Kind = "same"
	case (strings.HasPrefix(why, "plan ") && strings.HasSuffix(why, " is newer")) || (why == "" && planID != ""):
		v.Kind = "newer"
	case strings.HasPrefix(why, "the state of "):
		v.Kind = "state"
	case strings.Contains(why, "writ state move"):
		v.Kind = "moved"
	}
	return v
}

// newPlanView is the plan page of p before its document is read.
func newPlanView(p *server.PlanInfo, text string, page int) *planView {
	v := &planView{Plan: p, Text: text, Page: page, Steps: planSteps(p), Superseded: newSupersededView(p, nil, "")}
	if p.Run != "" {
		v.RunLine = runLine(v.Steps)
	}
	return v
}

// newPicker is a picker of label over values, "all" first. Each item is
// the link href builds from its value, "" for all.
func newPicker(label, current string, values []string, href func(string) string) picker {
	p := picker{Label: label, Value: cmp.Or(current, "all")}
	for _, v := range append([]string{""}, values...) {
		p.Items = append(p.Items, pickItem{Name: cmp.Or(v, "all"), Href: href(v), Current: v == current})
	}
	return p
}

// readPlanDoc reads a plan's document: the masked `tofu show -json` of an
// OpenTofu plan, which has a format_version, or the refusal of a plan that
// could not be made, which holds only diagnostics. A document with a
// summary or changes is a plan an older Writ made of a stack of the Writ
// language, and older is set.
func readPlanDoc(raw json.RawMessage) (tofu *mask.Plan, diags []docDiag, older bool, err error) {
	if isTofuPlan(raw) {
		p, err := readTofuPlan(raw)
		return p, nil, false, err
	}
	var doc struct {
		Summary     json.RawMessage `json:"summary"`
		Changes     json.RawMessage `json:"changes"`
		Diagnostics []docDiag       `json:"diagnostics"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, nil, false, err
	}
	if doc.Summary != nil || doc.Changes != nil {
		return nil, nil, true, nil
	}
	return nil, doc.Diagnostics, false, nil
}
