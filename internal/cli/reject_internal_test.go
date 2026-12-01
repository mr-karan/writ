package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

// writ reject --remote sends the reason to POST /v1/plans/{id}/reject and
// prints one line, or with --json the plan document as writ serve sent
// it. A reason out of bounds is a usage error that asks nothing.
func TestReject(t *testing.T) {
	const id = "931d8c00aa0b4c1d9e2f30415263748a"
	const why = "the subnet overlaps the VPN range"
	plan := server.RemotePlan{Format: server.FormatRemotePlan, OK: true, Diagnostics: []server.Diagnostic{}, Plan: &server.PlanInfo{ID: id, Status: server.PlanRejected, Env: "prod",
		Stacks: []server.PlanStack{{Stack: "app"}}, Rejection: &server.RejectionInfo{Person: "gitlab.com/user/2002", Display: "bob", Reason: why}}}
	for _, c := range []struct {
		name   string
		json   bool
		reason string
		want   string
		usage  bool
	}{
		{name: "human", reason: why, want: "Rejected plan " + id + " for prod (app): " + why + ".\n"},
		{name: "json", json: true, reason: why, want: `"status":"rejected"`},
		{name: "a reason too short", reason: "no", usage: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var asked int
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked++
				var body server.RejectRequest
				raw, _ := io.ReadAll(r.Body)
				if r.Method != http.MethodPost || r.URL.Path != "/v1/plans/"+id+"/reject" || json.Unmarshal(raw, &body) != nil || body.Reason != c.reason || body.Format != server.FormatRejectReq {
					t.Errorf("writ sent %s %s %s", r.Method, r.URL.Path, raw)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(plan)
			}))
			t.Cleanup(s.Close)
			var out bytes.Buffer
			a := standInApp(t, s.URL, &out)
			err := a.Reject(context.Background(), RejectOptions{JSON: c.json, ID: id, Reason: c.reason})
			if c.usage {
				var ue *UsageError
				if !errors.As(err, &ue) || asked != 0 {
					t.Fatalf("err %v after %d requests, want a usage error and none", err, asked)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.json && !strings.Contains(out.String(), c.want) || !c.json && out.String() != c.want {
				t.Fatalf("printed %q, want %q", out.String(), c.want)
			}
		})
	}
}
