# Supported platforms and limits

Writ plans and applies OpenTofu 1.13.9 stacks on your own Linux server, with Rego policy enforcement, Linux run isolation, scheduled drift checks, Slack and webhook notifications, a synchronous audit log, and bulk imports.

## What ships today

- `writ serve` plans OpenTofu 1.13.9 stacks by Git commit, then applies the exact [sealed](../concepts/glossary.md) saved plan ([How Writ works](../concepts/how-writ-works.md), [Plan and apply](../use/plan-and-apply.md)).
- State lives in a built-in sealed, versioned `http` backend in Postgres (or SQLite under `--dev`), or in existing `backend "s3"` buckets with read-only plan roles and `writ state adopt` for out-of-band state ([AWS roles and credentials](../server/aws-credentials.md), [Adopt existing state](../use/adopt-state.md)). `writ state migrate` moves a stack from S3 to the `http` backend one way: Writ never writes the S3 object, and there's no command to move a stack back ([Move a stack's state from S3 to Writ](../use/migrate-state.md)).
- One mask strips secrets from plans, run logs, diagnostics, egress hosts, and the state index ([Secrets and the mask](../server/secrets.md)).
- Each run is isolated with a dedicated `provider_uids` UID, Linux user/mount/PID/IPC namespaces, cgroup v2 resource limits, a seccomp filter, `nftables` EC2 metadata blocking, module-source allow-listing, and an opt-in per-run egress proxy ([Run isolation and egress](../server/run-isolation.md)).
- OPA Rego policies run at plan and apply time with `conftest` parity and no override for mandatory denials ([Write and test policies](../policies/write-a-policy.md)).
- Scheduled drift checks (`drift` block) and asynchronous Slack or HMAC-signed JSON webhook notifications (`notify` block) report drift, failures, applies, outside writes, and ready plans ([Drift checks](../use/drift.md), [Notifications](../ci/notifications.md)).
- Writ polls GitHub repositories (github.com or GitHub Enterprise Server, with a fine-grained read token) and GitLab projects, generates CI config with `writ ci github` and `writ ci gitlab`, and fetches GitHub Actions ID tokens in the CLI ([Repositories](../server/repositories.md), [Set up GitHub Actions](../ci/github-actions.md), [Set up GitLab CI](../ci/gitlab-ci.md)).
- The built-in control UI at `/ui/` (overview, stacks, plan review, stack resources and drift, runs, repos, access, settings, and `/ui/audit`) is backed by a synchronous audit log ([Control UI](../use/control-ui.md), [Audit log](../use/audit-log.md)).
- `writ import bulk` and `writ import accept` import existing objects ([Import existing objects](../use/import.md)).
- Every command except `serve`, `ci`, and `help` supports `--json` output ([Commands](../cli/commands.md), [JSON output](../cli/json-output.md)).

## How it's tested

End-to-end suites build `writ` and run real OpenTofu 1.13.9 and real providers inside isolated Linux namespaces, offline once providers are cached:

- `hashicorp/random`, `hashicorp/tls`, and `hashicorp/local` through `writ serve` on its `http` backend (including differential secret-masking and `conftest` policy-parity suites).
- `hashicorp/random` and `terraform_data` through `writ serve` on `backend "s3"` against local S3 and STS stand-ins.
- `hashicorp/nomad` against a local dev agent and `hashicorp/aws` against local stand-ins and AWS Emulator for `writ import bulk` and `writ import accept`.

No test contacts a live cloud account, GitHub, or a real GitLab instance.

## Platform requirements and limits

