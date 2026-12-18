package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writ serve --check prints what merge request plans get in each env
// that sets merge_request_plans: none of provider_env or the listed
// variable names, and whether they refresh or skip refresh. It prints
// no secret path.
func TestServeCheckMergeRequestPlans(t *testing.T) {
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

env "aws" {
  key = "aws.key"
}

env "netbird" {
  key          = "netbird.key"
  provider_env = { NB_PAT = "/secrets/netbird_pat", TF_VAR_region = "/secrets/region" }
  merge_request_plans {
    provider_env = { NB_PAT = "/secrets/netbird_read_pat", TF_VAR_region = "/secrets/region" }
  }
}

env "nomad" {
  key          = "nomad.key"
  provider_env = { NOMAD_TOKEN = "/secrets/nomad_token" }
  merge_request_plans {
    provider_env = {}
    refresh      = false
  }
}

env "nomad-acl" {
  key = "nomad-acl.key"
  provider_env = {
    NOMAD_TOKEN               = "/secrets/nomad_token"
    TF_VAR_oidc_client_id     = "/secrets/oidc_client_id"
    TF_VAR_oidc_client_secret = "/secrets/oidc_client_secret"
  }
  merge_request_plans {
    provider_env = {
      TF_VAR_oidc_client_id     = "/secrets/oidc_client_id"
      TF_VAR_oidc_client_secret = "/secrets/oidc_client_secret"
    }
    refresh = false
  }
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
		"env netbird: merge request plans get NB_PAT, TF_VAR_region instead of provider_env and refresh\n",
		"env nomad: merge request plans get none of provider_env and skip refresh (-refresh=false)\n",
		"env nomad-acl: merge request plans get TF_VAR_oidc_client_id, TF_VAR_oidc_client_secret instead of provider_env and skip refresh (-refresh=false)\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("--check printed:\n%s\nwant %q", out.String(), want)
		}
	}
	if strings.Contains(out.String(), "env aws: merge request plans") || strings.Contains(out.String(), "netbird_read_pat") {
		t.Errorf("--check printed a merge_request_plans line for env aws, or leaked a secret path:\n%s", out.String())
	}
}

// Deprecated preview_provider_env and preview_refresh still pass --check,
// warn with their merge_request_plans replacement, and print the
// translated summary lines.
func TestServeCheckLegacyPreviewProviderEnv(t *testing.T) {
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
  provider_env         = { NB_PAT = "/secrets/netbird_pat" }
  preview_provider_env = { NB_PAT = "/secrets/netbird_read_pat" }
}

env "nomad" {
  key                  = "nomad.key"
  provider_env         = { NOMAD_TOKEN = "/secrets/nomad_token" }
  preview_provider_env = false
}

env "nomad-acl" {
  key = "nomad-acl.key"
  provider_env = {
    NOMAD_TOKEN           = "/secrets/nomad_token"
    TF_VAR_oidc_client_id = "/secrets/oidc_client_id"
  }
  preview_provider_env = {
    TF_VAR_oidc_client_id = "/secrets/oidc_client_id"
  }
  preview_refresh = false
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
		"env netbird: preview_provider_env is deprecated; replace it with merge_request_plans { provider_env = { ... } }",
		"env nomad: preview_provider_env = false is deprecated; replace it with merge_request_plans { provider_env = {}; refresh = false }",
		"env nomad-acl: preview_refresh is deprecated; set refresh = false inside merge_request_plans",
		"env netbird: merge request plans get NB_PAT instead of provider_env and refresh\n",
		"env nomad: merge request plans get none of provider_env and skip refresh (-refresh=false)\n",
		"env nomad-acl: merge request plans get TF_VAR_oidc_client_id instead of provider_env and skip refresh (-refresh=false)\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("--check printed:\n%s\nwant %q", out.String(), want)
		}
	}
}
