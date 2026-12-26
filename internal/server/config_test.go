package server

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/authz"
	"github.com/mr-karan/writ/internal/control"
	"github.com/mr-karan/writ/internal/diag"
	"github.com/mr-karan/writ/internal/egress"
)

func TestParseConfigSample(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("testdata/serve.hcl")
	if err != nil {
		t.Fatal(err)
	}
	cfg, diags := ParseConfig("testdata/serve.hcl", src)
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	if len(diags) != 0 {
		t.Fatalf("warnings: %v", diags)
	}
	if cfg.URL != "https://writ.example.com" || cfg.TLS == nil || cfg.PlanTTL != 24*time.Hour || cfg.Retention.Audit != 400*24*time.Hour {
		t.Fatalf("got %+v", cfg)
	}
	if len(cfg.Policy.Teams) != 2 || cfg.Policy.Teams[0].Name != "infra_mr" || len(cfg.Policy.Grants) != 2 {
		t.Fatalf("policy %+v", cfg.Policy)
	}
	if g := cfg.Policy.Grants; !slices.Equal(g[0].Teams, []string{"infra_mr"}) || !slices.Equal(g[1].Teams, []string{"infra_operators"}) {
		t.Fatalf("grants out of order: %+v", g)
	}
	if cfg.Envs["prod"].ApplyRole != "arn:aws:iam::222222222222:role/writ-apply" || cfg.Limits.Applies != 4 {
		t.Fatalf("apply role %q, applies %d", cfg.Envs["prod"].ApplyRole, cfg.Limits.Applies)
	}
	if d := cfg.Policy.Decide([]string{"infra_mr"}, authz.Plan, []string{"network"}, "prod", nil); !d.Allowed {
		t.Fatal(d.Reason)
	}
	if cfg.Limits.Body != 16<<20 {
		t.Fatalf("limits %+v", cfg.Limits)
	}
	if got := cfg.Envs["staging"].S3Endpoints; !slices.Equal(got, []string{"https://s3.storage.example.com", "http://127.0.0.1:7070"}) || cfg.Envs["prod"].S3Endpoints != nil {
		t.Fatalf("s3_endpoints of staging %q and of prod %q", got, cfg.Envs["prod"].S3Endpoints)
	}
	prod := cfg.Envs["prod"]
	if prod.PlanRole != "arn:aws:iam::222222222222:role/writ-plan" || prod.ProviderEnv["NOMAD_TOKEN"] != "/run/secrets/prod/nomad_token" {
		t.Fatalf("prod %+v", prod)
	}
	if *cfg.AWS != (AWS{Region: "eu-west-1", Session: time.Hour}) || *cfg.ProviderUIDs != (UIDRange{First: 61000, Last: 61063}) {
		t.Fatalf("aws %+v, provider_uids %+v", cfg.AWS, cfg.ProviderUIDs)
	}
}

const minimal = `url = "http://127.0.0.1:8080"
listen = "127.0.0.1:8080"
database = "postgres://writ@/writ?host=/tmp"

issuer "gitlab" {
  kind = "gitlab-ci"
  identity = "gitlab"
  url = "https://gitlab.com"
}

team "mr" {
  issuer = "gitlab"
  match = { project_id = ["1"] }
}

grant {
  teams = ["mr"]
  stacks = ["*"]
  envs = ["prod"]
  can = ["plan"]
}

env "prod" {
  key = "keys/prod.key"
}

`

// edited is minimal with old replaced by new once, or with new added at
// the end when old is "".
func edited(t *testing.T, old, new string) string {
	t.Helper()
	if old == "" {
		return minimal + new + "\n"
	}
	src := strings.Replace(minimal, old, new, 1)
	if src == minimal {
		t.Fatalf("the edit %q matched nothing", old)
	}
	return src
}

