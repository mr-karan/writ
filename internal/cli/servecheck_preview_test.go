package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writ serve --check says what a preview gets in each env that keeps
// provider_env from previews: none of it with -refresh=false, or the
// names of a preview_provider_env map, with a refresh unless
// preview_refresh = false. It prints no path.
func TestServeCheckPreviewProviderEnv(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "serve.hcl")
	if err := os.WriteFile(config, []byte(`
url      = "https://writ.example.com"
listen   = "127.0.0.1:8443"
database = "postgres://writ@127.0.0.1:1/writ?connect_timeout=1"

issuer "gitlab" {
  kind     = "gitlab-ci"
  identity = "gitlab"
  url      = "https://gitlab.example.com"
}

team "eng" {
  issuer = "gitlab"
  match  = { project_id = ["4242"] }
}

env "netbird" {
  key                  = "netbird.key"
  provider_env         = { NB_PAT = "/secrets/netbird_pat", TF_VAR_region = "/secrets/region" }
  preview_provider_env = { NB_PAT = "/secrets/netbird_read_pat", TF_VAR_region = "/secrets/region" }
}

env "nomad" {
  key                  = "nomad.key"
  provider_env         = { NOMAD_TOKEN = "/secrets/nomad_token" }
  preview_provider_env = false
}

env "nomad-acl" {
  key = "nomad-acl.key"
  provider_env = {
    NOMAD_TOKEN               = "/secrets/nomad_token"
    TF_VAR_oidc_client_id     = "/secrets/oidc_client_id"
    TF_VAR_oidc_client_secret = "/secrets/oidc_client_secret"
  }
  preview_provider_env = {
    TF_VAR_oidc_client_id     = "/secrets/oidc_client_id"
    TF_VAR_oidc_client_secret = "/secrets/oidc_client_secret"
  }
  preview_refresh = false
}

env "dev" {
  key = "dev.key"
}

grant {
  teams  = ["eng"]
  stacks = ["*"]
  envs   = ["*"]
  can    = ["read", "plan"]
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := New(Options{Stdout: &out, Stderr: &out}).Serve(context.Background(), ServeOptions{Config: config, Check: true}); err != nil {
		t.Fatalf("--check: %v\n%s", err, out.String())
	}
	for _, want := range []string{
		"env netbird preview_provider_env sets NB_PAT, TF_VAR_region: a preview gets these in place of its provider_env and plans with refresh\n",
		"env nomad preview_provider_env = false: a preview gets none of its provider_env and plans with -refresh=false\n",
		"env nomad-acl preview_provider_env sets TF_VAR_oidc_client_id, TF_VAR_oidc_client_secret: a preview gets these in place of its provider_env and plans with -refresh=false\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("--check printed:\n%s\nwant %q", out.String(), want)
		}
	}
	if strings.Contains(out.String(), "env dev preview_provider_env") || strings.Contains(out.String(), "netbird_read_pat") {
		t.Errorf("--check printed a line for env dev, or a path of preview_provider_env:\n%s", out.String())
	}
}
