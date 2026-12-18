# AWS roles, credentials, and S3 state

Have `writ serve` assume a read-only `plan_role` and write-capable `apply_role` via AWS STS, serving short-lived credentials over loopback. CI jobs and laptops have no AWS credentials, and CloudTrail records the requesting person or CI pipeline in `SourceIdentity`.

Requires a Linux host with its own AWS identity, `provider_uids` configured (`--check` refuses AWS roles without it), and the [`nftables` metadata firewall rule](run-isolation.md#2-block-the-instance-metadata-service-for-provider_uids) blocking `169.254.169.254` and `fd00:ec2::254`.

## Set up AWS roles and credentials

### 1. Configure `aws` and `env`

```hcl
provider_uids = "61000-61063"

aws {
  region = "eu-west-1"
  # session      = "15m"   # 15m to 12h, default 15m
  # session_tags = true    # default false; needs sts:TagSession in each role's trust policy
  # sts_endpoint = "https://sts.eu-west-1.amazonaws.com" # optional VPC interface endpoint
}

env "staging" {
  key        = "/var/lib/writ/keys/staging.key"
  plan_role  = "arn:aws:iam::000000000000:role/writ-staging-plan"
  apply_role = "arn:aws:iam::000000000000:role/writ-staging-apply"
}

env "prod" {
  key          = "/var/lib/writ/keys/prod.key"
  plan_role    = "arn:aws:iam::000000000000:role/writ-prod-plan"
  apply_role   = "arn:aws:iam::000000000000:role/writ-prod-apply"
  provider_env = { NOMAD_TOKEN = "/run/secrets/prod/nomad_token" }
}
```

- `aws.session` defaults to `15m` (STS minimum) and renews automatically on longer runs; each role's max session duration must be >= `aws.session`.
- `provider_env` maps env vars to secret files for non-AWS providers or `TF_VAR_*`. Prefixes `AWS_`, `TF_` (except `TF_VAR_`), `PLUGIN_`, `WRIT_`, plus `HOME` and `TMPDIR`, are refused.

### 2. Create IAM roles

Create a read-only `plan_role` and write-capable `apply_role` per env (or per stack group via [`stack_roles`](#per-stack-roles)). Enforcing read-only scope in IAM is your responsibility. Trust `writ serve` for `sts:AssumeRole` and `sts:SetSourceIdentity`:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": {
        "AWS": "arn:aws:iam::000000000000:role/writ-control-plane"
      },
      "Action": [
        "sts:AssumeRole",
        "sts:SetSourceIdentity"
      ]
    }
  ]
}
```

### 3. S3 state permissions (optional)

`backend "http" {}` stores state in Postgres; `backend "s3"` stores it in S3 (API requests can't override a stack's backend). For S3:

| Role | Required | Must not have |
| --- | --- | --- |
| `plan_role` | `s3:ListBucket`, `s3:GetObject` on state key | `s3:PutObject`, `s3:DeleteObject` on state key and `KEY.tflock` |
| `apply_role` | `s3:ListBucket`, `s3:GetObject`, `s3:PutObject` on state key and `KEY.tflock`, `s3:DeleteObject` on `KEY.tflock` | |

> **Security boundary:** Writ grants don't stop one stack's `backend "s3"` from pointing to another stack's key in the same env. Scope mutually untrusted S3 stacks with [`stack_roles`](#per-stack-roles) or separate environments.

### 4. Validate

```sh
writ serve --config /etc/writ/serve --check
```

Verifies STS config, prints every env and `stack_roles` ARN, and checks that `provider_uids` can't read `provider_env` files.

## Loopback credential endpoint and CloudTrail

- Runs receive `AWS_CONTAINER_CREDENTIALS_FULL_URI`, a per-run `AWS_CONTAINER_AUTHORIZATION_TOKEN`, and `AWS_EC2_METADATA_DISABLED=true`.
- Refresh occurs at <15m left, or 2/3 of `aws.session` if shorter (10m for `15m`); the AWS Go SDK refreshes 5m before expiry.
- Run exit revokes the bearer token; the [mask](secrets.md) scrubs every `SecretAccessKey` and `SessionToken` (including refreshes).
- Envs without `plan_role` get no AWS creds. Providers never inherit `writ serve`'s environment (pass `AWS_REGION` etc. via `provider_env`).

CloudTrail attribution (logged per STS call with `access_key_id`):

| Field | Value |
| --- | --- |
| `RoleSessionName` | `writ-WHO-ID` (`ci`, person name, or `drift` + plan ref, run ID, `adopt-...`, or `index-...`; max 64 chars keeping `ID`) |
| `SourceIdentity` | `gitlab-PROJECTID-PIPELINEID`, `github-REPOID-RUNID`, person ID (`gitlab-user-2002`), `writ-serve-drift`, or `writ-serve-index` |
| `DurationSeconds` | `aws.session` (default `15m`) |
| `Tags` | With `session_tags = true`: `writ:stack`, `writ:env`, `writ:run-kind`, `writ:plan` on applies (non-transitive). |

## Keep provider_env out of previews

`preview_provider_env` keeps `provider_env` for default-branch plans matching the live head. Every other plan is a preview, and gets what the setting gives it.

When a provider has a read-only token, map the provider's name to that token. Previews refresh with it, so data sources and `import` blocks work:

```hcl
env "netbird" {
  key                  = "/var/lib/writ/keys/netbird.key"
  provider_env         = { NB_PAT = "/run/secrets/netbird/pat" }
  preview_provider_env = { NB_PAT = "/run/secrets/netbird/read_pat" }
  egress               = ["netbird.example.com:443"]
}
```

When a provider has no read-only token, but the stacks need values from `provider_env` that aren't its credential, map only those values and set `preview_refresh = false`. Previews get no provider token and run `tofu plan -refresh=false`:

```hcl
env "nomad" {
  key = "/var/lib/writ/keys/nomad.key"
  provider_env = {
    NOMAD_TOKEN               = "/run/secrets/nomad/token"
    TF_VAR_oidc_client_id     = "/run/secrets/nomad/oidc_client_id"
    TF_VAR_oidc_client_secret = "/run/secrets/nomad/oidc_client_secret"
  }
  preview_provider_env = {
    TF_VAR_oidc_client_id     = "/run/secrets/nomad/oidc_client_id"
    TF_VAR_oidc_client_secret = "/run/secrets/nomad/oidc_client_secret"
  }
  preview_refresh = false
}
```

When the stacks need nothing from `provider_env` in a preview, set `preview_provider_env = false`. Previews get no value and run `tofu plan -refresh=false`:

```hcl
env "prod" {
  key                  = "/var/lib/writ/keys/prod.key"
  provider_env         = { NOMAD_TOKEN = "/run/secrets/prod/nomad_token" }
  preview_provider_env = false
}
```

- **Who gets `provider_env`:** default-branch plans matching the live head and drift checks (`plan_role` unchanged). PR/MR plans, other branches, ref-less commits, stale default-branch commits, and unreadable heads run as previews, which are never applied.
- **Preview with a map:** gets only the map's values. A `provider_env` name the map leaves out is left out, or gets `""` when it's a required string/untyped `TF_VAR_*` without a default; list a non-secret name such as `TF_VAR_region` in the map to keep it. Each map name must be in `provider_env`. `GET /v1/plans/{id}` returns `"preview_provider_env": true`. It refreshes, and its text ends with a `Preview credentials:` line, unless `preview_refresh = false`.
- **Preview with no refresh:** with `false`, or a map and `preview_refresh = false`, it runs `tofu plan -refresh=false` and shows no drift. With `false`, it gets no `provider_env`, except required string/untyped `TF_VAR_*` without defaults get `""`. Keep non-secret config like `address` in stack code. `GET /v1/plans/{id}` returns `"no_refresh": true`, and the plan's text ends with a `No refresh:` line.
- **Masking:** the [mask](secrets.md) of every run in the environment learns the values of `provider_env` and of the map, whichever the run got.
- **Security and limits:** only as safe as default-branch push protection. Previews still read state, and a map's values reach code nobody has reviewed, so pair any form with `egress_mode = "enforce"` ([egress filtering](run-isolation.md#configure-egress-filtering); `--check` warns under `off`/`report`). Without the provider's token, data sources, `import` blocks (OpenTofu 1.13.11, 2026-12-11), and providers calling APIs on configure fail.

## Per-stack roles

```hcl
env "prod" {
  key        = "/var/lib/writ/keys/prod.key"
  plan_role  = "arn:aws:iam::222222222222:role/writ-prod-plan"
  apply_role = "arn:aws:iam::222222222222:role/writ-prod-apply"

  stack_roles {
    stacks     = ["payments/ledger"]
    plan_role  = "arn:aws:iam::333333333333:role/writ-ledger-plan"
    apply_role = "arn:aws:iam::333333333333:role/writ-ledger-apply"
  }

  stack_roles {
    stacks     = ["payments/**", "billing"]
    plan_role  = "arn:aws:iam::333333333333:role/writ-payments-plan"
    apply_role = "arn:aws:iam::333333333333:role/writ-payments-apply"
  }
}
```

- Uses [stack patterns](config.md#stack-patterns); **first matching block wins** (`payments/ledger` -> ledger, `payments/cards` -> payments, `network` -> env roles).
- No fallback to env roles: each block must set every role the env sets (and can set roles the env omits). Covers plans, applies, drift, S3 index refreshes, `writ state adopt`, and S3 state.
- `--check` rejects shadowed patterns (duplicates, anything after `**`, plain names after matching wildcards); order other overlaps narrowest first.
- Applies use the running config's `apply_role`; re-plan after changing roles and restarting if you want a plan under the new config.

## Session tags for ABAC

With `aws.session_tags = true`, every `AssumeRole` and refresh attaches four non-transitive tags (`aws:PrincipalTag/KEY`; `SourceIdentity` carries over to chained roles, tags don't):

| Tag | Value |
| --- | --- |
| `writ:stack` | Stack name (`payments/ledger`) |
| `writ:env` | Environment (`prod`) |
| `writ:run-kind` | `plan`, `apply`, `drift`, `index` (S3 index refresh), or `adopt` |
| `writ:plan` | Plan ID (applies only) |

Off by default because STS returns `AccessDenied` without `sts:TagSession` in each role's trust policy (`--check` can't read trust policies). Add `sts:TagSession` first (the `Condition` is optional):

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": {
        "AWS": "arn:aws:iam::000000000000:role/writ-control-plane"
      },
      "Action": [
        "sts:AssumeRole",
        "sts:SetSourceIdentity"
      ]
    },
    {
      "Effect": "Allow",
      "Principal": {
        "AWS": "arn:aws:iam::000000000000:role/writ-control-plane"
      },
      "Action": "sts:TagSession",
      "Condition": {
        "StringEquals": {
          "aws:RequestTag/writ:env": "prod"
        }
      }
    }
  ]
}
```

