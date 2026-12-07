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
	"time"

	"github.com/mr-karan/writ/internal/server"
)

func applyingStandIn(t *testing.T) *httptest.Server {
	t.Helper()
	const id = "d3f700d860a97483a7ad509c31fe9e28"
	run := &server.RunInfo{ID: standInRun, Plan: id, Status: "applying", Env: "prod", Stack: "network",
		Actor: server.Principal{Display: "alice"}, ApprovedBy: []server.ApprovalInfo{}, NamedBy: "plan", StartedAt: "2026-11-11T10:00:00Z"}
	reply := func(w http.ResponseWriter, status int, doc any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(doc)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/runs":
			reply(w, http.StatusAccepted, server.RemoteRun{Format: server.FormatRemoteRun, OK: true, Run: run, Document: json.RawMessage("null"), Diagnostics: []server.Diagnostic{}})
		case r.Method == "GET" && r.URL.Path == "/v1/runs/"+standInRun:
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// An interrupt while writ apply --remote --json follows its run writes
// nothing on stdout and returns an error, so writ writes the failure
// document.
func TestRemoteApplyJSONDetachIsAnError(t *testing.T) {
	s := applyingStandIn(t)
	var out bytes.Buffer
	a := standInApp(t, s.URL, &out)
	a.opts.Env = "prod"
	drain := make(chan struct{})
	a.opts.Drain = drain
	o := RemoteApplyOptions{JSON: true, ID: "d3f700d860a97483a7ad509c31fe9e28"}
	done := make(chan error, 1)
	go func() { done <- a.RemoteApply(context.Background(), o) }()
	close(drain)
	err := <-done
	if err == nil || errors.Is(err, ErrFailed) || !strings.Contains(err.Error(), "writ show --remote "+standInRun) {
		t.Fatalf("err %v, want an error that names the run", err)
	}
	if out.Len() != 0 {
		t.Fatalf("stdout holds %q, want nothing before the failure document", out.String())
	}
}

// A refusal whose body is not JSON, such as a proxy's error page, is not
// copied to stdout: it is an error, so writ writes the failure document.
func TestRemoteApplyRefusalNotJSON(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html>bad gateway</html>"))
	}))
	t.Cleanup(s.Close)
	for _, asJSON := range []bool{true, false} {
		var out bytes.Buffer
		a := standInApp(t, s.URL, &out)
		a.opts.Env = "prod"
		err := a.RemoteApply(context.Background(), RemoteApplyOptions{JSON: asJSON, ID: "d3f700d860a97483a7ad509c31fe9e28"})
		if err == nil || errors.Is(err, ErrFailed) {
			t.Fatalf("json %v: err %v, want an error that is not ErrFailed", asJSON, err)
		}
		if strings.Contains(out.String(), "<html>") {
			t.Fatalf("json %v: stdout holds the proxy's page:\n%s", asJSON, out.String())
		}
	}
}

func TestRemoteApplyChangedRunResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
	}{
		{"nothing to apply", http.StatusOK},
		{"started run", http.StatusAccepted},
		{"polled run", http.StatusOK},
		{"key outcome", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(server.VersionHeader, "9.9.9")
				w.Header().Set("Content-Type", "application/json")
				if tc.name == "polled run" && r.Method == http.MethodPost {
					w.WriteHeader(http.StatusAccepted)
					_ = json.NewEncoder(w).Encode(server.RemoteRun{Format: server.FormatRemoteRun, OK: true,
						Run: &server.RunInfo{ID: standInRun, Status: "applying"}})
					return
				}
				if tc.name == "key outcome" && r.URL.Path == "/v1/runs" {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"format":"writ.changed/v99","ok":true,"execution":{"id":"other","status":"applied"}}`))
			}))
			defer s.Close()
			for _, asJSON := range []bool{false, true} {
				var out bytes.Buffer
				a := standInApp(t, s.URL, &out)
				a.opts.Env = "prod"
				err := a.RemoteApply(context.Background(), RemoteApplyOptions{JSON: asJSON, ID: "d3f700d860a97483a7ad509c31fe9e28"})
				if err == nil || !strings.Contains(err.Error(), "install writ 9.9.9") {
					t.Errorf("json %v: got %v, want the version-skew error", asJSON, err)
				}
				if asJSON && out.Len() != 0 {
					t.Errorf("json mode printed an incompatible response: %s", out.String())
				}
			}
		})
	}
}

// A proxy's error page that keeps coming while writ polls a run is named,
// after pollMisses polls, as a page that is not JSON, with the run to
// follow, not as a version skew.
func TestRemoteApplyPollProxyPage(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(server.VersionHeader, "9.9.9")
		if r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(server.RemoteRun{Format: server.FormatRemoteRun, OK: true,
				Run: &server.RunInfo{ID: standInRun, Status: "applying"}})
			return
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html>bad gateway</html>"))
	}))
	defer s.Close()
	pause := pollPause
	pollPause = func(int) time.Duration { return time.Millisecond }
	t.Cleanup(func() { pollPause = pause })
	for _, asJSON := range []bool{false, true} {
		var out bytes.Buffer
		a := standInApp(t, s.URL, &out)
		a.opts.Env = "prod"
		err := a.RemoteApply(context.Background(), RemoteApplyOptions{JSON: asJSON, ID: "d3f700d860a97483a7ad509c31fe9e28"})
		if err == nil || !strings.Contains(err.Error(), "not JSON") || !strings.Contains(err.Error(), standInRun) || strings.Contains(err.Error(), "install writ") {
			t.Errorf("json %v: got %v, want an error naming the page and the run, not a version skew", asJSON, err)
		}
		if strings.Contains(out.String(), "<html>") {
			t.Errorf("json %v: stdout holds the proxy's page", asJSON)
		}
	}
}
