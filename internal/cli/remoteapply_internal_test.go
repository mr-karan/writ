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

	"github.com/mr-karan/writ/internal/server"
)

// standIn is a control plane for the client's side of an apply request.
// Its answers to POST /v1/runs are scripted, one for each request, until
// the plan has a run: then it answers every request with that run, as
// writ serve does. A "drop" or "503-proxy" answer starts the run when
// starts is set, as a commit that lands after the answer is lost does.
type standIn struct {
	*httptest.Server
	mu      sync.Mutex
	runs    []string
	starts  bool
	posts   int
	started bool
	// by is the person who started the run, when not the caller.
	by string
}

const standInRun = "LLGTGDJCKQ6LZQJWNBMA2ESMHV"

func newStandIn(t *testing.T, runs []string, starts bool) *standIn {
	t.Helper()
	s := &standIn{runs: runs, starts: starts}
	info := &server.RunInfo{ID: standInRun, Plan: "d3f700d860a97483a7ad509c31fe9e28", Status: "applying", Env: "prod", Stack: "network",
		Actor: server.Principal{Display: "alice"}, NamedBy: "plan", StartedAt: "2026-11-11T10:00:00Z"}
	reply := func(w http.ResponseWriter, status int, doc any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(doc)
	}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/runs":
			if r.Header.Get("Idempotency-Key") != "" {
				http.Error(w, "the client sent an apply key", http.StatusBadRequest)
				return
			}
			s.posts++
			if s.started {
				doc := server.RemoteRun{Format: server.FormatRemoteRun, OK: true, Run: info, Document: json.RawMessage("null"), Diagnostics: []server.Diagnostic{}}
				if s.by != "" {
					doc.Diagnostics = append(doc.Diagnostics, server.Diagnostic{Severity: "warning", Class: "state", Message: s.by + " started run " + standInRun})
				}
				reply(w, http.StatusAccepted, doc)
				return
			}
			answer := s.runs[0]
			s.runs = s.runs[1:]
			switch answer {
			case "202":
				s.started = true
				reply(w, http.StatusAccepted, server.RemoteRun{Format: server.FormatRemoteRun, OK: true, Run: info, Document: json.RawMessage("null"), Diagnostics: []server.Diagnostic{}})
			case "drop":
				s.started = s.starts
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					conn.Close()
				}
			case "503-proxy":
				s.started = s.starts
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte("<html>bad gateway</html>"))
			case "503":
				reply(w, http.StatusServiceUnavailable, map[string]any{"format": server.FormatRemoteRun, "ok": false,
					"diagnostics": []server.Diagnostic{{Severity: "error", Class: "state-io", Message: "the control database failed"}}})
			case "429":
				reply(w, http.StatusTooManyRequests, map[string]any{"format": server.FormatRemoteRun, "ok": false,
					"diagnostics": []server.Diagnostic{{Severity: "error", Class: "usage", Message: "Writ is running 2 applies"}}})
			case "409":
				reply(w, http.StatusConflict, map[string]any{"format": server.FormatRemoteRun, "ok": false,
					"diagnostics": []server.Diagnostic{{Severity: "error", Class: "state", Message: "plan d3f700d8 expired"}}})
			}
		case r.Method == "GET" && r.URL.Path == "/v1/runs/"+standInRun:
			done := *info
			done.Status, done.EndedAt = "applied", "2026-11-11T10:00:05Z"
			reply(w, http.StatusOK, server.RemoteRun{Format: server.FormatRemoteRun, OK: true, Run: &done, Document: json.RawMessage(`{"ok":true}`),
				Text: "Applied 1 change in 5ms.\n", Diagnostics: []server.Diagnostic{}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func standInApp(t *testing.T, url string, out *bytes.Buffer) *App {
	t.Helper()
	data := t.TempDir()
	return New(Options{Dir: t.TempDir(), Server: url, Stdout: out, LookupEnv: func(name string) (string, bool) {
		switch name {
		case "WRIT_ID_TOKEN":
			return "a-ci-token", true
		case "XDG_CONFIG_HOME", "XDG_DATA_HOME":
			return filepath.Join(data, name), true
		}
		return "", false
	}})
}

// After an answer that does not decide, writ apply --remote sends the
// same request again, and follows the run the plan has: the one this
// command started, or one that started before.
func TestRemoteApplyRetry(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		runs   []string
		starts bool
		by     string
		posts  int
		want   []string
		fails  bool
	}{
		{"a run that starts", []string{"202"}, false, "", 1, []string{"Run " + standInRun, "applied at"}, false},
		{"a late commit after a dropped connection", []string{"drop"}, true, "", 2,
			[]string{"got no answer", "starts no second run", "Run " + standInRun, "applied at"}, false},
		{"a dropped request that started nothing", []string{"drop", "202"}, false, "", 2, []string{"Run " + standInRun, "applied at"}, false},
		{"503 from a proxy after a commit", []string{"503-proxy"}, true, "", 2, []string{"Run " + standInRun, "applied at"}, false},
		{"503", []string{"503", "202"}, false, "", 2, []string{"Run " + standInRun, "applied at"}, false},
		{"429", []string{"429", "202"}, false, "", 2, []string{"Run " + standInRun, "applied at"}, false},
		{"a run another person started", nil, true, "bob", 1, []string{"warning: state: bob started run " + standInRun, "applied at"}, false},
		{"a refusal", []string{"409"}, false, "", 1, []string{"error: state: plan d3f700d8 expired"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			// Most cases wait out the client's pause before it asks again.
			t.Parallel()
			s := newStandIn(t, c.runs, c.starts)
			s.by = c.by
			s.started = c.by != ""
			var out bytes.Buffer
			a := standInApp(t, s.URL, &out)
			err := a.RemoteApply(context.Background(), RemoteApplyOptions{ID: "d3f700d860a97483a7ad509c31fe9e28"})
			if c.fails != errors.Is(err, ErrFailed) || !c.fails && err != nil {
				t.Fatalf("err %v\n%s", err, out.String())
			}
			for _, w := range c.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("the output lacks %q:\n%s", w, out.String())
				}
			}
			if s.posts != c.posts {
				t.Fatalf("%d requests to apply, want %d", s.posts, c.posts)
			}
		})
	}
}
