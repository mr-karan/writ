# Server config

Reference for every setting and block in a team's `writ serve` HCL config file. Every value must be a literal (no variables, functions, or `${...}`); secrets live in files on disk, and relative paths resolve from the config file's directory. See [Deploy and operate writ serve](deploy.md) to validate and run the server.

## Sample config

```hcl
// /etc/writ/serve
url           = "https://writ.example.com"
listen        = "0.0.0.0:443"
database      = "postgres://writ@/writ?host=/run/postgresql"
data          = "/var/lib/writ"
provider_uids = "61000-61063"
plan_ttl      = "24h"
session_ttl   = "12h"

tls {
  cert = "/var/lib/writ/tls/fullchain.pem"
  key  = "/var/lib/writ/tls/key.pem"
}

aws {
  region  = "eu-west-1"
  session = "1h"
}

limits {
  requests_per_second  = 10
  requests_per_address = 20
  plans_per_principal  = 4
  plans                = 8
  applies              = 4
  body                 = "16MiB"
  plan_timeout         = "30m"
  apply_start_timeout  = "10m"
  apply_timeout        = "4h"
  run_memory           = "4GiB"
  run_pids             = 1024
  run_cpus             = 2
  run_scratch          = "8GiB"
}

retention {
  audit = "400d"
  plans = "30d"
}

issuer "github" {
  kind     = "github-actions"
  identity = "github"
  url      = "https://token.actions.githubusercontent.com"
}

issuer "sso" {
  kind               = "people"
  identity           = "sso"
  url                = "https://idp.example.com"
  client_id          = "8f1c0b7e4d2a"
  client_secret_file = "/run/secrets/writ/oidc_client_secret"
  groups             = "userinfo"
}

forge "github" {
  kind            = "github"
  read_token_file = "/run/secrets/writ/github_read"
}

repo {
  name    = "infra"
  forge   = "github"
  project = "acme/infra"
}

team "infra_ci" {
  issuer = "github"
  match  = { repository_id = ["777001"] }
}

team "platform" {
  issuer = "sso"
  match  = { groups = ["acme/platform"] }
}

grant {
  teams  = ["infra_ci"]
  stacks = ["*"]
  envs   = ["staging", "prod"]
  can    = ["read", "plan"]
  risks  = []
}

grant {
  teams  = ["platform"]
  stacks = ["*"]
  envs   = ["staging", "prod"]
  can    = ["read", "plan", "apply"]
  risks  = ["create", "update", "replace", "delete"]
}

env "staging" {
  key        = "/var/lib/writ/keys/staging.key"
  plan_role  = "arn:aws:iam::111111111111:role/writ-plan"
  apply_role = "arn:aws:iam::111111111111:role/writ-apply"
}

env "prod" {
  key          = "/var/lib/writ/keys/prod.key"
  plan_role    = "arn:aws:iam::222222222222:role/writ-plan"
  apply_role   = "arn:aws:iam::222222222222:role/writ-apply"
  provider_env = { NOMAD_TOKEN = "/run/secrets/prod/nomad_token" }
}
```

For a GitLab CI team setup (`kind = "gitlab-ci"` and `kind = "gitlab"`), see [Set up GitLab CI](../ci/gitlab-ci.md).

## Top-level settings and blocks