- Writ runs OpenTofu 1.13.9 and doesn't run Terraform. Each stack has one state (no `tofu workspace`).
- Team `writ serve` instances run on Linux only. They require Linux namespaces, `provider_uids`, `nftables` (on hosts with metadata services), and cgroup v2 on Linux 5.14+ for per-step memory/PID/CPU limits. Without namespaces, a team server runs no OpenTofu and `/healthz` reports why.
- The CLI and `writ serve --dev` run on Linux and macOS (`amd64`, `arm64`). The [quick start](quick-start.md) reached an apply on macOS `arm64` and in a default Ubuntu 24.04 Docker container on 2026-12-12. macOS `amd64` hasn't been tested. There is no Windows build.
- On macOS, and on Linux where the host or container runtime blocks namespaces (Docker's default seccomp profile does), `writ serve --dev` runs OpenTofu as your user with no filesystem, process, or network isolation and no seccomp filter. It logs a warning at startup and lists it in `/healthz`.
- Run one `writ serve` process per Postgres database. A second process marks the first process's in-flight runs as `failed` and releases their locks.
- GitHub and GitLab are the remote Git hosts Writ polls (`writ serve --dev` also reads local Git repos). On both hosts, a person applies the default-branch plan in Writ.
- Built-in `plan_role` and `apply_role` assumption supports AWS IAM roles via STS only. Other cloud providers read credentials from `provider_env` secret files.
- With `preview_provider_env = false`, an environment's `provider_env` reaches only plans whose stack sources match the default branch's head, so it's only as safe as push protection on that branch. Previews run with `-refresh=false` and show no drift, still read the stack's state, and fail when an `import` block or a data source needs the withheld credentials ([Keep provider_env out of previews](../server/aws-credentials.md#keep-provider_env-out-of-previews)).
- At most 1,000 device logins and 1,000 browser logins can wait in memory, and 10 of both flows together per client IP. A browser sign-in expires after 10 minutes; a device sign-in follows the issuer's expiry, capped at 30 minutes ([Sign-in and access](../server/sign-in-and-access.md)).
- The control UI's Drift page lists drift alerts for up to 200 stacks with alerts per environment ([Control UI](../use/control-ui.md#waiting-to-apply-and-drift)).
- Merge request comments show up to 20 stacks and 5 addresses for each, from the newest 100 plans of the merge request. Writ looks for its own comment among the first 2,000. Each write token queues up to 256 writes, and writes still queued when `writ serve` stops aren't sent ([Merge request comments](../ci/merge-request-comments.md)).
- S3 state, STS assumption, GitHub reads, merge request comments, commit statuses, and labels, GitHub Actions ID tokens, GitLab CI components, GitLab OIDC sign-in, and bulk imports are verified against local stand-ins, without contacting live cloud, GitHub, or GitLab accounts.
- `writ import bulk` covers the AWS and Nomad patterns it has been tested against; see [Import existing objects](../use/import.md).

## Not built yet

### Server and CI

- Multi-node active-active `writ serve`.
- A GitHub App for repository reads (a `github` forge reads with a fine-grained token).
- The [merge gate](../ci/gitlab-ci.md#the-merge-gate) for GitHub pull requests. It checks GitLab merge request pipelines only.
- Built-in STS role brokers for clouds other than AWS.
- Multi-stack atomic plans and `--changed` stack detection on the server.
- `writ login --print-token` and `writ serve --init`.
- Full server config under `writ serve --dev`. See [Dev server config](../server/config.md#writ-serve---dev-defaults).
- Console-to-code automatic MR generation, cloud cost estimation, editor plugins, or a `test` wrapper command.

### Applies and UI

- Streaming plan events (`GET /v1/plans/{id}/events`), a push stream of run events, and run cancellation (`POST /v1/runs/{id}/cancel`). Clients follow a run by polling `GET /v1/runs/{id}/log`, which holds each request until a new line arrives. The log has one line per resource OpenTofu starts, completes, or fails; it doesn't carry OpenTofu's diagnostics or provider output, which stay in the run's document.
- `tofu destroy` through the control plane.
- Refusal reasons in `GET /v1/audit` or `/ui/audit` (withheld by design to prevent echoing untrusted request input; stored in Postgres and stderr logs).
- Step-up hardware second-factor prompts at apply time beyond the caller's session or OIDC token.

### Repositories and policy

- Deleting a repository via the HTTP API (pinned `repo` blocks reconcile automatically on config reload).
- Garbage collection of unreferenced Git blobs in the control database.
- Overriding a mandatory policy `deny`, loading Rego policies from application Git repos, or `writ policy test`/`eval` subcommands (use `conftest verify` and `conftest test`).
