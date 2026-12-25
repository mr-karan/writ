package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

// writ serve --check prints drift.every and aws.session as the config
// writes them, also when the number before the unit ends in 0.
func TestServeCheckDurations(t *testing.T) {
	for _, c := range []struct{ every, session string }{
		{"6h", "1h"},
		{"30m", "20m"},
		{"10m", "15m"},
		{"20h", "10h"},
		{"1h30m", "1h10m"},
		{"1m30s", "15m10s"},
		{"1h0m30s", "1h0m10s"},
	} {
		t.Run(c.every, func(t *testing.T) {
			cfg, diags := server.ParseConfig("/etc/writ/serve", []byte(`
url           = "https://writ.example.com"
listen        = "127.0.0.1:8443"
database      = "postgres://writ@127.0.0.1:1/writ"
provider_uids = "61000-61063"

issuer "gitlab" {
  kind     = "gitlab-ci"
  identity = "gitlab"
  url      = "https://gitlab.example.com"
}

team "eng" {
  issuer = "gitlab"
  match  = { project_id = ["4242"] }
}

env "prod" {
  key = "prod.key"
}

grant {
  teams  = ["eng"]
  stacks = ["*"]
  envs   = ["*"]
  can    = ["read", "plan"]
}

tofu {
  binary       = "tofu"
  plugin_cache = "/var/lib/writ-tofu/plugins"
  scratch_dir  = "/var/lib/writ-tofu/runs"
}

drift {
  every = "`+c.every+`"
}

aws {
  region  = "eu-west-1"
  session = "`+c.session+`"
}
`))
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			var out bytes.Buffer
			if err := printServeCheck(&out, "serve.hcl", cfg); err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{
				"drift: each stack@env is checked every " + c.every + "\n",
				", sessions of " + c.session + "\n",
			} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("no line with %q in:\n%s", want, out.String())
				}
			}
		})
	}
}