| Key | Purpose, values, default, and limits |
| --- | --- |
| `url` | Public URL of `writ serve` and sole accepted token audience. Must be `https://`, or loopback `http://` behind a TLS proxy. Required. |
| `listen` | Bind address. Must be loopback when `tls` is omitted. Default `"127.0.0.1:7340"`. |
| `tls` | Optional block: `cert` and `key` PEM file paths. |
| `database` | Postgres DSN. Passwords forbidden in URL; use peer auth, `?passfile=`, or `PGPASSFILE` ([Deploy and operate writ serve](deploy.md#1-configure-postgres)). Required. |
| `data` | Working directory for server files. Default `"/var/lib/writ"`. |
| `state_key` | Path to an existing raw 32-byte state key file. Environments without their own `key` use it to seal HTTP state, saved plans, and secret sets. |
| `previous_state_keys` | Ordered list of paths to previous state key files. Writ tries them only to open data after the current key fails. Default `[]`. While the list contains any keys, Writ never creates a missing key file. |
| `provider_uids` | Unused UID range `"FIRST-LAST"` (`1000 <= first <= last < 2^31`, at most `65,536` UIDs, at least `limits.plans` UIDs). Required when any `env` sets a role or `tofu` is configured ([Run isolation and egress](run-isolation.md)). |
| `aws` | Block: `region`, optional `sts_endpoint`, optional `session` (`15m` to `12h`, default `15m`), optional `session_tags` (`true` or `false`, default `false`; `true` tags each role session with `writ:stack`, `writ:env`, `writ:run-kind`, and `writ:plan`, and needs `sts:TagSession` in each role's trust policy). Required when any `env` sets an AWS role ([AWS roles, credentials, and S3 state](aws-credentials.md)). |
| `plan_ttl` | Positive duration a plan stays live before expiring. Default `"24h"`. |
| `data_loss_types` | Resource types whose deletion or replacement adds the `data-loss` risk class. See [Data loss resource types](#data-loss-resource-types) for the built-in list. |
| `session_ttl` | Positive duration for human sessions with no refresh. Default `"12h"` ([Sign in and access](sign-in-and-access.md)). |
| `ui` | Optional block: `enabled` (`true` or `false`). Defaults to `true` when a `people` issuer exists; `enabled = true` is refused without one. |
| `limits` | Concurrency, size, timeout, and per-step run caps. See [limits](#limits). |
| `trusted_proxies` | Optional CIDR list of reverse proxies permitted to supply `X-Forwarded-For` ([API: Rate limits](api.md#rate-limits)). |
| `retention` | Optional block: `audit` and `plans`, each a positive duration or `"forever"`. `plans` defaults to `"90d"`; `audit` to `"forever"` ([Deploy and operate writ serve](deploy.md#3-configure-retention-optional)). |
| `issuer "NAME"` | Trusted OIDC issuer. See [issuer](#issuer). |
| `team "NAME"` | Claim-matching team rule. See [team and grant](#team-and-grant). |
| `grant` | Permission grant (numbered from 1). See [team and grant](#team-and-grant). |
| `env "NAME"` | Environment definition. See [env](#env). |
| `forge "NAME"` | Optional Git host. See [forge and repo](#forge-and-repo). |
| `repo` | Optional pinned repository block. Disables `POST /v1/repos`. See [forge and repo](#forge-and-repo). |
| `poll_every` | Default-branch poll interval (`>= 1s`). Default `"60s"`. |
| `tofu` | OpenTofu execution block. See [tofu and drift](#tofu-and-drift). |
| `drift` | Optional scheduled drift check block. Without one, drift checks run every `24h` when `tofu` is set and `limits.plans >= 2`. See [tofu and drift](#tofu-and-drift). |
| `egress_mode` | `"off"`, `"report"`, or `"enforce"` (requires `tofu`). Default `"report"` with `tofu`, `"off"` without ([Run isolation and egress](run-isolation.md#configure-egress-filtering)). |
| `provider_registries` | Allowed provider registry hostnames during cache fills under `report`/`enforce`. Default `["registry.opentofu.org", "registry.terraform.io"]`. |
| `notify "NAME"` | Optional Slack or webhook notifier. See [notify](#notify). |
| `policy` | Optional Rego policy sets block. See [policy](#policy). |

## Data loss resource types

`data_loss_types` accepts exact resource types and prefixes ending in `*`. Set the list to replace the defaults. To classify no resource types, set `data_loss_types = []`.

The default list covers `aws_db_instance`, `aws_rds_cluster`, `aws_ebs_volume`, `aws_s3_bucket`, `aws_dynamodb_table`, `aws_efs_file_system`, `aws_elasticache_*`, `aws_fsx_*`, `nomad_csi_volume`, `nomad_dynamic_host_volume`, `nomad_external_volume`, and `nomad_volume`.

Writ adds `data-loss` to a new plan when OpenTofu will delete a matching resource, including during replacement. An apply needs a grant that covers `data-loss`. The plan and the merge request comment show the risk. Plan again to classify changes in a saved plan under a different list.

## limits

All keys are optional; defaults match the sample config above. See [API: Rate limits](api.md#rate-limits), [API: Time limits](api.md#time-limits), and [Run isolation and egress](run-isolation.md#configure-per-step-resource-limits).

| Key | Purpose | Default | Valid range |
| --- | --- | --- | --- |
| `requests_per_second` | Per-principal API request rate | `10` | `>= 1` |
| `requests_per_address` | Per-client-address API request rate | `20` | `>= 1` |
| `plans_per_principal` | Concurrent plans per principal | `4` | `>= 1` |
| `plans` | Concurrent plans server-wide | `8` | `>= 1` (`>= 2` with a `drift` interval; below `2`, drift checks are off by default) |
| `applies` | Concurrent applies server-wide | `4` | `>= 1` |
| `body` | Max HTTP request body after gzip decompression | `"16MiB"` | `1B` to `2GiB` |
| `plan_timeout` | Max duration for commit fetch, UID wait, `init`, and `plan` | `"30m"` | Positive duration |
| `apply_start_timeout` | Max wait before an apply's first change starts | `"10m"` | Positive duration |
| `apply_timeout` | Max duration for `tofu apply` before `SIGINT` | `"4h"` | Positive duration |
| `run_memory` | Per-step cgroup memory cap | `"4GiB"` | `128MiB` to `1024GiB` |
| `run_pids` | Per-step cgroup process and thread cap | `1024` | `>= 64` |
| `run_cpus` | Per-step cgroup CPU quota | `2` | `0.1` to `1024` |
| `run_scratch` | Per-step polled scratch directory cap | `"8GiB"` | `64MiB` to `1024GiB` |

## issuer

See [Sign in and access](sign-in-and-access.md) for OAuth setup, `identity` sharing, and person IDs.

| Key | Purpose | Values / Default |
| --- | --- | --- |
| `kind` | Issuer protocol kind | `"github-actions"`, `"gitlab-ci"`, or `"people"`. Required. |
| `identity` | Lowercase provider name shared by issuers for the same Git host or IdP (never `"dev"`) | Required. |
| `url` | OIDC issuer URL (`https://`, or loopback `http://` for tests) | Required. |
| `ca_file` | PEM root CA bundle for `url` | Optional. |
| `client_id` | OAuth application client ID | Required for `kind = "people"`. |
| `client_secret_file` | File containing the OAuth client secret | Required for `kind = "people"`. |
| `groups` | Where to read the `groups` claim for `people` issuers | `"id_token"` (default) or `"userinfo"`. |

## team and grant

See [Sign in and access](sign-in-and-access.md#teams) for claim matching and `admin` scopes.

| Block | Key | Purpose and values |
| --- | --- | --- |
| `team "NAME"` | `issuer` | Name of a configured `issuer` block. Required. |
| `team "NAME"` | `match` | Map of claim names to non-empty lists of allowed strings (`/*` one segment, `/**` any depth; numbers/booleans as JSON text). Required. |
| `grant` | `teams` | Non-empty list of configured team names. |
| `grant` | `stacks` | Non-empty list of [stack patterns](#stack-patterns). |
| `grant` | `envs` | Non-empty list of configured environment names or `["*"]`. |
| `grant` | `can` | Non-empty list from `read`, `plan`, `apply`, `override`, `adopt`, `admin`. |
| `grant` | `risks` | Optional list from `create`, `update`, `replace`, `delete`, `data-loss` (checked for `apply` and `override`, default `[]`). |

### Stack patterns

Stack patterns split on `/`. Within a segment, `*`, `?`, and `[...]` match characters without crossing `/`. A standalone `**` segment matches zero or more segments (`data/**` matches `data`, `data/pg`, and `data/pg/replica`; `**` matches every stack). At most one `**` segment is allowed per pattern (`apps**` and `a/**/b/**` are refused).

## env

See [AWS roles, credentials, and S3 state](aws-credentials.md), [Run isolation and egress](run-isolation.md#configure-egress-filtering), and [Rotate or merge state keys](rotate-state-keys.md).

| Key | Purpose |
| --- | --- |
| `key` | Path to a raw 32-byte key file. Takes precedence over `state_key`. Required when `state_key` is omitted. |
| `plan_role` | Optional AWS IAM role ARN assumed for plans, drift checks, S3 index refreshes, and adoptions. |
| `apply_role` | Optional AWS IAM role ARN assumed for applies. |
| `stack_roles` | Optional repeated block: `stacks` (list of [stack patterns](#stack-patterns), required), `plan_role`, and `apply_role`. A stack takes the roles of the first block, in config order, that matches it, and the env's roles when none does. A block must set each role the env sets ([Per-stack roles](aws-credentials.md#per-stack-roles)). |
| `s3_endpoints` | Optional list of custom `https://` (or loopback `http://`) endpoint URLs allowed in `backend "s3"`. |
| `provider_env` | Optional map of environment variable names to secret file paths (read and masked per run; refuses `AWS_*`, `TF_*` except `TF_VAR_*`, `PLUGIN_*`, `WRIT_*`, `HOME`, `TMPDIR`). |
| `preview_provider_env` | Optional `true`, `false`, or a map of `provider_env` names to secret file paths. Default `true`. With `false` or a map, a plan gets `provider_env` only when it's of the default branch and its stack sources match those at the branch's head; any other plan is a `preview` that gets none of `provider_env`. With `false`, a preview runs `tofu plan -refresh=false` and gets only an empty value for a `TF_VAR_*` name whose variable has no default and takes a string. With a map, a preview gets the map's values, refreshes unless `preview_refresh = false`, and gets that empty value for a `provider_env` name the map leaves out. Each map name must be in `provider_env`. Drift checks keep `provider_env` and refresh, and `plan_role` is unchanged. Use it with `egress_mode = "enforce"`. See [Keep provider_env out of previews](aws-credentials.md#keep-provider_env-out-of-previews). |
| `preview_refresh` | Optional `true` or `false`, with a `preview_provider_env` map. Default `true`. With `false`, a preview runs `tofu plan -refresh=false`, for a provider that can't read with the map's values. |
| `egress` | Optional list of allowed `HOST`, `*.DOMAIN` (subdomains only, >= 2 labels), or IP/IPv6 with optional `:PORT` (default `443`) under `egress_mode` `report`/`enforce`. |

## forge and repo

See [Add a repository](repositories.md).

| Block | Key | Purpose and values |
| --- | --- | --- |
| `forge "NAME"` | `kind` | `"github"` or `"gitlab"`. Required. |
| `forge "NAME"` | `url` | Git host URL (`https://` or loopback `http://`). Defaults to `"https://github.com"` for `github`; required for `gitlab`. |
| `forge "NAME"` | `read_token_file` | File containing the read-only Git host token (re-read per call). Required. |
| `forge "NAME"` | `ca_file` | Optional PEM root CA bundle for `url`. |
| `forge "NAME"` | `write_token_file` | Optional file containing a token that posts plans back to merge requests and pull requests, as a comment, and a commit status for each apply (re-read per call). GitLab: `api` scope, Developer role. GitHub: Commit statuses: write and Pull requests: write. See [Merge request comments](../ci/merge-request-comments.md). |
| `forge "NAME"` | `merge_request_labels` | Optional `true` or `false`. Default `false`. With `true`, Writ labels each merge request or pull request with what its plans do, such as `writ: changes` or `writ: destroy`, using the write token. Needs `write_token_file` on the forge or on one of its `repo` blocks. See [Labels](../ci/merge-request-comments.md#labels). |
| `repo` | `name` | Unique repository name (`[a-z0-9][a-z0-9._-]*`). Required. |
| `repo` | `forge` | Name of a configured `forge` block. Required. |
| `repo` | `project` | `OWNER/REPO` (GitHub), `namespace/project` (GitLab), or numeric ID. Required. |
| `repo` | `path` | Optional subdirectory limiting stack discovery. |
| `repo` | `prefix` | Optional stack name prefix ending in `/`. |
| `repo` | `write_token_file` | Optional write token for this repository only, such as a GitLab project access token. Replaces the forge's `write_token_file`. |

## tofu and drift

See [Run isolation and egress](run-isolation.md) and [Drift checks](../use/drift.md).

| Block | Key | Purpose and values |
| --- | --- | --- |
| `tofu` | `binary` | OpenTofu 1.13.9 path or name on `PATH`. Required (requires `provider_uids`). |
| `tofu` | `plugin_cache` | Plugin cache directory outside `data`. Required. |
| `tofu` | `scratch_dir` | Per-run scratch directory outside `data`. Required. |
| `tofu` | `git` | Optional `git` path or name on `PATH` (must include `git-remote-http` and `git-remote-https`; needed for `git::https://` or `github.com/` modules). |
| `drift` | `every` | Drift check interval (`>= 1m`), or `"off"` for no drift checks. An interval requires `tofu` and `limits.plans >= 2`. Default `"24h"` when the config sets `tofu` and `limits.plans >= 2`, otherwise off. |

## notify

See [Configure notifications](../ci/notifications.md) for payload formats, signing, retries, and delivery bounds.

| Key | Purpose and values |
| --- | --- |
| `notify "NAME"` | Block label (`[a-z0-9_-]+`). |
| `kind` | `"slack"` (a Slack or Mattermost incoming webhook) or `"webhook"`. Required. |
| `url_file` | File containing an `https://` (or loopback `http://`) URL with no embedded credentials (read at startup). Required. |
| `secret_file` | Optional HMAC-SHA256 signing key file (`kind = "webhook"` only; read at startup). |
| `mentions` | Optional map of stable person IDs to Slack user IDs or Mattermost `@username` handles. Mentions the merger on default branch `ready-to-apply`, `plan-failed`, and `apply-failed` chat messages. |
| `events` | Non-empty subset of `drift`, `plan-failed`, `apply-failed`, `applied`, `outside-write`, `ready-to-apply`. |
| `envs` | Optional environment names or `["*"]` (default: all). |
| `stacks` | Optional [stack patterns](#stack-patterns) (default: all). |
| `drift_mode` | Optional `"on-change"` (default) or `"every-check"` (valid only when `events` includes `drift`). |

## policy

Host-side Rego directories loaded at startup (never from stack commits). See [Policy reference](../policies/reference.md) and [Write and test policies](../policies/write-a-policy.md).

| Key | Purpose | Default |
| --- | --- | --- |
| `timeout` | Max total duration per evaluation decision | `"10s"` |
| `memory` | Max added address space for the policy worker (`>= 64MiB`) | `"1GiB"` |
| `set "NAME"` | One or more policy sets (`[a-z0-9_-]+`) | |
| `set.dir` | Directory of `.rego` files (relative to config file; excludes `*_test.rego`; max `1 MiB` per set) | |
| `set.level` | `"mandatory"` (denies block), `"advisory"` (denies warn), or `"overridable"` (keeps the plan for review and allows a recorded override at apply) | `"mandatory"` |

## writ serve --dev defaults

| Area | Behavior |
| --- | --- |
| Store | SQLite `control.db` under `$XDG_DATA_HOME/writ/dev` (or `~/.local/share/writ/dev`). `--data DIR` moves it; `--database postgres://...` uses Postgres instead. |
| Listen | `127.0.0.1:7340` by default. `--listen` accepts loopback addresses only; `:0` picks an ephemeral port. |
| Identity | 32-byte random token created at startup, written with URL to `client.json` (`0600` in a `0700` dir). Full permissions: team `dev`, principal `dev/USER`. |
| Environments | Any valid name (`[a-z][a-z0-9_-]{0,62}`) works on demand and gets `keys/ENV.key` by default. Set `state_key` in the dev config to use a shared key. While `previous_state_keys` contains any keys, Writ never creates a missing key file. In that case, a new on-demand environment without a shared key fails until you provision its key file. `--env` defaults to `dev`. |
| Credentials | No AWS role assumption. Runs get `PATH=/usr/local/bin:/usr/bin:/bin` (prefixed with `tofu.git`'s dir if set), `AWS_EC2_METADATA_DISABLED=true`, the starting shell's `TF_VAR_*`, and a per-run `HOME`. |
| Isolation | No `provider_uids`: OpenTofu runs as your user. On Linux with namespaces, runs use the read-only filesystem view (no access to your other files) but share your network. On macOS, and on Linux without namespaces, OpenTofu has your user's filesystem and network access. |
| Temporary files | Without the filesystem view, each step gets a private `0700` temporary directory under `/tmp`, removed when the step ends. `HOME` stays under the data directory. These temporary files are outside `limits.run_scratch`. |
| Single instance | Refuses to start if another dev server answers for the same data directory. Clean shutdown removes `client.json`. |
| Control UI | `/ui/`, with a one-time 10-minute sign-in link printed at startup and by `writ ui`. |
| Repositories | `writ repo add .` registers a local Git repository. See [Add a repository](repositories.md). |
| Config | `--config FILE` accepts `forge`, `repo`, `poll_every`, `tofu`, `policy`, `state_key`, and `previous_state_keys`. |

## What writ serve --check refuses and warns on

`--check` prints the current key path for each environment and indicates when there are previous keys. It prints a line for each environment that sets `preview_provider_env` to `false` or a map, with the map's names:

```
env netbird preview_provider_env sets NB_PAT, TF_VAR_region: a preview gets these in place of its provider_env and plans with refresh
env nomad preview_provider_env = false: a preview gets none of its provider_env and plans with -refresh=false
env nomad-acl preview_provider_env sets TF_VAR_oidc_client_id, TF_VAR_oidc_client_secret: a preview gets these in place of its provider_env and plans with -refresh=false
```

_Printed by `TestServeCheckPreviewProviderEnv` on 2026-12-18._

When `state_key` is set or `previous_state_keys` contains any keys, startup and `--check` require readable, valid current and previous key files.

`--check` fails with source file and line on:

- Unknown or mistyped settings or blocks, and duplicate names.
- Undefined issuer, team, operation, risk class, or environment references; issuer missing `identity`.
- An environment with neither `key` nor `state_key`.
- Malformed `trusted_proxies` CIDRs or host bits set past prefix length.
- Invalid `drift` (`every < 1m`, or an interval with missing `tofu` or `limits.plans < 2`), empty `retention` values, `tofu` without `provider_uids`, or out-of-range `limits.run_*`.
- Invalid `egress_mode`, `report`/`enforce` without `tofu`, `report` (the default with `tofu`) or `enforce` with loopback `http://` `s3_endpoints`, invalid `egress` entries (single-label wildcards, loopback/link-local/metadata/multicast/unspecified/NAT64 IPs), or invalid `provider_registries` hostnames.
- Invalid stack patterns and `override` or `adopt` grants to a CI team.
- A `stack_roles` block without `stacks`, without a role, or missing a role its env sets; a `stack_roles` pattern that an earlier one covers (the same pattern, any pattern after `**`, or a stack name after a pattern that matches it).
- `aws.session` outside `15m` to `12h`, or `aws.session_tags` that isn't `true` or `false`.
- `env.preview_provider_env` that isn't `true`, `false`, or a map; an empty map; or a map name that isn't in the environment's `provider_env`.
- `env.preview_refresh` that isn't `true` or `false`; `preview_refresh = true` with `preview_provider_env = false`; or `preview_refresh = false` without a `preview_provider_env` map.

`--check` warns on:

- Missing `tls` block without `trusted_proxies`.
- A team matching a repo path without a numeric ID, or a CI team with an `apply` grant.
- Missing `provider_uids`; distinct issuer identities pointing to the same host.
- `env.egress` or `provider_registries` set while `egress_mode = "off"`.
- `notify` subscribing to `drift` while drift checks are off.
- `env.preview_provider_env` set to `false` or a map under `egress_mode` `off` or `report`, where a preview can send what it reads from the stack's state, and a map's credentials, to any host.
- Unenforceable cgroup run limits or unavailable seccomp filter ([Run isolation and egress](run-isolation.md#configure-per-step-resource-limits)).
