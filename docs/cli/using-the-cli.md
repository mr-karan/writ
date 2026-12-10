# Use the CLI

Install `writ`, sign in to your team's control plane, run everyday plan and apply commands, and configure how the CLI picks its server and token. For every command and flag, see [Commands](commands.md).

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

`writ login` uses the OAuth device flow when the identity provider publishes a device endpoint, and otherwise opens a browser on your machine with a loopback callback. Pass `--device`, `--browser`, or `--issuer` to override ([Commands](commands.md#flags)). Session lifetimes, storage, and revocation are covered in [Sign-in and access](../server/sign-in-and-access.md#sessions-and-revoking-access).

Check who you are, which control plane you're using, and what your grants allow. Sign out when finished.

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

No file under the repository's `path` can differ from `HEAD`, and a remote branch in your clone must contain the commit, so push or `git fetch` first. Don't pass `--repo` or `--commit` here: they select a commit to plan, which only CI can do. A plan of a branch is a preview; Writ applies only plans of the default branch. See [Plan a commit](../use/plan-and-apply.md#1-plan-a-commit) for the checks and the errors they print.

Run `writ plan --default-branch` to plan the newest commit of the default branch. In CI, pass `--repo`, `--commit`, `--env`, and `--stack` explicitly.

### 2. Apply a default-branch plan

Open the default-branch plan in Writ and choose **Apply this plan**. From the CLI, pass the plan ID.

```sh
writ apply --remote PLAN_ID
```

If a run fails, plan the default branch again and apply the new plan.

Press Ctrl-C while following a run to detach. Inspect the run later with `writ show RUN_ID`.
If the network drops the reply to the apply request, run the same command again. It starts no second run and follows the plan's run.
See [Plan and apply](../use/plan-and-apply.md) for apply grants and policy checks.

### 4. List plans, runs, and audit rows

Run `writ status` to see which stacks have plans in progress, a default-branch plan that waits for its apply, or drift.

```sh
writ plans --env prod
writ plans --repo infra --mr 42
writ plans --commit "$(git rev-parse HEAD)"
writ runs --env prod
writ audit --changes
```

Each command's filters and paging flags are in [Commands](commands.md#flags). Reading the audit log is covered in [Audit log](../use/audit-log.md).

### 5. Inspect a plan or run

```sh
writ show ID
```

`writ show ID` prints a stored plan (by plan ID or ref) or apply run (by run ID).

### 6. Read a stack's state and outputs

Run these from the stack directory, or pass the stack with `--stack` and the environment with `--env`:

```sh
writ state list
writ state show ADDRESS
writ output [NAME]
```

They read the newest state version on Writ's `http` backend, with the `read` grant that `writ status` needs. A CI job can list and read outputs, but only a person can run `writ state show`. `writ serve` hides secrets before it sends the state: a value OpenTofu marks sensitive, a sensitive output, and a secret Writ's [mask](../concepts/glossary.md) knows all print `(sensitive value)`. A value OpenTofu doesn't mark shows, as it would to anyone holding the state:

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

`writ state show` prints attributes as `tofu state show` does, with these differences:

- A write-only attribute is left out, because the state keeps no value for it.
- A key of a map that OpenTofu keys by a secret prints as `["(sensitive)"]` in the address, so pass the address as `writ state list` prints it.
- A data source is listed, but `writ state show` refuses its address, because OpenTofu marks nothing it read.

A stack whose state is in S3, and a state version with no [secret set](../concepts/glossary.md), print nothing. For the second, run the `writ state adopt` command the error prints. To get the state with its secrets, a person with `admin` runs `writ state pull` ([Get the state back out](../use/migrate-state.md#get-the-state-back-out)).

### 7. Open the control UI

```sh
writ ui
```

Prints the control UI URL (and a one-time 10-minute sign-in link under `writ serve --dev`). See [Control UI](../use/control-ui.md).

## Output for people and scripts

In human output, `writ plan` and `writ apply` print the control plane's masked results. Writ uses color on a terminal, and plain text in a pipe or when `NO_COLOR` is set.

- **Plans:** `writ plan --remote` and `writ show ID` print OpenTofu's own text of the plan, complete, after [the mask](../server/secrets.md#opentofus-plan-text) replaced every secret it knows with `(sensitive)`. On a terminal each line takes the color of its symbol: `+` create, `~` update in place, `-` destroy, `-/+` replace. The policy decision and warnings follow.
- **Applies:** per-resource outcomes and summary on completion, re-printable with `writ show RUN`.

A plan that moves one CIDR between two rules of a security group, with the middle of the change left out here:

```text
OpenTofu 1.13.9 plan of app@dev

OpenTofu used the selected providers to generate the following execution
plan. Resource actions are indicated with the following symbols:
  ~ update in-place (current -> planned)

OpenTofu will perform the following actions:

  # aws_security_group.edge will be updated in-place
  ~ resource "aws_security_group" "edge" {
        id                     = "sg-0123456789abcdef0"
      ~ ingress                = [
          - {
              - cidr_blocks      = [
                  - "198.51.100.75/32",
                  - "203.0.113.118/32",
                ]
              - description      = "Allow HTTPS from the deploy hosts"
```

```text
            # (2 unchanged elements hidden)
        ]
        name                   = "edge"
        tags                   = {}
        # (8 unchanged attributes hidden)
    }

Plan: 0 to add, 1 to change, 0 to destroy.
```

Two excerpts from `writ show` in `TestTofuPlanOwnText`, 2026-12-10. [Control UI](../use/control-ui.md#plans) shows the whole change.

A plan without OpenTofu's text prints a diff that Writ builds from the [masked plan](../concepts/glossary.md) in the same form, under a line that says so:

```text
OpenTofu 1.13.9 plan of app@dev

Writ wrote this diff from the masked plan. OpenTofu printed no text of this plan.

  # local_file.note will be created
  + resource "local_file" "note" {
      + content              = (sensitive value)
      + content_base64sha256 = (known after apply)
```

The first lines of the plan's text from `writ show` in `TestTofuPlanWithoutOwnText`, 2026-12-10.

That diff has no provider schema, so it infers one from each value: a list of objects in a resource is a list of nested blocks, and an object of plain values is a map. A set of objects reads as a list there, which OpenTofu's own text doesn't do.

Pass `--json` on any command except `serve`, `ci`, `status`, and `help` to get one JSON document on stdout on exit codes 0, 1, and 2 ([JSON output](json-output.md)).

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
| `WRIT_CACHE_DIR` | Provider binary and schema cache used by `writ import bulk`. Default `$XDG_CACHE_HOME/writ` (`~/.cache/writ` on Linux; `/var/lib/writ/cache` in the container image). |
| `WRIT_CPUPROFILE` | Write a Go pprof CPU profile to this path on exit. |
| `PGPASSFILE` | Postgres password file read by `writ serve` (default `~/.pgpass`). |
| `DISPLAY`, `WAYLAND_DISPLAY` | Checked by `writ login` on Linux before calling `xdg-open`. |
| `USER` | Local display name under `writ serve --dev` (`dev/USER`, fallback `local`). |
| `NO_COLOR` | Non-empty disables terminal color. |

`writ import bulk` passes the caller's environment to providers, so `AWS_PROFILE` and similar provider variables work.

## Version skew

Every `writ serve` response includes `X-Writ-Version`. If the server is a newer release than the CLI (any higher version prior to `1.0`, or higher major/minor after), `writ` warns once on stderr:

```
writ: warning: writ serve is v0.1.7 and this writ is v0.1.5: a newer writ serve can answer in ways an older writ cannot read; install writ v0.1.7, the version of writ serve
```

`dev` builds and older servers never trigger this warning. If a newer server returns an unrecognized status or shape, `writ` exits 1 and prints both versions. Pin CI workflows and images to the server release ([Set up GitHub Actions](../ci/github-actions.md), [Set up GitLab CI](../ci/gitlab-ci.md)).

## Next steps

- [Commands](commands.md): complete command, flag, and `install.sh` reference.
- [JSON output](json-output.md): scripting with `--json`.
- [Errors](errors.md): exit codes, error classes, and recovery steps.
- [Plan and apply](../use/plan-and-apply.md): default-branch applies and overrides.
