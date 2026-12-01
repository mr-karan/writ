package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mr-karan/writ/internal/server"
)

// writ serve --check prints the listen address, whether drift checks run,
// and names each env where a plan with changes may match no approval rule,
// and so needs the default one approval.
func TestServeCheckDefaults(t *testing.T) {
	const base = `url = "http://127.0.0.1:8080"
database = "postgres://writ@/writ?host=/tmp"

issuer "gitlab" {
  kind     = "gitlab-ci"
  identity = "gitlab"
  url      = "https://gitlab.example.com"
}

team "eng" {
  issuer = "gitlab"
  match  = { project_id = ["1"] }
}

grant {
  teams  = ["eng"]
  stacks = ["*"]
  envs   = ["*"]
  can    = ["read", "plan"]
}

env "prod" {
  key = "prod.key"
}

env "sandbox" {
  key = "sandbox.key"
}
`
	const notice = "approvals: in env %s, a plan with changes that no rule matches needs 1 approval from someone other than its author; earlier versions needed none, and an approval rule with need = 0 keeps that\n"
	rule := func(envs, need string) string {
		return "approval {\n  stacks = [\"**\"]\n  envs   = [" + envs + "]\n  risks  = [\"create\", \"update\", \"replace\", \"delete\", \"data-loss\"]\n  need   = " + need + "\n}\n"
	}
	for _, tc := range []struct {
		name     string
		more     string
		want     []string
		dontWant []string
	}{
		{"no rule", "", []string{"listen: 127.0.0.1:7340\n", "drift: off\n", strings.Replace(notice, "%s", "prod, sandbox", 1)}, nil},
		{"prod covered", rule(`"prod"`, "1"), []string{strings.Replace(notice, "%s", "sandbox", 1)}, []string{"in env prod"}},
		{"every env covered, sandbox at need 0", rule(`"prod"`, "1") + rule(`"sandbox"`, "0"), nil, []string{"approvals: in env"}},
		{"listen set", `listen = "127.0.0.1:9000"`, []string{"listen: 127.0.0.1:9000\n"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, diags := server.ParseConfig("serve.hcl", []byte(base+tc.more+"\n"))
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			var out bytes.Buffer
			if err := printServeCheck(&out, "serve.hcl", cfg); err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("--check printed:\n%s\nwant %q", out.String(), w)
				}
			}
			for _, w := range tc.dontWant {
				if strings.Contains(out.String(), w) {
					t.Errorf("--check printed:\n%s\nwant no %q", out.String(), w)
				}
			}
		})
	}
}
