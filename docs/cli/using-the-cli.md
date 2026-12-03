# Use the CLI

Install `writ`, sign in to your team's control plane, run everyday plan, approve, and apply commands, and configure how the CLI picks its server and token. For every command and flag, see [Commands](commands.md).

## Install

Install `writ` with the install script, Nix, the container image, or from source ([Install](../get-started/install.md)). Check it with `writ version`.

## Sign in and check your identity

Sign in to a team `writ serve` with `writ login URL` (local `writ serve --dev` needs no sign-in):

```
$ writ login http://127.0.0.1:44701
To sign in, open https://127.0.0.1:40329/oauth/device and enter the code HMEZ-SNDH.
The code expires in 5 minutes.
Signed in to http://127.0.0.1:44701 as bob (gitlab/user/2002).
Session ends 2026-11-11T22:36:29Z.
```

Excerpt of a real run against a local test issuer, 2026-11-11.

`writ login` uses the OAuth device flow when the identity provider publishes a device endpoint, and otherwise opens a browser on your machine with a loopback callback. Pass `--device`, `--browser`, or `--issuer` to override ([Commands](commands.md#flags)). How sessions last, where they're saved, and how to revoke one are in [Sign-in and access](../server/sign-in-and-access.md#sessions-and-revoking-access).

Check which control plane, token, teams, and grants `writ` uses, and sign out when finished:

```
$ writ whoami --remote
http://127.0.0.1:44701 (from your session), session of bob (gitlab/user/2002, issuer sso), ends 2026-11-11T22:36:29Z
$ writ logout
Signed out of http://127.0.0.1:44701: session 3VGMLAJ2CWONYGAD3SG56GEP4S of bob ended.
```

Excerpt of a real run against a local test issuer, 2026-11-11. See [Sign-in and access](../server/sign-in-and-access.md) for how sessions, teams, and grants work.

## Everyday commands

Remote commands execute on `writ serve` and take `--remote` (or `--server URL`, which implies `--remote`).

### 1. Plan a commit

From a clean Git working tree of a registered repository, run:

```sh
writ plan --remote --env prod
```

Under `writ serve --dev`, `--env` defaults to `dev`. Without a local checkout (such as in CI), pass `--stack`, `--commit`, and optionally `--repo` and `--slot-wait`. To plan what is merged from anywhere, pass `--stack` and `--default-branch`: `writ serve` reads the default branch's newest commit itself. See [Commands](commands.md#flags).

### 2. Approve a teammate's plan

Approve a plan by its plan ID:

```sh
writ approve --remote PLAN_ID
```

Where an approval rule applies, the plan's author can't approve it. Pass `--withdraw` to revoke your approval before an apply starts, or `--pipeline` in GitLab CI to approve all live plans of the current pipeline atomically. See [Plan and apply](../use/plan-and-apply.md).

If the plan should not apply at all, reject it with a reason of 10 to 500 characters. Its author or anyone who may approve it can do this while it is `pending` or `approved`, and no one can approve or apply it after ([Reject a plan](../use/plan-and-apply.md#reject-a-plan)):

```sh
writ reject --remote PLAN_ID --reason "TEXT"
```

### 3. Apply an approved plan

Apply a saved plan by ID and follow its progress:

```sh
writ apply --remote PLAN_ID
```

Pressing Ctrl-C once detaches without stopping the apply on `writ serve`; inspect it later with `writ show --remote RUN_ID`. Common modes:

- `writ apply --remote --merged --env ENV --stack NAME --repo REPO --commit SHA`: apply the approved plan matching a merged default-branch commit's sources.
- `writ apply --remote --yes`: plan and apply in one step when the plan needs no approval.
- `writ apply --remote PLAN_ID --override "REASON"`: skip approval rules with a 10 to 500 character reason (requires `override`; never bypasses mandatory Rego policy).

If a network error drops the reply, `writ apply --remote` prints a request key and `writ show --remote --request KEY`. Always check that key before retrying ([Plan and apply](../use/plan-and-apply.md)).

### 4. List plans, runs, and audit rows

```sh
writ plans --remote --env prod
writ runs --remote --env prod
writ audit --remote --changes
```

Each command's filters and paging flags are in [Commands](commands.md#flags). Reading the audit log is covered in [Audit log](../use/audit-log.md).

### 5. Inspect a plan, run, or apply request

```sh
writ show --remote ID
writ show --remote --request KEY
```

`writ show --remote ID` prints a stored plan (by plan ID or ref) or apply run (by run ID). `writ show --remote --request KEY` queries whether an interrupted apply request started a run and closes an unused key.

### 6. Open the control UI

```sh
writ ui
```

Prints the control UI URL (and a one-time 10-minute sign-in link under `writ serve --dev`). See [Control UI](../use/control-ui.md).

## Output for people and scripts

Without `--json`, `writ plan --remote` and `writ apply --remote` print plain text formatted by the control plane (control characters escaped). Output is colored on a terminal and plain when piped or when `NO_COLOR` is set:

- **Plans:** one line per changed resource (`+` create, `~` update, `-` delete, `-/+` replace with replace paths, `<-` import), summary counts, changed outputs, policy decision, and warnings.
- **Applies:** per-resource outcomes and summary on completion, re-printable with `writ show --remote RUN`.

Pass `--json` on any command except `serve`, `mcp`, `ci`, and `help` to get one JSON document on stdout on exit codes 0, 1, and 2 ([JSON output](json-output.md)).

## How the CLI picks a server and token

Remote commands, `writ login`, and `writ logout` pick the first control plane found:

1. `--server URL`, or `--server dev` (either implies `--remote`).
2. `WRIT_SERVER`.
3. Your only active `writ login` session. With several sessions saved, the command stops and lists them.
4. A running `writ serve --dev`, found through `client.json` in `$XDG_DATA_HOME/writ/dev` (`~/.local/share/writ/dev`).

A server URL must be `https://` (or loopback `http://`) with no path, credentials, query, or fragment. The CLI never follows HTTP redirects from `writ serve`, so `Authorization` headers can't leak across schemes or ports.

For that server, `writ` sends the first credential it has:

1. `WRIT_ID_TOKEN` (a CI OIDC token).
2. A GitHub Actions job's ID token via `ACTIONS_ID_TOKEN_REQUEST_URL` and `ACTIONS_ID_TOKEN_REQUEST_TOKEN` (when the job has `permissions: id-token: write`).
3. Your `writ login` session in `~/.config/writ/sessions.json`.
4. The dev token from `client.json`, for dev servers only.

With no server, `writ` exits 2. With no token, it prints how to sign in:

```
$ writ whoami
writ: no control plane: start one with writ serve --dev, or sign in to your team's with writ login URL
run writ help for usage
$ writ runs --remote --server http://127.0.0.1:41093
writ: no token for http://127.0.0.1:41093: sign in with writ login http://127.0.0.1:41093, or in GitLab CI set id_tokens: { WRIT_ID_TOKEN: { aud: http://127.0.0.1:41093 } } on the job
run writ help for usage
```

Output of real runs, 2026-11-16. `writ whoami` shows which server and token `writ` chose. If `writ serve --dev` runs with a custom `--data` directory, set `XDG_DATA_HOME` to its grandparent so the CLI finds `client.json`.

## Environment variables

| Variable | Meaning |
| --- | --- |
| `WRIT_ENV` | Default environment (same as `--env`). |
| `WRIT_SERVER` | Control plane URL (checked after `--server`). |
| `WRIT_ID_TOKEN` | CI OIDC token (checked before GitHub Actions ID tokens and `writ login` sessions). |
| `ACTIONS_ID_TOKEN_REQUEST_URL`, `ACTIONS_ID_TOKEN_REQUEST_TOKEN` | Set by GitHub Actions in a job with `permissions: id-token: write`. With `WRIT_ID_TOKEN` unset, `writ` asks this URL for an ID token whose audience is the server URL, before `writ login` sessions. The URL must be `https://`, or `http://` on loopback. |
| `XDG_CONFIG_HOME` | Base directory for `writ/sessions.json` (default `~/.config`). |
| `XDG_DATA_HOME` | Base directory for `writ/dev` and `client.json` (default `~/.local/share`). |
| `WRIT_CACHE_DIR` | Provider binary and schema cache used by `writ import bulk` and `writ mcp` `schema`. Default `$XDG_CACHE_HOME/writ` (`~/.cache/writ` on Linux; `/var/lib/writ/cache` in the container image). |
| `WRIT_CPUPROFILE` | Write a Go pprof CPU profile to this path on exit. |
| `PGPASSFILE` | Postgres password file read by `writ serve` (default `~/.pgpass`). |
| `DISPLAY`, `WAYLAND_DISPLAY` | Checked by `writ login` on Linux before calling `xdg-open`. |
| `USER` | Local display name under `writ serve --dev` (`dev/USER`, fallback `local`). |
| `NO_COLOR` | Non-empty disables terminal color. |

`writ import bulk` and `writ mcp`'s `import_bulk` pass the caller's environment to providers, so `AWS_PROFILE` and similar provider variables work.

## Version skew

Every `writ serve` response includes `X-Writ-Version`. If the server is a newer release than the CLI (any higher version prior to `1.0`, or higher major/minor after), `writ` warns once on stderr:

```
writ: warning: writ serve is v0.1.7 and this writ is v0.1.5: a newer writ serve can answer in ways an older writ cannot read; install writ v0.1.7, the version of writ serve
```

`dev` builds and older servers never trigger this warning. If a newer server returns an unrecognized status or shape, `writ` exits 1 naming both versions. Pin CI workflows and images to the server release ([Set up GitHub Actions](../ci/github-actions.md), [Set up GitLab CI](../ci/gitlab-ci.md)).

## Next steps

- [Commands](commands.md): complete command, flag, and `install.sh` reference.
- [JSON output](json-output.md): scripting with `--json`.
- [Errors](errors.md): exit codes, error classes, and recovery steps.
- [Plan and apply](../use/plan-and-apply.md): approval rules, merged applies, and overrides.
