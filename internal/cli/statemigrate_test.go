package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

const pulledState = `{"version":4,"terraform_version":"1.13.9","serial":6,"lineage":"L","outputs":{},"resources":[]}`

// stateStandIn answers state requests as writ serve does and records
// each request body.
func stateStandIn(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var bodies []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := readAll(r)
		bodies = append(bodies, r.URL.Path+" "+string(b))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/state/migrate":
			_ = json.NewEncoder(w).Encode(server.StateMigrateDoc{Format: server.FormatStateMigrate, OK: true, Stack: "app", Env: "prod", Version: 1, Serial: 6, Lineage: "L",
				Repo: "infra", Commit: "4b825dc642cb6eb9a060e54bf8d69288fbee4904", Resources: 3, Diagnostics: []server.Diagnostic{{Severity: "warning", Class: "state", Message: server.AdoptLimit}}})
		case "/v1/state/move":
			_ = json.NewEncoder(w).Encode(server.StateMoveDoc{Format: server.FormatStateMove, OK: true, From: "app", To: "web", Env: "prod", Version: 1, Serial: 6, Lineage: "L",
				Diagnostics: []server.Diagnostic{}})
		case "/v1/state/pull":
			_ = json.NewEncoder(w).Encode(server.StatePullDoc{Format: server.FormatStatePull, OK: true, Stack: "app", Env: "prod", Version: 1, Serial: 6, Lineage: "L",
				State: json.RawMessage(pulledState), Diagnostics: []server.Diagnostic{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(s.Close)
	return s, &bodies
}

func readAll(r *http.Request) ([]byte, error) {
	var b bytes.Buffer
	_, err := b.ReadFrom(r.Body)
	return b.Bytes(), err
}

// writ state migrate sends the stack, the env, and the reason, and says
// what moved and what to do next.
func TestStateMigrate(t *testing.T) {
	s, bodies := stateStandIn(t)
	var out bytes.Buffer
	a := standInApp(t, s.URL, &out)
	a.opts.Env = "prod"
	if err := a.StateMigrate(context.Background(), StateMigrateOptions{Stack: "app", Reason: "move app to the http backend, OPS-412"}); err != nil {
		t.Fatal(err)
	}
	want := `/v1/state/migrate {"format":"writ.state-migrate-request/v0","env":"prod","stack":"app","reason":"move app to the http backend, OPS-412"}`
	if len(*bodies) != 1 || (*bodies)[0] != want {
		t.Fatalf("the requests: %q", *bodies)
	}
	for _, line := range []string{
		"Migrated serial 6 of app@prod, lineage L, from S3 to state version 1 on writ serve's http backend, read with the backend block of infra at 4b825dc6.",
		"The state index holds its 3 resources.",
		`Next: switch the stack's code to backend "http" {} and merge it`,
	} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("the output lacks %q:\n%s", line, &out)
		}
	}
}

func TestStateMove(t *testing.T) {
	s, bodies := stateStandIn(t)
	var out bytes.Buffer
	a := standInApp(t, s.URL, &out)
	a.opts.Env = "prod"
	if err := a.StateMove(t.Context(), StateMoveOptions{From: "app", To: "web", Reason: "Rename the directory"}); err != nil {
		t.Fatal(err)
	}
	const want = `/v1/state/move {"format":"writ.state-move-request/v0","env":"prod","from":"app","to":"web","reason":"Rename the directory"}`
	if len(*bodies) != 1 || (*bodies)[0] != want {
		t.Fatalf("requests: %q", *bodies)
	}
	if out.String() != "Moved state from app@prod to web@prod (version 1, serial 6, lineage L).\n" {
		t.Fatalf("output: %q", out.String())
	}
}

// writ state pull prints the state, or writes it to a new file that only
// its owner reads, and never replaces a file.
func TestStatePull(t *testing.T) {
	for _, tc := range []struct {
		name     string
		out      bool
		json     bool
		existing bool
		stdout   string
	}{
		{"to stdout", false, false, false, pulledState + "\n"},
		{"to stdout as JSON", false, true, false, `"state":` + pulledState},
		{"to a file", true, false, false, "Wrote state version 1 of app@prod, serial 6 of lineage L, to "},
		{"to a file, as JSON", true, true, false, `"state":null`},
		{"to a file that exists", true, false, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, bodies := stateStandIn(t)
			var out bytes.Buffer
			a := standInApp(t, s.URL, &out)
			a.opts.Env = "prod"
			o := StatePullOptions{JSON: tc.json, Stack: "app", Reason: "incident OPS-413"}
			if tc.out {
				o.Out = filepath.Join(t.TempDir(), "app.tfstate")
			}
			if tc.existing {
				if err := os.WriteFile(o.Out, []byte("mine"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			err := a.StatePull(context.Background(), o)
			if tc.existing {
				if b, _ := os.ReadFile(o.Out); err == nil || !strings.Contains(err.Error(), "exists") || string(b) != "mine" || len(*bodies) != 0 {
					t.Fatalf("a pull to a file that exists: %v, the file holds %q, %d requests", err, b, len(*bodies))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), tc.stdout) {
				t.Fatalf("stdout lacks %q:\n%s", tc.stdout, &out)
			}
			if !tc.out {
				return
			}
			fi, err := os.Stat(o.Out)
			if err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(o.Out); string(b) != pulledState+"\n" || fi.Mode().Perm() != 0o600 {
				t.Fatalf("the file holds %q with mode %v", b, fi.Mode().Perm())
			}
		})
	}
}
