# AWS roles, credentials, and S3 state

Have `writ serve` assume a read-only plan role and a write-capable apply role through AWS STS, serving short-lived credentials to each OpenTofu run over loopback. CI jobs and laptops have no AWS credentials, and every CloudTrail event records the requesting person or CI pipeline in `SourceIdentity`.

Each run gets its own STS session, 15 minutes long by default and renewed while the run lasts. You can give one stack, or a group of stacks, its own roles with [`stack_roles`](#per-stack-roles), and tag each session with its stack, environment, and run with [`session_tags`](#session-tags-for-abac). AWS IAM decides what each role can do. Writ picks the role and keeps the credentials short-lived.

## Before you begin

- A Linux host running a team's `writ serve` with its own AWS identity (instance profile, web identity, shared credentials, or standard AWS SDK environment variables).
- `provider_uids` configured (`writ serve --check` refuses AWS roles without `provider_uids`).
- The [`nftables` metadata firewall rule](run-isolation.md#2-block-the-instance-metadata-service-for-provider_uids) active so provider UIDs can't reach `169.254.169.254` or `fd00:ec2::254`.

## Set up AWS roles and credentials

### 1. Create plan and apply IAM roles

Create two IAM roles per environment, or per group of stacks with [`stack_roles`](#per-stack-roles):

- **`plan_role`:** Read-only infrastructure permissions (enforcing read-only scope in IAM is your responsibility).
- **`apply_role`:** Write permissions for that environment, assumed only for applies.

Trust `writ serve`'s AWS identity for both `sts:AssumeRole` and `sts:SetSourceIdentity`:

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

### 2. Grant S3 state permissions (optional)

Each stack's backend controls where its state lives: `backend "http" {}` stores state in Postgres, and `backend "s3"` stores state in S3. API requests can't override a stack's state location.

For stacks using `backend "s3"`, grant these bucket permissions:

| Role | Required permissions | Must not have |
| --- | --- | --- |
| `plan_role` | `s3:ListBucket`, `s3:GetObject` on the state key | `s3:PutObject`, `s3:DeleteObject` on the state key and `KEY.tflock` |
| `apply_role` | `s3:ListBucket`, `s3:GetObject`, `s3:PutObject` on the state key and `KEY.tflock`, `s3:DeleteObject` on `KEY.tflock` | |

> **Security boundary for S3 state:** Writ grants don't stop one stack's `backend "s3"` from pointing to another stack's key in the same environment. Give mutually untrusted S3 stacks their own roles, scoped in IAM to their own key prefix, with [`stack_roles`](#per-stack-roles), or put them in separate environments.

### 3. Configure `aws` and `env`

Add `aws` and per-environment roles to `/etc/writ/serve`:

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

`aws.session` is how long each set of credentials lasts. The default, `15m`, is the shortest session STS issues, so a credential a run leaks stays valid for the least time. A longer run gets new credentials before the old ones expire (see [Loopback credential endpoint](#loopback-credential-endpoint-and-cloudtrail)). Each role's maximum session duration must be at least `aws.session`.

Use `provider_env` (variable name to secret file path) for non-AWS providers or `TF_VAR_*` variables.

> **Warning:** `provider_env` refuses names starting with `AWS_`, `TF_` (other than `TF_VAR_`), `PLUGIN_`, or `WRIT_`, as well as `HOME` and `TMPDIR`.

When a provider's only credential can write, give it only to code whose stack sources match the default branch's head with `preview_provider_env = false`. See [Keep provider_env out of previews](#keep-provider_env-out-of-previews).

### 4. Give stacks their own roles (optional)

See [Per-stack roles](#per-stack-roles).

### 5. Turn on session tags (optional)

See [Session tags for ABAC](#session-tags-for-abac).

### 6. Check the configuration

```sh
writ serve --config /etc/writ/serve --check
```

The output lists the session length and each env's roles:

```
aws: sts in eu-west-1 at the regional endpoint, sessions of 1h
role: prod plan arn:aws:iam::222222222222:role/writ-plan
role: staging plan arn:aws:iam::111111111111:role/writ-plan
isolation: uid 61000 cannot read provider_env NOMAD_TOKEN of env prod, /var/lib/writ/secrets/nomad_token: ok
```

Output of a real run with `session = "1h"`, 2026-11-16.

With the default session, `session_tags = true`, and the [`stack_roles` example](#per-stack-roles), the same lines read:

```
aws: sts in eu-west-1 at the regional endpoint, sessions of 15m
aws: session tags writ:stack, writ:env, writ:run-kind, and writ:plan on each session; each role's trust policy must allow sts:TagSession, which writ serve cannot check
role: prod plan arn:aws:iam::222222222222:role/writ-prod-plan
role: prod apply arn:aws:iam::222222222222:role/writ-prod-apply
role: prod stacks payments/ledger plan arn:aws:iam::333333333333:role/writ-ledger-plan
role: prod stacks payments/ledger apply arn:aws:iam::333333333333:role/writ-ledger-apply
role: prod stacks payments/**,billing plan arn:aws:iam::333333333333:role/writ-payments-plan
role: prod stacks payments/**,billing apply arn:aws:iam::333333333333:role/writ-payments-apply
```

Lines of a real run, 2026-12-01.

## How it works

### Loopback credential endpoint and CloudTrail

1. `writ serve` runs a loopback AWS container credentials endpoint.
2. Each run gets `AWS_CONTAINER_CREDENTIALS_FULL_URI`, a random per-run `AWS_CONTAINER_AUTHORIZATION_TOKEN`, and `AWS_EC2_METADATA_DISABLED=true`.
3. A run longer than its session gets new credentials before the old ones expire. The endpoint assumes the role again when its current credentials have less than 15 minutes left, or two thirds of `aws.session` when that's shorter: 10 minutes for the default `15m`. The AWS SDK for Go, which OpenTofu and its AWS provider use, fetches container credentials again 5 minutes before they expire, so it always gets credentials with more than 5 minutes left.
4. When the run finishes, its bearer token is revoked. The run's [mask](secrets.md) tracks every issued `SecretAccessKey` and `SessionToken` (including refreshes) and strips them from stored outputs and logs.

- An environment with no `plan_role` gives its providers no AWS credential.
- Providers don't inherit the environment of `writ serve`. A variable such as `AWS_REGION`, or a proxy setting in its unit, doesn't reach them; pass it in `provider_env`. A provider's environment contains only the credential endpoint and token, `provider_env` values, `PATH`, `AWS_EC2_METADATA_DISABLED=true`, `HOME` and `TMPDIR` set to the provider's directory, and plugin settings.

CloudTrail session attribution:

| Field | Value |
| --- | --- |
| `RoleSessionName` | `writ-WHO-ID` (`ci`, person display name, or `drift` plus plan ref, run ID, `adopt-...`, or `index-...`; truncated to 64 chars keeping `ID`) |
| `SourceIdentity` | `gitlab-PROJECTID-PIPELINEID`, `github-REPOID-RUNID`, person ID (`gitlab-user-2002`), `writ-serve-drift`, or `writ-serve-index` |
| `DurationSeconds` | `aws.session` (default `15m`) |
| `Tags` | With `aws.session_tags = true` only: `writ:stack`, `writ:env`, `writ:run-kind`, and `writ:plan` on applies. None is transitive. |

Each STS assumption logs the session name, source identity, and access key ID:

```
{"time":"2026-11-10T19:21:56.87338551+05:30","level":"INFO","msg":"assumed role","component":"credentials","role":"arn:aws:iam::222222222222:role/writ-plan","session":"writ-ci-OH7MRPZTDKWIQBRXFHJDKV3GAD","source_identity":"gitlab-4242-1849213","why":"start","access_key_id":"ASIATEST000000000001","expires":"2026-11-10T14:51:56Z"}
```

Output of a real run against a local STS stand-in, 2026-11-10.

## Keep provider_env out of previews

A plan of a merge request or pull request branch runs that branch's code, and providers and data sources run during a plan. Some providers have no read-only credential, so the token that reads their objects can also change them. Set `preview_provider_env = false` to give the environment's `provider_env` only to code whose stack sources match the default branch's head:

```hcl
env "prod" {
  key                  = "/var/lib/writ/keys/prod.key"
  provider_env         = { NOMAD_TOKEN = "/run/secrets/prod/nomad_token" }
  preview_provider_env = false
}
```

Keep values that aren't secret, such as the provider's address, in the stack's code, as `address = "https://nomad.example.internal:4646"` in its `provider "nomad"` block. A preview gets none of `provider_env`, so it would lose them there.

A plan gets the environment's `provider_env` when it's a plan of the default branch and its stack sources match those at the branch's head, as the Git host shows it when the plan starts. These plans are previews instead:

- a plan of a merge request, a pull request, another branch, or a commit with no ref;
- a plan of an older commit of the default branch whose stack sources changed since;
- a plan of the default branch when Writ can't read the branch's head or the stack's sources there.

Such a preview runs `tofu plan -refresh=false`. It compares the code with the stored state, reads no managed object, and shows no drift. It gets none of the environment's `provider_env`, with one exception: a `TF_VAR_*` name gets an empty value when its variable in the stack's directory has no default and has type `string` or no type constraint, which takes a string. The plan still has a value for that required variable. Writ leaves out every other name. A variable with a default keeps its default, and a required variable of another type gets no value and fails the plan.

A preview with a plan ends its text with a `No refresh:` line that says why, and a failed one gets a warning that names the setting. Either way `GET /v1/plans/{id}` returns `"no_refresh": true`, and the plan never applies. Drift checks keep `provider_env` and refresh. `plan_role` credentials are unchanged. The [mask](secrets.md) still learns the `provider_env` values, because a state can contain them.

`writ serve --check` prints a line for each environment that sets `preview_provider_env = false`, and `GET /v1/config` shows each environment's `preview_provider_env`.

What the setting doesn't protect:

- The credential is only as safe as push protection on the default branch. Code that reaches the branch, by a push or a merge, runs with it.
- A preview still reads the stack's state, and with `-refresh=false` the plan uses every value the state has. If the state holds a secret, such as a token's `secret_id`, the branch's code can send it to another host, through a data source for example. Set `egress_mode = "enforce"` with this setting, so a run reaches only the hosts its environment's `egress` lists ([Run isolation and egress](run-isolation.md#configure-egress-filtering)). `writ serve --check` warns when an environment sets `preview_provider_env = false` under `egress_mode` `off` or `report`.

Limits:

- OpenTofu reads data sources during a plan even with `-refresh=false`. A data source that needs the withheld credentials fails the preview.
- An `import` block reads the object it imports even with `-refresh=false`, as a run of OpenTofu 1.13.11 showed on 2026-12-11. When a preview fails, Writ adds a warning that names `preview_provider_env` and says an import block may be why. The default branch's plan imports the object once the change merges.
- A provider that calls its API when it's configured fails without its credentials.

## Per-stack roles

Give some stacks of an environment their own `plan_role` and `apply_role` with `stack_roles` blocks inside its `env`:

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

- `stacks` takes [stack patterns](config.md#stack-patterns), as a grant does.
- A stack gets the roles of the first `stack_roles` block, in config order, with a pattern that matches it. Above, `payments/ledger` gets the ledger roles, `payments/cards` and `billing` the payments roles, and `network` the env's roles.
- A stack a block matches never falls back to the env's roles. A block must set each role the env sets, so a block can't give its stacks the env's broader apply role by leaving `apply_role` out. A block can set a role the env doesn't, such as an `apply_role` for a few stacks in an env with none.
- The chosen role is used for everything that stack's runs do with AWS: plans, applies, drift checks, index refreshes of state on S3, `writ state adopt`, and S3 state access.

`writ serve --check` refuses a block without `stacks` or a role, a role that isn't an IAM role's ARN, and a pattern that an earlier pattern already covers, because the first match wins and the later block would never apply to it. It catches the same pattern twice, any pattern after `**`, and a plain stack name after a pattern that matches it. Order other overlaps from narrowest to widest yourself. With the two blocks above in the other order:

```
Error[usage] etc/serve:42:18
  env prod: stack_roles 2: stack pattern "payments/ledger" is covered by "payments/**", listed before it: the first block that matches a stack gives it its roles, so this pattern would never apply; move the narrower block first
```

Output of a real run, 2026-12-01.

### When the config changes between plan and apply

`writ serve` reads its config at start, and an apply uses the roles the running config chooses. If you change an environment's `apply_role`, move a stack to another `stack_roles` block, or change a role's ARN and restart `writ serve`, a plan created before the restart applies with the new `apply_role`. Plan again after the restart if you want a plan created under the new config.

## Session tags for ABAC

With `aws.session_tags = true`, each `AssumeRole` passes these session tags, which an IAM policy reads as `aws:PrincipalTag/KEY`:

| Tag | Value |
| --- | --- |
| `writ:stack` | The stack, such as `payments/ledger` |
| `writ:env` | The environment, such as `prod` |
| `writ:run-kind` | `plan`, `apply`, `drift`, `index` (a refresh of the state index of a stack on S3), or `adopt` |
| `writ:plan` | The plan ID, on applies only. A plan's ID doesn't exist until its run ends. |

Refreshes of a run's credentials carry the same tags. No tag is transitive, so a role that a provider assumes from the run's session, such as through the AWS provider's `assume_role` block, doesn't carry them. `SourceIdentity` still carries over.

Every stack name and env name Writ accepts fits the STS tag rules (at most 256 characters of letters, digits, spaces, and `_ . : / = + - @`). If a tag ever couldn't be sent as it is, Writ refuses the run and reports the tag without dropping or changing it.

Session tags are off by default because STS refuses `AssumeRole` with tags unless the role's trust policy allows `sts:TagSession`. Turning them on without that change makes every run fail with `AccessDenied`. `writ serve --check` can't read a trust policy, so update each plan and apply role first:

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

The second statement adds `sts:TagSession`. Its `Condition` is optional. With it, the role accepts only sessions tagged for `prod`.

### Example: an apply role that writes only its own stack's resources

Tag each resource with its stack, for example with the AWS provider's `default_tags { tags = { "writ:stack" = "payments/ledger" } }`. Then an apply role shared by many stacks can change only resources whose `writ:stack` tag matches the session's, and can create only resources tagged with it:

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

This outline isn't a complete policy. Which actions support `aws:ResourceTag` and `aws:RequestTag` differs by service and action, so check the [service authorization reference](https://docs.aws.amazon.com/service-authorization/latest/reference/reference_policies_actions-resources-contextkeys.html) for each one you allow. The stack's own code sets the tags it creates resources with, so the `aws:RequestTag` condition is what stops it from tagging a resource as another stack's.

### S3 backend rules

- Literal values only (no expressions or variables), with `use_lockfile = true` or a non-empty `dynamodb_table`.
- Only allow-listed OpenTofu 1.13.9 attributes: `bucket`, `key`, `region`, `workspace_key_prefix`, `use_lockfile`, `dynamodb_table`, `encrypt`, `kms_key_id`, `use_path_style`, `force_path_style`, `use_dualstack_endpoint`, `use_fips_endpoint`, `skip_credentials_validation`, `skip_region_validation`, `skip_requesting_account_id`, `skip_s3_checksum`, `max_retries`, `retry_mode`, and `endpoints`. Inline credentials, roles, profiles, ACLs, proxies, and TLS overrides are refused.
- Custom `endpoints = { s3 = "..." }` must match `env.s3_endpoints` exactly.
- Requires `plan_role` and `apply_role` (not supported under `writ serve --dev`). OpenTofu state and plan encryption aren't supported because Writ reads serials from the plan and state.

### S3 serials and outside writes

Writ tracks up to 20 Writ-applied serials and 20 external serials per `stack@env`. Tracking starts when a plan, an apply, or an adoption reads the state while a default branch has the stack. A merge request's plan of a stack that isn't on the default branch yet records nothing. Once tracking starts, any S3 serial not written by a Writ apply is flagged as `outside_write` in the control UI, `GET /v1/drift`, and `GET /v1/index`, logged at `WARN` (`state written outside writ`), and sent to matching `outside-write` [notifiers](../ci/notifications.md) once per serial. Writ refuses to index the state or plan against it until you run [`writ state adopt`](../use/adopt-state.md).

## Limits

- Built-in role assumption supports AWS STS only; other providers use `provider_env` files.
- With `preview_provider_env = false`, a preview shows no drift, still reads the stack's state, and fails when an `import` block or a data source needs the environment's `provider_env`. The credential is only as safe as push protection on the default branch.
- Revoking the loopback token stops future refreshes, while STS credentials already fetched stay valid until they expire, at most `aws.session` after they were issued (though scrubbed from all Writ outputs). Writ doesn't revoke a session's credentials one by one.
- Writ chooses a run's role and tags. AWS IAM decides what the role can do through its policies, trust policy, and any permissions boundary or SCP.
- Between `tofu apply` releasing an S3 state lock and Writ reading the resulting serial, an external same-lineage write could be attributed to that apply.
- S3 state and STS flows have been tested against local stand-ins, not a live AWS account.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Immediate `denied` citing the role | Allow `sts:AssumeRole` and `sts:SetSourceIdentity` in the trust policy, and set the role's maximum session duration to at least `aws.session`. |
| `denied` citing `sts:TagSession` | `aws.session_tags` is on and the role's trust policy doesn't allow `sts:TagSession`. Add it, or turn `session_tags` off. |
| `PackedPolicyTooLarge` | STS counts session tags toward a packed size limit that only STS measures. Writ's four tags are short, so check for session policies added elsewhere. |
| A stack uses the wrong role | Blocks match in config order. Move the narrower `stack_roles` block before the wider one. |
| `--check` refuses a `provider_env` key | Rename it. Names starting with `AWS_`, `TF_` (other than `TF_VAR_`), `PLUGIN_`, or `WRIT_` are reserved, along with `HOME` and `TMPDIR`. |
| S3 stack refused | Use literal values only, set `use_lockfile = true` or `dynamodb_table`, remove inline credentials, profiles, and roles, and match custom `endpoints.s3` to `env.s3_endpoints`. |
| S3 stack fails under `--dev` | Dev mode has no credential broker. Use `backend "http" {}`. |

## Next steps

- [Run isolation and egress](run-isolation.md): provider UIDs, namespaces, cgroups, and metadata firewalling.
- [Secrets and the mask](secrets.md): how assumed credentials and `provider_env` stay masked.
- [Adopt existing state](../use/adopt-state.md): seal a secret set for externally written state.
- [Server config](config.md#env): full `aws` and `env` key reference.
