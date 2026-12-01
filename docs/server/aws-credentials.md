# AWS roles, credentials, and S3 state

Have `writ serve` assume a read-only plan role and a write-capable apply role through AWS STS, serving short-lived credentials to each OpenTofu run over loopback. CI jobs and laptops hold no AWS credentials, and every CloudTrail event records the requesting person or CI pipeline in `SourceIdentity`.

## Before you begin

- A Linux host running a team's `writ serve` with its own AWS identity (instance profile, web identity, shared credentials, or standard AWS SDK environment variables).
- `provider_uids` configured (`writ serve --check` refuses AWS roles without `provider_uids`).
- The [`nftables` metadata firewall rule](run-isolation.md#2-block-the-instance-metadata-service-for-provider_uids) active so provider UIDs can't reach `169.254.169.254` or `fd00:ec2::254`.

## Set up AWS roles and credentials

### 1. Create plan and apply IAM roles

Create two IAM roles per environment:

- **`plan_role`:** Read-only infrastructure permissions (enforcing read-only scope in IAM is your responsibility).
- **`apply_role`:** Write permissions for that environment, assumed only for approved or overridden applies.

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

> **Security boundary for S3 state:** Writ grants don't stop one stack's `backend "s3"` from pointing to another stack's key in the same environment. Isolate mutually untrusted S3 stacks into separate environments with key-prefix-scoped IAM roles.

### 3. Configure `aws` and `env`

Add `aws` and per-environment roles to `/etc/writ/serve`:

```hcl
provider_uids = "61000-61063"

aws {
  region  = "eu-west-1"
  session = "1h" # 15m to 12h, default 1h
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

Use `provider_env` (variable name to secret file path) for non-AWS providers or `TF_VAR_*` variables.

> **Warning:** `provider_env` refuses names starting with `AWS_`, `TF_` (other than `TF_VAR_`), `PLUGIN_`, or `WRIT_`, as well as `HOME` and `TMPDIR`.

### 4. Check the configuration

```sh
writ serve --config /etc/writ/serve --check
```

Expected output:

```
aws: sts in eu-west-1 at the regional endpoint, sessions of 1h
role: prod plan arn:aws:iam::222222222222:role/writ-plan
role: staging plan arn:aws:iam::111111111111:role/writ-plan
isolation: uid 61000 cannot read provider_env NOMAD_TOKEN of env prod, /var/lib/writ/secrets/nomad_token: ok
```

Output of a real run, 2026-11-16.

## How it works

### Loopback credential endpoint and CloudTrail

1. `writ serve` runs a loopback AWS container credentials endpoint.
2. Each run gets `AWS_CONTAINER_CREDENTIALS_FULL_URI`, a random per-run `AWS_CONTAINER_AUTHORIZATION_TOKEN`, and `AWS_EC2_METADATA_DISABLED=true`.
3. Long runs refresh credentials 15 minutes before expiry.
4. When the run finishes, its bearer token is revoked. The run's [mask](secrets.md) tracks every issued `SecretAccessKey` and `SessionToken` (including refreshes) and strips them from stored outputs and logs.

- An environment with no `plan_role` gives its providers no AWS credential.
- Providers don't inherit the environment of `writ serve`. A variable such as `AWS_REGION`, or a proxy setting in its unit, doesn't reach them; pass it in `provider_env`. A provider's environment contains only the credential endpoint and token, `provider_env` values, `PATH`, `AWS_EC2_METADATA_DISABLED=true`, `HOME` and `TMPDIR` set to the provider's directory, and plugin settings.

CloudTrail session attribution:

| Field | Value |
| --- | --- |
| `RoleSessionName` | `writ-WHO-ID` (`ci`, person display name, or `drift` plus plan ref, run ID, `adopt-...`, or `index-...`; truncated to 64 chars keeping `ID`) |
| `SourceIdentity` | `gitlab-PROJECTID-PIPELINEID`, `github-REPOID-RUNID`, person ID (`gitlab-user-2002`), `writ-serve-drift`, or `writ-serve-index` |
| `DurationSeconds` | `aws.session` (default `1h`) |

Each STS assumption logs the session name, source identity, and access key ID:

```
{"time":"2026-11-10T19:21:56.87338551+05:30","level":"INFO","msg":"assumed role","component":"credentials","role":"arn:aws:iam::222222222222:role/writ-plan","session":"writ-ci-OH7MRPZTDKWIQBRXFHJDKV3GAD","source_identity":"gitlab-4242-1849213","why":"start","access_key_id":"ASIATEST000000000001","expires":"2026-11-10T14:51:56Z"}
```

Output of a real run against a local STS stand-in, 2026-11-10.

### S3 backend rules

- Literal values only (no expressions or variables), with `use_lockfile = true` or a non-empty `dynamodb_table`.
- Only allow-listed OpenTofu 1.13.9 attributes: `bucket`, `key`, `region`, `workspace_key_prefix`, `use_lockfile`, `dynamodb_table`, `encrypt`, `kms_key_id`, `use_path_style`, `force_path_style`, `use_dualstack_endpoint`, `use_fips_endpoint`, `skip_credentials_validation`, `skip_region_validation`, `skip_requesting_account_id`, `skip_s3_checksum`, `max_retries`, `retry_mode`, and `endpoints`. Inline credentials, roles, profiles, ACLs, proxies, and TLS overrides are refused.
- Custom `endpoints = { s3 = "..." }` must match `env.s3_endpoints` exactly.
- Requires `plan_role` and `apply_role` (not supported under `writ serve --dev`). OpenTofu state and plan encryption aren't supported because Writ reads serials from the plan and state.

### S3 serials and outside writes

Writ tracks up to 20 Writ-applied serials and 20 external serials per `stack@env`. Any S3 serial not written by a Writ apply is flagged as `outside_write` in the control UI, `GET /v1/drift`, and `GET /v1/index`, logged at `WARN` (`state written outside writ`), and sent to matching `outside-write` [notifiers](../ci/notifications.md) once per serial. Writ refuses to index or approve plans against that serial until you run [`writ state adopt`](../use/adopt-state.md) or apply a newer Writ plan.

## Limits

- Built-in role assumption supports AWS STS only; other providers use `provider_env` files.
- Revoking the loopback token stops future refreshes, while STS credentials already fetched stay valid until `aws.session` expires (though scrubbed from all Writ outputs).
- Between `tofu apply` releasing an S3 state lock and Writ reading the resulting serial, an external same-lineage write could be attributed to that apply.
- S3 state and STS flows have been tested against local stand-ins, not a live AWS account.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Immediate `denied` naming the role | Allow `sts:AssumeRole` and `sts:SetSourceIdentity` in the trust policy, and set the role's maximum session duration to at least `aws.session`. |
| `--check` refuses a `provider_env` key | Rename it. Names starting with `AWS_`, `TF_` (other than `TF_VAR_`), `PLUGIN_`, or `WRIT_` are reserved, along with `HOME` and `TMPDIR`. |
| S3 stack refused | Use literal values only, set `use_lockfile = true` or `dynamodb_table`, remove inline credentials, profiles, and roles, and match custom `endpoints.s3` to `env.s3_endpoints`. |
| S3 stack fails under `--dev` | Dev mode has no credential broker. Use `backend "http" {}`. |

## Next steps

- [Run isolation and egress](run-isolation.md): provider UIDs, namespaces, cgroups, and metadata firewalling.
- [Secrets and the mask](secrets.md): how assumed credentials and `provider_env` stay masked.
- [Adopt existing state](../use/adopt-state.md): seal a secret set for externally written state.
- [Server config](config.md#env): full `aws` and `env` key reference.
