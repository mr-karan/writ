# Supported platforms and limits

Writ plans, approves, and applies OpenTofu 1.13.9 stacks on your own Linux server, with Rego policy enforcement, Linux run isolation, scheduled drift checks, Slack and webhook notifications, a synchronous audit log, bulk imports, and an MCP server for coding agents.

## What ships today

- **Control plane (`writ serve`)**: Plans OpenTofu 1.13.9 stacks by Git commit, binds approvals to one SHA-256 plan ID, excludes plan authors from approving, and applies the exact [sealed](../concepts/glossary.md) saved plan ([How Writ works](../concepts/how-writ-works.md), [Plan and apply](../use/plan-and-apply.md)).
- **State backends**: Built-in sealed and versioned `http` backend in Postgres (or SQLite under `--dev`), or existing `backend "s3"` buckets with read-only plan roles and `writ state adopt` for out-of-band state ([AWS roles and credentials](../server/aws-credentials.md), [Adopt existing state](../use/adopt-state.md)). `writ state migrate` moves a stack from S3 to the `http` backend one way: Writ never writes the S3 object, and there's no command to move a stack back ([Move a stack's state from S3 to Writ](../use/migrate-state.md)).
- **Secret masking**: Strips secrets from plans, run logs, diagnostics, egress records, and the state index ([Secrets and the mask](../server/secrets.md)).
- **Run isolation and egress**: Dedicated `provider_uids`, Linux user/mount/PID/IPC namespaces, cgroup v2 resource limits, a seccomp filter, `nftables` EC2 metadata blocking, module-source allow-listing, and an opt-in per-run egress proxy ([Run isolation and egress](../server/run-isolation.md)).
- **OPA Rego policy**: Evaluated at plan and apply time with `conftest` parity and no override for mandatory denials ([Write and test policies](../policies/write-a-policy.md)).
- **Drift checks and notifications**: Scheduled drift checks (`drift` block) and asynchronous Slack or HMAC-signed JSON webhook notifications (`notify` block) for drift, failures, applies, outside writes, and pending approvals ([Drift checks](../use/drift.md), [Notifications](../ci/notifications.md)).
- **GitHub and GitLab**: Polling of GitHub repositories (github.com or GitHub Enterprise Server, with a fine-grained read token) and GitLab projects, verified push webhooks (`POST /v1/hooks/{forge}/{repo}`) to trigger immediate default-branch reads with periodic polling as a backstop, `writ ci github` and `writ ci gitlab`, and GitHub Actions ID tokens fetched by the CLI ([Repositories](../server/repositories.md), [Webhooks](../ci/webhooks.md), [Set up GitHub Actions](../ci/github-actions.md), [Set up GitLab CI](../ci/gitlab-ci.md)).
- **Control UI and audit log**: Built-in web UI at `/ui/` (overview, stacks, plan review, approvals, stack resources and drift, runs, repos, access, settings, and `/ui/audit`) backed by a synchronous audit log ([Control UI](../use/control-ui.md), [Audit log](../use/audit-log.md)).
- **Bulk import and coding agents**: `writ import bulk` and `writ import accept` for existing objects, plus `writ mcp` and `writ agent init` ([Import existing objects](../use/import.md), [Use Writ with a coding agent](../agents/agents.md)).
- **Structured output**: `--json` on every command except `serve`, `mcp`, `ci`, and `help` ([Commands](../cli/commands.md), [JSON output](../cli/json-output.md)).

## How it's tested

End-to-end suites build `writ` and run real OpenTofu 1.13.9 and real providers inside isolated Linux namespaces, offline once providers are cached:

- `hashicorp/random`, `hashicorp/tls`, and `hashicorp/local` through `writ serve` on its `http` backend (including differential secret-masking and `conftest` policy-parity suites).
- `hashicorp/random` and `terraform_data` through `writ serve` on `backend "s3"` against local S3 and STS stand-ins.
- `hashicorp/nomad` against a local dev agent and `hashicorp/aws` against local stand-ins and AWS Emulator for `writ import bulk` and `writ import accept`.

No test contacts a live cloud account, GitHub, or a real GitLab instance.

## Platform requirements and limits