func TestParseConfigErrors(t *testing.T) {
	t.Parallel()
	const key = `key = "keys/prod.key"`
	env := func(more string) string { return key + "\n  " + more }
	const people = "kind = \"people\"\n  client_id = \"c\"\n  client_secret_file = \"s\""
	const tofuBlock = "provider_uids = \"61000-61063\"\ntofu {\n  binary = \"tofu\"\n  plugin_cache = \"/var/lib/writ-tofu/plugins\"\n  scratch_dir = \"/var/lib/writ-tofu/runs\"\n}\n"
	tests := []struct {
		name, old, new, want string
	}{
		{"not a body", minimal, `[1]`, "argument or block definition required"},
		{"unknown egress_mode", "", `egress_mode = "on"`, `egress_mode must be "off", "report", or "enforce", not "on"`},
		{"egress_mode without tofu", "", `egress_mode = "report"`, "egress_mode applies to the OpenTofu runs, and the config has no tofu block"},
		{"egress not a list", key, env(`egress = "*.amazonaws.com"`), "egress of env prod must be a list [ ... ]"},
		{"egress wildcard too wide", key, env(`egress = ["*.com"]`), `env prod: egress item "*.com": a wildcard needs a domain of two labels or more`},
		{"egress loopback", key, env(`egress = ["127.0.0.1:5432"]`), `env prod: egress item "127.0.0.1:5432": the egress proxy never connects to a loopback address`},
		{"egress url", key, env(`egress = ["https://sts.amazonaws.com"]`), `env prod: egress item "https://sts.amazonaws.com": it is not HOST, *.DOMAIN, or an IP address`},
		{"provider_registries not a list", "", `provider_registries = "registry.opentofu.org"`, "provider_registries must be a list [ ... ]"},
		{"provider_registries url", "", `provider_registries = ["https://registry.opentofu.org"]`, `provider_registries item "https://registry.opentofu.org": it is not a registry's host name, such as registry.opentofu.org, as a lock file's provider address starts with`},
		{"provider_registries with a port", "", `provider_registries = ["registry.example.com:8443"]`, `provider_registries item "registry.example.com:8443": it is not a registry's host name`},
		{"egress with a loopback s3 endpoint", key, env("s3_endpoints = [\"http://127.0.0.1:7070\"]\n}\negress_mode = \"enforce\"\n" + tofuBlock + "env \"qa\" {\n  key = \"k\""), "env prod: s3_endpoints lists http://127.0.0.1:7070, a loopback address, which a run cannot reach from its own network namespace under egress_mode enforce"},
		{"unknown key", "", `lisen = "x"`, "the config has no field lisen"},
		{"unknown block", "", `listen_on { port = 1 }`, "the config has no field listen_on"},
		{"a block as an attribute", "", `tls = { cert = "c", key = "k" }`, "tls is a block in the config: write tls { ... }"},
		{"a named block as an attribute", "", `env = { qa = { key = "k" } }`, `env is a block in the config: write env "NAME" { ... }`},
		{"an attribute as a block", "", `url { host = "x" }`, "url is an attribute in the config: write url = ..."},
		{"a block with a label", "", `tls "main" { cert = "c" }`, "tls takes no label"},
		{"a named block without a name", "", `env { key = "k" }`, "env takes one label, its name"},
		{"a named block twice", "", `env "prod" { key = "k" }`, "the config names env prod twice"},
		{"a block twice", "", "limits { plans = 2 }\nlimits { plans = 3 }", "the config sets limits twice"},
		{"no tls off loopback", `listen = "127.0.0.1:8080"`, `listen = "0.0.0.0:8080"`, "needs tls"},
		{"http url off loopback", `url = "http://127.0.0.1:8080"`, `url = "http://writ.example.com"`, "url must be https"},
		{"url with a path", `url = "http://127.0.0.1:8080"`, `url = "https://writ.example.com/api"`, "url must be https"},
		{"missing url", "url = \"http://127.0.0.1:8080\"\n", ``, "the config needs url"},
		{"password in the database url", `postgres://writ@`, `postgres://writ:hunter2@`, "holds a password"},
		{"sqlite database", `postgres://writ@/writ?host=/tmp`, `/var/lib/writ/control.db`, "must be postgres"},
		{"unknown issuer kind", `kind = "gitlab-ci"`, `kind = "jenkins"`, "not one of"},
		{"people issuer without a client", `kind = "gitlab-ci"`, `kind = "people"`, "needs client_id"},
		{"people issuer without a secret", `kind = "gitlab-ci"`, "kind = \"people\"\n  client_id = \"c\"", "needs client_secret_file"},
		{"people issuer with other groups", `kind = "gitlab-ci"`, people + "\n  groups = \"ldap\"", "not \"userinfo\""},
		{"client of a CI issuer", `kind = "gitlab-ci"`, "kind = \"gitlab-ci\"\n  client_id = \"c\"", "client_id is for kind people"},
		{"CI issuer without an identity", "  identity = \"gitlab\"\n", ``, "issuer gitlab needs identity"},
		{"people issuer without an identity", "kind = \"gitlab-ci\"\n  identity = \"gitlab\"", people, "issuer gitlab needs identity"},
		{"identity of a host", `identity = "gitlab"`, `identity = "gitlab.com"`, "must be lowercase letters"},
		{"identity of the dev user", `identity = "gitlab"`, `identity = "dev"`, "and not dev"},
		{"issuer name of a host", `issuer "gitlab" {`, `issuer "gitlab.com" {`, `issuer name "gitlab.com" must be lowercase letters`},
		{"no issuer", "issuer \"gitlab\" {\n  kind = \"gitlab-ci\"\n  identity = \"gitlab\"\n  url = \"https://gitlab.com\"\n}\n", ``, "names no issuer, so no token can pass"},
		{"ui without a people issuer", "", `ui { enabled = true }`, "needs an issuer of kind people"},
		{"ui enabled not a bool", "", `ui { enabled = "yes" }`, "true or false"},
		{"ui enabled a number", "", `ui { enabled = 1 }`, "true or false"},
		{"ui with an unknown field", "", `ui { actions = [] }`, "ui has no field actions"},
		{"issuer over http", `url = "https://gitlab.com"`, `url = "http://gitlab.com"`, "must be https"},
		{"team of an unknown issuer", `issuer = "gitlab"`, `issuer = "github"`, "which no issuer block defines"},
		{"team with no rule", `match = { project_id = ["1"] }`, `match = {}`, "matches no claim"},
		{"team match not an object", `match = { project_id = ["1"] }`, `match = ["project_id"]`, "match of team mr must be an object"},
		{"team match with a computed key", `match = { project_id = ["1"] }`, `match = { (x) = ["1"] }`, "a key must be a name or a plain string"},
		{"team match with a key twice", `match = { project_id = ["1"] }`, `match = { project_id = ["1"], "project_id" = ["2"] }`, "sets project_id twice"},
		{"rule with no value", `project_id = ["1"]`, `project_id = []`, "lists no value"},
		{"no team", "team \"mr\" {\n  issuer = \"gitlab\"\n  match = { project_id = [\"1\"] }\n}\n", ``, "the config needs a team"},
		{"grant of an unknown team", `teams = ["mr"]`, `teams = ["mx"]`, "team mx"},
		{"grant of an unknown op", `can = ["plan"]`, `can = ["deploy"]`, "not one of read"},
		{"grant of an unknown env", `envs = ["prod"]`, `envs = ["qa"]`, "env qa"},
		{"grant of an unknown risk", `can = ["plan"]`, "can = [\"plan\"]\n  risks = [\"destroy\"]", "risk class"},
		{"grant without can", "  can = [\"plan\"]\n", ``, "grant 1 needs can"},
		{"no grant", "grant {\n  teams = [\"mr\"]\n  stacks = [\"*\"]\n  envs = [\"prod\"]\n  can = [\"plan\"]\n}\n", ``, "the config needs a grant"},
		{"bad stack glob", `stacks = ["*"]`, `stacks = ["["]`, "not a glob"},
		{"** inside a part", `stacks = ["*"]`, `stacks = ["apps**"]`, `grant 1: stack pattern "apps**" has ** inside the part "apps**"`},
		{"two **", `stacks = ["*"]`, `stacks = ["a/**/b/**"]`, `grant 1: stack pattern "a/**/b/**" holds ** more than once`},
		{"empty stack pattern", `stacks = ["*"]`, `stacks = [""]`, `grant 1: stack pattern "" is empty`},
		{"stacks not a list", `stacks = ["*"]`, `stacks = "*"`, "stacks must be a list"},
		{"interpolated string", `url = "http://127.0.0.1:8080"`, `url = "http://${x}"`, "plain string"},
		{"a reference for a string", `url = "http://127.0.0.1:8080"`, `url = var.url`, "plain string"},
		{"missing envs", "env \"prod\" {\n  key = \"keys/prod.key\"\n}\n", ``, "names no env, so nothing can be planned"},
		{"duplicate key", `listen = "127.0.0.1:8080"`, "listen = \"127.0.0.1:8080\"\nlisten = \"127.0.0.1:8081\"", "attribute redefined"},
		{"bad duration", "", `plan_ttl = "a day"`, "must be a duration"},
		{"bad size", "", `limits { body = "16MB" }`, "must be a size"},
		{"bad role", key, env(`plan_role = "arn:aws:iam::1:role/p"`), "not an IAM role's ARN"},
		{"s3 endpoint over http", key, env(`s3_endpoints = ["http://s3.example.com"]`), `s3_endpoints lists "http://s3.example.com", which is not https://HOST, or http:// on a loopback address`},
		{"s3 endpoint with a query", key, env(`s3_endpoints = ["https://s3.example.com/?x=1"]`), "which is not https://HOST"},
		{"s3 endpoints not a list", key, env(`s3_endpoints = "https://s3.example.com"`), "s3_endpoints must be a list"},
		{"role without aws", key, env(`plan_role = "arn:aws:iam::111111111111:role/p"`), "needs aws"},
		{"role without provider_uids", key, env(`plan_role = "arn:aws:iam::111111111111:role/p"`), "needs provider_uids"},
		{"aws without region", "", `aws {}`, "aws needs region"},
		{"bad region", "", `aws { region = "Europe" }`, "not a region"},
		{"sts over http", "", "aws {\n  region = \"eu-west-1\"\n  sts_endpoint = \"http://sts.example.com\"\n}", "sts_endpoint must be https"},
		{"short session", "", "aws {\n  region = \"eu-west-1\"\n  session = \"5m\"\n}", "from 15m to 12h"},
		{"provider_env AWS name", key, env(`provider_env = { AWS_ACCESS_KEY_ID = "/k" }`), "starts with AWS_"},
		{"provider_env HOME", key, env(`provider_env = { HOME = "/k" }`), "own directory"},
		{"provider_env TMPDIR", key, env(`provider_env = { TMPDIR = "/k" }`), "own directory"},
		{"provider_env WRIT_ name", key, env(`provider_env = { WRIT_DATA = "/k" }`), "starts with WRIT_"},
		{"provider_env PLUGIN_ name", key, env(`provider_env = { PLUGIN_PROTOCOL_VERSIONS = "/k" }`), "is a plugin setting"},
		{"merge_request_plans empty block", key, env(`merge_request_plans {}`), "env prod: merge_request_plans needs provider_env"},
		{"merge_request_plans missing provider_env", key, env("merge_request_plans {\n    refresh = false\n  }"), "env prod: merge_request_plans needs provider_env"},
		{"merge_request_plans provider_env not object", key, env("merge_request_plans {\n    provider_env = false\n  }"), "merge_request_plans.provider_env of env prod must be an object"},
		{"merge_request_plans empty provider_env without refresh", key, env("provider_env = { NB_PAT = \"/k\" }\n  merge_request_plans {\n    provider_env = {}\n  }"), "env prod: merge_request_plans sets provider_env = {} without refresh = false"},
		{"merge_request_plans empty provider_env with refresh true", key, env("provider_env = { NB_PAT = \"/k\" }\n  merge_request_plans {\n    provider_env = {}\n    refresh = true\n  }"), "env prod: merge_request_plans sets provider_env = {} with refresh = true"},
		{"merge_request_plans not in provider_env", key, env("provider_env = { NB_PAT = \"/k\" }\n  merge_request_plans {\n    provider_env = { NB_TOKEN = \"/r\" }\n  }"), "env prod: merge_request_plans.provider_env name NB_TOKEN is not in provider_env, whose values it replaces in merge request plans"},
		{"merge_request_plans without provider_env", key, env("merge_request_plans {\n    provider_env = { NB_PAT = \"/r\" }\n  }"), "merge_request_plans.provider_env name NB_PAT is not in provider_env"},
		{"merge_request_plans AWS name", key, env("merge_request_plans {\n    provider_env = { AWS_SECRET_ACCESS_KEY = \"/r\" }\n  }"), "merge_request_plans.provider_env name AWS_SECRET_ACCESS_KEY starts with AWS_"},
		{"merge_request_plans not a variable name", key, env("merge_request_plans {\n    provider_env = { \"NB-PAT\" = \"/r\" }\n  }"), `merge_request_plans.provider_env name "NB-PAT" is not an environment variable name`},
		{"merge_request_plans empty path", key, env("provider_env = { NB_PAT = \"/k\" }\n  merge_request_plans {\n    provider_env = { NB_PAT = \"\" }\n  }"), "merge_request_plans.provider_env.NB_PAT must not be empty"},
		{"merge_request_plans a reference", key, env("provider_env = { NB_PAT = \"/k\" }\n  merge_request_plans {\n    provider_env = { NB_PAT = var.read }\n  }"), "merge_request_plans.provider_env.NB_PAT must be a plain string"},
		{"merge_request_plans refresh a string", key, env("provider_env = { NB_PAT = \"/k\" }\n  merge_request_plans {\n    provider_env = { NB_PAT = \"/r\" }\n    refresh = \"no\"\n  }"), "env prod: merge_request_plans.refresh must be true or false"},
		{"merge_request_plans unknown field", key, env("merge_request_plans {\n    provider_env = {}\n    refresh = false\n    extra = true\n  }"), "merge_request_plans of env prod has no field extra"},
		{"merge_request_plans duplicate", key, env("merge_request_plans {\n    provider_env = {}\n    refresh = false\n  }\n  merge_request_plans {\n    provider_env = {}\n    refresh = false\n  }"), "env prod sets merge_request_plans twice"},
		{"merge_request_plans with preview_provider_env", key, env("preview_provider_env = false\n  merge_request_plans {\n    provider_env = {}\n    refresh = false\n  }"), "env prod sets both merge_request_plans and preview_provider_env; remove preview_provider_env"},
		{"merge_request_plans with preview_refresh", key, env("preview_refresh = false\n  merge_request_plans {\n    provider_env = {}\n    refresh = false\n  }"), "env prod sets both merge_request_plans and preview_refresh; remove preview_refresh"},
		{"preview_provider_env a string", key, env(`preview_provider_env = "no"`), "env prod: preview_provider_env must be true, false, or an object { NAME = FILE }"},
		{"preview_provider_env a list", key, env(`preview_provider_env = ["/k"]`), "env prod: preview_provider_env must be true, false, or an object { NAME = FILE }"},
		{"preview_provider_env empty", key, env("provider_env = { NB_PAT = \"/k\" }\n  preview_provider_env = {}"), "env prod: preview_provider_env = {} gives a merge request plan no credential and still refreshes"},
		{"preview_provider_env not in provider_env", key, env("provider_env = { NB_PAT = \"/k\" }\n  preview_provider_env = { NB_TOKEN = \"/r\" }"), "env prod: preview_provider_env name NB_TOKEN is not in provider_env, whose values it replaces in merge request plans"},
		{"preview_provider_env without provider_env", key, env(`preview_provider_env = { NB_PAT = "/r" }`), "preview_provider_env name NB_PAT is not in provider_env"},
		{"preview_provider_env AWS name", key, env(`preview_provider_env = { AWS_SECRET_ACCESS_KEY = "/r" }`), "preview_provider_env name AWS_SECRET_ACCESS_KEY starts with AWS_"},
		{"preview_provider_env not a variable name", key, env(`preview_provider_env = { "NB-PAT" = "/r" }`), `preview_provider_env name "NB-PAT" is not an environment variable name`},
		{"preview_provider_env empty path", key, env("provider_env = { NB_PAT = \"/k\" }\n  preview_provider_env = { NB_PAT = \"\" }"), "preview_provider_env.NB_PAT must not be empty"},
		{"preview_provider_env a reference", key, env("provider_env = { NB_PAT = \"/k\" }\n  preview_provider_env = { NB_PAT = var.read }"), "preview_provider_env.NB_PAT must be a plain string"},
		{"preview_refresh a string", key, env("provider_env = { NB_PAT = \"/k\" }\n  preview_provider_env = { NB_PAT = \"/r\" }\n  preview_refresh = \"no\""), "env prod: preview_refresh must be true or false"},
		{"preview_refresh true with false", key, env("preview_provider_env = false\n  preview_refresh = true"), "env prod: preview_refresh = true needs preview_provider_env to be a map: with false, a merge request plan has no credential to refresh with"},
		{"preview_refresh false with true", key, env("preview_provider_env = true\n  preview_refresh = false"), "env prod: preview_refresh = false needs preview_provider_env to be a map: with true, a merge request plan gets provider_env and refreshes"},
		{"preview_refresh false alone", key, env("preview_refresh = false"), "env prod: preview_refresh = false needs preview_provider_env to be a map"},
		{"bad uid range", "", `provider_uids = "61000"`, "provider_uids must be a range"},
		{"system uids", "", `provider_uids = "0-63"`, "provider_uids must be a range"},
		{"too few uids", "", "provider_uids = \"61000-61003\"", "fewer than limits.plans"},
		{"more than 65536 uids", "", `provider_uids = "61000-126536"`, "provider_uids must be a range"},
		{"uids past 2^31", "", `provider_uids = "2147483000-2147483648"`, "provider_uids must be a range"},
		{"a notify block with no name", "", `notify { url_file = "/u" }`, "notify takes one label, its name"},
		{"override to a CI team", `can = ["plan"]`, `can = ["plan", "override"]`, "gives override to team mr"},
		{"adopt to a CI team", `can = ["plan"]`, `can = ["plan", "adopt"]`, "gives adopt to team mr, whose issuer gitlab is a CI issuer"},
		{"trusted proxy not a CIDR", "", `trusted_proxies = ["10.0.0.1"]`, "must be a CIDR"},
		{"trusted proxy with host bits", "", `trusted_proxies = ["10.0.0.1/8"]`, "write 10.0.0.0/8"},
		{"trusted proxy in IPv6 form", "", `trusted_proxies = ["::ffff:10.0.0.0/104"]`, "write it as IPv4"},
		{"address limit of zero", "", `limits { requests_per_address = 0 }`, "limits.requests_per_address must be a whole number"},
		{"address limit of a negative number", "", `limits { requests_per_address = -1 }`, "limits.requests_per_address must be a whole number"},
		{"plan timeout not a duration", "", `limits { plan_timeout = "soon" }`, "limits.plan_timeout must be a duration"},
		{"apply timeout not a duration", "", `limits { apply_timeout = 4 }`, "limits.apply_timeout must be a plain string"},
		{"run memory not a size", "", `limits { run_memory = "4GB" }`, `limits.run_memory must be a size from 128MiB to 1024GiB, such as "4GiB", got "4GB"`},
		{"run memory too small", "", `limits { run_memory = "64MiB" }`, "limits.run_memory must be a size from 128MiB"},
		{"run memory too large", "", `limits { run_memory = "2048GiB" }`, "limits.run_memory must be a size from 128MiB to 1024GiB"},
		{"run memory a number", "", `limits { run_memory = 4294967296 }`, "limits.run_memory must be a plain string"},
		{"run scratch too small", "", `limits { run_scratch = "1MiB" }`, "limits.run_scratch must be a size from 64MiB to 1024GiB"},
		{"run pids too few", "", `limits { run_pids = 16 }`, "limits.run_pids must be at least 64: it counts every thread"},
		{"run pids zero", "", `limits { run_pids = 0 }`, "limits.run_pids must be a whole number"},
		{"run cpus zero", "", `limits { run_cpus = 0 }`, "limits.run_cpus must be a number of CPUs from 0.1 to 1024, such as 2 or 0.5"},
		{"run cpus a string", "", `limits { run_cpus = "2" }`, "limits.run_cpus must be a number of CPUs"},
		{"a repo with no forge", "", "repo {\n  name = \"infra\"\n  forge = \"gitlab\"\n  project = \"acme/infra\"\n}", "the config names no forge"},
		{"tofu without a binary", "", "tofu {\n  plugin_cache = \"/var/lib/writ-tofu/plugins\"\n  scratch_dir = \"/var/lib/writ-tofu/runs\"\n}", "tofu needs binary"},
		{"tofu without provider_uids", "", "tofu {\n  binary = \"tofu\"\n  plugin_cache = \"/var/lib/writ-tofu/plugins\"\n  scratch_dir = \"/var/lib/writ-tofu/runs\"\n}", "tofu needs provider_uids: a stack runs the code of any commit"},
		{"tofu with one directory for both", "", "tofu {\n  binary = \"tofu\"\n  plugin_cache = \"/t\"\n  scratch_dir = \"/t\"\n}", "must be two directories"},
		{"tofu plugin cache inside data", "", "provider_uids = \"61000-61063\"\ntofu {\n  binary = \"tofu\"\n  plugin_cache = \"/var/lib/writ/tofu\"\n  scratch_dir = \"/var/lib/writ-runs\"\n}", "tofu.plugin_cache /var/lib/writ/tofu is inside data"},
		{"drift without every", "", "provider_uids = \"61000-61063\"\ntofu {\n  binary = \"tofu\"\n  plugin_cache = \"/var/lib/writ-tofu/plugins\"\n  scratch_dir = \"/var/lib/writ-tofu/runs\"\n}\ndrift {}", "drift needs every"},
		{"drift every under a minute", "", "provider_uids = \"61000-61063\"\ntofu {\n  binary = \"tofu\"\n  plugin_cache = \"/var/lib/writ-tofu/plugins\"\n  scratch_dir = \"/var/lib/writ-tofu/runs\"\n}\ndrift { every = \"30s\" }", "drift.every must be at least 1m"},
		{"drift without tofu", "", "drift { every = \"6h\" }", "drift checks plan OpenTofu stacks, and this config has no tofu block"},
		{"drift every empty", "", tofuBlock + "drift { every = \"\" }", "drift.every is empty: set how often each stack is checked"},
		{"drift every zero", "", tofuBlock + "drift { every = \"0s\" }", "drift.every must be a duration"},
		{"drift with one plan slot", "", tofuBlock + "limits { plans = 1 }\ndrift { every = \"6h\" }", "drift checks need limits.plans of at least 2, and it is 1"},
		{"drift every a word", "", tofuBlock + "drift { every = \"never\" }", "drift.every must be a duration"},
		{"retention plans empty", "", `retention { plans = "" }`, `retention.plans is empty: set a duration such as "90d", or "forever"`},
		{"retention audit zero", "", `retention { audit = "0s" }`, "retention.audit must be a duration"},
		{"provider_env of another TF_ name", key, env(`provider_env = { TF_CLI_ARGS = "/k" }`), "is a plugin setting"},
		{"a forge of another kind", "", "forge \"corp\" {\n  kind = \"gitea\"\n  url = \"https://git.example.com\"\n  read_token_file = \"t\"\n}", `forge corp: kind "gitea" is not gitlab`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := edited(t, tt.old, tt.new)
			_, diags := ParseConfig("/etc/writ/serve", []byte(src))
			if !diags.HasErrors() || !strings.Contains(diagText(diags), tt.want) {
				t.Fatalf("got %v, want %q", diags, tt.want)
			}
			for _, d := range diags {
				if d.Severity == diag.Error && (d.Span.File != "/etc/writ/serve" || d.Span.Start.Line == 0) {
					t.Errorf("error without a file and line: %s at %s", d.Message, d.Span)
				}
			}
		})
	}
}

