package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

// gatewayStandIn is a control plane behind a load balancer that ends a
// request it holds with a 504 or a 502 page. Its answers to the polls of
// a run or a plan are scripted, one for each poll: "504" and "502" are the
// load balancer's HTML pages, "running" is the run or plan still going,
// and the last answer ends it with its status.
type gatewayStandIn struct {
	*httptest.Server
	mu    sync.Mutex
	polls []string
	waits []string
}

func newGatewayStandIn(t *testing.T, polls []string) *gatewayStandIn {
	t.Helper()
	g := &gatewayStandIn{polls: polls}
	reply := func(w http.ResponseWriter, status int, doc any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(doc)
	}
	run := func(status string) *server.RunInfo {
		info := &server.RunInfo{ID: standInRun, Plan: "d3f700d860a97483a7ad509c31fe9e28", Status: status, Env: "prod", Stack: "network",
			Actor: server.Principal{Display: "alice"}, ApprovedBy: []server.ApprovalInfo{}, NamedBy: "plan", StartedAt: "2026-11-11T10:00:00Z"}
		if status != "applying" {
			info.EndedAt = "2026-11-11T10:09:00Z"
		}
		return info
	}
	plan := func(status string) *server.PlanInfo {
		return &server.PlanInfo{Ref: "PLANREF1", ID: "d3f700d860a97483a7ad509c31fe9e28", Status: status, Env: "prod",
			Stacks: []server.PlanStack{{Stack: "network"}}, Risks: []string{}}
	}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if r.Method == "POST" {
			switch r.URL.Path {
			case "/v1/runs":
				reply(w, http.StatusAccepted, server.RemoteRun{Format: server.FormatRemoteRun, OK: true, Run: run("applying"), Document: json.RawMessage("null"), Diagnostics: []server.Diagnostic{}})
			case "/v1/plans":
				reply(w, http.StatusAccepted, server.RemotePlan{Format: server.FormatRemotePlan, OK: true, Plan: plan("planning"), Diagnostics: []server.Diagnostic{}})
			default:
				http.NotFound(w, r)
			}
			return
		}
		g.waits = append(g.waits, r.URL.Query().Get("wait"))
		answer := g.polls[0]
		if len(g.polls) > 1 {
			g.polls = g.polls[1:]
		}
		switch answer {
		case "504", "502":
			w.Header().Set("Content-Type", "text/html")
			if answer == "504" {
				w.WriteHeader(http.StatusGatewayTimeout)
			} else {
				w.WriteHeader(http.StatusBadGateway)
			}
			_, _ = w.Write([]byte("<html><body>gateway timeout</body></html>"))
			return
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/runs/"):
			status := map[string]string{"running": "applying"}[answer]
			if status == "" {
				status = answer
			}
			reply(w, http.StatusOK, server.RemoteRun{Format: server.FormatRemoteRun, OK: status != "failed", Run: run(status), Document: json.RawMessage("null"),
				Text: "Apply ended: " + status + ".\n", Diagnostics: []server.Diagnostic{}})
		case strings.HasPrefix(r.URL.Path, "/v1/plans/"):
			status := map[string]string{"running": "planning"}[answer]
			if status == "" {
				status = answer
			}
			reply(w, http.StatusOK, server.RemotePlan{Format: server.FormatRemotePlan, OK: status != "failed", Plan: plan(status),
				Text: "Plan ended: " + status + ".\n", Diagnostics: []server.Diagnostic{}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(g.Close)
	return g
}

func (g *gatewayStandIn) seen() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.waits...)
}

// writ apply --remote and writ plan --remote follow a run or a plan
// through a load balancer that ends each held request with a 504 or a
// 502: each poll asks writ serve to hold it under 50 seconds, a gateway's
// answer is polled again, and the command exits 0 only for a run that
// applied or a plan that was made. With --json, stdout holds only the
// last document.
func TestFollowThroughGateway(t *testing.T) {
	pause, note := pollPause, pollNote
	pollPause = func(int) time.Duration { return time.Millisecond }
	t.Cleanup(func() { pollPause, pollNote = pause, note })
	for _, c := range []struct {
		name   string
		plan   bool
		polls  []string
		asJSON bool
		fails  bool
		want   string
	}{
		{"an apply through 504s", false, []string{"504", "running", "504", "502", "applied"}, false, false, "applied at"},
		{"an apply through 504s with --json", false, []string{"504", "504", "applied"}, true, false, `"status":"applied"`},
		{"a failed apply exits 1", false, []string{"504", "failed"}, false, true, "failed at"},
		{"a failed apply exits 1 with --json", false, []string{"502", "failed"}, true, true, `"status":"failed"`},
		{"a plan through 504s", true, []string{"504", "running", "504", "approved"}, false, false, "Plan ended: approved."},
		{"a failed plan exits 1", true, []string{"504", "failed"}, false, true, "Plan ended: failed."},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := newGatewayStandIn(t, c.polls)
			var out, errOut bytes.Buffer
			data := t.TempDir()
			a := New(Options{Dir: t.TempDir(), Server: g.URL, Env: "prod", Stdout: &out, Stderr: &errOut, LookupEnv: func(name string) (string, bool) {
				switch name {
				case "WRIT_ID_TOKEN":
					return "a-ci-token", true
				case "XDG_CONFIG_HOME", "XDG_DATA_HOME":
					return filepath.Join(data, name), true
				}
				return "", false
			}})
			var err error
			if c.plan {
				err = a.RemotePlan(context.Background(), RemotePlanOptions{JSON: c.asJSON, Repo: "infra", Commit: strings.Repeat("ab", 20), RemoteOptions: RemoteOptions{Stack: "network"}})
			} else {
				err = a.RemoteApply(context.Background(), RemoteApplyOptions{ID: "d3f700d860a97483a7ad509c31fe9e28", JSON: c.asJSON})
			}
			if c.fails != errors.Is(err, ErrFailed) || !c.fails && err != nil {
				t.Fatalf("err %v\nstdout:\n%s\nstderr:\n%s", err, out.String(), errOut.String())
			}
			if !strings.Contains(out.String(), c.want) {
				t.Errorf("stdout lacks %q:\n%s", c.want, out.String())
			}
			if c.asJSON {
				dec := json.NewDecoder(&out)
				var doc map[string]any
				if err := dec.Decode(&doc); err != nil || dec.More() {
					t.Fatalf("stdout is not one JSON document: %v", err)
				}
			}
			if !strings.Contains(errOut.String(), "answered 50") || !strings.Contains(errOut.String(), "again in") {
				t.Errorf("stderr does not say the poll is sent again:\n%s", errOut.String())
			}
			waits := g.seen()
			if len(waits) != len(c.polls) {
				t.Fatalf("%d polls, want %d", len(waits), len(c.polls))
			}
			for _, w := range waits {
				d, err := time.ParseDuration(w)
				if err != nil || d <= 0 || d >= 50*time.Second {
					t.Fatalf("a poll asked to wait %q, want a duration under 50s", w)
				}
			}
		})
	}
}