- **OpenTofu 1.13.9 only**: Writ runs OpenTofu 1.13.9 and doesn't run Terraform. Each stack has one state (no `tofu workspace`).
- **Linux required for `writ serve`**: Team servers require Linux namespaces, `provider_uids`, `nftables` (on hosts with metadata services), and cgroup v2 on Linux 5.14+ for per-step memory/PID/CPU limits. The CLI builds for Linux and macOS (`amd64`, `arm64`), though macOS binaries are cross-built on Linux and haven't been tested on macOS.
- **Single-node server**: Run one `writ serve` process per Postgres database. A second process marks the first process's in-flight runs as `failed` and releases their locks.
- **GitHub and GitLab only**: GitHub and GitLab are the remote Git hosts Writ polls and accepts webhooks from (`writ serve --dev` also reads local Git repos). A GitHub Actions token plans; approving a whole run and applying after a merge from a CI job take GitLab CI tokens only, so on GitHub people approve and apply.
- **AWS STS roles only**: Built-in `plan_role` and `apply_role` assumption supports AWS IAM roles. Other cloud providers read credentials from `provider_env` secret files.
- **Pending login slots**: At most 1,000 device logins and 1,000 browser logins can wait in memory, and 10 of both flows together per client IP. A browser sign-in expires after 10 minutes; a device sign-in follows the issuer's expiry, capped at 30 minutes ([Sign-in and access](../server/sign-in-and-access.md)).
- **Merge request comments**: A comment shows up to 20 stacks and 5 addresses for each, from the newest 100 plans of the merge request. Writ looks for its own comment among the first 2,000. Each write token queues up to 256 writes, and writes still queued when `writ serve` stops are not sent ([Merge request comments](../ci/merge-request-comments.md)).
- **Stand-in verification**: S3 state, STS assumption, GitHub reads, merge request comments and commit statuses, GitHub Actions ID tokens, GitLab CI components, GitLab OIDC sign-in, webhooks, and bulk imports are verified against local stand-ins rather than live cloud, GitHub, or GitLab accounts.
- **Bulk import scope**: `writ import bulk` covers the AWS and Nomad patterns it has been tested against; see [Import existing objects](../use/import.md).

## Not built yet

### Server and CI

- Multi-node active-active `writ serve`.
- A GitHub App for repository reads (a `github` forge reads with a fine-grained token).
- Approving a whole run (`writ approve --remote --pipeline`) and applying after a merge (`writ apply --remote --merged`) from a GitHub Actions token.
- Built-in STS role brokers for clouds other than AWS.
- Multi-stack atomic plans and `--changed` stack detection on the server.
- `writ login --print-token` and `writ serve --init`.
- Full server config blocks under `writ serve --dev` (`--dev --config` accepts only `forge`, `repo`, `tofu`, `policy`, `poll_every`, and `poll_every_with_hook`).
- Console-to-code automatic MR generation, cloud cost estimation, editor plugins, or a `test` wrapper command.

### Approvals, applies, and UI

- Streaming plan events (`GET /v1/plans/{id}/events`), a push stream of run events, and run cancellation (`POST /v1/runs/{id}/cancel`). Clients follow a run by polling `GET /v1/runs/{id}/log`, which holds each request until a new line arrives. The log has one line per resource OpenTofu starts, completes, or fails; it does not carry OpenTofu's diagnostics or provider output, which stay in the run's document.
- Withdrawing approvals or cancelling runs from the control UI. The UI reviews, approves, plans again, and applies (**Apply this plan**); withdraw an approval with `writ approve --remote ID --withdraw`.
- `tofu destroy` through the control plane.
- Refusal reasons in `GET /v1/audit` or `/ui/audit` (withheld by design to prevent echoing untrusted request input; stored in Postgres and stderr logs).
- Step-up hardware second-factor prompts at apply time beyond the caller's session or OIDC token.

### Repositories and policy

- Deleting a repository via the HTTP API (pinned `repo` blocks reconcile automatically on config reload).
- Garbage collection of unreferenced Git blobs in the control database.
- Dynamically raising `approval.need` from Rego at plan time (an apply-point Rego rule can inspect `count(input.writ.approvals)` and deny until enough approvals exist).
- Overriding a mandatory policy `deny`, loading Rego policies from application Git repos, or `writ policy test`/`eval` subcommands (use `conftest verify` and `conftest test`).