// An error points at the line and column of what is wrong, deep in the
// file, as writ serve --check prints it.
func TestParseConfigErrorPosition(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, old, new, at, want string
	}{
		{"a value", `can = ["plan"]`, `can = ["deploy"]`, `["deploy"]`, "not one of read"},
		{"a block's name", `env "prod" {`, `env "Prod" {`, `"Prod"`, `environment name "Prod"`},
		{"a value in an object", `project_id = ["1"]`, "project_id = [\"1\"]\n    \"ref\" = []", `[]`, "match.ref of team mr lists no value"},
		{"a syntax error", `teams = ["mr"]`, `teams = ["mr"] @`, `@`, "invalid character"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := edited(t, tt.old, tt.new)
			_, diags := ParseConfig("/etc/writ/serve", []byte(src))
			i := slices.IndexFunc(diags, func(d diag.Diagnostic) bool { return strings.Contains(d.Message, tt.want) })
			if i < 0 {
				t.Fatalf("no error %q in %v", tt.want, diags)
			}
			off := strings.Index(src, tt.new)
			if tt.at != "" {
				off += strings.Index(tt.new, tt.at)
			}
			line := strings.Count(src[:off], "\n") + 1
			if got := diags[i].Span; got.File != "/etc/writ/serve" || got.Start.Line != line {
				t.Fatalf("%q at %s, want line %d", diags[i].Message, got, line)
			}
			if tt.at != "" {
				col := off - strings.LastIndex(src[:off], "\n")
				if got := diags[i].Span.Start.Col; got != col {
					t.Fatalf("%q at column %d, want %d", diags[i].Message, got, col)
				}
			}
		})
	}
}

