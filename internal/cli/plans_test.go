package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

func TestFailedPlanRetryUsesDefaultBranchOnlyForThatRef(t *testing.T) {
	for _, tc := range []struct {
		name, status, ref, suffix string
	}{
		{"refused branch plan", server.PlanRefused, "refs/heads/topic", ""},
		{"failed default-branch plan", server.PlanFailed, "refs/heads/trunk", " --default-branch --repo infra"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const id = "5be0c1d27f3a4e968b2d0a71c4f9e352"
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/plans/" + id:
					_ = json.NewEncoder(w).Encode(server.RemotePlan{Format: server.FormatRemotePlan, Plan: &server.PlanInfo{
						ID: id, Status: tc.status, Env: "prod", Stacks: []server.PlanStack{{Stack: "network"}},
						Source: server.PlanSourceInfo{Kind: server.SourceCommit, Repo: "infra", Ref: tc.ref, Commit: id, RefCheck: "on-ref"},
					}})
				case "/v1/repos/infra":
					_ = json.NewEncoder(w).Encode(server.RepoDoc{Format: server.FormatRepo, OK: true,
						Repo: server.RepoInfo{Name: "infra", DefaultBranch: "trunk"}})
				default:
					http.NotFound(w, r)
				}
			}))
			defer s.Close()
			var out, stderr bytes.Buffer
			a := standInApp(t, s.URL, &out)
			a.opts.Stderr = &stderr
			if err := a.Show(t.Context(), ShowOptions{ID: id}); !errors.Is(err, ErrFailed) {
				t.Fatalf("writ show returned %v, want a failed plan", err)
			}
			want := "Try: writ plan --remote --env prod --stack network" + tc.suffix
			if got := strings.TrimSpace(stderr.String()); got != want {
				t.Fatalf("retry hint = %q, want %q", got, want)
			}
		})
	}
}

