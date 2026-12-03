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

Check who you are, which control plane you are using, and what your grants allow. Sign out when finished.

```sh
writ whoami
writ logout
```

See [Sign-in and access](../server/sign-in-and-access.md) for sessions, teams, and grants.

## Everyday commands

Remote commands run on the control plane you signed in to. Use `--server URL` to select a different control plane.

### 1. Plan a commit

Run this from the stack directory in a clean checkout of a registered repository.

```sh
writ plan
```

Writ uses the Git remote and current directory to find the stack. It picks the environment when exactly one has state you can read for that stack. If there is no state or you see several environments, pass `--env prod` with the target environment.

Run `writ plan --default-branch` to plan the newest commit of the default branch. In CI, pass `--repo`, `--commit`, `--env`, and `--stack` explicitly.

### 2. Approve a teammate's plan

Approve a plan by its plan ID:

```sh
writ approve PLAN_ID
```

Where an approval rule applies, the plan's author can't approve it. Pass `--withdraw` to revoke your approval before an apply starts, or `--pipeline` in GitLab CI to approve all live plans of the current pipeline atomically. See [Plan and apply](../use/plan-and-apply.md).

If the plan should not apply at all, reject it with a reason of 10 to 500 characters. Its author or anyone who may approve it can do this while it is `pending` or `approved`, and no one can approve or apply it after ([Reject a plan](../use/plan-and-apply.md#reject-a-plan)):

```sh
writ reject PLAN_ID --reason "TEXT"
```

### 3. Apply an approved plan

Run this from the stack directory.

```sh
writ apply
```

Writ shows the latest applicable default-branch plan and asks `Apply? [y/N]`.
If the stack is new or has state in several environments, pass `--env ENV`.
Use `--yes` to skip confirmation in a script or when you have already checked the plan.

Use `writ apply PLAN_ID` when you need a specific plan.
If a run fails, plan the default branch again and apply the new plan.

Press Ctrl-C while following a run to detach. Inspect the run later with `writ show RUN_ID`.
If the network drops the reply to the apply request, use the `writ show --request KEY` command that Writ prints to check whether a run started before you retry.
See [Plan and apply](../use/plan-and-apply.md) for the apply modes and approval rules.

### 4. List plans, runs, and audit rows

Run `writ status` to see which stacks have pending plans, a default-branch plan ready to apply, or drift.

```sh
writ plans --env prod
writ plans --repo infra --mr 42
writ plans --commit "$(git rev-parse HEAD)"
writ runs --env prod
writ audit --changes
```

Each command's filters and paging flags are in [Commands](commands.md#flags). Reading the audit log is covered in [Audit log](../use/audit-log.md).

### 5. Inspect a plan, run, or apply request

```sh
writ show ID
writ show --request KEY
```

`writ show ID` prints a stored plan (by plan ID or ref) or apply run (by run ID). `writ show --request KEY` queries whether an interrupted apply request started a run and closes an unused key.

### 6. Open the control UI

```sh
writ ui
```

Prints the control UI URL (and a one-time 10-minute sign-in link under `writ serve --dev`). See [Control UI](../use/control-ui.md).

## Output for people and scripts

In human output, `writ plan` and `writ apply` print the control plane's masked results. Writ uses color on a terminal. It prints plain text in a pipe or when `NO_COLOR` is set.

- **Plans:** one line per changed resource (`+` create, `~` update, `-` delete, `-/+` replace with replace paths, `<-` import), summary counts, changed outputs, policy decision, and warnings.
- **Applies:** per-resource outcomes and summary on completion, re-printable with `writ show RUN`.

Pass `--json` on any command except `serve`, `mcp`, `ci`, `status`, and `help` to get one JSON document on stdout on exit codes 0, 1, and 2 ([JSON output](json-output.md)).

## How the CLI picks a server and token

Run `writ plan --verbose` to see how Writ picked the control plane, repository, stack, and environment. Apply also reports the plan it selected. Add `--debug` to see HTTP methods, routes, statuses, timings, and retries. The trace omits headers, query strings, request and response bodies, and IDs in routes. Diagnostics go to stderr, so you can use either flag with `--json`.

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