func TestParseConfigWarnings(t *testing.T) {
	t.Parallel()
	src := strings.Replace(minimal, `key = "keys/prod.key"`, "key = \"keys/prod.key\"\n  apply_role = \"arn:aws:iam::111111111111:role/writ-apply\"", 1)
	src += "aws { region = \"eu-west-1\" }\nprovider_uids = \"61000-61063\"\n"
	src = strings.Replace(src, `match = { project_id = ["1"] }`, `match = { project_path = ["acme/infra"] }`, 1)
	src = strings.Replace(src, `can = ["plan"]`, `can = ["plan", "apply"]`, 1)
	cfg, diags := ParseConfig("/etc/writ/serve", []byte(src))
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	text := diagText(diags)
	for _, want := range []string{"without project_id", "Remove apply from its grants"} {
		if !strings.Contains(text, want) {
			t.Errorf("no warning %q in %s", want, text)
		}
	}
	people := `issuer "sso" {
  kind               = "people"
  identity           = "sso"
  url                = "https://idp.example.com"
  client_id          = "c"
  client_secret_file = "/run/secrets/writ/oidc_client_secret"
}
team "ops" {
  issuer = "sso"
  match  = { groups = ["ops"] }
}
grant {
  teams = ["ops"]
  stacks = ["*"]
  envs = ["*"]
  can = ["apply"]
  risks = ["create"]
}
`
	_, pdiags := ParseConfig("/etc/writ/serve", []byte(minimal+people))
	if pdiags.HasErrors() {
		t.Fatal(pdiags)
	}
	if ptext := diagText(pdiags); strings.Contains(ptext, "team ops is a CI team. Remove apply") {
		t.Errorf("a people team's apply grant is reported as a CI grant: %s", ptext)
	}
	if strings.Contains(text, "set provider_uids") {
		t.Errorf("a config with provider_uids is warned to set them: %s", text)
	}
	_, diags = ParseConfig("/etc/writ/serve", []byte(minimal))
	if !strings.Contains(diagText(diags), "providers run as writ's own user") {
		t.Errorf("a config without provider_uids is not warned: %v", diags)
	}
	if !strings.Contains(diagText(diags), "trusted_proxies is not set") {
		t.Errorf("a config behind a proxy without trusted_proxies is not warned: %v", diags)
	}
	src = minimal + `trusted_proxies = ["127.0.0.1/32", "fd00::/8"]` + "\n"
	cfg2, diags := ParseConfig("/etc/writ/serve", []byte(src))
	if diags.HasErrors() || strings.Contains(diagText(diags), "trusted_proxies is not set") {
		t.Errorf("a config with trusted_proxies: %v", diags)
	}
	if fmt.Sprint(cfg2.TrustedProxies) != "[127.0.0.1/32 fd00::/8]" || cfg2.Limits.RequestsPerAddress != DefaultRequestsPerAddress {
		t.Errorf("trusted_proxies %v, requests_per_address %d", cfg2.TrustedProxies, cfg2.Limits.RequestsPerAddress)
	}
	if l := cfg2.Limits; l.PlanTimeout != 30*time.Minute || l.ApplyStartTimeout != 10*time.Minute || l.ApplyTimeout != 4*time.Hour {
		t.Errorf("time limits %s %s %s, want 30m 10m 4h by default", l.PlanTimeout, l.ApplyStartTimeout, l.ApplyTimeout)
	}
	if l := cfg2.Limits; l.RunMemory != 4<<30 || l.RunPids != 1024 || l.RunCPUs != 2 || l.RunScratch != 8<<30 {
		t.Errorf("run limits %d %d %v %d, want 4GiB, 1024, 2, and 8GiB by default", l.RunMemory, l.RunPids, l.RunCPUs, l.RunScratch)
	}
	cfg3, diags := ParseConfig("/etc/writ/serve", []byte(minimal+"limits {\n  run_memory = \"2GiB\"\n  run_pids = 512\n  run_cpus = 0.5\n  run_scratch = \"512MiB\"\n}\n"))
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	if l := cfg3.Limits; l.RunMemory != 2<<30 || l.RunPids != 512 || l.RunCPUs != 0.5 || l.RunScratch != 512<<20 {
		t.Errorf("run limits %d %d %v %d, want 2GiB, 512, 0.5, and 512MiB", l.RunMemory, l.RunPids, l.RunCPUs, l.RunScratch)
	}
	if cfg.Envs["prod"].Key != "/etc/writ/keys/prod.key" {
		t.Errorf("a relative key path is %s, want it under the config's directory", cfg.Envs["prod"].Key)
	}
}