func plansStandIn(t *testing.T, next string) (*httptest.Server, <-chan string, []byte) {
	t.Helper()
	queries := make(chan string, 1)
	plans := []server.PlanInfo{
		{ID: "5be0c1d27f3a4e968b2d0a71c4f9e352", Status: "ready", Env: "prod", Stacks: []server.PlanStack{{Stack: "network"}}, StartedBy: "ci",
			Author: server.Principal{Display: "gitlab acme/infra #1849213 (alice)"}, RequestedAt: "2026-11-19T10:02:00Z"},
		{ID: "c0ffee00c0ffee00c0ffee00c0ffee00", Status: "applied", Env: "prod", Stacks: []server.PlanStack{{Stack: "app"}}, StartedBy: "person",
			Author: server.Principal{Display: "carol"}, RequestedAt: "2026-11-19T09:40:00Z"},
	}
	body, err := json.MarshalIndent(server.RemotePlans{
		Format: server.FormatRemotePlans, OK: true, Plans: plans, Next: next, Diagnostics: []server.Diagnostic{},
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	body = append(body, '\n')
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/plans" {
			http.NotFound(w, r)
			return
		}
		select {
		case queries <- r.URL.RawQuery:
		default:
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(s.Close)
	return s, queries, body
}

// writ plans --remote lists the plans of an environment with what started
// each, passes its filters to GET /v1/plans, and with --json prints the
// document writ serve sent.
func TestRemotePlans(t *testing.T) {
	s, queries, jsonBody := plansStandIn(t, "")
	var out bytes.Buffer
	a := standInApp(t, s.URL, &out)
	a.opts.Env = "prod"
	if err := a.RemotePlans(context.Background(), PlansOptions{Stack: "network", Status: "ready", StartedBy: "ci", Limit: 20}); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	select {
	case got := <-queries:
		if want := "env=prod&limit=20&stack=network&started_by=ci&status=ready"; got != want {
			t.Errorf("GET /v1/plans?%s, want ?%s", got, want)
		}
	default:
		t.Fatal("writ plans sent no request")
	}
	want := `PLAN                              REQUESTED             STACK    STATUS   STARTED BY  BY
5be0c1d27f3a4e968b2d0a71c4f9e352  2026-11-19T10:02:00Z  network  ready    ci          gitlab acme/infra #1849213 (alice)
c0ffee00c0ffee00c0ffee00c0ffee00  2026-11-19T09:40:00Z  app      applied  person      carol
`
	if out.String() != want {
		t.Errorf("writ plans --remote printed\n%s\nwant\n%s", out.String(), want)
	}

	out.Reset()
	if err := a.RemotePlans(context.Background(), PlansOptions{Limit: 50, JSON: true}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), jsonBody) {
		t.Errorf("writ plans --remote --json printed %q, want %q", out.Bytes(), jsonBody)
	}

	s, _, _ = plansStandIn(t, "Q1VSU09S")
	out.Reset()
	a = standInApp(t, s.URL, &out)
	a.opts.Env = "prod"
	if err := a.RemotePlans(context.Background(), PlansOptions{Limit: 2}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "More plans match: run the command again with --cursor Q1VSU09S\n") {
		t.Errorf("a page with more plans after it ends\n%s", out.String())
	}
}

// --started-by takes person or ci; a drift check is no plan of this list,
// and the refusal says where drift checks are.
func TestRemotePlansStartedByUsage(t *testing.T) {
	s, queries, _ := plansStandIn(t, "")
	var out bytes.Buffer
	a := standInApp(t, s.URL, &out)
	a.opts.Env = "prod"
	for value, says := range map[string]string{"drift": "drift checks are not plans, and GET /v1/drift lists them", "robot": "--started-by must be person or ci"} {
		err := a.RemotePlans(context.Background(), PlansOptions{StartedBy: value, Limit: 50})
		if _, ok := err.(*UsageError); !ok || !strings.Contains(err.Error(), says) {
			t.Errorf("--started-by %s: %v, want a usage error that says %q", value, err, says)
		}
	}
	select {
	case query := <-queries:
		t.Errorf("a refused command line asked writ serve for %s", query)
	default:
	}
}

// --hide-stale asks GET /v1/plans to leave out the stale plans, and a list
// that has them names a ready plan that a newer plan replaced stale, as
// the control UI does.
func TestRemotePlansStale(t *testing.T) {
	s, queries, _ := plansStandIn(t, "")
	var out bytes.Buffer
	a := standInApp(t, s.URL, &out)
	a.opts.Env = "prod"
	if err := a.RemotePlans(context.Background(), PlansOptions{HideStale: true, Limit: 50}); err != nil {
		t.Fatal(err)
	}
	if got, want := <-queries, "env=prod&hide_stale=true&limit=50"; got != want {
		t.Errorf("GET /v1/plans?%s, want ?%s", got, want)
	}

	body, err := json.Marshal(server.RemotePlans{Format: server.FormatRemotePlans, OK: true, Diagnostics: []server.Diagnostic{}, Plans: []server.PlanInfo{
		{ID: "5be0c1d27f3a4e968b2d0a71c4f9e352", Status: "ready", NewerPlan: "c0ffee00c0ffee00c0ffee00c0ffee00", Env: "prod",
			Stacks: []server.PlanStack{{Stack: "network"}}, StartedBy: "person", Author: server.Principal{Display: "carol"}, RequestedAt: "2026-11-19T10:02:00Z"},
		{ID: "c0ffee00c0ffee00c0ffee00c0ffee00", Status: "ready", Env: "prod",
			Stacks: []server.PlanStack{{Stack: "network"}}, StartedBy: "person", Author: server.Principal{Display: "carol"}, RequestedAt: "2026-11-19T10:05:00Z"},
		{ID: "0ddba11ec0ffee00c0ffee00c0ffee00", Status: "ready", SupersededBy: "c0ffee00c0ffee00c0ffee00c0ffee00", Env: "prod",
			Stacks: []server.PlanStack{{Stack: "app"}}, StartedBy: "person", Author: server.Principal{Display: "carol"}, RequestedAt: "2026-11-19T10:06:00Z"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	stale := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(stale.Close)
	out.Reset()
	a = standInApp(t, stale.URL, &out)
	a.opts.Env = "prod"
	if err := a.RemotePlans(context.Background(), PlansOptions{Limit: 50}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	// A plan that a newer plan of its merge request superseded is stale too.
	if len(lines) != 4 || !strings.Contains(lines[1], " stale ") || !strings.Contains(lines[2], " ready ") || !strings.Contains(lines[3], " stale ") {
		t.Errorf("writ plans --remote printed\n%s\nwant two stale plans and a ready one", out.String())
	}
}