### Example: scope a shared apply role by stack tag

Tag resources with `default_tags { tags = { "writ:stack" = "payments/ledger" } }`, then gate actions on `aws:ResourceTag` and `aws:RequestTag` (verify per-action support in the [AWS service authorization reference](https://docs.aws.amazon.com/service-authorization/latest/reference/reference_policies_actions-resources-contextkeys.html)):

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "ChangeOwnStack",
      "Effect": "Allow",
      "Action": ["ec2:*", "rds:*"],
      "Resource": "*",
      "Condition": {
        "StringEquals": {
          "aws:ResourceTag/writ:stack": "${aws:PrincipalTag/writ:stack}"
        }
      }
    },
    {
      "Sid": "CreateTaggedForOwnStack",
      "Effect": "Allow",
      "Action": ["ec2:RunInstances", "ec2:CreateVolume", "rds:CreateDBInstance", "ec2:CreateTags", "rds:AddTagsToResource"],
      "Resource": "*",
      "Condition": {
        "StringEquals": {
          "aws:RequestTag/writ:stack": "${aws:PrincipalTag/writ:stack}"
        }
      }
    },
    {
      "Sid": "KeepStackTag",
      "Effect": "Deny",
      "Action": ["ec2:DeleteTags", "rds:RemoveTagsFromResource"],
      "Resource": "*",
      "Condition": {
        "ForAnyValue:StringEquals": { "aws:TagKeys": ["writ:stack"] }
      }
    }
  ]
}
```

## S3 backend rules

- Literal values only, with `use_lockfile = true` or non-empty `dynamodb_table`.
- Allow-listed OpenTofu 1.13.9 attributes only: `bucket`, `key`, `region`, `workspace_key_prefix`, `use_lockfile`, `dynamodb_table`, `encrypt`, `kms_key_id`, `use_path_style`, `force_path_style`, `use_dualstack_endpoint`, `use_fips_endpoint`, `skip_credentials_validation`, `skip_region_validation`, `skip_requesting_account_id`, `skip_s3_checksum`, `max_retries`, `retry_mode`, `endpoints`. Inline credentials, roles, profiles, ACLs, proxies, and TLS overrides are refused.
- Custom `endpoints = { s3 = "..." }` must match `env.s3_endpoints` exactly.
- Requires `plan_role` and `apply_role` (not supported in `--dev`); OpenTofu state/plan encryption isn't supported because Writ reads serials.

**Outside writes:** once tracked on the default branch, Writ keeps up to 20 Writ-applied and 20 external serials per `stack@env`. Unexpected serials set `outside_write` (UI, `/v1/drift`, `/v1/index`), log `WARN`, fire `outside-write` [notifiers](../ci/notifications.md) once, and block indexing and planning until [`writ state adopt`](../use/adopt-state.md).

## Limits

- Built-in STS brokering is AWS-only; other providers use `provider_env`.
- Revoking a loopback token stops refreshes, but issued STS credentials stay valid until expiry (at most `aws.session`, scrubbed from all outputs).
- An external same-lineage S3 write between lock release and serial read could be attributed to the apply.
- Tested against local STS and S3 stand-ins, not a live AWS account.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `denied` citing the role | Allow `sts:AssumeRole` and `sts:SetSourceIdentity`; set max session >= `aws.session`. |
| `denied` citing `sts:TagSession` | Add `sts:TagSession` to trust policies, or set `session_tags = false`. |
| `PackedPolicyTooLarge` | Check for extra session policies added outside Writ. |
| Wrong role used | Move the narrower `stack_roles` block first. |
| `--check` refuses `provider_env` key | Avoid `AWS_`, `TF_` (except `TF_VAR_`), `PLUGIN_`, `WRIT_`, `HOME`, `TMPDIR`. |
| S3 stack refused | Use literals, `use_lockfile` or `dynamodb_table`, no inline auth/roles, exact `env.s3_endpoints`. |
| S3 stack fails in `--dev` | Dev mode has no broker; use `backend "http" {}`. |

## Next steps

[Run isolation](run-isolation.md) · [Secrets and the mask](secrets.md) · [Adopt state](../use/adopt-state.md) · [Server config](config.md#env)