// The warnings of one team come in the same order each time, so two runs
// of writ serve --check compare equal.
func TestParseConfigWarningOrder(t *testing.T) {
	t.Parallel()
	src := strings.Replace(minimal, `match = { project_id = ["1"] }`, `match = { project_path = ["acme/infra"], namespace_path = ["acme"] }`, 1)
	for range 50 {
		_, diags := ParseConfig("/etc/writ/serve", []byte(src))
		text := diagText(diags)
		namespace, project := strings.Index(text, "without namespace_id"), strings.Index(text, "without project_id")
		if namespace < 0 || project < namespace {
			t.Fatalf("want the warning of namespace_path, then of project_path:\n%s", text)
		}
	}
}

// A tofu.binary that is not a string is one error, printed once.
func TestParseConfigTofuBinaryOnce(t *testing.T) {
	t.Parallel()
	_, diags := ParseConfig("/etc/writ/serve", []byte(minimal+`provider_uids = "61000-61063"
tofu {
  binary       = 1
  plugin_cache = "/var/lib/writ-tofu/plugins"
  scratch_dir  = "/var/lib/writ-tofu/runs"
}
`))
	if n := strings.Count(diagText(diags), "tofu.binary must be a plain string"); n != 1 {
		t.Fatalf("the error is printed %d times, want 1:\n%s", n, diagText(diags))
	}
}

func TestParseConfigTofuBinaryEmpty(t *testing.T) {
	t.Parallel()
	_, diags := ParseConfig("/etc/writ/serve", []byte(minimal+`provider_uids = "61000-61063"
tofu {
  binary       = ""
  plugin_cache = "/var/lib/writ-tofu/plugins"
  scratch_dir  = "/var/lib/writ-tofu/runs"
}
`))
	if n := strings.Count(diagText(diags), "tofu.binary must not be empty"); n != 1 {
		t.Fatalf("the error is printed %d times, want 1:\n%s", n, diagText(diags))
	}
}

// HCL's other spellings read the same: comments of each kind, a quoted
// key, and a key set with a colon.
func TestParseConfigHCLForms(t *testing.T) {
	t.Parallel()
	src := strings.Replace(minimal, `match = { project_id = ["1"] }`, `match = {
    # a comment
    "project_id" = ["1"] // another
    user_login: ["alice"] /* and a third */
  }`, 1)
	src = strings.Replace(src, `key = "keys/prod.key"`, "key = \"keys/prod.key\"\n  provider_env = { \"DB_PASSWORD\" = \"secrets/db\" }", 1)
	cfg, diags := ParseConfig("/etc/writ/serve", []byte(src))
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	if m := cfg.Policy.Teams[0].Match; len(m) != 2 || m[0].Claim != "project_id" || m[1].Claim != "user_login" || m[1].Values[0] != "alice" {
		t.Fatalf("match %+v", m)
	}
	if e := cfg.Envs["prod"]; e.Key != "/etc/writ/keys/prod.key" || e.ProviderEnv["DB_PASSWORD"] != "/etc/writ/secrets/db" {
		t.Fatalf("env %+v", e)
	}
}

// Repositories parse, and are not warned about as not built.
func TestParseConfigRepos(t *testing.T) {
	t.Parallel()
	src := minimal + `forge "gitlab" {
  kind = "gitlab"
  url = "https://gitlab.com"
  read_token_file = "secrets/gitlab_read"
}
repo {
  name = "infra"
  forge = "gitlab"
  project = "acme/infra"
  path = "infra"
}
repo {
  name = "apps"
  forge = "gitlab.com"
  project = "acme/apps"
}
poll_every = "2m"
`
	cfg, diags := ParseConfig("/etc/writ/serve", []byte(src))
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	if len(cfg.Forges) != 1 || cfg.Forges[0].ReadTokenFile != "/etc/writ/secrets/gitlab_read" || len(cfg.Repos) != 2 || cfg.Repos[1].Name != "apps" || !cfg.PinRepos || cfg.PollEvery != 2*time.Minute {
		t.Fatalf("forges %+v, repos %+v, pinned %v, poll_every %s", cfg.Forges, cfg.Repos, cfg.PinRepos, cfg.PollEvery)
	}
	if cfg.Forges[0].WriteTokenFile != "" || cfg.Repos[0].WriteTokenFile != "" || cfg.Forges[0].MergeRequestLabels {
		t.Fatalf("a config with no write_token_file has one, or labels: %+v %+v", cfg.Forges[0], cfg.Repos[0])
	}
	t.Run("merge_request_labels", func(t *testing.T) {
		const read = `  read_token_file = "secrets/gitlab_read"`
		for _, tc := range []struct {
			name, forge, repo, err string
		}{
			{"with the forge's write token", read + "\n  write_token_file = \"secrets/gitlab_write\"\n  merge_request_labels = true", "", ""},
			{"with a repo's write token", read + "\n  merge_request_labels = true", "  path = \"infra\"\n  write_token_file = \"secrets/infra_write\"", ""},
			{"with no write token", read + "\n  merge_request_labels = true", "", "forge gitlab: merge_request_labels needs a write token"},
			{"not a bool", read + "\n  write_token_file = \"secrets/gitlab_write\"\n  merge_request_labels = \"yes\"", "", "forge gitlab: merge_request_labels must be true or false"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				text := strings.Replace(src, read, tc.forge, 1)
				if tc.repo != "" {
					text = strings.Replace(text, `  path = "infra"`, tc.repo, 1)
				}
				cfg, diags := ParseConfig("/etc/writ/serve", []byte(text))
				if tc.err != "" {
					if !strings.Contains(diagText(diags), tc.err) {
						t.Fatalf("diagnostics %v, want %q", diags, tc.err)
					}
					return
				}
				if diags.HasErrors() || !cfg.Forges[0].MergeRequestLabels {
					t.Fatalf("labels %v: %v", cfg.Forges[0].MergeRequestLabels, diags)
				}
			})
		}
	})
	t.Run("write_token_file", func(t *testing.T) {
		for _, tc := range []struct {
			name, edit, forge, repo, err string
		}{
			{"on the forge", `  read_token_file = "secrets/gitlab_read"
  write_token_file = "secrets/gitlab_write"`, "/etc/writ/secrets/gitlab_write", "", ""},
			{"on a repo", `  path = "infra"
  write_token_file = "secrets/infra_write"`, "", "/etc/writ/secrets/infra_write", ""},
			{"empty", `  read_token_file = "secrets/gitlab_read"
  write_token_file = ""`, "", "", "write_token_file must not be empty"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				old := `  read_token_file = "secrets/gitlab_read"`
				if strings.Contains(tc.edit, "path") {
					old = `  path = "infra"`
				}
				cfg, diags := ParseConfig("/etc/writ/serve", []byte(strings.Replace(src, old, tc.edit, 1)))
				if tc.err != "" {
					if !strings.Contains(diagText(diags), tc.err) {
						t.Fatalf("diagnostics %v, want %q", diags, tc.err)
					}
					return
				}
				if diags.HasErrors() || strings.Contains(diagText(diags), "write_token_file") {
					t.Fatal(diags)
				}
				if cfg.Forges[0].WriteTokenFile != tc.forge || cfg.Repos[0].WriteTokenFile != tc.repo {
					t.Fatalf("forge %q, repo %q", cfg.Forges[0].WriteTokenFile, cfg.Repos[0].WriteTokenFile)
				}
			})
		}
	})
	src += "repo {\n  name = \"infra\"\n  forge = \"gitlab\"\n  project = \"acme/other\"\n}\n"
	if _, diags := ParseConfig("/etc/writ/serve", []byte(src)); !strings.Contains(diagText(diags), "repos names infra twice") {
		t.Fatalf("a repository named twice: %v", diags)
	}
}

