<a href="https://zerodha.tech"><img src="https://zerodha.tech/static/images/github-badge.svg" align="right" /></a>

# Writ

**Plan and apply OpenTofu on your own server.**

Writ is an open-source, self-hosted control plane for teams running [OpenTofu](https://opentofu.org) in production. It ships as one Go binary under Apache 2.0 with no limits on users, runs, or resources.

CI never applies infrastructure:

1. CI requests a plan for each pull request or merge request so your team reviews the changes on the Git host.
2. After merge, Writ plans each changed stack on the default branch.
3. A signed-in person with an `apply` grant applies that exact [sealed](docs/concepts/glossary.md) (encrypted with the environment's key) saved plan in the control UI or with `writ apply --remote PLAN_ID`.

Review happens on the Git host (GitHub or GitLab). Writ checks that the saved plan still matches the live default branch and state before it runs.

## Why Writ

- **No cloud credentials in CI or on laptops.** CI jobs authenticate with single-use OIDC tokens and never touch cloud keys or state keys. `writ serve` assumes a read-only `plan_role` for plans and `apply_role` only when a signed-in person applies a default-branch plan ([AWS roles and credentials](docs/server/aws-credentials.md)).
- **Isolated server-side runs.** Each OpenTofu step runs under a dedicated `provider_uids` UID in private Linux namespaces, with `nftables` metadata blocking, optional cgroup v2 limits, a seccomp filter, and a per-run egress proxy (`report` by default, or `enforce` against an allow-list) ([Run isolation and egress](docs/server/run-isolation.md)).
- **One secret-masking boundary.** Every plan, run log, diagnostic, egress host, and state index row passes through one mask before Writ stores or serves it ([Secrets and the mask](docs/server/secrets.md)).
- **Server-enforced Rego policies.** OPA Rego policy sets evaluate masked plans at plan time and again before apply, with `conftest` parity. Mandatory denials have no override; overridable denials require an `override` grant alongside your `apply` grant and a recorded reason ([Write and test policies](docs/policies/write-a-policy.md)).
- **Built-in HTTP state backend, plus S3.** Store sealed, versioned state in Postgres (SQLite under `--dev`) with `backend "http" {}`, or keep existing `backend "s3"` buckets. Move S3 state into Writ with `writ state migrate`, move HTTP state across stack names or repositories with `writ state move`, and share or rotate a server-wide `state_key` online with `writ serve rekey` ([Move a stack's state from S3 to Writ](docs/use/migrate-state.md), [Rotate or merge state keys](docs/server/rotate-state-keys.md)).
- **Synchronous audit log, drift checks, and failure notifications.** Every API, control UI, and state request (except `/healthz`, `/v1/server`, and per-IP `429`s) commits an audit row before `writ serve` responds. Scheduled drift checks and failure notifications show a masked diagnostic line, a fix when Writ knows one, and a direct link when the control UI is enabled ([Audit log](docs/use/audit-log.md), [Drift checks](docs/use/drift.md), [Notifications](docs/ci/notifications.md)).

## Quick start

Try Writ locally with `writ serve --dev` (loopback SQLite, no sign-in, no cloud account). You need Linux, [`minisign`](https://jedisct1.github.io/minisign/), Git, and [OpenTofu 1.13.9](https://opentofu.org/docs/intro/install/) on `PATH`.

```sh
# 1. Install the latest writ (checks minisign signature and SHA-256)
curl -fsSL https://writ.mrkaran.dev/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"

# 2. Start the dev control plane (keep running in this terminal)
writ serve --dev

# 3. In a second terminal, register a Git repository of OpenTofu stacks and plan the default branch
writ repo add /path/to/repo
cd /path/to/repo/app && writ plan --remote --default-branch

# 4. Apply the printed plan ID
writ apply --remote PLAN_ID
```

Open the control UI URL printed by `writ serve --dev` to inspect plans and runs in a browser. See [Quick start](docs/get-started/quick-start.md) for the full walkthrough with sample stack code and real output, or [Install](docs/get-started/install.md) for the container image (`ghcr.io/mr-karan/writ:0.1.33`), Nix flake (`nix run github:mr-karan/writ -- version` and `nixosModules.writ-serve`), and building from source (Go 1.27.3+ and `just build`).

## Supported platforms and limits

- **OpenTofu only.** Writ runs OpenTofu 1.13.9 exclusively and doesn't run Terraform. Each stack has one state, with no `tofu workspace`.
- **GitHub and GitLab.** GitHub (github.com or GitHub Enterprise Server) and GitLab are the remote Git hosts Writ reads with a read-only token; there is no GitHub App yet. `writ ci github` and `writ ci gitlab` generate the CI config (`writ serve --dev` also reads local Git directories).
- **AWS roles only.** Built-in role assumption supports AWS IAM roles via STS. Other providers get credentials from `provider_env` secret files on the server.
- **One node, on Linux.** A team `writ serve` runs as a single process on Linux with namespace isolation. Running a second process against the same database fails the first process's in-flight work.
- **Stand-in test suite.** End-to-end tests run real OpenTofu 1.13.9 and real providers in isolated namespaces, and no test contacts a live cloud account.

See [Supported platforms and limits](docs/get-started/limits.md) for the full list and test coverage.

## Documentation

Read the docs at [writ.mrkaran.dev/docs](https://writ.mrkaran.dev/docs) or browse the full index in [`docs/README.md`](docs/README.md).

- **Try Writ locally or install it:** [Quick start](docs/get-started/quick-start.md), [Install](docs/get-started/install.md), [Compare Writ](docs/get-started/compare.md)
- **Understand how it works:** [How Writ works](docs/concepts/how-writ-works.md), [Security model](docs/concepts/security-model.md), [Glossary](docs/concepts/glossary.md)
- **Deploy and operate a server:** [Deploy a server](docs/server/deploy.md), [Sign-in and access](docs/server/sign-in-and-access.md), [Repositories](docs/server/repositories.md), [AWS roles and credentials](docs/server/aws-credentials.md), [Run isolation and egress](docs/server/run-isolation.md), [Secrets and the mask](docs/server/secrets.md), [Rotate or merge state keys](docs/server/rotate-state-keys.md)
- **Connect CI and notifications:** [Set up GitHub Actions](docs/ci/github-actions.md), [Set up GitLab CI](docs/ci/gitlab-ci.md), [Webhooks](docs/ci/webhooks.md), [Merge request comments](docs/ci/merge-request-comments.md), [Notifications](docs/ci/notifications.md)
- **Plan, apply, and manage state:** [Plan and apply](docs/use/plan-and-apply.md), [Control UI](docs/use/control-ui.md), [Drift checks](docs/use/drift.md), [Audit log](docs/use/audit-log.md), [Adopt existing state](docs/use/adopt-state.md), [Move a stack's state from S3 to Writ](docs/use/migrate-state.md), [Import existing objects](docs/use/import.md), [Migrate from Terraform](docs/server/migrate-from-terraform.md)
- **Enforce policies and connect agents:** [Write and test policies](docs/policies/write-a-policy.md), [Policy cookbook](docs/policies/cookbook.md), [Use Writ with a coding agent](docs/agents/agents.md), [MCP reference](docs/agents/mcp-reference.md), [`skills/writ/`](skills/writ/SKILL.md)
- **Look up CLI flags, config, and routes:** [Use the CLI](docs/cli/using-the-cli.md), [Commands](docs/cli/commands.md), [JSON output](docs/cli/json-output.md), [Errors](docs/cli/errors.md), [Server config](docs/server/config.md), [API](docs/server/api.md)

## Contributing

Bug reports, design questions, and pull requests are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) before sending a change. Report security issues privately per [SECURITY.md](SECURITY.md).

## License

[Apache 2.0](LICENSE). `proto/tfplugin5.proto` and `proto/tfplugin6.proto` are copied from OpenTofu under MPL 2.0; see [NOTICE](NOTICE).
