# Errors

Every error Writ prints carries a `class` (such as `saved-plan` or `denied`) so scripts and agents can branch reliably while humans read the message.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Succeeded. |
| `1` | Operation failed: diagnostic, refused/failed plan or apply, server refusal, or runtime error. |
| `2` | Invalid command line or preconditions (unknown flag, missing arg, non-stack directory, no control plane). Note: `writ agent init` may write `AGENTS.md` before exiting 2 on a later symlink error. |
| `130` | Interrupted by `SIGINT` or `SIGTERM`. |

With `--json`, stdout always contains one JSON document on exit codes 0, 1, and 2 ([JSON output](json-output.md)).

## How an error looks

Server refusals print `error: CLASS: MESSAGE`. With `--json`, stdout carries the server document. See [Diagnostic](json-output.md#diagnostic).

Local file checks (`writ serve --check`, `writ import bulk`) print `error[CLASS] FILE:LINE:COL`:

```
$ writ serve --config bad.hcl --check
error[syntax] bad.hcl:1:6
  unclosed configuration block: There is no closing brace for this block before the end of the file. This may be caused by incorrect brace nesting elsewhere in this file
```

Invalid CLI invocations print to stderr and exit 2:

```
$ writ plan
writ: plan runs on the control plane: writ plan --remote
run writ help for usage
```

Output of real runs, 2026-11-16.

## Classes at a glance

| Class | Meaning | Exit code | HTTP status |
| --- | --- | --- | --- |
| [`usage`](#usage) | Caller's CLI arguments or request are wrong | `2` for bad CLI flags, arguments, or preconditions (`writ agent init` may still write `AGENTS.md` before exiting 2 on a symlink error); `1` for server refusals or timeouts | `400`, `404`, `405`, `409`, `413`, `429` |
| [`auth`](#auth) | Missing or invalid token, spent CI token, or failed webhook verification | `1` | `401` |
| [`denied`](#denied) | Grant missing, approvals missing, or author tried to approve | `1` | `403` |
| [`policy`](#policy) | Mandatory Rego policy refused the apply | `1` | `403` |
| [`state`](#state) | Plan stale/expired/`no-changes`, stack busy, or key closed | `1` | `409` (`404` when `writ state adopt` specifies an unknown version or serial) |
| [`saved-plan`](#saved-plan) | Plan sources don't match or branch moved | `1` | `409` |
| [`state-io`](#state-io) | Database/audit write failed or apply response lost | `1` | `503` (`502` when an IdP fails to start sign-in) |
| [`provider`](#provider) | Provider, lock file, S3 read, or Git host failed | `1` | `502` (Git host failure), `503` with `Retry-After` (Git host rate limit), or `409` (S3 adoption read failure) |
| [`tofu-error`](#tofu-error) | An OpenTofu step failed | `1` | Plan or run document |
| [`internal`](#internal) | Local I/O error or bug | `1` | `500` |
| [`syntax`](#syntax) | Server config HCL failed to parse | `1` | none |

See [API](../server/api.md) for HTTP error details. Below, capitalized words are placeholders.

## `usage`

Common messages:

- `plan runs on the control plane: writ plan --remote`
- `no control plane: start one with writ serve --dev, or sign in to your team's with writ login URL`
- `no plan ID`, `no route METHOD PATH`, `limit must be 1 to 200`
- `plan ID is of env ENV, which this config no longer serves`
- `the config pins the repositories with repos, so they are added there and reviewed with the config`
- `more than N requests a second from PRINCIPAL`
- `more than 10 webhook deliveries a second from ADDRESS`, `more than 5 webhook deliveries a second for repository NAME`
- `writ serve is running N applies; try again when one ends`
- `a rejection's reason needs 10 to 500 characters, such as what is wrong with the plan`
- `the apply ran past limits.apply_timeout, DURATION: OpenTofu was interrupted, started no more changes, and wrote the state it reached; plan again`

**Recovery:** Fix the flags or request per the message (`writ help`), or retry after `429`.

## `auth`

Common messages:

- `no token: sign in with writ login, or send Authorization: Bearer with the OIDC token of a CI job`
- `the Authorization header is not Bearer TOKEN`
- `the session ended, ran out, or is not one writ login gave: sign in again with writ login URL`
- `the sign-in is unknown, finished, or ran out: run writ login again`
- `the delivery failed verification` (any [webhook](../ci/webhooks.md) failure, including a body over 1 MiB; inspect the audit row's `check`)

**Recovery:** Re-run `writ login`, re-run the CI job for a fresh OIDC token, or check the webhook secret and audit `check` ([API](../server/api.md)).

## `denied`

Common messages:

- `PRINCIPAL may not apply plan ID: REASON`, `PRINCIPAL may not approve plan ID: REASON`
- `PRINCIPAL made plan ID and cannot approve it: it needs 1 approval from someone else`
- Writ refuses apply requests from CI jobs. Remove the CI apply job. Open the default-branch plan in Writ, or run `writ apply --remote PLAN_ID` from a signed-in session.
- `the key KEY started a run of another principal`
- `PRINCIPAL may not reject plan ID: only its author or a person who may approve it may: REASON`
- `a rejection is a person's, and PRINCIPAL names no person`
- `a CI job rejects only the plans of its own pipeline, and plan ID is not of it`

**Recovery:** Obtain required teammate approvals or missing grants ([Plan and apply](../use/plan-and-apply.md)).

## `policy`

The apply refusal gives the policy decision and one diagnostic per result (`OUTCOME: [SET] MESSAGE`).

Update the stack code to satisfy the rule, or give a reason for an [eligible override](../use/plan-and-apply.md#apply-with-an-override).

## `state`

Common messages:

- A newer plan replaced this one. Open the newer plan.
- `plan ID expired at TIME: plan again`
- `plan ID was rejected by WHO: REASON: plan again`
- `plan ID is STATUS, and only a pending or approved plan can be rejected`
- `plan ID changes no resource; there is nothing to apply` / `nothing to approve or apply`
- Writ could not verify that the plan still matches state. Plan again.
- `another run is applying to STACK@ENV; try again when it ends`
- `plan ID is a drift check of STACK@ENV, which writ serve never approves or applies: plan the stack to change it`
- `plan ID is a speculative plan, of files a client sent, which writ serve never approves: push the commit and plan it`
- `the key KEY is closed with no run: no run started; run the command again`
- `state version N of STACK@ENV is not its newest, version N: adopt the newest`
- `an apply of STACK@ENV runs, which may write a newer state: adopt after it ends`

**Recovery:** Plan again, wait for the active apply, or adopt the newest state. For a speculative plan, push the commit and plan it ([Why an approved plan can still be refused](../concepts/how-writ-works.md#why-an-approved-plan-can-still-be-refused)).

## `saved-plan`

Common messages:

- Writ has no saved plan to apply. Plan the default branch again.
- For a speculative plan, push the commit, merge it, and plan the default branch.

**Recovery:** Plan the current default branch and get the new plan approved ([Plan and apply](../use/plan-and-apply.md)).

## `state-io`

Common messages:

- `the control database failed; the request id is ID`
- `the control database failed as run ID began, and writ serve cannot tell yet whether it started; ask with: writ show --remote --request KEY`
- `no run started: writ serve closed the key KEY of this command's requests with no run; run the command again`
- `writ serve did not say whether the apply request with the key KEY started a run; ask later with: writ show --remote --request KEY`
- `the identity provider of issuer ISSUER did not start a sign-in: REASON`

**Recovery:** Retry later. For a lost apply response, always run `writ show --remote --request KEY` before retrying ([Plan and apply](../use/plan-and-apply.md)). Give admins the request ID.

## `provider`

Common messages:

- `WHAT: the forge answered STATUS`
- `WHAT: the forge limits the rate of calls until TIME, so writ serve sends it none before then` (GitHub's rate limit: `writ serve` sends that forge no call before `TIME`, at most an hour away)
- `the lock file is over N bytes, so a plan of the stack is refused`
- `provider SOURCE finds no TYPE with that import id`
- `N objects could not be imported, so nothing was written`

**Recovery:** Check Git host availability and read token, refresh `.terraform.lock.hcl` with `tofu providers lock`, or fix the `writ import bulk` selection ([Import existing objects](../use/import.md)).

## `tofu-error`

OpenTofu returned an error while planning or applying. Open the plan or run to read the masked diagnostics, then fix the reported cause and plan again.

## `internal`

Common messages:

- `writ serve hit a bug; the request id is ID`
- `the mask could not read the saved plan, so the run keeps none of OpenTofu's events: REASON`

**Recovery:** Fix any local file permission reported, or report bugs with the request ID and server log or stderr stack trace.

## `syntax`

HCL parse error in server config. Fix the reported file, line, and column and verify with `writ serve --config FILE --check` ([Server config](../server/config.md)).
