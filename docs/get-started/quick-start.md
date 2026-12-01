# Quick start

Plan and apply an OpenTofu stack locally in four steps with `writ serve --dev`, using no cloud account.

## Before you begin

- Linux and [`minisign`](https://jedisct1.github.io/minisign/), which the install script needs.
- Git with `user.name` and `user.email` set.
- [OpenTofu 1.13.9](https://opentofu.org/docs/intro/install/) on `PATH`, and network access to `registry.opentofu.org`.

## 1. Install writ

The script installs `writ` v0.1.12 to `~/.local/bin` and checks its minisign signature and SHA-256 checksum:

```sh
curl -fsSL https://github.com/mr-karan/writ/releases/download/v0.1.12/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
writ version
```

You can also build from source with Go 1.27.3+ and `just build`, or run `nix develop` for Go, `just`, and OpenTofu 1.13.9. See [Install](install.md) for the container image and Nix.

## 2. Start the dev control plane

`writ serve --dev` runs a single-user [control plane](../concepts/glossary.md) on loopback with SQLite, no sign-in, and no approval rules. Leave it running in one terminal:

```
$ writ serve --dev
writ serve --dev: http://127.0.0.1:7340, for alice only
data: /home/alice/.local/share/writ/dev (control.db, state/, keys/)
OpenTofu runs get PATH=/usr/local/bin:/usr/bin:/bin and this shell's TF_VAR_ variables, and no other variable of this shell.
control UI: http://127.0.0.1:7340/ui/login/dev?code=KLBC-ZBYU (works once, for 10 minutes; writ ui prints another)
ready in 102 ms
```

Open the `control UI` link to inspect plans and runs in your browser. OpenTofu runs get an isolated `HOME` and only `PATH` and `TF_VAR_` variables from your shell, so providers don't pick up local cloud credentials.

## 3. Create a stack and add its repository

In a second terminal with `writ` on `PATH`, create a Git repository with one [stack](../concepts/glossary.md) using `hashicorp/random`, `backend "http" {}`, and a committed `.terraform.lock.hcl`:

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
Repository writ-demo: /home/alice/writ-demo, path the root, branch main.
Read main at 570edf03 from the local repository: 1 file, 1 stack.
STACK  SERVED
app    dev
Next: in a clean work tree of it, writ plan --remote plans the commit you are on.
```

## 4. Plan and apply

Plan the commit, then apply the plan ID. The first plan downloads `hashicorp/random` into the plugin cache.

```
$ cd app
$ writ plan --remote
commit plan of app@dev: repository writ-demo at 570edf03 (main), sent to http://127.0.0.1:7340
OpenTofu 1.13.9 plan of app@dev

  + random_pet.name (create)

Plan: 1 to add, 0 to change, 0 to destroy.
Outputs that change: name.
Plan 7ff2ad97b106fcbf4b4633baee25626a for dev (app), by alice (dev), expires 2026-11-17T05:32:18Z.
It is a commit plan of writ-demo at 570edf03.
It needs no approval. Apply it with: writ apply --remote 7ff2ad97b106fcbf4b4633baee25626a
$ writ apply --remote 7ff2ad97b106fcbf4b4633baee25626a
Run I3EP3I6DTYNC5PMVULSW6JYINL of plan 7ff2ad97b106fcbf4b4633baee25626a for dev (app), by alice (dev).
OpenTofu apply of app@dev
  random_pet.name: create complete
Apply: 1 added, 0 changed, 0 destroyed.
State version 1 of app@dev.
Run I3EP3I6DTYNC5PMVULSW6JYINL of plan 7ff2ad97b106fcbf4b4633baee25626a for dev (app), by alice (dev): applied at 2026-11-16T05:32:19Z.
```

Real run, 2026-11-16. A second `writ plan --remote` returns `no-changes`. List runs with `writ runs --remote`:

```
$ writ runs --remote --stack app
RUN                         STARTED               STACK  STATUS   BY           PLAN
I3EP3I6DTYNC5PMVULSW6JYINL  2026-11-16T05:32:18Z  app    applied  alice (dev)  7ff2ad97b106fcbf4b4633baee25626a
```

Press Ctrl-C in the first terminal when done.

## With a second person

On a team server with an approval rule, a pull request or merge request produces a masked plan:

```
OpenTofu 1.13.9 plan of app@prod

  + random_pet.name (create)
  + terraform_data.note (create)
  + terraform_data.secret (create)
  + module.cert.tls_private_key.key (create)

Plan: 4 to add, 0 to change, 0 to destroy.
Outputs that change: pet.
```

If `alice`, the plan's author, tries to approve it, Writ refuses:

```
$ writ approve --remote 927b69ec7af23641c68c3ce3cce370ec
error: denied: gitlab acme/infra #1849401 (alice) made plan 927b69ec7af23641c68c3ce3cce370ec and cannot approve it: it needs 1 approval from someone else
```

`bob`, a reviewer, approves that plan ID:

```
$ writ approve --remote 927b69ec7af23641c68c3ce3cce370ec
Approved plan 927b69ec7af23641c68c3ce3cce370ec for prod (app): 1 of 1 approvals (gitlab acme/infra #1849401 (bob)), approved.
```

After merge, Writ applies the exact [sealed](../concepts/glossary.md) saved plan `bob` approved:

```
OpenTofu apply of app@prod
  terraform_data.note: create complete
  terraform_data.secret: create complete
  random_pet.name: create complete
  module.cert.tls_private_key.key: create complete
Apply: 4 added, 0 changed, 0 destroyed.
State version 1 of app@prod.
```

Real runs against Postgres and a local GitLab stand-in, 2026-11-16.

## Set up Writ for a team

To run a team `writ serve` with Postgres, OIDC sign-in, and peer approvals:

1. [Deploy a server](../server/deploy.md) on Linux with Postgres, a container image, or NixOS.
2. [Configure sign-in and access](../server/sign-in-and-access.md) for OIDC issuers, `writ login`, the control UI, teams, and grants.
3. [Configure approval rules](../server/approval-rules.md) by stack, environment, and risk class, then connect [GitHub Actions](../ci/github-actions.md) or [GitLab CI](../ci/gitlab-ci.md).

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `writ: no control plane` | Start `writ serve --dev` in another terminal, or make `XDG_DATA_HOME` match in both terminals. |
| `writ: git is not installed` | Put `git` on `PATH` ([Install: Git](install.md#git)). |
| OpenTofu version error | Writ requires OpenTofu `1.13.9`. Check `tofu version`. |
| Dirty work tree refused | Commit first. Writ plans commits only. |
| Dev UI sign-in link expired | A link works once, for 10 minutes. `writ ui` prints a new one. |

## Next steps

- [Use the CLI](../cli/using-the-cli.md): sign in, everyday commands, and environment variables.
- [Plan and apply](../use/plan-and-apply.md): approve plans, apply after merge, recover lost replies, and override.
- [How Writ works](../concepts/how-writ-works.md): plan lifecycle, staleness checks, and run records.
- [Compare Writ](compare.md): how Writ compares with plain GitLab CI and other control planes.
