<a href="https://zerodha.tech"><img src="https://zerodha.tech/static/images/github-badge.svg" align="right" /></a>

# Writ

**Plan, approve, and apply OpenTofu on your own server.**

Writ is an open-source, self-hosted control plane for [OpenTofu](https://opentofu.org), shipped as one Go binary under Apache 2.0 with no limits on users, runs, or resources. Point `writ serve` at a Git repository of stacks; when you or a CI job send a commit, Writ plans it on your server, enforces Rego policies, waits for peer approval on that exact plan, and applies it.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="website/public/ui/overview-1280-dark.webp">
  <img src="website/public/ui/overview-1280-light.webp" alt="Writ control UI showing plans waiting for approval, active applies, failed runs, and drifted stacks." width="900">
</picture>

## Why Writ

- **No cloud credentials in CI or on laptops.** CI jobs authenticate with single-use OIDC tokens and never touch cloud keys or state encryption keys. `writ serve` assumes `plan_role` (read-only) for plans and `apply_role` only for approved or overridden applies.
- **Plan-bound peer approvals.** Reviewers approve a SHA-256 plan ID, and `writ apply --remote` runs that exact saved plan. Wherever an approval rule applies, the plan's author can't approve it.
- **Server-enforced Rego policies.** OPA Rego policy sets run on `writ serve` at plan time and again before apply. Mandatory denials have no override.
- **Synchronous audit log.** Every API, UI, and state request (except health checks, discovery, and per-IP rate limits) commits an audit row to your database before `writ serve` responds.

## Quick start

Try Writ locally with `writ serve --dev` (loopback SQLite, no sign-in, no cloud account). Requires Linux, [`minisign`](https://jedisct1.github.io/minisign/), Git, and [OpenTofu 1.13.9](https://opentofu.org/docs/intro/install/) on `PATH`.

```sh
# 1. Install the latest writ (checks minisign signature and SHA-256)
curl -fsSL https://writ.mrkaran.dev/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"

# 2. Start the dev control plane (keep running in this terminal)
writ serve --dev

# 3. In a second terminal, register a Git repo of OpenTofu stacks and plan a commit
writ repo add /path/to/repo
cd /path/to/repo/app && writ plan --remote --default-branch

# 4. Apply the printed plan ID
writ apply --remote PLAN_ID
```

Open the control UI URL printed by `writ serve --dev` to inspect plans and runs in your browser. See the full walkthrough in [Quick start](docs/get-started/quick-start.md), or deploy for a team with [Deploy a server](docs/server/deploy.md).

## Features

- **Isolated server-side runs.** Each OpenTofu step runs in private Linux namespaces under a dedicated `provider_uids` UID, with optional cgroup v2 limits, a seccomp filter, `nftables` metadata blocking, and a per-run egress proxy that records every destination or limits runs to an allow-list. [Run isolation and egress](docs/server/run-isolation.md)
- **Single secret-masking boundary.** One mask strips secrets from every stored or served plan, run log, diagnostic, egress record, and state index row. [Secrets and the mask](docs/server/secrets.md)
- **GitHub and GitLab integration.** Polls GitHub and GitLab with a read-only token, accepts signed push webhooks, and generates CI workflows with `writ ci github` and `writ ci gitlab`. [Set up GitHub Actions](docs/ci/github-actions.md), [Set up GitLab CI](docs/ci/gitlab-ci.md)
- **State backends and drift checks.** Includes a sealed, versioned HTTP state backend in Postgres (SQLite under `--dev`) and supports existing `backend "s3"` buckets, scheduled drift checks, and Slack or HMAC-signed webhook notifications. [AWS roles and credentials](docs/server/aws-credentials.md), [Drift checks](docs/use/drift.md), [Notifications](docs/ci/notifications.md)
- **Web UI, JSON CLI, bulk imports, and MCP.** Review and approve plans in `/ui/`, script every command with `--json`, generate `resource` and `import` blocks with `writ import bulk`, or expose read-only planning to coding agents through `writ mcp`. [Control UI](docs/use/control-ui.md), [Import existing objects](docs/use/import.md), [Use Writ with a coding agent](docs/agents/agents.md)

## Install

- **Install script:** `curl -fsSL https://writ.mrkaran.dev/install.sh | sh` (installs the latest release, verifies minisign and SHA-256, installs to `~/.local/bin/writ`).
- **Container image:** `ghcr.io/mr-karan/writ:0.1.22` (multi-arch `amd64`/`arm64`, bundles `writ` and OpenTofu 1.13.9).
- **Nix:** `nix run github:mr-karan/writ -- version`, plus `nixosModules.writ-serve` for NixOS with Postgres.
- **Coding agents:** in Claude Code, `/plugin install writ --marketplace mr-karan/writ` adds the `writ` skill and the `writ mcp` server. Other agents can use [`skills/writ/`](skills/writ/SKILL.md), or run `writ agent init` in a repository.
- **From source:** Go 1.27.3+ and `just` (`just build` writes `bin/writ`).

See [Install](docs/get-started/install.md) for verification steps and options.

## Supported platforms and limits

- **OpenTofu only.** Writ runs OpenTofu 1.13.9 exclusively and doesn't run Terraform. Each stack has one state, with no `tofu workspace`.
- **GitHub and GitLab.** GitHub (github.com or GitHub Enterprise Server) and GitLab are the remote Git hosts Writ reads with a read-only token; there is no GitHub App yet. `writ ci github` and `writ ci gitlab` write the CI config (`writ serve --dev` also reads local Git directories).
- **AWS roles only.** Built-in role assumption supports AWS IAM roles via STS. Other providers get credentials from `provider_env` secret files on the server.
- **One node, on Linux.** A team `writ serve` runs as a single process on Linux with namespace isolation. Running a second process against the same database fails the first process's in-flight work.
- **Stand-in test suite.** End-to-end tests run real OpenTofu 1.13.9 and real providers in isolated namespaces, and no test contacts a live cloud account.

See [Supported platforms and limits](docs/get-started/limits.md) for the full list and test coverage.

## Documentation

Read the docs at [writ.mrkaran.dev/docs](https://writ.mrkaran.dev/docs) or browse the full index in [`docs/README.md`](docs/README.md):

- **Get started:** [Quick start](docs/get-started/quick-start.md), [Install](docs/get-started/install.md), [Compare Writ](docs/get-started/compare.md), [Supported platforms and limits](docs/get-started/limits.md)
- **Concepts:** [How Writ works](docs/concepts/how-writ-works.md), [Security model](docs/concepts/security-model.md), [Glossary](docs/concepts/glossary.md)
- **CLI:** [Use the CLI](docs/cli/using-the-cli.md), [Commands](docs/cli/commands.md), [JSON output](docs/cli/json-output.md), [Errors](docs/cli/errors.md)
- **Use Writ:** [Plan and apply](docs/use/plan-and-apply.md), [Control UI](docs/use/control-ui.md), [Drift checks](docs/use/drift.md), [Audit log](docs/use/audit-log.md)
- **Policies and agents:** [Write and test policies](docs/policies/write-a-policy.md), [Use Writ with a coding agent](docs/agents/agents.md)
- **CI and server:** [GitHub Actions](docs/ci/github-actions.md), [GitLab CI](docs/ci/gitlab-ci.md), [Deploy a server](docs/server/deploy.md), [Sign-in and access](docs/server/sign-in-and-access.md), [Server config](docs/server/config.md), [API](docs/server/api.md)

## Contributing

Bug reports, design questions, and pull requests are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) before sending a change. Report security issues privately per [SECURITY.md](SECURITY.md).

## License

[Apache 2.0](LICENSE). `proto/tfplugin5.proto` and `proto/tfplugin6.proto` are copied from OpenTofu under MPL 2.0; see [NOTICE](NOTICE).
