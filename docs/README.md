# Writ documentation

Writ is an open-source, self-hosted control plane for [OpenTofu](https://opentofu.org). Point `writ serve` at a Git repository of [stacks](concepts/glossary.md) and submit a commit; Writ plans it on your server, enforces OPA Rego policies, waits for peer approvals on that exact plan ID, and applies the [sealed](concepts/glossary.md) (encrypted with the environment's key) saved plan.

Writ ships as one Go binary under the Apache 2.0 license, with no limits on users, runs, or resources. A team server stores records in Postgres; `writ serve --dev` runs on loopback with SQLite and needs no cloud account.

## Get started

- [Quick start](get-started/quick-start.md): plan and apply a local stack in four steps with `writ serve --dev`.
- [Install](get-started/install.md): install the verified release binary, container image, Nix package, or build from source.
- [Compare Writ](get-started/compare.md): compare Writ with plain GitLab CI, open-source control planes, and paid tools.
- [Supported platforms and limits](get-started/limits.md): what ships today, how it's tested, platform requirements, and what isn't built yet.

## Concepts

- [How Writ works](concepts/how-writ-works.md): plan lifecycle, statuses, staleness checks, risk classes, merged applies, state index, and run records.
- [Security model](concepts/security-model.md): credential boundaries, isolation layers, masking, and known limits.
- [Glossary](concepts/glossary.md): definitions of Writ terms and their Terraform equivalents.

## CLI

- [Use the CLI](cli/using-the-cli.md): sign in, everyday commands, server and token lookup, environment variables, and version skew.
- [Commands](cli/commands.md): complete reference for every subcommand, flag, and `install.sh` option.
- [JSON output](cli/json-output.md): `--json` document schemas, format versions, and webhook notification payloads.
- [Errors](cli/errors.md): exit codes, error classes, common messages, and recovery steps.

## Use Writ

- [Plan and apply](use/plan-and-apply.md): plan commits, approve plans, apply by ID or after merge, recover lost replies, and override.
- [Control UI](use/control-ui.md): review masked plans, inspect stacks and drift, approve changes, and read audit rows in a browser.
- [Drift checks](use/drift.md): schedule drift checks and detect out-of-band state writes.
- [Audit log](use/audit-log.md): query who did what via the CLI, control UI, or HTTP API.
- [Adopt existing state](use/adopt-state.md): seal a secret set for state that Writ didn't write.
- [Move a stack's state from S3 to Writ](use/migrate-state.md): copy an S3 state into Writ's `http` backend with `writ state migrate`, and get it back out with `writ state pull`.
- [Import existing objects](use/import.md): generate `resource` and `import` blocks with `writ import bulk` and verify plans with `writ import accept`.

## Coding agents

- [Use Writ with a coding agent](agents/agents.md): set up a repository with `writ agent init` and run the read-only `writ mcp` server.
- [MCP reference](agents/mcp-reference.md): tool names, parameters, outputs, and limits for `writ mcp`.

## Policies

- [Write and test policies](policies/write-a-policy.md): write OPA Rego policy sets, test them with `conftest`, and load them on `writ serve`.
- [Policy cookbook](policies/cookbook.md): ready-to-use Rego examples for plan and apply checks.
- [Policy reference](policies/reference.md): policy input schema, evaluation semantics, and `policy` configuration.

## CI and automation

- [Set up GitHub Actions](ci/github-actions.md): plan pull requests and pushes from GitHub Actions with OIDC tokens and `writ ci github`.
- [Set up GitLab CI](ci/gitlab-ci.md): plan, approve, and apply with GitLab CI components and `writ ci gitlab`.
- [Webhooks](ci/webhooks.md): receive verified push webhooks from GitHub and GitLab for immediate default-branch reads.
- [Merge request comments](ci/merge-request-comments.md): post each plan back to its merge request or pull request as one comment, and a commit status for each stack.
- [Notifications](ci/notifications.md): send drift, failure, apply, outside-write, and approval events to Slack or HMAC-signed webhooks.

## Run a server

- [Deploy a server](server/deploy.md): run `writ serve` with Postgres, a container image, or NixOS, and back up or upgrade.
- [Sign-in and access](server/sign-in-and-access.md): configure OIDC issuers, browser and device login, sessions, teams, grants, and `admin`.
- [Approval rules](server/approval-rules.md): require 1 to 10 approvals by stack, environment, and risk class.
- [Repositories](server/repositories.md): connect GitHub, GitLab, or local repositories and configure stack discovery rules.
- [AWS roles and credentials](server/aws-credentials.md): configure `plan_role`, `apply_role`, S3 state backends, and `provider_env`.
- [Run isolation and egress](server/run-isolation.md): configure `provider_uids`, Linux namespaces, cgroup limits, seccomp, and the egress proxy.
- [Secrets and the mask](server/secrets.md): how Writ's mask strips secrets from outputs and what it doesn't cover.
- [Migrate from Terraform](server/migrate-from-terraform.md): move Terraform stacks onto OpenTofu 1.13.9 and Writ.
- [Server config](server/config.md): complete `writ serve` HCL configuration reference.
- [API](server/api.md): HTTP routes, token checks, rate limits, time limits, and synchronous audit guarantees.

## Contributing

- [Architecture](contributing/architecture.md): package map and design decisions.
- [Writing style](contributing/style.md): rules for Writ documentation, UI copy, and error messages.