// A github forge reads github.com when it names no url, and takes
// another instance's url by the same rule as gitlab. A GitHub App's
// attributes are refused until the App is built.
func TestParseGitHubForge(t *testing.T) {
	t.Parallel()
	forge := func(body string) string {
		return minimal + "forge \"github\" {\n  kind = \"github\"\n  read_token_file = \"secrets/github_read\"\n" + body + "}\n" +
			"repo {\n  name = \"web\"\n  forge = \"github\"\n  project = \"acme/web\"\n}\n"
	}
	for _, tc := range []struct{ name, body, url string }{
		{"no url", "", "https://github.com"},
		{"an enterprise server", "  url = \"https://ghe.example.com/\"\n", "https://ghe.example.com"},
		{"a stand-in on loopback", "  url = \"http://127.0.0.1:9000\"\n", "http://127.0.0.1:9000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, diags := ParseConfig("/etc/writ/serve", []byte(forge(tc.body)))
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			if len(cfg.Forges) != 1 || cfg.Forges[0].Kind != control.GitHub || cfg.Forges[0].URL != tc.url || cfg.Forges[0].ReadTokenFile != "/etc/writ/secrets/github_read" {
				t.Fatalf("forges %+v", cfg.Forges)
			}
		})
	}
	for _, tc := range []struct{ name, body, want string }{
		{"plain http off loopback", "  url = \"http://ghe.example.com\"\n", "url must be https://HOST, or http:// on a loopback address"},
		{"a path", "  url = \"https://github.com/acme\"\n", "url must be https://HOST"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, diags := ParseConfig("/etc/writ/serve", []byte(forge(tc.body))); !strings.Contains(diagText(diags), tc.want) {
				t.Fatalf("got %v, want %q", diags, tc.want)
			}
		})
	}
	src := minimal + "forge \"github\" {\n  kind = \"github\"\n}\n"
	if _, diags := ParseConfig("/etc/writ/serve", []byte(src)); !strings.Contains(diagText(diags), "needs read_token_file, the file that holds a read-only token: a fine-grained token with Contents: read and Metadata: read") {
		t.Fatalf("no read token: %v", diags)
	}
}

// The dev config takes forge and repo blocks, which may name a local
// directory, poll_every, and a tofu block, and nothing else.
func TestParseDevConfig(t *testing.T) {
	t.Parallel()
	src := `forge "gitlab" {
  kind = "gitlab"
  url = "https://gitlab.com"
  read_token_file = "secrets/gitlab_read"
}
repo {
  name = "infra"
  forge = "gitlab"
  project = "acme/infra"
}
repo {
  name = "local"
  forge = "dir"
  project = "/srv/git/local"
}
poll_every = "5s"
tofu {
  binary = "/opt/tofu/bin/tofu"
  plugin_cache = "plugins"
  scratch_dir = "/var/tmp/writ-runs"
  git = "bin/git"
}
`
	cfg, diags := ParseDevConfig("/home/u/.config/writ/dev", []byte(src))
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	if len(cfg.Forges) != 1 || cfg.Forges[0].ReadTokenFile != "/home/u/.config/writ/secrets/gitlab_read" || len(cfg.Repos) != 2 || cfg.Repos[1].Forge != "dir" || !cfg.PinRepos || cfg.PollEvery != 5*time.Second || cfg.Text != src {
		t.Fatalf("dev config %+v", cfg)
	}
	if want := (Tofu{Binary: "/opt/tofu/bin/tofu", PluginCache: "/home/u/.config/writ/plugins", ScratchDir: "/var/tmp/writ-runs", Git: "/home/u/.config/writ/bin/git"}); cfg.Tofu == nil || *cfg.Tofu != want {
		t.Fatalf("dev tofu %+v, want %+v", cfg.Tofu, want)
	}
	for _, tt := range []struct{ src, want string }{
		{`listen = "127.0.0.1:1"`, "the dev config has no field listen"},
		{`env "prod" { key = "k" }`, "the dev config has no field env"},
		{"repo {\n  name = \"x\"\n  forge = \"dir\"\n  project = \"rel/path\"\n}", "absolute path"},
		{`poll_every = "10ms"`, "at least 1s"},
	} {
		_, diags := ParseDevConfig("/home/u/.config/writ/dev", []byte(tt.src))
		if !diags.HasErrors() || !strings.Contains(diagText(diags), tt.want) {
			t.Errorf("%s: got %v, want %q", tt.src, diags, tt.want)
		}
	}
}

// The dev config declares the team its grant names, so a plan's page and
// GET /v1/config name the team that may apply.
func TestDevConfigDeclaresItsTeam(t *testing.T) {
	t.Parallel()
	cfg := DevConfig(DevOptions{URL: "http://127.0.0.1:1", Data: t.TempDir()})
	for _, op := range []authz.Op{authz.Read, authz.Apply} {
		if got := cfg.Policy.TeamsWith(op, "net/core/vpc", "staging", authz.Risks); !slices.Equal(got, []string{DevTeam}) {
			t.Errorf("the teams that may %s every risk class: %v, want [%s]", op, got, DevTeam)
		}
	}
}

func diagText(l diag.List) string {
	var b strings.Builder
	for _, d := range l {
		b.WriteString(d.Message + "\n")
	}
	return b.String()
}

func TestCheckStackName(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", ".", "..", "a/..", "/a", "a//b", "-x/../y", strings.Repeat("a", 129)} {
		if CheckStackName(bad) == nil {
			t.Errorf("accepted stack name %q", bad)
		}
	}
	for _, good := range []string{"network", "data/pg", "e2e.serve_1"} {
		if err := CheckStackName(good); err != nil {
			t.Error(err)
		}
	}
}

func TestParseConfigPeople(t *testing.T) {
	t.Parallel()
	src := minimal + `issuer "sso" {
  kind = "people"
  identity = "gitlab"
  url = "https://gitlab.com"
  client_id = "8f1c0b7e4d2a"
  client_secret_file = "secrets/oidc"
  groups = "userinfo"
}
session_ttl = "8h"
`
	cfg, diags := ParseConfig("/etc/writ/serve", []byte(src))
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	sso := cfg.Issuers[1]
	if sso.Kind != "people" || sso.ClientID != "8f1c0b7e4d2a" || sso.ClientSecretFile != "/etc/writ/secrets/oidc" || !sso.GroupsFromUserinfo {
		t.Fatalf("issuer %+v", sso)
	}
	if !cfg.UI || cfg.SessionTTL != 8*time.Hour {
		t.Fatalf("ui %v, session_ttl %s", cfg.UI, cfg.SessionTTL)
	}
	off, diags := ParseConfig("/etc/writ/serve", []byte(strings.Replace(src, `session_ttl = "8h"`, `ui { enabled = false }`, 1)))
	if diags.HasErrors() || off.UI || off.SessionTTL != DefaultSessionTTL {
		t.Fatalf("ui %v, session_ttl %s, %v", off.UI, off.SessionTTL, diags)
	}
}

// The config sample in docs/server/config.md parses with no error and no warning.
func TestParseConfigTofu(t *testing.T) {
	t.Parallel()
	src := edited(t, "", "provider_uids = \"61000-61063\"\ntofu {\n  binary = \"tofu\"\n  plugin_cache = \"/var/lib/writ-tofu/plugins\"\n  scratch_dir = \"runs\"\n  git = \"git\"\n}\ndrift {\n  every = \"6h\"\n}")
	src = strings.Replace(src, `key = "keys/prod.key"`, "key = \"keys/prod.key\"\n  provider_env = { TF_VAR_region = \"/run/writ/region\" }", 1)
	cfg, diags := ParseConfig("/etc/writ/serve", []byte(src))
	if diags.HasErrors() {
		t.Fatal(diags)
	}
	want := Tofu{Binary: "tofu", PluginCache: "/var/lib/writ-tofu/plugins", ScratchDir: "/etc/writ/runs", Git: "git"}
	if cfg.Tofu == nil || *cfg.Tofu != want {
		t.Fatalf("tofu %+v, want %+v", cfg.Tofu, want)
	}
	if cfg.DriftEvery != 6*time.Hour {
		t.Fatalf("drift.every = %s, want 6h", cfg.DriftEvery)
	}
	if got := cfg.Envs["prod"].ProviderEnv["TF_VAR_region"]; got != "/run/writ/region" {
		t.Fatalf("provider_env TF_VAR_region = %q: a variable of an OpenTofu stack comes from provider_env", got)
	}
}

