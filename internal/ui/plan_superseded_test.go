package ui

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

// TestSupersededViewForms verifies every form of superseded_why renders as
// one readable sentence and links run/plan IDs only when verified readable.
func TestSupersededViewForms(t *testing.T) {
	t.Parallel()
	a, err := loadAssets()
	if err != nil {
		t.Fatal(err)
	}
	u := &UI{assets: a, now: time.Now}
	if u.tmpl, err = parseTemplates(u); err != nil {
		t.Fatal(err)
	}
	const (
		thisID  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		otherID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		runID   = "RUN1234567890ABCDEFGHIJKLM"
	)
	appliedRun := &server.RunInfo{ID: runID, Status: server.RunApplied, Env: "prod", Stack: "app", Plan: otherID}
	failedRun := &server.RunInfo{ID: runID, Status: server.PlanFailed, Env: "prod", Stack: "app", Plan: otherID}

	tests := []struct {
		name     string
		why      string
		run      *server.RunInfo
		planID   string
		wantText []string
		wantHref []string
		noHref   bool
	}{
		{
			name:     "finishRun applied readable",
			why:      "run " + runID + " applied plan " + otherID + " to app@prod",
			run:      appliedRun,
			planID:   otherID,
			wantText: []string{"This plan was superseded when run", short(runID), "applied plan", short(otherID)},
			wantHref: []string{"/ui/runs/" + runID + "?env=prod&amp;stack=app", "/ui/plans/" + otherID},
		},
		{
			name:     "finishRun failed readable",
			why:      "run " + runID + " failed plan " + otherID + " to app@prod",
			run:      failedRun,
			planID:   otherID,
			wantText: []string{"This plan was superseded when run", short(runID), "failed to apply plan", short(otherID)},
			wantHref: []string{"/ui/runs/" + runID + "?env=prod&amp;stack=app", "/ui/plans/" + otherID},
		},
		{
			name:     "finishRun unreadable hides IDs",
			why:      "run " + runID + " applied plan " + otherID + " to app@prod",
			wantText: []string{"This plan was superseded when another run applied to this stack."},
			noHref:   true,
		},
		{
			name:     "finishOwn while made readable",
			why:      "run " + runID + " applied to app@prod while the plan was made",
			run:      appliedRun,
			planID:   otherID,
			wantText: []string{"This plan was superseded because run", short(runID), "applied plan", short(otherID), "while it was being made."},
			wantHref: []string{"/ui/runs/" + runID + "?env=prod&amp;stack=app", "/ui/plans/" + otherID},
		},
		{
			name:     "finishOwn while made unreadable",
			why:      "run " + runID + " applied to app@prod while the plan was made",
			wantText: []string{"This plan was superseded because another run applied while it was being made."},
			noHref:   true,
		},
		{
			name:     "stateConflict after requested readable",
			why:      "run " + runID + " applied to app@prod after the plan was requested",
			run:      appliedRun,
			planID:   otherID,
			wantText: []string{"This plan was superseded because run", short(runID), "applied plan", short(otherID), "after it was requested."},
			wantHref: []string{"/ui/runs/" + runID + "?env=prod&amp;stack=app", "/ui/plans/" + otherID},
		},
		{
			name:     "FinishPlan duplicate readable",
			why:      "the same plan as REF123",
			planID:   otherID,
			wantText: []string{"This plan was superseded because it matches plan", short(otherID)},
			wantHref: []string{"/ui/plans/" + otherID},
		},
		{
			name:     "FinishPlan duplicate unreadable",
			why:      "the same plan as REF123",
			wantText: []string{"This plan was superseded because it matches an earlier plan."},
			noHref:   true,
		},
		{
			name:     "applyConflict newer plan readable",
			why:      "plan " + otherID + " of app@prod is newer",
			planID:   otherID,
			wantText: []string{"This plan was superseded by newer plan", short(otherID)},
			wantHref: []string{"/ui/plans/" + otherID},
		},
		{
			name:     "applyConflict newer plan unreadable",
			why:      "plan " + otherID + " of app@prod is newer",
			wantText: []string{"This plan was superseded by a newer plan."},
			noHref:   true,
		},
		{
			name:     "stateVersionMoved",
			why:      "the state of app@prod is at version 3, and the plan read version 2",
			wantText: []string{"This plan was superseded because", "the state of app@prod is at version 3, and the plan read version 2"},
			noHref:   true,
		},
		{
			name:     "MoveState",
			why:      "use web@prod because writ state move relocated the state of app@prod",
			wantText: []string{"This plan was superseded:", "use web@prod because writ state move relocated the state of app@prod"},
			noHref:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &server.PlanInfo{
				Ref: "REF0", ID: thisID, Status: server.PlanSuperseded, Env: "prod",
				Stacks: []server.PlanStack{{Stack: "app"}}, Origin: json.RawMessage(`{}`),
				SupersededBy: otherID, SupersededWhy: tt.why,
				ApplyVerdict: &server.ApplyVerdict{Reason: server.ApplySuperseded, Sentence: "This plan was superseded", Fix: "Plan again."},
			}
			v := newPlanView(p, "", 1)
			v.Superseded = newSupersededView(p, tt.run, tt.planID)
			var b bytes.Buffer
			if err := u.tmpl.ExecuteTemplate(&b, "plan", &page{Session: &server.Session{Person: "gitlab/user/1"}, Data: v}); err != nil {
				t.Fatal(err)
			}
			htmlStr := b.String()
			start := strings.Index(htmlStr, `id="ended-why"`)
			if start < 0 {
				t.Fatalf("missing #ended-why in output")
			}
			end := strings.Index(htmlStr[start:], `</div>`)
			note := htmlStr[start : start+end]
			if strings.Contains(note, "Plan again.") {
				t.Errorf("note glues Plan again.: %s", note)
			}
			if strings.Contains(htmlStr, "A newer plan exists.") {
				t.Errorf("redundant 'A newer plan exists.' banner rendered on superseded plan")
			}
			for _, w := range tt.wantText {
				if !strings.Contains(note, w) {
					t.Errorf("note lacks %q:\n%s", w, note)
				}
			}
			for _, h := range tt.wantHref {
				if !strings.Contains(note, `href="`+h+`"`) {
					t.Errorf("note lacks href %q:\n%s", h, note)
				}
			}
			if tt.noHref && strings.Contains(note, "<a ") {
				t.Errorf("note must not contain links when IDs are unreadable:\n%s", note)
			}
		})
	}
}
