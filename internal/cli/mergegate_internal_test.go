package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/server"
)

// writ plan sends --skip-merge-gate, prints the merge gate's answer that
// the merge request leaves the stack unchanged and exits 0, asks again
// while Writ plans the default branch, and prints a refusal and exits 1.
func TestPlanAtTheMergeGate(t *testing.T) {
	pause := gatePause
	gatePause = time.Millisecond
	t.Cleanup(func() { gatePause = pause })
	const head = "4002e9faed1836404b12bf9ee68089c9b88bf00b"
	gate := func(outcome string) server.MergeGate {
		return server.MergeGate{Outcome: outcome, Env: "prod", Stack: "network", Head: head}
	}
	refusal := func(outcome, says string) (int, any) {
		g := gate(outcome)
		return http.StatusConflict, server.RemotePlan{Format: server.FormatRemotePlan, MergeGate: &g,
			Diagnostics: []server.Diagnostic{{Severity: "error", Class: "usage", Message: says}}}
	}
	const closed = "network@prod has merged changes that are not applied. Apply plan 931d8c00 first, then retry this job."
	unchanged := gate(server.GateUnchanged)
	for _, c := range []struct {
		name    string
		skip    bool
		answers []func() (int, any)
		fails   bool
		out     string
		stderr  string
	}{
		{"unchanged", false, []func() (int, any){func() (int, any) {
			return http.StatusOK, server.RemotePlan{Format: server.FormatRemotePlan, OK: true, MergeGate: &unchanged, Diagnostics: []server.Diagnostic{}}
		}}, false, "This merge request leaves network@prod as it is at 4002e9fa, the head of the default branch, so Writ made no plan.\n", ""},
		{"closed", true, []func() (int, any){func() (int, any) { return refusal(server.GateClosed, closed) }}, true, "error: usage: " + closed + "\n", ""},
		{"planning, then closed", false, []func() (int, any){
			func() (int, any) { return refusal(server.GatePlanning, "Writ is planning") },
			func() (int, any) { return refusal(server.GatePlanning, "Writ is planning") },
			func() (int, any) { return refusal(server.GateClosed, closed) },
		}, true, "error: usage: " + closed + "\n", "writ: the merge gate holds the plan of network@prod while Writ plans the default branch; asking again in 1ms\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var mu sync.Mutex
			var bodies []map[string]any
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/v1/plans" {
					http.NotFound(w, r)
					return
				}
				b, _ := io.ReadAll(r.Body)
				var body map[string]any
				_ = json.Unmarshal(b, &body)
				mu.Lock()
				n := len(bodies)
				bodies = append(bodies, body)
				mu.Unlock()
				if n >= len(c.answers) {
					t.Errorf("plan request %d, want %d", n+1, len(c.answers))
					n = len(c.answers) - 1
				}
				status, doc := c.answers[n]()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(doc)
			}))
			defer s.Close()
			var out, errOut bytes.Buffer
			data := t.TempDir()
			a := New(Options{Dir: t.TempDir(), Server: s.URL, Env: "prod", Stdout: &out, Stderr: &errOut, LookupEnv: func(name string) (string, bool) {
				switch name {
				case "WRIT_ID_TOKEN":
					return "a-ci-token", true
				case "XDG_CONFIG_HOME", "XDG_DATA_HOME":
					return filepath.Join(data, name), true
				}
				return "", false
			}})
			err := a.RemotePlan(t.Context(), RemotePlanOptions{Repo: "infra", Commit: strings.Repeat("ab", 20), RemoteOptions: RemoteOptions{Stack: "network"}, SkipMergeGate: c.skip})
			if c.fails != errors.Is(err, ErrFailed) || !c.fails && err != nil {
				t.Fatalf("err %v\nstdout:\n%s\nstderr:\n%s", err, out.String(), errOut.String())
			}
			if out.String() != c.out {
				t.Errorf("stdout:\n%s\nwant:\n%s", out.String(), c.out)
			}
			if got := strings.Count(errOut.String(), c.stderr); c.stderr != "" && got != 2 {
				t.Errorf("stderr says %d times %q:\n%s", got, c.stderr, errOut.String())
			}
			if len(bodies) != len(c.answers) {
				t.Errorf("%d plan requests, want %d", len(bodies), len(c.answers))
			}
			for _, b := range bodies {
				if skip, _ := b["skip_merge_gate"].(bool); skip != c.skip {
					t.Errorf("the request's skip_merge_gate is %v, want %v", b["skip_merge_gate"], c.skip)
				}
			}
		})
	}
}