// egress_mode is report with a tofu block and off without one unless the
// config sets it, and an env's egress list is kept as written and parsed.
func TestParseConfigEgress(t *testing.T) {
	t.Parallel()
	const tofuBlock = "provider_uids = \"61000-61063\"\ntofu {\n  binary = \"tofu\"\n  plugin_cache = \"/var/lib/writ-tofu/plugins\"\n  scratch_dir = \"/var/lib/writ-tofu/runs\"\n}\n"
	for _, tc := range []struct {
		name, text string
		want       egress.Mode
	}{
		{"no tofu block", "", egress.Off},
		{"a tofu block", tofuBlock, egress.Report},
		{"a tofu block and off", tofuBlock + "egress_mode = \"off\"", egress.Off},
		{"a tofu block and enforce", tofuBlock + "egress_mode = \"enforce\"", egress.Enforce},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, diags := ParseConfig("/etc/writ/serve", []byte(edited(t, "", tc.text)))
			if diags.HasErrors() || cfg.EgressMode != tc.want {
				t.Fatalf("egress_mode %q, %v; want %q", cfg.EgressMode, diags, tc.want)
			}
		})
	}
	src := edited(t, "", tofuBlock+"egress_mode = \"enforce\"")
	src = strings.Replace(src, `key = "keys/prod.key"`, "key = \"keys/prod.key\"\n  egress = [\"*.amazonaws.com\", \"nomad.example.internal:80\"]", 1)
	cfg, diags := ParseConfig("/etc/writ/serve", []byte(src))
	if diags.HasErrors() || len(diags) > 1 {
		t.Fatal(diags)
	}
	prod := cfg.Envs["prod"]
	if cfg.EgressMode != egress.Enforce || !slices.Equal(prod.Egress, []string{"*.amazonaws.com", "nomad.example.internal:80"}) {
		t.Fatalf("egress_mode %q, egress of prod %q", cfg.EgressMode, prod.Egress)
	}
	if _, err := egress.ParseList(prod.Egress); err != nil {
		t.Fatal(err)
	}

	if want := []string{"registry.opentofu.org", "registry.terraform.io"}; !slices.Equal(cfg.ProviderRegistries, want) {
		t.Fatalf("provider_registries %q by default, want %q", cfg.ProviderRegistries, want)
	}
	cfg, diags = ParseConfig("/etc/writ/serve", []byte(src+"\nprovider_registries = [\"registry.example.com\"]\n"))
	if diags.HasErrors() || !slices.Equal(cfg.ProviderRegistries, []string{"registry.example.com"}) {
		t.Fatalf("provider_registries %q, %v", cfg.ProviderRegistries, diags)
	}

	// A loopback s3 endpoint, which a run in its own network namespace
	// cannot reach, is refused under the default report, and works off.
	loop := strings.Replace(edited(t, "", tofuBlock), `key = "keys/prod.key"`, "key = \"keys/prod.key\"\n  s3_endpoints = [\"http://127.0.0.1:7070\"]", 1)
	if _, diags := ParseConfig("/etc/writ/serve", []byte(loop)); !strings.Contains(diagText(diags), `env prod: s3_endpoints lists http://127.0.0.1:7070, a loopback address, which a run cannot reach from its own network namespace under egress_mode report; list an https endpoint, or set egress_mode = "off"`) {
		t.Errorf("a loopback s3 endpoint under the default report: %v", diags)
	}
	if _, diags := ParseConfig("/etc/writ/serve", []byte(loop+"egress_mode = \"off\"\n")); diags.HasErrors() {
		t.Errorf("a loopback s3 endpoint under egress_mode off: %v", diags)
	}

	// A list with egress_mode off has no effect, which --check says.
	src = strings.Replace(edited(t, "", tofuBlock+"egress_mode = \"off\""), `key = "keys/prod.key"`, "key = \"keys/prod.key\"\n  egress = [\"*.amazonaws.com\"]", 1)
	_, diags = ParseConfig("/etc/writ/serve", []byte(src+"\nprovider_registries = [\"registry.example.com\"]\n"))
	for _, want := range []string{
		"env prod sets egress, and egress_mode is off, so its runs keep the host's network",
		"provider_registries is set, and egress_mode is off, so a provider install asks any registry a lock file names; set egress_mode to report or enforce",
	} {
		if diags.HasErrors() || !strings.Contains(diagText(diags), want) {
			t.Errorf("lists under egress_mode off: %v, want %q", diags, want)
		}
	}
}

func TestDocsConfigSample(t *testing.T) {
	t.Parallel()
	doc, err := os.ReadFile("../../docs/server/config.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(doc), "## Sample config\n")
	if !ok {
		t.Fatal("docs/server/config.md has no section Sample config")
	}
	_, rest, ok = strings.Cut(rest, "```hcl\n")
	sample, _, closed := strings.Cut(rest, "```\n")
	if !ok || !closed {
		t.Fatal("the section has no hcl block")
	}
	_, diags := ParseConfig("/etc/writ/serve", []byte(sample))
	if len(diags) != 0 {
		t.Fatal(diags)
	}
}

// Each default that a setting overrides, and the settings that turn
// drift checks and plan retention off.
func TestParseConfigDefaults(t *testing.T) {
	t.Parallel()
	const tofuBlock = "provider_uids = \"61000-61063\"\ntofu {\n  binary = \"tofu\"\n  plugin_cache = \"/var/lib/writ-tofu/plugins\"\n  scratch_dir = \"/var/lib/writ-tofu/runs\"\n}\n"
	const day = 24 * time.Hour
	noListen := strings.Replace(minimal, "listen = \"127.0.0.1:8080\"\n", "", 1)
	for _, tc := range []struct {
		name   string
		src    string
		listen string
		plans  time.Duration
		audit  time.Duration
		drift  time.Duration
	}{
		{"defaults", noListen, "127.0.0.1:7340", 90 * day, 0, 0},
		{"listen", minimal, "127.0.0.1:8080", 90 * day, 0, 0},
		{"retention", minimal + "retention {\n  plans = \"30d\"\n  audit = \"400d\"\n}\n", "127.0.0.1:8080", 30 * day, 400 * day, 0},
		{"plans kept forever", minimal + "retention {\n  plans = \"forever\"\n  audit = \"forever\"\n}\n", "127.0.0.1:8080", 0, 0, 0},
		{"drift with tofu", minimal + tofuBlock, "127.0.0.1:8080", 90 * day, 0, day},
		{"drift with one plan slot", minimal + tofuBlock + "limits { plans = 1 }\n", "127.0.0.1:8080", 90 * day, 0, 0},
		{"drift every 6h", minimal + tofuBlock + "drift { every = \"6h\" }\n", "127.0.0.1:8080", 90 * day, 0, 6 * time.Hour},
		{"drift off", minimal + tofuBlock + "drift { every = \"off\" }\n", "127.0.0.1:8080", 90 * day, 0, 0},
		{"drift off without tofu", minimal + "drift { every = \"off\" }\n", "127.0.0.1:8080", 90 * day, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, diags := ParseConfig("/etc/writ/serve", []byte(tc.src))
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			if cfg.Listen != tc.listen || cfg.Retention.Plans != tc.plans || cfg.Retention.Audit != tc.audit || cfg.DriftEvery != tc.drift {
				t.Fatalf("listen %s, retention %+v, drift %s", cfg.Listen, cfg.Retention, cfg.DriftEvery)
			}
		})
	}
}

