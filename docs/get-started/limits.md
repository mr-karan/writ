# Supported platforms and limits

Writ plans and applies OpenTofu 1.13.9 stacks on Linux with Rego policy, run isolation, drift checks, notifications, a synchronous audit log, and bulk imports.

## What ships today

| Area | Capability |
| --- | --- |
| Plan & apply | Commit-based OpenTofu 1.13.9 plans; applies only the exact [sealed](../concepts/glossary.md) saved plan ([How Writ works](../concepts/how-writ-works.md)). |
| State | Sealed, versioned Postgres `http` backend (SQLite in `--dev`), existing `backend "s3"` with `writ state adopt`, and one-way `writ state migrate` from S3 without writing S3 ([Adopt](../use/adopt-state.md), [Migrate](../use/migrate-state.md)). |
| Masking | Single mask across plans, logs, diagnostics, egress hosts, and the state index ([Secrets](../server/secrets.md)). |
| Isolation | `provider_uids`, Linux namespaces, cgroup v2, seccomp, `nftables` metadata blocking, module allow-list, and opt-in egress proxy ([Run isolation](../server/run-isolation.md)). |
| Policy | OPA Rego at plan and apply with `conftest` parity; mandatory denies can't override ([Policies](../policies/write-a-policy.md)). |
| Drift & alerts | Scheduled `drift` checks and async Slack or HMAC webhook `notify` alerts ([Drift](../use/drift.md), [Notifications](../ci/notifications.md)). |
| Git & CI | Polls GitHub (github.com/GHES, fine-grained read token) and GitLab; `writ ci github` and `writ ci gitlab` ([Repositories](../server/repositories.md)). |
| UI, audit, CLI | Built-in `/ui/` with synchronous audit log ([Control UI](../use/control-ui.md), [Audit](../use/audit-log.md)); `writ import bulk`/`accept` ([Import](../use/import.md)); `--json` on every command except `serve`, `ci`, and `help` ([JSON](../cli/json-output.md)). |

## How it's tested

End-to-end suites run real OpenTofu 1.13.9 and cached providers offline in Linux namespaces: `random`/`tls`/`local` on the `http` backend (including differential masking and `conftest` parity), `random`/`terraform_data` on `backend "s3"` with local S3/STS stand-ins, and `nomad`/`aws` (local Nomad dev agent and AWS Emulator) for bulk import. No test hits live cloud, GitHub, or GitLab accounts.

## Platform requirements and limits

| Area | Requirement or limit |
| --- | --- |
| Engine | OpenTofu 1.13.9 only; no Terraform and no `tofu workspace` (one state per stack). |
| Team server | Linux only: requires namespaces, `provider_uids`, `nftables` (on metadata hosts), and cgroup v2 on Linux 5.14+ for limits. Refuses OpenTofu without namespaces and reports why in `/healthz`. |
| CLI & `--dev` | Linux and macOS (`amd64`, `arm64`; no Windows). Quick start verified on macOS `arm64` and Ubuntu 24.04 Docker on 2026-12-12; macOS `amd64` untested. Without namespaces (macOS or default Docker seccomp), `--dev` runs unisolated as your user and warns in logs and `/healthz`. |
| Server topology | One `writ serve` per Postgres database; a second process fails the first's in-flight runs and releases locks. |
| Git & applies | Polls GitHub, GitLab, and local Git (`--dev`); a signed-in person applies default-branch plans in Writ. |
| Cloud roles | Built-in STS `plan_role`/`apply_role` is AWS IAM only; other clouds use `provider_env` files. |
| Preview credentials | With `preview_provider_env` set to `false` or a map, `provider_env` reaches only plans matching the default-branch head (relying on branch protection). With a map, previews run with its values. With `false`, or a map and `preview_refresh = false`, previews run `-refresh=false` with no drift, and fail if `import` or data sources need withheld credentials ([AWS credentials](../server/aws-credentials.md#keep-provider_env-out-of-previews)). |
| Pending logins | 1,000 device + 1,000 browser in memory (10 combined per IP); browser TTL 10m, device follows issuer up to 30m ([Sign-in](../server/sign-in-and-access.md)). |
| UI & comments | Drift page caps at 200 alerted stacks per environment ([Control UI](../use/control-ui.md#waiting-to-apply-and-drift)). MR comments list up to 20 stacks and 5 addresses each from the newest 100 plans, scan 2,000 comments, and queue 256 writes per token (dropped on shutdown) ([Plan comments](../ci/merge-request-comments.md)). |
| Bulk import | Covers tested AWS and Nomad patterns ([Import](../use/import.md)). |

## Not built yet

### Server and CI

- Active-active multi-node `writ serve` or a GitHub App for repo reads.
- GitHub PR [merge gate](../ci/gitlab-ci.md#the-merge-gate) (GitLab MR pipelines only).
- Non-AWS STS brokers, multi-stack atomic plans, or server-side `--changed` detection.
- `writ login --print-token`, `writ serve --init`, or full server config in `--dev` ([Dev defaults](../server/config.md#writ-serve---dev-defaults)).
- Console-to-code MR generation, cost estimation, editor plugins, or a `test` wrapper.

### Applies and UI

- Plan event streams (`GET /v1/plans/{id}/events`), pushed run streams, or run cancellation (`POST /v1/runs/{id}/cancel`). Clients long-poll `GET /v1/runs/{id}/log` (resource start/complete/error lines; diagnostics stay in the run document).
- `tofu destroy` via Writ or step-up hardware 2FA prompts at apply time.
- Refusal reasons in `GET /v1/audit` or `/ui/audit` (withheld to avoid echoing untrusted input; stored in Postgres and stderr).

### Repositories and policy

- Deleting repositories via HTTP (pinned `repo` blocks reconcile on reload) or garbage collection of unreferenced Git blobs.
- Overriding mandatory denies, loading Rego from app repos, or `writ policy test`/`eval` (use `conftest`).
