package server_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/control/controltest"
	"github.com/mr-karan/writ/internal/server"
)

// The plans that wait for an apply are the default branch's: GET
// /v1/overview and GET /v1/plans?pending=true list the same plans, one a
// stack@env, each that the caller may read, and never a preview.
func TestPendingApplies(t *testing.T) {
	controltest.Each(t, func(t *testing.T, e controltest.Engine) {
		f := driftFixtureOn(t, e, &fakeTofu{})
		preview, _ := f.planCommit(tofuFiles(), "feat")
		waiting, _ := f.planCommit(tofuFiles(), "main")
		if preview.Plan.Status != server.PlanPreview || waiting.Plan.Status != server.PlanReady {
			t.Fatalf("plans %s and %s, want a preview and a ready plan", preview.Plan.Status, waiting.Plan.Status)
		}
		ids := func(plans []server.PlanInfo) []string {
			var out []string
			for _, p := range plans {
				out = append(out, p.ID)
			}
			return out
		}
		for _, c := range []struct {
			name, tok, query string
			want             []string
		}{
			{"reader of every stack", f.token(nil), "", []string{waiting.Plan.ID}},
			{"reader of prod", f.token(nil), "&env=prod", []string{waiting.Plan.ID}},
			{"reader of app", f.token(nil), "&env=prod&stack=app", []string{waiting.Plan.ID}},
			{"reader of another stack", f.token(nil), "&env=prod&stack=web", nil},
			{"reader of web", f.token(map[string]any{"project_id": "4343"}), "", nil},
		} {
			t.Run(c.name, func(t *testing.T) {
				r := f.do("GET", "/v1/plans?pending=true"+c.query, c.tok, nil)
				var doc server.RemotePlans
				if r.status != http.StatusOK || json.Unmarshal(r.body, &doc) != nil || doc.Next != "" {
					t.Fatalf("GET /v1/plans?pending=true%s: %d %s", c.query, r.status, r.body)
				}
				if got := ids(doc.Plans); !slices.Equal(got, c.want) {
					t.Errorf("pending %q, want %q", got, c.want)
				}
				if c.query != "" {
					return
				}
				r = f.do("GET", "/v1/overview", c.tok, nil)
				var ov server.OverviewDoc
				if r.status != http.StatusOK || json.Unmarshal(r.body, &ov) != nil {
					t.Fatalf("GET /v1/overview: %d %s", r.status, r.body)
				}
				if got := ids(ov.Pending); !slices.Equal(got, c.want) {
					t.Errorf("the overview's pending %q, want %q", got, c.want)
				}
			})
		}
		for _, q := range []string{"pending=yes", "pending=true&status=ready", "pending=true&limit=5", "pending=true&cursor=x"} {
			if r := f.do("GET", "/v1/plans?"+q, f.token(nil), nil); r.status != http.StatusBadRequest || r.class() != "usage" {
				t.Errorf("GET /v1/plans?%s: %d %s", q, r.status, r.body)
			}
		}

		// Once applied, the stack waits for nothing.
		if run := f.tofuRun(f.reviewer(), map[string]any{"plan": waiting.Plan.ID}); run.Run.Status != server.RunApplied {
			t.Fatalf("run %+v", run.Run)
		}
		r := f.do("GET", "/v1/plans?pending=true", f.token(nil), nil)
		if r.status != http.StatusOK || strings.Contains(string(r.body), waiting.Plan.ID) {
			t.Errorf("pending after the apply: %d %s", r.status, r.body)
		}
	})
}
