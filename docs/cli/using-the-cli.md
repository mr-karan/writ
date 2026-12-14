# Use the CLI

Install `writ`, sign in to your control plane, and run everyday plan, apply, and inspection commands. For every command and flag, see [Commands](commands.md).

## Install

Install `writ` via the install script, Nix, container image, or source ([Install](../get-started/install.md)), then verify with `writ version`.

## Sign in and check your identity

Sign in to a team server with `writ login URL` (local `writ serve --dev` needs no sign-in; see [Quick start](../get-started/quick-start.md)):

```
$ writ login http://127.0.0.1:44701
To sign in, open https://127.0.0.1:40329/oauth/device and enter the code HMEZ-SNDH.
The code expires in 5 minutes.
Signed in to http://127.0.0.1:44701 as bob (gitlab/user/2002).
Session ends 2026-11-11T22:36:29Z.
```

Excerpt of a real run against a local test issuer, 2026-11-11.

`writ login` uses OAuth device flow when available, otherwise a browser with a loopback callback (`--device`, `--browser`, and `--issuer` override; see [Commands](commands.md#flags)). Check your server and grants or sign out with `writ whoami` and `writ logout` ([Sign-in and access](../server/sign-in-and-access.md#sessions-and-revoking-access)).

## Everyday commands

Remote commands target your signed-in server; pass `--server URL` to target another.

### Plan and apply

```sh
writ plan                         # preview pushed commit from stack directory
writ plan --default-branch        # plan newest default-branch commit
writ apply --remote PLAN_ID       # apply a ready default-branch plan
```

- Run `writ plan` from a clean stack directory whose `HEAD` is on a remote branch (`git fetch` if needed). Writ picks `--env` automatically when one readable environment has state. Don't pass `--repo` or `--commit` locally (CI passes `--repo`, `--commit`, `--env`, and `--stack`). Branch plans are previews and never apply ([Plan a commit](../use/plan-and-apply.md#1-plan-a-commit)).
- Press Ctrl-C while following `writ apply --remote` to detach (`writ show RUN_ID` inspects it). Re-running an apply after a dropped reply never starts a second run ([Plan and apply](../use/plan-and-apply.md)).

### List and inspect

```sh
writ status
writ plans --env prod             # or --repo infra --mr 42 / --commit "$(git rev-parse HEAD)"
writ runs --env prod
writ show ID                      # plan ID/ref or run ID
writ audit --changes
writ ui                           # control UI URL (one-time 10-minute link on --dev)
```

See [Commands](commands.md#flags), [Audit log](../use/audit-log.md), and [Control UI](../use/control-ui.md).

### Read state and outputs

Run from the stack directory, or pass `--stack` and `--env`:

```sh
writ state list
writ state show ADDRESS
writ output [NAME]
```

These read the newest `http`-backend state with a `read` grant (CI can list and read outputs; only people can run `writ state show`). Values marked sensitive by OpenTofu or known to Writ's [mask](../concepts/glossary.md) print as `(sensitive value)`:

```text
$ writ state list
local_file.motd
random_password.db
random_pet.name
$ writ state show random_password.db
# random_password.db:
resource "random_password" "db" {
    bcrypt_hash = (sensitive value)
    id          = "none"
    length      = 20
    lower       = true
    min_lower   = 0
    min_numeric = 0
    min_special = 0
    min_upper   = 0
    number      = true
    numeric     = true
    result      = (sensitive value)
    special     = true
    upper       = true
}
$ writ output
db_password = (sensitive value)
name = "concrete-ostrich"
$ writ output name
"concrete-ostrich"
```

Real run against `writ serve --dev` with a stack of `random_pet`, `random_password`, and `local_file`, 2026-12-10.

Write-only attributes are omitted, secret-keyed map addresses print as `["(sensitive)"]` (pass them as listed), and `writ state show` refuses data sources. S3 stacks and unadopted state versions print nothing (`writ state adopt` fixes unadopted state; `writ state pull` requires `admin`, see [Get the state back out](../use/migrate-state.md#get-the-state-back-out)).

## Output for people and scripts

- **Plans:** `writ plan --remote` and `writ show ID` print OpenTofu's complete masked plan text ([the mask](../server/secrets.md#opentofus-plan-text) replaces secrets with `(sensitive)`), colored on terminals (plain in pipes or with `NO_COLOR`), followed by policy results. Without OpenTofu text, Writ renders a diff from the [masked plan](../concepts/glossary.md) under a notice line (sets of objects render as lists).
- **Applies:** Per-resource outcomes and summary, re-printable with `writ show RUN`.
- **JSON:** Pass `--json` on any command except `serve`, `ci`, `status`, and `help` for one JSON document on stdout on exit codes `0`, `1`, and `2` ([JSON output](json-output.md)).

## How the CLI picks a server and token

Pass `--verbose` to inspect server/repo/stack/env resolution, or `--debug` for HTTP methods, routes, statuses, timings, and retries on stderr (omits headers, query strings, bodies, and route IDs; safe with `--json`).

- **Server order:** `1.` `--server URL` or `--server dev` (implies `--remote`), `2.` `WRIT_SERVER`, `3.` your sole active `writ login` session (multiple sessions stop and list them), `4.` `writ serve --dev` via `$XDG_DATA_HOME/writ/dev/client.json`. URLs must be `https://` or loopback `http://` with no path, credentials, query, or fragment; the CLI never follows redirects.
- **Token order:** `1.` `WRIT_ID_TOKEN`, `2.` GitHub Actions ID token (`ACTIONS_ID_TOKEN_REQUEST_URL`/`TOKEN` with `permissions: id-token: write`), `3.` `~/.config/writ/sessions.json`, `4.` dev token from `client.json`.

No server exits `2`; no token prints sign-in instructions (`writ whoami` shows what was chosen). For a custom `--data` dir under `--dev`, set `XDG_DATA_HOME` to its grandparent so `writ` finds `client.json`.

## Environment variables

| Variable | Meaning |
| --- | --- |
| `WRIT_ENV` | Default environment (same as `--env`). |
| `WRIT_SERVER` | Control plane URL (after `--server`). |
| `WRIT_ID_TOKEN` | CI OIDC token (checked first). |
| `ACTIONS_ID_TOKEN_REQUEST_URL`, `ACTIONS_ID_TOKEN_REQUEST_TOKEN` | GitHub Actions ID token endpoint (`https://` or loopback `http://`) when `WRIT_ID_TOKEN` is unset. |
| `XDG_CONFIG_HOME` | Base dir for `writ/sessions.json` (default `~/.config`). |
| `XDG_DATA_HOME` | Base dir for `writ/dev/client.json` (default `~/.local/share`). |
| `WRIT_CACHE_DIR` | Provider cache for `writ import bulk` (default `$XDG_CACHE_HOME/writ`; `/var/lib/writ/cache` in container). |
| `WRIT_CPUPROFILE` | Write a Go pprof CPU profile on exit. |
| `PGPASSFILE` | Postgres password file for `writ serve` (default `~/.pgpass`). |
| `DISPLAY`, `WAYLAND_DISPLAY` | Checked by `writ login` on Linux before calling `xdg-open`. |
| `USER` | Local display name under `--dev` (`dev/USER`, fallback `local`). |
| `NO_COLOR` | Non-empty disables terminal color. |

`writ import bulk` passes caller variables like `AWS_PROFILE` to providers.

## Version skew

`writ serve` sends `X-Writ-Version` on every response. When the server is newer than the CLI (any higher version before `1.0`, or higher major/minor after), `writ` warns once on stderr (`dev` builds and older servers don't warn). On an unrecognized status or shape from a newer server, `writ` exits `1` printing both versions. Pin CI workflows to the server release ([GitHub Actions](../ci/github-actions.md), [GitLab CI](../ci/gitlab-ci.md)).

## Next steps

- [Commands](commands.md): full command, flag, and `install.sh` reference.
- [JSON output](json-output.md): scripting with `--json`.
- [Errors](errors.md): exit codes, error classes, and recovery.
- [Plan and apply](../use/plan-and-apply.md): default-branch applies and overrides.
