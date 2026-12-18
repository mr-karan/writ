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

## Credentials for merge request plans

A merge request plan runs unreviewed code. Add a `merge_request_plans` block inside `env` to replace `provider_env` for merge request plans and choose whether OpenTofu refreshes live infrastructure. Default-branch plans at the live head, drift checks, and applies always keep `provider_env` and refresh.

### AWS-only environment (default)

Omit `merge_request_plans`. `plan_role` is already read-only, so merge request plans use it and refresh normally:

```hcl
env "staging" {
  key        = "/var/lib/writ/keys/staging.key"
  plan_role  = "arn:aws:iam::000000000000:role/writ-staging-plan"
  apply_role = "arn:aws:iam::000000000000:role/writ-staging-apply"
}
```

### Provider with a read-only token

Pass the read-only token in `merge_request_plans.provider_env`. Refresh stays on by default, so data sources and `import` blocks work:

```hcl
env "netbird" {
  key          = "/var/lib/writ/keys/netbird.key"
  provider_env = { NB_PAT = "/run/secrets/netbird/pat" }
  egress       = ["netbird.example.com:443"]

  merge_request_plans {
    provider_env = { NB_PAT = "/run/secrets/netbird/read_pat" }
  }
}
```

### Provider with no read-only token, plus non-credential values

Map only the non-credential values the stack needs and set `refresh = false`. Merge request plans run `tofu plan -refresh=false` without the provider token:

```hcl
env "nomad" {
  key = "/var/lib/writ/keys/nomad.key"
  provider_env = {
    NOMAD_TOKEN               = "/run/secrets/nomad/token"
    TF_VAR_oidc_client_id     = "/run/secrets/nomad/oidc_client_id"
    TF_VAR_oidc_client_secret = "/run/secrets/nomad/oidc_client_secret"
  }

  merge_request_plans {
    provider_env = {
      TF_VAR_oidc_client_id     = "/run/secrets/nomad/oidc_client_id"
      TF_VAR_oidc_client_secret = "/run/secrets/nomad/oidc_client_secret"
    }
    refresh = false
  }
}
```

### Write token only

Set `provider_env = {}` and `refresh = false`. Merge request plans get no `provider_env` values and run `tofu plan -refresh=false`:

```hcl
env "prod" {
  key          = "/var/lib/writ/keys/prod.key"
  provider_env = { NOMAD_TOKEN = "/run/secrets/prod/nomad_token" }

  merge_request_plans {
    provider_env = {}
    refresh      = false
  }
}
```

- **Scope:** `merge_request_plans` applies to merge requests, pull requests, other branches, ref-less commits, older default-branch commits whose stack sources differ from the live head, and plans where Writ can't read the default-branch head. Those plans end `preview` and never apply. `plan_role` is unchanged.
- **Variable rules:** Every key in `merge_request_plans.provider_env` must also exist in `provider_env`. An omitted `TF_VAR_*` variable gets `""` if it has no default and takes a string; every other omitted key is left out. Keep non-secret config like `address` in stack code.
- **Masking:** Every run's [mask](secrets.md) learns both `provider_env` and `merge_request_plans.provider_env`.
- **Limits:** Protection depends on default-branch push protection. Merge request plans still read state and any mapped values, so pair `merge_request_plans` with `egress_mode = "enforce"` ([egress filtering](run-isolation.md#configure-egress-filtering); `--check` warns under `off` or `report`). With `refresh = false`, plans show no drift, and data sources, `import` blocks (OpenTofu 1.13.11, 2026-12-11), and providers that call APIs on configure fail without a token.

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
