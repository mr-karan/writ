//go:build nixos

package nixos

import (
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/oidc/oidctest"
)

// TestIssuer runs the loopback OIDC issuer for the NixOS VM test.
func TestIssuer(t *testing.T) {
	ctx, stop := signal.NotifyContext(t.Context(), syscall.SIGTERM)
	defer stop()
	issuer := oidctest.New(t)
	const publicURL = "https://127.0.0.1:7443"
	issuer.SetDiscovery(publicURL, publicURL+"/oauth/discovery/keys")
	claims := oidctest.GitLabJob(publicURL, "http://127.0.0.1:7340", time.Now())
	token := oidctest.Sign(issuer.Keys()[0], claims)
	write := func(name string, data []byte, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join("/run/writ-test", name), data, mode); err != nil {
			t.Fatal(err)
		}
	}
	write("issuer.pem", issuer.CAPEM(), 0o644)
	write("token", []byte(token), 0o600)
	write("issuer-address", []byte(issuer.URL[len("https://"):]), 0o644)
	<-ctx.Done()
}
