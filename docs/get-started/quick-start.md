# Quick start

Plan and apply an OpenTofu stack on your own machine with `writ serve --dev`. It takes four steps and no cloud account, on Linux or macOS.

## Before you begin

- Linux or macOS. There is no Windows build.
- `curl`, Git with `user.name` and `user.email` set, and [`minisign`](https://jedisct1.github.io/minisign/), which the install script uses to check the release signature.
- [OpenTofu 1.13.9](https://opentofu.org/docs/intro/install/) on `PATH`, and network access to `registry.opentofu.org`.

On Debian or Ubuntu, `sudo apt install curl git minisign` covers the first three. On macOS, `brew install minisign`.

## 1. Install writ

The script installs the latest `writ` release to `~/.local/bin` after it checks the release's minisign signature and the binary's SHA-256:

```sh
curl -fsSL https://writ.mrkaran.dev/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
writ version
```

```
installed writ v0.1.38 to /root/.local/bin/writ (SHA-256 checked, signature checked)
/root/.local/bin is not on your PATH; add it: export PATH="/root/.local/bin:$PATH"
writ v0.1.38
```

Real run in an Ubuntu 24.04 container, 2026-12-11. Your version is the latest release. See [Install](install.md) for the container image, Nix, and building from source.

## 2. Start the dev control plane

`writ serve --dev` runs a single-user [control plane](../concepts/glossary.md) on loopback, with SQLite and no sign-in.

Leave the server running in one terminal:

```
$ writ serve --dev
writ serve --dev: http://127.0.0.1:7340, for root only
data: /root/.local/share/writ/dev (control.db, state/, keys/)
OpenTofu runs get PATH=/usr/local/bin:/usr/bin:/bin and this shell's TF_VAR_ variables, and no other variable of this shell.
control UI: http://127.0.0.1:7340/ui/login/dev?code=[REDACTED] (works once, for 10 minutes; writ ui prints another)
ready in 87 ms
```

Real run in an Ubuntu 24.04 container, 2026-12-12, with its `time=` log lines left out. The one-time code is redacted.

Open the `control UI` link to see plans and runs in your browser. OpenTofu runs get their own `HOME` and only `PATH` and `TF_VAR_` variables from your shell, so providers don't pick up local cloud credentials.

On Linux, each run gets a private filesystem view in Linux namespaces. On macOS, and in a container whose runtime blocks namespaces (Docker's default seccomp profile does), the dev server runs OpenTofu as your user with your user's file and network access. It logs a warning at startup and reports it in `GET /healthz`:

```
writ serve --dev runs OpenTofu as your user without filesystem, process, or network isolation because run /usr/bin/tofu version: linux namespaces are not permitted: allow user, mount, pid, and IPC namespaces on the host or in the container runtime; only writ serve --dev can fall back to running without namespaces: fork/exec /proc/self/exe: operation not permitted
```

The `/healthz` diagnostic from a default Docker container, 2026-12-12. Only `writ serve --dev` falls back this way. A team `writ serve` runs no OpenTofu without namespaces, and its `/healthz` reports why.

## 3. Create a stack and add its repository

In a second terminal, with `writ` on `PATH`, create a Git repository with one [stack](../concepts/glossary.md). It uses `hashicorp/random`, `backend "http" {}`, and a committed `.terraform.lock.hcl`:

```sh
mkdir -p ~/writ-demo/app
cd ~/writ-demo
git init -b main
cat > app/main.tf <<'EOF'
terraform {
  backend "http" {}

  required_providers {
    random = { source = "hashicorp/random", version = "3.9.1" }
  }
}

resource "random_pet" "name" {
  length = 2
}

output "name" {
  value = random_pet.name.id
}
EOF
(cd app && tofu providers lock)
git add .
git commit -m "one stack"
```

Register the repository with the dev server:

```
$ writ repo add .
Repository writ-demo: /root/writ-demo, path the root, branch main.
Read main at 2b088bf2 from the local repository: 1 file, 1 stack.
STACK  SERVED
app    dev
Next: in a clean work tree of it, writ plan --remote plans the commit you are on.
```

## 4. Plan and apply

Plan the commit, then apply the plan ID it prints. The first plan downloads `hashicorp/random` into the plugin cache.

```
$ cd app
$ writ plan --remote
commit plan of app@dev: repository writ-demo at 2b088bf2 (main), sent to http://127.0.0.1:7340
Plan 727e86b2bb822d66ece270b146802a64 for dev (app) is ready.
Made by root (dev), of writ-demo at 2b088bf2. Expires 2026-12-13T03:54:12Z.
To apply, run writ apply --remote 727e86b2bb822d66ece270b146802a64
OpenTofu 1.13.9 plan of app@dev

OpenTofu used the selected providers to generate the following execution
plan. Resource actions are indicated with the following symbols:
  + create

OpenTofu will perform the following actions:

  # random_pet.name will be created
  + resource "random_pet" "name" {
      + id        = (known after apply)
      + length    = 2
      + separator = "-"
    }

Plan: 1 to add, 0 to change, 0 to destroy.

Changes to Outputs:
  + name = (known after apply)
$ writ apply --remote 727e86b2bb822d66ece270b146802a64
Run IVDJADX4T4KTTPGQPNQGKWA2I3 of plan 727e86b2bb822d66ece270b146802a64 for dev (app), by root (dev).
random_pet.name: create started
random_pet.name: create complete after 0s
OpenTofu apply of app@dev
  random_pet.name: create complete
Apply: 1 added, 0 changed, 0 destroyed.
State version 1 of app@dev.
Run IVDJADX4T4KTTPGQPNQGKWA2I3 of plan 727e86b2bb822d66ece270b146802a64 for dev (app), by root (dev): applied at 2026-12-12T03:54:13Z.
```

Plan again to confirm the state matches the code, and list the run:

```
$ writ plan --remote
commit plan of app@dev: repository writ-demo at 2b088bf2 (main), sent to http://127.0.0.1:7340
Plan 94675d975527613f997848113cf40d60 for dev (app), by root (dev), changes no resource: there is nothing to apply.
OpenTofu 1.13.9 plan of app@dev

No changes. Your infrastructure matches the configuration.
$ writ runs --remote --stack app
RUN                         STARTED               STACK  STATUS   BY          PLAN
IVDJADX4T4KTTPGQPNQGKWA2I3  2026-12-12T03:54:12Z  app    applied  root (dev)  727e86b2bb822d66ece270b146802a64
```

Real run in a default Ubuntu 24.04 Docker container, 2026-12-12. A run on macOS arm64 the same day used the default data directory and printed the same lines with its own IDs and paths.

Press Ctrl-C in the first terminal when you're done.

## Preview a team change

On a team server, CI sends each pull request or merge request to Writ, and Writ posts a [masked plan](../concepts/glossary.md) for review on the Git host:

```
OpenTofu 1.13.9 plan of app@prod

  + random_pet.name (create)
  + terraform_data.note (create)
  + terraform_data.secret (create)
  + module.cert.tls_private_key.key (create)

Plan: 4 to add, 0 to change, 0 to destroy.
Outputs that change: pet.
```

After merge, Writ plans the default branch. Open that plan in Writ and choose **Apply this plan** if your apply grant covers the change.

## Set up Writ for a team

A team `writ serve` runs on Linux with Postgres and OIDC sign-in:

1. [Deploy a server](../server/deploy.md) on Linux with Postgres, or from the container image.
2. [Configure sign-in and access](../server/sign-in-and-access.md) for OIDC issuers, `writ login`, the control UI, teams, and grants.
3. Connect [GitHub Actions](../ci/github-actions.md) or [GitLab CI](../ci/gitlab-ci.md) to preview changes before merge.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `writ: no control plane` | Start `writ serve --dev` in another terminal, and set the same `XDG_DATA_HOME` (or none) in both terminals. |
| `writ: git is not installed` | Put `git` on `PATH` ([Install: Git](install.md#git)). |
| `sh: 1: curl: not found` | Install `curl`, such as `sudo apt install curl`. |
| OpenTofu version error | Writ requires OpenTofu `1.13.9`. Check `tofu version`. |
| `app - (not served: dev)` after `writ repo add .` | The dev server couldn't start OpenTofu. The `warning:` line that `writ repo add` prints says why. Fix the cause and restart `writ serve --dev`. |
| Dirty work tree refused | Commit first. Writ plans commits only. |
| Can't reach the dev server from outside a container | It listens on the container's loopback. Run the CLI inside the container, or run the container with host networking. |
| Dev UI sign-in link expired | A link works once, for 10 minutes. `writ ui` prints a new one. |

## Next steps

- [Use the CLI](../cli/using-the-cli.md): sign in, everyday commands, and environment variables.
- [Plan and apply](../use/plan-and-apply.md): apply after merge, recover lost replies, and override policy.
- [How Writ works](../concepts/how-writ-works.md): plan lifecycle, staleness checks, and run records.
- [Compare Writ](compare.md): how Writ compares with running OpenTofu in CI and other control planes.
