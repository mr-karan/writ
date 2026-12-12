<a href="https://zerodha.tech"><img src="https://zerodha.tech/static/images/github-badge.svg" align="right" /></a>

# Writ

**Plan and apply OpenTofu on your own server.**

Writ is an open-source, self-hosted control plane for teams that run [OpenTofu](https://opentofu.org) in production. It's one Go binary under Apache 2.0, with no limits on users, runs, or resources.

CI never applies infrastructure:

1. CI asks Writ to plan each pull request or merge request, and your team reviews the plan on GitHub or GitLab.
2. After merge, Writ plans each changed stack on the default branch.
3. A signed-in person with an `apply` grant applies that exact saved plan, from the control UI or with `writ apply --remote PLAN_ID`. Writ first checks that the plan still matches the default branch and the state.

## Why Writ

- **No cloud credentials in CI.** CI jobs sign in with short-lived OIDC tokens. `writ serve` holds the cloud roles and uses its apply role only when a person applies ([AWS roles and credentials](docs/server/aws-credentials.md)).
- **Isolated runs.** On a team server, each OpenTofu run gets its own UID, Linux namespaces, a seccomp filter, and an optional egress proxy ([Run isolation and egress](docs/server/run-isolation.md)).
- **One secret mask.** Plans, run logs, diagnostics, and the state index pass through one mask before Writ stores or shows them ([Secrets and the mask](docs/server/secrets.md)).
- **Policy on the server.** OPA Rego runs at plan time and again before apply, with `conftest` parity ([Write and test policies](docs/policies/write-a-policy.md)).
- **State, drift, and audit built in.** An encrypted, versioned `http` state backend (or your existing S3 buckets), scheduled drift checks, and an audit log of every request to the API, control UI, and state backend ([Move state from S3](docs/use/migrate-state.md), [Drift checks](docs/use/drift.md), [Audit log](docs/use/audit-log.md)).

## Quick start

Try it on Linux or macOS with `writ serve --dev`: a single-user server on loopback, with SQLite and no cloud account. You need `curl`, Git, [`minisign`](https://jedisct1.github.io/minisign/), and [OpenTofu 1.13.9](https://opentofu.org/docs/intro/install/).

```sh
curl -fsSL https://writ.mrkaran.dev/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
writ serve --dev
```

The install script checks the release's minisign signature and SHA-256. Then follow the [Quick start](docs/get-started/quick-start.md) to commit a stack, plan it, and apply it. [Install](docs/get-started/install.md) covers the container image, Nix, and building from source.

## Supported platforms and limits

- **OpenTofu only.** Writ runs OpenTofu 1.13.9 and doesn't run Terraform. Each stack has one state, with no `tofu workspace`.
- **GitHub and GitLab.** Writ reads repositories from GitHub (github.com or GitHub Enterprise Server) and GitLab with a read-only token. There's no GitHub App.
- **AWS roles only.** Built-in role assumption supports AWS IAM roles via STS. Other providers get credentials from `provider_env` secret files on the server.
- **Team servers run on Linux, as one node.** A team `writ serve` needs Linux namespaces and runs as a single process per database. `writ serve --dev` also runs on macOS, without run isolation.
- **Tested against stand-ins.** End-to-end tests run real OpenTofu 1.13.9 and real providers, and no test contacts a live cloud account, GitHub, or GitLab.

The full list is in [Supported platforms and limits](docs/get-started/limits.md), and [Compare Writ](docs/get-started/compare.md) sets Writ beside plain CI and other control planes.

## Documentation

Read the docs at [writ.mrkaran.dev/docs](https://writ.mrkaran.dev/docs), or start from [`docs/README.md`](docs/README.md).

- **Start:** [Quick start](docs/get-started/quick-start.md), [Install](docs/get-started/install.md), [How Writ works](docs/concepts/how-writ-works.md), [Security model](docs/concepts/security-model.md)
- **Run a server:** [Deploy a server](docs/server/deploy.md), [Sign-in and access](docs/server/sign-in-and-access.md), [Rotate or merge state keys](docs/server/rotate-state-keys.md) with `writ serve rekey`
- **Connect CI:** [GitHub Actions](docs/ci/github-actions.md), [GitLab CI](docs/ci/gitlab-ci.md)
- **Reference:** [Commands](docs/cli/commands.md), [Server config](docs/server/config.md), [API](docs/server/api.md)

## Community

Ask questions and share how you use Writ in [GitHub Discussions](https://github.com/mr-karan/writ/discussions). Report bugs as [issues](https://github.com/mr-karan/writ/issues), and read [CONTRIBUTING.md](CONTRIBUTING.md) before you send a change. Report security issues privately, as [SECURITY.md](SECURITY.md) describes.

## License

[Apache 2.0](LICENSE). `proto/tfplugin5.proto` and `proto/tfplugin6.proto` are copied from OpenTofu under MPL 2.0; see [NOTICE](NOTICE).