// writ apply --remote writes a run's log to stderr as writ serve reads it
// from OpenTofu: each poll reads the lines past those it has and holds
// until the next, and stdout holds the run once it ended, as before. A
// writ serve that keeps no log of a run is followed by the run alone.
func TestApplyFollowsTheRunLog(t *testing.T) {
	const plan = "d3f700d860a97483a7ad509c31fe9e28"
	for _, c := range []struct {
		name string
		// logs is set for a writ serve that keeps a log of a run.
		logs   bool
		asJSON bool
		// asked are the reads of the log, by their after, and seen the
		// lines stderr holds, in order.
		asked []string
		seen  []string
	}{
		{"the lines as they arrive", true, false, []string{"0", "2", "3"}, []string{"random_pet.p: create started", "random_pet.p: create complete after 2s", `random_id.i["(sensitive)"]: create complete after 0s`}},
		{"with --json, stdout keeps one document", true, true, []string{"0", "2", "3"}, []string{"random_pet.p: create started", "random_pet.p: create complete after 2s", `random_id.i["(sensitive)"]: create complete after 0s`}},
		{"a writ serve with no run log", false, false, []string{"0"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			var mu sync.Mutex
			var asked []string
			ended := false
			reply := func(w http.ResponseWriter, status int, doc any) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(doc)
			}
			run := func(status string) server.RemoteRun {
				info := &server.RunInfo{ID: standInRun, Plan: plan, Status: status, Env: "prod", Stack: "network", Actor: server.Principal{Display: "alice"},
					ApprovedBy: []server.ApprovalInfo{}, NamedBy: "plan", StartedAt: "2026-11-11T10:00:00Z"}
				out := server.RemoteRun{Format: server.FormatRemoteRun, OK: true, Run: info, Document: json.RawMessage("null"), Diagnostics: []server.Diagnostic{}}
				if status != "applying" {
					info.EndedAt, out.Text = "2026-11-11T10:09:00Z", "OpenTofu apply of network@prod\n"
				}
				return out
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.Method == "POST" && r.URL.Path == "/v1/runs":
					reply(w, http.StatusAccepted, run("applying"))
				case r.URL.Path == "/v1/runs/"+standInRun+"/log":
					asked = append(asked, r.URL.Query().Get("after"))
					if !c.logs {
						reply(w, http.StatusNotFound, map[string]any{"format": "writ.error/v0", "ok": false, "diagnostics": []server.Diagnostic{{Severity: "error", Class: "usage", Message: "no route"}}})
						return
					}
					log := server.RunLog{Format: server.FormatRunLog, OK: true, Run: standInRun, Status: "applying", Lines: []string{}, Diagnostics: []server.Diagnostic{}}
					switch r.URL.Query().Get("after") {
					case "0":
						log.Lines, log.Next = c.seen[:2], 2
					case "2":
						log.Lines, log.Next = c.seen[2:], 3
					default:
						log.Status, log.Next, ended = "applied", 3, true
					}
					reply(w, http.StatusOK, log)
				case r.URL.Path == "/v1/runs/"+standInRun:
					if c.logs && !ended {
						t.Error("the run was read before its log said it ended")
					}
					reply(w, http.StatusOK, run("applied"))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			var out, errOut bytes.Buffer
			data := t.TempDir()
			a := New(Options{Dir: t.TempDir(), Server: srv.URL, Env: "prod", Stdout: &out, Stderr: &errOut, LookupEnv: func(name string) (string, bool) {
				switch name {
				case "WRIT_ID_TOKEN":
					return "a-ci-token", true
				case "XDG_CONFIG_HOME", "XDG_DATA_HOME":
					return filepath.Join(data, name), true
				}
				return "", false
			}})
			if err := a.RemoteApply(context.Background(), RemoteApplyOptions{ID: plan, JSON: c.asJSON}); err != nil {
				t.Fatalf("err %v\nstdout:\n%s\nstderr:\n%s", err, out.String(), errOut.String())
			}
			if got := strings.Join(asked, " "); got != strings.Join(c.asked, " ") {
				t.Errorf("the log was read from lines %q, want %q", got, strings.Join(c.asked, " "))
			}
			if want := strings.Join(c.seen, "\n"); !strings.Contains(errOut.String(), want) || strings.Count(errOut.String(), "create started") != min(len(c.seen), 1) {
				t.Errorf("stderr holds the log's lines once and in order: false, want\n%s\nin\n%s", want, errOut.String())
			}
			for _, line := range c.seen {
				if strings.Contains(out.String(), line) {
					t.Errorf("stdout holds the log's line %q:\n%s", line, out.String())
				}
			}
			if c.asJSON {
				dec := json.NewDecoder(&out)
				var doc map[string]any
				if err := dec.Decode(&doc); err != nil || dec.More() || doc["format"] != server.FormatRemoteRun {
					t.Fatalf("stdout is not the run's one document: %v\n%s", err, out.String())
				}
			} else if !strings.Contains(out.String(), "OpenTofu apply of network@prod") || !strings.Contains(out.String(), "applied at") {
				t.Errorf("stdout lacks the run:\n%s", out.String())
			}
		})
	}
}
