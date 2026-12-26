# Errors

Every error Writ prints carries a `class` (such as `saved-plan` or `denied`) so scripts can branch reliably while humans read the message.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Succeeded. |
| `1` | Operation failed: diagnostic, refused or failed plan/apply, server refusal, or runtime error. |
| `2` | Invalid command line or preconditions (unknown flag, missing arg, non-stack dir, no control plane). |
| `130` | Interrupted by `SIGINT` or `SIGTERM`. |

With `--json`, stdout carries one JSON document on exit codes `0`, `1`, and `2` ([JSON output](json-output.md)).

## How an error looks

Server refusals print `error: CLASS: MESSAGE` ([Diagnostic](json-output.md#diagnostic)). Local file checks (`writ serve --check`, `writ import bulk`) print `error[CLASS] FILE:LINE:COL`, and invalid CLI invocations print to stderr and exit `2`:

```
$ writ serve --config bad.hcl --check
error[syntax] bad.hcl:1:6
  unclosed configuration block: There is no closing brace for this block before the end of the file. This may be caused by incorrect brace nesting elsewhere in this file
```

```
$ writ plan
writ: plan runs on the control plane: writ plan --remote
run writ help for usage
```

Output of real runs, 2026-11-16.

## Classes at a glance

| Class | Meaning | Exit | HTTP status |
| --- | --- | --- | --- |
| [`usage`](#usage) | Bad CLI args, request, timeout, or rate/concurrency limit | `2` / `1` | `400`, `404`, `405`, `409`, `413`, `429` |
| [`auth`](#auth) | Missing, invalid, expired, or spent token | `1` | `401` |
| [`denied`](#denied) | Missing grant or CI attempted apply | `1` | `403` |
| [`policy`](#policy) | Rego policy refused apply | `1` | `403` |
| [`state`](#state) | Stale/expired/`no-changes` plan, busy stack, or version mismatch | `1` | `409` (`404` on unknown version/serial in `adopt`) |
| [`saved-plan`](#saved-plan) | No saved plan, or sources/branch moved | `1` | `409` |
| [`state-io`](#state-io) | Control DB/audit write failed, IdP start failed, or reply lost | `1` | `503` (`502` on IdP start failure) |
| [`provider`](#provider) | Provider, lock file, S3 read, or Git host failed | `1` | `502`, `503` + `Retry-After`, `409` (S3 adoption) |
| [`tofu-error`](#tofu-error) | OpenTofu plan or apply failed | `1` | Plan or run document |
| [`internal`](#internal) | Local I/O error or server bug | `1` | `500` |
| [`syntax`](#syntax) | Server config HCL parse error | `1` | none |

See [API](../server/api.md) for HTTP error details.

## `usage`

Bad CLI flags or preconditions (missing `--remote`, no control plane), unknown plan/route, `limit` outside `1` to `200`, unserved env, pinned `repos` config, rate limit (`429`), `limits.applies` cap, `limits.apply_timeout`, or a `writ serve` that stopped during an apply (in both, OpenTofu stops starting new changes and saves reached state). Fix flags (`writ help`), plan again after an interrupted apply, or retry after `429`.

## `auth`

Missing token, non-`Bearer` `Authorization` header, expired/revoked session, spent CI token, or expired sign-in flow. Run `writ login URL`, or re-run the CI job for a fresh OIDC token ([API](../server/api.md)).

## `denied`

Missing `apply` grant on the stack, environment, or plan risk classes, or a CI job tried to apply (only people apply merged plans). The message names the missing operation or risk classes and the `STACK@ENV` to ask an administrator for. Check `writ whoami` and apply from a signed-in session ([Plan and apply](../use/plan-and-apply.md)).

## `policy`

Returns the verdict and one diagnostic per rule (`OUTCOME: [SET] MESSAGE`). Fix code for mandatory denies, or pass a reason for an [eligible override](../use/plan-and-apply.md#apply-with-an-override).

## `state`

Replaced, expired, or `no-changes` plan; moved state; active apply on `STACK@ENV`; attempting to apply a drift check; or `writ state adopt` on an older state version or during an apply. Plan again, wait for the apply, or adopt the newest state ([Why a ready plan can still be refused](../concepts/how-writ-works.md#why-a-ready-plan-can-still-be-refused)).

## `saved-plan`

The plan has no saved plan (such as a `preview` plan) or sources no longer match the default branch. Plan the current default branch ([Plan and apply](../use/plan-and-apply.md)).

## `state-io`

Control DB or audit write failed (`request id`), apply got no answer after 5 tries, or an IdP failed to start sign-in. Retry later and share the request ID with admins; re-running `writ apply --remote` never starts a second run ([Plan and apply](../use/plan-and-apply.md)).

## `provider`

Git host error or GitHub rate limit (paused until `TIME`, at most 1h), oversized `.terraform.lock.hcl`, S3 adoption read error, or missing `writ import bulk` target. Check Git host access, run `tofu providers lock`, or fix import targets ([Import existing objects](../use/import.md)).

## `tofu-error`

OpenTofu failed while planning or applying. Open the plan or run to read masked diagnostics, fix the cause, and plan again.

## `internal`

Local I/O error, server bug (`request id`), or mask failure reading a saved plan. Fix local permissions, or report the bug with the request ID and server log or stack trace.

## `syntax`

HCL parse error in server config. Fix the file, line, and column, then run `writ serve --config FILE --check` ([Server config](../server/config.md)).
