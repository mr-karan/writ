package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

// writ status reads the plans that wait for an apply from the overview
// alone, and names each by its status: one still planning waits too.
func TestStatusNamesThePlansThatWait(t *testing.T) {
	var paths []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path != "/v1/overview" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(server.OverviewDoc{Format: server.FormatOverview, OK: true,
			Stacks: []server.OverviewStack{
				{Env: "prod", Stack: "app", Plans: server.LiveCounts{Planning: 1}},
				{Env: "prod", Stack: "db"},
				{Env: "prod", Stack: "network", Plans: server.LiveCounts{Ready: 1}},
			},
			Pending: []server.PlanInfo{
				{Ref: "2a7f0e3c", Status: server.PlanPlanning, Env: "prod", Stacks: []server.PlanStack{{Stack: "app"}}},
				{ID: "931d8c00", Ref: "5be0c1d2", Status: server.PlanReady, Env: "prod", Stacks: []server.PlanStack{{Stack: "network"}}},
			}})
	}))
	defer s.Close()
	var out bytes.Buffer
	if err := standInApp(t, s.URL, &out).Status(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := `3 stacks, 2 waiting to apply, 0 with drift.
STACK    ENV   SAVED  DEFAULT BRANCH     DRIFT
app      prod  0      planning 2a7f0e3c  -
network  prod  1      ready 931d8c00     -
db       prod  0      -                  -
`
	if got := out.String(); got != want {
		t.Errorf("writ status printed:\n%s\nwant:\n%s", got, want)
	}
	if len(paths) != 1 {
		t.Errorf("writ status read %q, want the overview alone", paths)
	}
}

// A stack whose drift check found only merged code not applied yet
// waits to apply, and isn't drift.
func TestStatusCountsUnappliedAsWaiting(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		check := func(status string, outside, code int) *server.DriftStack {
			return &server.DriftStack{Check: &server.DriftCheckInfo{Status: status, Outside: outside, Code: code}}
		}
		_ = json.NewEncoder(w).Encode(server.OverviewDoc{Format: server.FormatOverview, OK: true,
			Stacks: []server.OverviewStack{
				{Env: "prod", Stack: "app", Drift: check(server.DriftClean, 0, 0)},
				{Env: "prod", Stack: "db", Drift: check(server.DriftUnapplied, 0, 2)},
				{Env: "prod", Stack: "network", Drift: check(server.DriftDrifted, 1, 0)},
			}})
	}))
	defer s.Close()
	var out bytes.Buffer
	if err := standInApp(t, s.URL, &out).Status(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := `3 stacks, 1 waiting to apply, 1 with drift.
STACK    ENV   SAVED  DEFAULT BRANCH  DRIFT
network  prod  0      -               drifted
db       prod  0      -               unapplied
app      prod  0      -               clean
`
	if got := out.String(); got != want {
		t.Errorf("writ status printed:\n%s\nwant:\n%s", got, want)
	}
}
