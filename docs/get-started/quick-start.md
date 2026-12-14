# Quick start

Plan and apply an OpenTofu stack locally with `writ serve --dev` in four steps, with no cloud account.

## Before you begin

- Linux or macOS (no Windows build).
- `curl`, Git (`user.name` and `user.email` set), and [`minisign`](https://jedisct1.github.io/minisign/) (`sudo apt install curl git minisign` or `brew install minisign`).
- [OpenTofu 1.13.9](https://opentofu.org/docs/intro/install/) on `PATH` with access to `registry.opentofu.org`.

## 1. Install writ

The script verifies the minisign signature and SHA-256, then installs `writ` to `~/.local/bin`:

```sh
curl -fsSL https://writ.mrkaran.dev/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
writ version
```

See [Install](install.md) for the container image, Nix, and source builds.

## 2. Start the dev control plane

`writ serve --dev` runs a single-user [control plane](../concepts/glossary.md) on loopback with SQLite and no sign-in. Leave it running in one terminal:

```
$ writ serve --dev
writ serve --dev: http://127.0.0.1:7340, for root only
data: /root/.local/share/writ/dev (control.db, state/, keys/)
OpenTofu runs get PATH=/usr/local/bin:/usr/bin:/bin and this shell's TF_VAR_ variables, and no other variable of this shell.
control UI: http://127.0.0.1:7340/ui/login/dev?code=[REDACTED] (works once, for 10 minutes; writ ui prints another)
ready in 87 ms
```

Ubuntu 24.04 container, 2026-12-12 (one-time code redacted). Open the `control UI` link to inspect plans in your browser; each run gets its own `HOME` and only `PATH` and `TF_VAR_` from your shell so providers don't read local cloud credentials.

On Linux, runs use isolated namespaces. On macOS or containers that block namespaces (such as Docker's default seccomp profile), `--dev` runs as your user without isolation and warns at startup and in `GET /healthz`, whereas a team `writ serve` never falls back.

## 3. Create a stack and add its repository

In a second terminal, create a Git repo with one [stack](../concepts/glossary.md) and a committed `.terraform.lock.hcl`:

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

Register it with the dev server:

```
$ writ repo add .
Repository writ-demo: /root/writ-demo, path the root, branch main.
Read main at 2b088bf2 from the local repository: 1 file, 1 stack.
STACK  SERVED
app    dev
Next: in a clean work tree of it, writ plan --remote plans the commit you are on.
```

## 4. Plan and apply

Plan the commit, then apply the printed plan ID (the first plan caches `hashicorp/random`):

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

Plan again to confirm no drift, then list runs:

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

Ubuntu 24.04 Docker container, 2026-12-12 (also verified on macOS arm64). Press Ctrl-C in the first terminal when done.

## Preview a team change

On a team server, CI requests a preview plan on each PR or MR and Writ posts a [masked plan](../concepts/glossary.md) to the Git host:

```
OpenTofu 1.13.9 plan of app@prod

  + random_pet.name (create)
  + terraform_data.note (create)
  + terraform_data.secret (create)
  + module.cert.tls_private_key.key (create)

Plan: 4 to add, 0 to change, 0 to destroy.
Outputs that change: pet.
```

Local GitLab stand-in, 2026-11-16. After merge, Writ plans the default branch and a teammate with an apply grant applies it in Writ.

## Set up Writ for a team

1. [Deploy a server](../server/deploy.md) on Linux with Postgres.
2. [Configure sign-in and access](../server/sign-in-and-access.md) for OIDC, teams, and grants.
3. Connect [GitHub Actions](../ci/github-actions.md) or [GitLab CI](../ci/gitlab-ci.md).

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `writ: no control plane` | Start `writ serve --dev` with matching `XDG_DATA_HOME`. |
| `writ: git is not installed` | Put `git` on `PATH` ([Install: Git](install.md#git)). |
| OpenTofu version error | Install OpenTofu `1.13.9` (`tofu version`). |
| `app - (not served: dev)` | Fix the `warning:` printed by `writ repo add` and restart `--dev`. |
| Dirty work tree refused | Commit first because Writ plans commits only. |
| Unreachable outside container | Run the CLI inside the container or use host networking. |
| Dev UI link expired | Run `writ ui` for a new single-use link (10m TTL). |

## Next steps

- [Use the CLI](../cli/using-the-cli.md)
- [Plan and apply](../use/plan-and-apply.md)
- [How Writ works](../concepts/how-writ-works.md)
- [Compare Writ](compare.md)
