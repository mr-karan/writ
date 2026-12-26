package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mr-karan/writ/internal/forge"
	"github.com/mr-karan/writ/internal/oidc/oidctest"
	"github.com/mr-karan/writ/internal/server"
)

// TestCAFileKeepsProxy checks that writ serve's calls to an issuer and to
// a forge go through HTTPS_PROXY with ca_file set, as they do without it.
func TestCAFileKeepsProxy(t *testing.T) {
	const child = "WRIT_TEST_CA_FILE_PROXY"
	if os.Getenv(child) == "" {
		// net/http reads the proxy variables once in a process, at the
		// first request, so the test needs a process of its own.
		cmd := exec.Command(os.Args[0], "-test.run=^TestCAFileKeepsProxy$", "-test.v", "-test.count=1")
		cmd.Env = append(os.Environ(), child+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "--- PASS: TestCAFileKeepsProxy") {
			t.Fatalf("in its own process: %v\n%s", err, out)
		}
		return
	}

	// The proxy refuses every call: which host it was asked for is enough.
	var asked atomic.Value
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Store(r.Method + " " + r.Host)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	dir := t.TempDir()
	ca, token := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "token")
	if err := os.WriteFile(ca, oidctest.New(t).CAPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte("a-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, caFile := range []string{"", ca} {
		issuers, err := server.Issuers(&server.Config{Issuers: []server.Issuer{{Name: "idp", URL: "https://idp.invalid", CAFile: caFile}}})
		if err != nil {
			t.Fatal(err)
		}
		gitlab, err := forge.NewGitLab(forge.GitLabOptions{URL: "https://forge.invalid", TokenFile: token, CAFile: caFile})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name, want string
			call       func() error
		}{
			{"issuer", "CONNECT idp.invalid:443", func() error {
				resp, err := issuers[0].Client.Get(issuers[0].URL)
				if err == nil {
					resp.Body.Close()
				}
				return err
			}},
			{"forge", "CONNECT forge.invalid:443", func() error {
				_, err := gitlab.Project(context.Background(), "acme/infra")
				return err
			}},
		} {
			asked.Store("nothing")
			err := tc.call()
			if got := asked.Load(); err == nil || got != tc.want {
				t.Errorf("%s with ca_file %q: the proxy was asked for %q, want %q; the call: %v", tc.name, caFile, got, tc.want, err)
			}
		}
	}
}