func TestStateKeyConfig(t *testing.T) {
	t.Parallel()
	const envKey = `  key = "keys/prod.key"`
	const shared = `state_key = "keys/shared.key"` + "\n" +
		`previous_state_keys = ["keys/old-prod.key", "/keys/old-staging.key"]` + "\n"
	for _, tc := range []struct {
		name, input, path string
	}{
		{"env key", minimal, "/etc/writ/keys/prod.key"},
		{"env key takes precedence", shared + minimal, "/etc/writ/keys/prod.key"},
		{"shared key", shared + strings.Replace(minimal, envKey, "", 1), "/etc/writ/keys/shared.key"},
		{"missing key", strings.Replace(minimal, envKey, "", 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, diags := ParseConfig("/etc/writ/serve.hcl", []byte(tc.input))
			if tc.path == "" {
				if !diags.HasErrors() || !strings.Contains(fmt.Sprint(diags), "set key in the env or state_key in the config") {
					t.Fatalf("expected a missing state key error, got %v", diags)
				}
				return
			}
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			if got := cfg.StateKeyPath(cfg.Envs["prod"]); got != tc.path {
				t.Fatalf("key path %q, want %q", got, tc.path)
			}
			if strings.HasPrefix(tc.input, shared) {
				if want := []string{"/etc/writ/keys/old-prod.key", "/keys/old-staging.key"}; !slices.Equal(cfg.PreviousStateKeys, want) {
					t.Fatalf("previous_state_keys = %q, want %q", cfg.PreviousStateKeys, want)
				}
			}
		})
	}
}

// merge_request_plans replaces provider_env and controls refresh for
// merge request plans. Legacy preview_provider_env and preview_refresh
// translate to the same setting with deprecation warnings. Under any
// egress_mode but enforce, --check warns that a merge request plan can
// still send out what it reads from state and any mapped values.
func TestParseConfigMergeRequestPlans(t *testing.T) {
	t.Parallel()
	const key = `key = "keys/prod.key"`
	const off = key + "\n  merge_request_plans {\n    provider_env = {}\n    refresh = false\n  }"
	const read = key + "\n  provider_env = { NB_PAT = \"/secrets/nb_pat\", TF_VAR_region = \"region\" }\n  merge_request_plans {\n    provider_env = { NB_PAT = \"secrets/nb_read_pat\" }\n  }"
	const readExplicit = key + "\n  provider_env = { NB_PAT = \"/secrets/nb_pat\", TF_VAR_region = \"region\" }\n  merge_request_plans {\n    provider_env = { NB_PAT = \"secrets/nb_read_pat\" }\n    refresh = true\n  }"
	const subset = key + "\n  provider_env = { NB_PAT = \"/secrets/nb_pat\", TF_VAR_region = \"region\" }\n  merge_request_plans {\n    provider_env = { NB_PAT = \"secrets/nb_read_pat\" }\n    refresh = false\n  }"
	const legacyOff = key + "\n  preview_provider_env = false"
	const legacyRead = key + "\n  provider_env = { NB_PAT = \"/secrets/nb_pat\", TF_VAR_region = \"region\" }\n  preview_provider_env = { NB_PAT = \"secrets/nb_read_pat\" }"
	const tofuBlock = "provider_uids = \"61000-61063\"\ntofu {\n  binary = \"tofu\"\n  plugin_cache = \"/var/lib/writ-tofu/plugins\"\n  scratch_dir = \"/var/lib/writ-tofu/runs\"\n}\n"
	const warning = "env prod sets merge_request_plans under egress_mode %s, so a merge request plan can still send what it reads from the stack's state to any host; set egress_mode = \"enforce\""
	const mapWarning = "env prod sets merge_request_plans under egress_mode %s, so a merge request plan can send its provider_env values and what it reads from the stack's state to any host; set egress_mode = \"enforce\""
	const enforce = tofuBlock + "egress_mode = \"enforce\"\n"
	readFiles := map[string]string{"NB_PAT": "/etc/writ/secrets/nb_read_pat"}
	empty := map[string]string{}
	for _, tc := range []struct {
		name, src string
		want      *MergeRequestPlans
		warns     []string
		noWarn    []string
	}{
		{"unset", edited(t, "", ""), nil, nil, []string{"merge_request_plans", "preview_provider_env"}},
		{"empty under egress_mode off", edited(t, key, off), &MergeRequestPlans{ProviderEnv: empty, Refresh: false}, []string{fmt.Sprintf(warning, "off")}, []string{"deprecated"}},
		{"empty under egress_mode report", edited(t, key, off) + tofuBlock, &MergeRequestPlans{ProviderEnv: empty, Refresh: false}, []string{fmt.Sprintf(warning, "report")}, []string{"deprecated"}},
		{"empty under egress_mode enforce", edited(t, key, off) + enforce, &MergeRequestPlans{ProviderEnv: empty, Refresh: false}, nil, []string{"merge_request_plans", "deprecated"}},
		{"map under egress_mode report", edited(t, key, read) + tofuBlock, &MergeRequestPlans{ProviderEnv: readFiles, Refresh: true}, []string{fmt.Sprintf(mapWarning, "report")}, []string{"deprecated"}},
		{"map under egress_mode enforce", edited(t, key, read) + enforce, &MergeRequestPlans{ProviderEnv: readFiles, Refresh: true}, nil, []string{"merge_request_plans", "deprecated"}},
		{"map with refresh = true", edited(t, key, readExplicit) + enforce, &MergeRequestPlans{ProviderEnv: readFiles, Refresh: true}, nil, []string{"merge_request_plans", "deprecated"}},
		{"map with refresh = false", edited(t, key, subset) + enforce, &MergeRequestPlans{ProviderEnv: readFiles, Refresh: false}, nil, []string{"merge_request_plans", "deprecated"}},
		{"legacy true", edited(t, key, key+"\n  preview_provider_env = true"), nil, []string{"preview_provider_env is deprecated; remove it"}, nil},
		{"legacy true with preview_refresh = true", edited(t, key, key+"\n  preview_refresh = true"), nil, []string{"env prod: preview_refresh is deprecated; remove it"}, nil},
		{"legacy false under egress_mode off", edited(t, key, legacyOff), &MergeRequestPlans{ProviderEnv: empty, Refresh: false}, []string{
			"env prod: preview_provider_env = false is deprecated; replace it with merge_request_plans { provider_env = {}; refresh = false }",
			fmt.Sprintf(warning, "off"),
		}, nil},
		{"legacy false under egress_mode enforce", edited(t, key, legacyOff) + enforce, &MergeRequestPlans{ProviderEnv: empty, Refresh: false}, []string{
			"env prod: preview_provider_env = false is deprecated; replace it with merge_request_plans { provider_env = {}; refresh = false }",
		}, []string{"egress_mode"}},
		{"legacy false with preview_refresh = false", edited(t, key, legacyOff+"\n  preview_refresh = false") + enforce, &MergeRequestPlans{ProviderEnv: empty, Refresh: false}, []string{
			"preview_provider_env = false is deprecated",
			"env prod: preview_refresh is deprecated; set refresh = false inside merge_request_plans",
		}, nil},
		{"legacy map under egress_mode report", edited(t, key, legacyRead) + tofuBlock, &MergeRequestPlans{ProviderEnv: readFiles, Refresh: true}, []string{
			"env prod: preview_provider_env is deprecated; replace it with merge_request_plans { provider_env = { ... } }",
			fmt.Sprintf(mapWarning, "report"),
		}, nil},
		{"legacy map with preview_refresh = true", edited(t, key, legacyRead+"\n  preview_refresh = true") + enforce, &MergeRequestPlans{ProviderEnv: readFiles, Refresh: true}, []string{
			"preview_provider_env is deprecated",
			"env prod: preview_refresh is deprecated; remove it or set refresh = true inside merge_request_plans",
		}, nil},
		{"legacy map with preview_refresh = false", edited(t, key, legacyRead+"\n  preview_refresh = false") + enforce, &MergeRequestPlans{ProviderEnv: readFiles, Refresh: false}, []string{
			"preview_provider_env is deprecated",
			"env prod: preview_refresh is deprecated; set refresh = false inside merge_request_plans",
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, diags := ParseConfig("/etc/writ/serve.hcl", []byte(tc.src))
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			got := cfg.Envs["prod"].MergeRequestPlans
			if (got == nil) != (tc.want == nil) {
				t.Fatalf("env prod's MergeRequestPlans = %+v, want %+v", got, tc.want)
			}
			if got != nil {
				if !maps.Equal(got.ProviderEnv, tc.want.ProviderEnv) || got.Refresh != tc.want.Refresh {
					t.Fatalf("env prod's MergeRequestPlans = %+v, want %+v", got, tc.want)
				}
			}
			text := diagText(diags)
			for _, w := range tc.warns {
				if !strings.Contains(text, w) {
					t.Fatalf("warnings %q, want %q", text, w)
				}
			}
			for _, nw := range tc.noWarn {
				if strings.Contains(text, nw) {
					t.Fatalf("unexpected warning %q in %q", nw, text)
				}
			}
		})
	}
}
