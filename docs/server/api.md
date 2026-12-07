# API reference

HTTP REST API of `writ serve`, used by the CLI, the control UI, and CI jobs.

- Request bodies can be plain or `Content-Encoding: gzip`, capped at `limits.body` after decompression.
- Every `/v1/` response carries `format`, `ok`, and `diagnostics`, plus the `X-Writ-Version` header ([Using the CLI](../cli/using-the-cli.md), [JSON output](../cli/json-output.md)).
- Refusals use the route's own format with `ok: false` (exception: pre-handler `/v1/policy` refusals return `writ.error/v0`).

## Routes

| Method and path | Grant | Response |
| --- | --- | --- |
| `GET /` | none | `303` redirect to `/ui/` (or `writ.server/v0` when UI is off) |
| `GET /v1/server` | none | `writ.server/v0`: version, URL, `dev`, issuers, `login`, `device_issuers` |
| `GET /healthz` | none | `writ.health/v0`: database and issuer status (`503` if unhealthy) |
| `POST /v1/auth/device` | none | `writ.device/v0`: starts device-flow [`writ login`](sign-in-and-access.md#device-flow) (`429` past [pending limits](sign-in-and-access.md#pending-sign-in-limits)) |
| `POST /v1/auth/device/token` | none | `writ.session/v0`: `pending` or `signed-in` (token returned once) |
| `POST /v1/auth/browser` | none | `writ.browser/v0`: starts PKCE loopback [`writ login`](sign-in-and-access.md#browser-flow) (`429` past pending limits) |
| `POST /v1/auth/browser/token` | none | `writ.session/v0`: `signed-in` (token returned once) |
| `DELETE /v1/auth/session` | session | `writ.session/v0` (`ended`): revokes caller's session |
| `GET /v1/sessions?person=` | `admin` | `writ.sessions/v0`: up to 1,000 active sessions, newest first (never tokens) |
| `DELETE /v1/sessions/{id}` | `admin` | `writ.sessions/v0` with the revoked session |
| `GET /v1/whoami` | any token | `writ.whoami/v0`: principal, teams, grants |
| `POST /v1/plans` | `plan` | `202` and `writ.remote-plan/v0` for a new or reused plan |
| `GET /v1/plans?env=&stack=&status=&started_by=&policy_set=&limit=&cursor=` | `read` | `writ.remote-plans/v0`, newest first, across every environment the token can read when `env` is omitted (`status` evaluated under current config; `started_by` is `person`, `ci`, or `writ`; `policy_set` lists only the plans that set denied or warned on at the plan point, each with `policy_outcome`, and takes no `status` or `started_by`) |
| `GET /v1/plans/{id}?wait=60s` | `read` | `writ.remote-plan/v0` by ID or ref (`wait` up to `120s`) |
| `POST /v1/state/adopt` | `adopt` (person) | `writ.state-adopt/v0` ([Adopt existing state](../use/adopt-state.md)) |
| `POST /v1/state/migrate` | `adopt` (person) | `writ.state-migrate/v0`: copies the newest S3 state into the `http` backend ([Move a stack's state from S3 to Writ](../use/migrate-state.md)) |
| `POST /v1/state/move` | `adopt` and `admin` on both stacks (person) | `writ.state-move/v0`. Moves retained HTTP state between stack names and supersedes live plans for both names. [Move a stack to another repository](../use/migrate-state.md#move-a-stack-to-another-repository). |
| `POST /v1/state/pull` | `admin` (person) | `writ.state-pull/v0`: the newest `http` backend state, unsealed; the audit row commits before the state is sent |
| `GET /v1/config` | `read` on any stack | `writ.config/v0` (adds `limits` and `retention` for `admin`; no paths or secrets) |
| `GET /v1/policy` | `read` or `admin` on any stack | `writ.policy/v0`: active policy sets and `.rego` text ([Policy reference](../policies/reference.md)) |
| `POST /v1/repos` | global `admin` | `201` and `writ.repo/v0` ([Repository routes](#repository-routes)) |
| `GET /v1/repos`, `GET /v1/repos/{name}` | `read` on any stack | `writ.repos/v0`, `writ.repo/v0` |
| `POST /v1/hooks/{forge}/{repo}` | webhook secret | `writ.hook/v0` ([Webhook route](#webhook-route)) |
| `POST /v1/dev/ui-link` | dev token | `writ.ui-link/v0` (`writ serve --dev` only) |
| `GET /v1/drift?env=&stack=&limit=` | `read` | `writ.drift/v0` (up to `limit`, default 50, max 200; adds `checks` history when both `env` and `stack` are set) |
| `GET /v1/drift/{id}` | `read` | `writ.drift-check/v0` by check `ref` or plan ID (`404` once pruned past 20 kept checks) |
| `GET /v1/index?env=&stack=` | `read` | `writ.state-index/v0` (`404` if unindexed) |
| `GET /v1/overview` | any token | `writ.overview/v0`: authorized counts, stacks, active and pending plans, alerts, and repo poll status |
| `POST /v1/plans/{id}/approvals`, `POST /v1/approvals`, `DELETE /v1/plans/{id}/approvals/mine` | `approve` | `writ.approve/v0` ([Approval routes](#approval-routes)) |
| `POST /v1/plans/{id}/reject` | `approve`, or the plan's author | `writ.remote-plan/v0` ([Approval routes](#approval-routes)) |
| `POST /v1/runs` | `apply` + risk classes | `202` and `writ.remote-run/v0` (`applying`), or `200` with `run: null` when merged apply has nothing to apply |
| `GET /v1/runs/{id}?wait=60s` | `read` | `writ.remote-run/v0` (`wait` up to `120s`) |
| `GET /v1/runs/{id}/log?after=N&wait=25s` | `read` | `writ.run-log/v0`: the run's masked log lines past the first `N`. With `wait` (up to `120s`), a read of a run that is applying holds until a new line arrives or the run ends |
| `GET /v1/applies?env=&stack=&limit=` | `read` | `writ.remote-runs/v0`, newest first, across every environment the token can read when `env` is omitted |
| `POST /v1/apply-requests/{key}/outcome` | token (`started`: caller or `admin`) | `writ.apply-outcome/v0`: `started` with run, or `none` (closes unused key) |
| `GET /v1/audit?plan=&run=&env=&stack=&person=&op=&changes=&since=&until=&limit=&cursor=` | any token | `writ.audit/v0` ([Read the audit log](../use/audit-log.md)) |
| `GET`, `POST`, `LOCK`, `UNLOCK /v1/tfstate/{stack}` (and `/lock`) | run state token | OpenTofu `http` backend (`plan` tokens: `GET` only; `apply` tokens: `GET`/`POST`/`LOCK`/`UNLOCK`) |
| `GET`, `POST /ui/...` | browser session | [Control UI](../use/control-ui.md) (`/ui/`, `/ui/stack?stack=&env=`, `/ui/plans`, `/ui/plans/{id}`, `POST /ui/plans/{id}/approve`, `/ui/runs`, `/ui/runs/{id}`, `/ui/drift/{id}`, `/ui/approvals`, `/ui/access`, `/ui/whoami`, `/ui/audit`, `/ui/repos`, `/ui/repos/new`, `/ui/repos/{name}`, `/ui/settings`, `/ui/start`, `/ui/login`, `/ui/login/dev`, `/ui/callback`, `/ui/logout`) |

### Error classes

Each error's class, HTTP status, and exit code are in [Errors](../cli/errors.md#classes-at-a-glance).

### Plans

A saved plan started by Writ has `started_by: "writ"`. When Writ knows which merge changed the stack, `origin.merged_request` gives its merge request or pull request number. A CI plan from a merge request pipeline uses `origin.merge_request`.

A plan receives its hash `id` only after OpenTofu finishes; the `202` response references it by `ref` and `Location`:

```
$ curl -sS -i -X POST $SERVER/v1/plans -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' --data @req.json
HTTP/1.1 202 Accepted
Cache-Control: no-store
Content-Type: application/json
Location: /v1/plans/A37QLN5SAWRF4BPAFWTECPCBY2
X-Content-Type-Options: nosniff
X-Request-Id: DVMTCUXLO3LWMBRU44ORICSS7S
Date: Mon, 16 Nov 2026 03:29:55 GMT
Content-Length: 695

{"format":"writ.remote-plan/v0","ok":true,"plan":{"ref":"A37QLN5SAWRF4BPAFWTECPCBY2","id":"","status":"planning","env":"dev","stacks":[{"stack":"app","changes":0,"source_digest":""}],"author":{"kind":"dev","issuer":"dev","subject":"alice","display":"alice (dev)","person":"dev/alice","expires_at":""},"requested_at":"2026-11-16T03:29:55Z","risks":[],"teams_that_may_apply":[],"origin":{"kind":"dev"},"superseded_by":"","source":{"kind":"commit","repo":"demo","ref":"refs/heads/main","commit":"552091ed387347e8948abc28dd127d91513415e2","ref_check":"on-ref"},"approvals":{"need":0,"rules":[],"approved_by":[],"teams_that_may_approve":[]}},"document":null,"text":"","policy":null,"diagnostics":[]}
```

Output under `writ serve --dev`, 2026-11-16 (responses also include `network`, `null` when `egress_mode = "off"`).

`POST /v1/plans` takes `writ.plan-request/v1` (`env`, single-element `stacks`, `hints`, `source`); unknown fields are refused. A person can send `"source": {"default_branch": true}` in place of a ref and a commit: writ serve reads the default branch's newest commit from the Git host at that moment and plans it. It finds the repository by the stack, or takes `repo` when several repositories hold a stack of that name. A CI job always plans its own commit. A completed plan adds its `id`, final `status`, each stack's `changes` and `source_digest`, and the masked `document`.

A request for a default branch commit reuses an in-progress or live plan of the same stack, environment, commit, and source digest. The `Location` header and `plan.ref` identify the existing plan. The caller needs the `read` grant to receive its details.

`superseded_by` links to a newer pending plan in the same merge request:

```
$ curl -sS "$SERVER/v1/plans?env=prod&stack=network" -H "Authorization: Bearer $WRIT_ID_TOKEN" | jq -c '.plans[] | {id, superseded_by}'
{"id":"03bd0af91430f472335c13a6cd274a61","superseded_by":""}
{"id":"5f5963813d1e23e5d72d59f6d3570457","superseded_by":"03bd0af91430f472335c13a6cd274a61"}
```

A pending or approved plan of an OpenTofu stack also carries `newer_plan`, on `GET /v1/plans/{id}`, in `GET /v1/plans`, and in the plans of `GET /v1/overview`: the id of the newer plan of the same stack and environment that replaces it. Under `apply_from = "default-branch"`, newer plans must come from the same branch. A plan with one is stale: writ serve refuses to apply it, and the control UI offers no approval of it. Approve and apply the newer plan. The field is left out when there is none. On a review plan's detail response, `merged_plan` points to the plan linked to the merge for that stack and environment, when Writ has that link.

Output of a real run, 2026-11-10. `document` is the masked plan ([Policy reference](../policies/reference.md)); the [sealed](../concepts/glossary.md) (encrypted with the environment's key) saved plan is never served. `source_digest` hashes the stack's files, local modules, and `.terraform.lock.hcl`. Failed or refused plans store `{"format":"writ.plan.json/v2","ok":false,"diagnostics":[...]}` in `document`.

Example CI token refusals (replayed token, wrong audience, missing grant):

```
HTTP/1.1 401 Unauthorized
{"format":"writ.remote-plan/v0","ok":false,"diagnostics":[{"severity":"error","class":"auth","message":"this token already made a plan; each CI token makes one"}]}

HTTP/1.1 401 Unauthorized
{"format":"writ.remote-plan/v0","ok":false,"diagnostics":[{"severity":"error","class":"auth","message":"the token failed a check: audience: aud is not writ serve's URL"}]}

HTTP/1.1 403 Forbidden
{"format":"writ.remote-plan/v0","ok":false,"diagnostics":[{"severity":"error","class":"denied","message":"gitlab acme/infra #1849213 (alice) may not plan network@prod: no grant gives a principal in no team plan on network@prod"}]}
```

Output of a real run, 2026-11-10.

`writ serve` marks two pre-acceptance plan refusals with `X-Writ-Retry`: `plan-slots` on `429` when all plan slots for the principal or server are busy, and `forge-rate-limit` on `503` (class `provider`, with `Retry-After`) when the Git host rate-limits calls while checking the commit. Clients can retry requests with either status and header pair unchanged; any other `429` or `503` may come from a proxy after `writ serve` accepted the request.

## Approval routes

| Method and path | Grant | Body | Response |
| --- | --- | --- | --- |
| `POST /v1/plans/{id}/approvals` | `approve` | empty, `{}`, or `writ.approve-request/v0` | `writ.approve/v0` |
| `POST /v1/approvals` | `approve` (CI token) | `writ.approve-request/v0` (`pipeline: true`) | `writ.approve/v0` (approves all live plans in the pipeline; passes `200` on all-`no-changes` pipelines) |
| `DELETE /v1/plans/{id}/approvals/mine` | `approve` | none | `writ.approve/v0` |
| `POST /v1/plans/{id}/reject` | `approve`, or the plan's author (person; a CI token only for its own pipeline's plan, once) | `{"reason": "..."}`, optionally with `"format": "writ.reject-request/v0"` | `writ.remote-plan/v0` with `plan.status` `rejected` |
| `POST /v1/runs` | `apply` + risk classes (+ `override` if overriding) | `writ.run-request/v1` | `202` `writ.remote-run/v0`, or `200` with `run: null` for no-op merged apply |
| `POST /v1/state/adopt` | `adopt` (person) | `writ.state-adopt-request/v0` | `writ.state-adopt/v0` |
| `POST /v1/state/migrate` | `adopt` (person) | `writ.state-migrate-request/v0` | `writ.state-migrate/v0` |
| `POST /v1/state/move` | `adopt` and `admin` on both stacks (person) | `writ.state-move-request/v0` | `writ.state-move/v0` |
| `POST /v1/state/pull` | `admin` (person) | `writ.state-pull-request/v0` | `writ.state-pull/v0` |
| `GET /v1/runs/{id}?wait=` | `read` | none | `writ.remote-run/v0` |
| `GET /v1/runs/{id}/log?after=&wait=` | `read` | none | `writ.run-log/v0` |
| `POST /v1/apply-requests/{key}/outcome` | token (`started`: caller or `admin`) | none | `writ.apply-outcome/v0` ([Plan and apply](../use/plan-and-apply.md)) |

`POST /v1/runs` accepts `Idempotency-Key` and either a plan ID or a merged-commit target:

```json
{"format": "writ.run-request/v1", "plan": "d3f700d860a97483a7ad509c31fe9e28"}
{"format": "writ.run-request/v1", "env": "prod", "stacks": ["network"], "merged": {}}
```

`POST /v1/plans/{id}/reject` refuses a reason outside 10 to 500 characters with `400` `usage`; a caller who is neither the author nor an approver, a principal with no person, or another pipeline's CI job with `403` `denied`; a CI token that already rejected with `401` `auth`; and a plan that is not `pending` or `approved` with `409` `state` ([Reject a plan](../use/plan-and-apply.md#reject-a-plan)).

Direct apply of a `no-changes` plan by ID returns `409 state`. Merged applies return `200` (`run: null`, `plan: ID`) when a current `no-changes` plan matches or when the newest run already applied those sources and wrote the current HTTP state version (after checking the caller's `apply` grant).

## Apply request keys

Idempotency rules behind lost-reply recovery in [Plan and apply](../use/plan-and-apply.md).

### How the key works

Each `writ apply --remote` invocation creates one `Idempotency-Key`: Unix seconds, a dash, and 26 random characters (for example `1794405508-IDTB4TY5M2Z4M4RFR773KN4BKQ`). If omitted, `writ serve` creates one. Once recorded, a key's outcome is final:

| Outcome | Meaning |
| --- | --- |
| `started` | A run started. Repeating the same request as the same principal returns `202` with that run without starting a second run or spending a second CI token. Reusing the key on a different request returns `usage`; another principal gets `denied`. |
| `none` | Closed with no run by the outcome route or after a rolled-back commit. Any later apply with the key returns `state` with `key_closed: true`. |
| Unrecorded | No run started and no refusal committed the key. The client can reuse it. |

### Ask whether a run started

`POST /v1/apply-requests/{key}/outcome` returns `started` (with the run) or `none`. Asking about an unused key atomically closes it to `none`, preventing any delayed retry with that key from starting a run.

### What writ apply does for you

After a transport error, timeout, or `503` whose `outcome` isn't `none`, `writ apply --remote` queries the outcome route up to 5 times:

| Answer | CLI |
| --- | --- |
| `started` | Prints and follows the run. |
| `none` | Prints that no run started and exits 1. Rerun the command to use a new key. |
| Unreachable | Prints the key and `writ show --remote --request KEY`, then exits 1. |

- After a `429`, or a `503` with `outcome: "none"` and `key_closed: false`, it retries with the same key.
- After a `503` or `409` with `key_closed: true`, it retries with a new key.
- All retries share the 5-attempt cap. A `503` with `outcome: "unknown"` never rotates the key.

Messages printed by `writ apply --remote` (real runs against a local stand-in, 2026-11-16):

| Case | Message |
| --- | --- |
| No answer, run had started | `The apply request got no answer: POST http://127.0.0.1:41971/v1/runs: EOF`, then `Asking writ serve whether it started a run.`, then the run as usual |
| No run started | `error: state-io: no run started: writ serve closed the key KEY of this command's requests with no run; run the command again` |
| Outcome route failed | `error: state-io: writ serve did not say whether the apply request with the key KEY started a run; ask later with: writ show --remote --request KEY` |
| Server rolled back, `503` with `key_closed: true` | `writ serve closed the key KEY with no run. Sending the request again with a new key.` |

### What each 503 means

- A `503` from `POST /v1/runs` sets `outcome: "none"` if no run started, or `outcome: "unknown"` if the server can't tell. A `503` from the outcome route always sets `outcome: "unknown"`.
- Only `outcome: "none"` from the outcome route, or `key_closed: true` on `POST /v1/runs`, guarantees the key can never start a run.
- A `503` with `outcome: "none"` and no `key_closed` failed before commit, so the same key can be retried.
- If a database commit error leaves the outcome unknown, `writ serve` returns `503` with `outcome: "unknown"` and reconciles the run in the background, or marks an orphaned `applying` run `failed` on its minute sweep ([How Writ works](../concepts/how-writ-works.md)).

### Who can learn a key's outcome

- A `started` key: only the principal that started the run (same issuer and subject) or an `admin`. Anyone else gets `403 denied` (audited).
- An unused key: any authenticated principal can query it and close it to `none`.
- Keys have 130 random bits and can't be guessed, but anyone who reads a key from a log before the apply runs can close it.
- In GitLab CI, a job's subject identifies the project and branch, so jobs on the same branch share a principal here.

### How long a key lives

- Keys are accepted for 24 hours after their embedded Unix timestamp, and at most 5 minutes ahead of server time.
- `started` rows live as long as their run.
- Hourly pruning deletes `none` rows older than 25 hours and records a monotonic prune floor in the same transaction. Keys at or below the floor are refused as `state` with `key_closed: true`, preventing clock rollbacks from reopening pruned keys.

## Repository routes

| Method and path | Grant | Response |
| --- | --- | --- |
| `POST /v1/repos` | global `admin` | `201` `writ.repo/v0` (`409` if pinned or colliding; `404` if missing on Git host) |
| `GET /v1/repos`, `GET /v1/repos/{name}` | `read` on any stack | `writ.repos/v0`, `writ.repo/v0` |
| `POST /v1/dev/ui-link` | dev token | `writ.ui-link/v0` (`--dev` only) |

```json
{"format": "writ.repo-request/v0", "name": "infra", "forge": "github", "project": "acme/infra", "path": "infra", "prefix": ""}
```

Unknown fields (such as tokens) are refused; forge tokens never appear in responses, logs, audit rows, or UI pages.

## Webhook route

`POST /v1/hooks/{forge}/{repo}` receives GitHub and GitLab webhooks for pinned repositories with `webhook_secret_file` ([Set up webhooks](../ci/webhooks.md)). It takes no bearer token. GitHub deliveries authenticate with `X-Hub-Signature-256` (`sha256=` plus hex HMAC-SHA256 of the raw body); GitLab deliveries authenticate with `X-Gitlab-Token` or a `whsec_` `webhook-signature`.

| Delivery | Response |
| --- | --- |
| Verified `X-GitHub-Event: push` (GitHub) or `Push Hook` (GitLab) | `202`, `writ.hook/v0`, `queued: true`. Queues an immediate default-branch read via the Git host API. Body capped at `1 MiB` and never stored or logged. For GitHub, `writ serve` parses `ref` and `after` only to confirm it is a push and believes nothing else in the body; GitLab bodies are never parsed. |
| Duplicate GitHub signed body SHA-256, or duplicate GitLab `webhook-id` (`Idempotency-Key` before GitLab 19.0) | `200`, `duplicate: true` |
| Verified non-push (such as GitHub `ping`), or GitHub `push` missing `ref` or `after` | `200`, `queued: false` |
| Any verification failure (unknown repo or webhook, missing or wrong secret, bad signature or timestamp, body over `1 MiB`) | `401`, `auth`: `the delivery failed verification` |
| Over 10 deliveries/s from one client IP | `429`, `Retry-After: 1`. Dropped before reading the body; no audit row. |
| Over 5 deliveries/s for one repository | `429`, `Retry-After: 1`. Audited. |

### Audit rows and check codes

Every delivery passing the per-IP rate limit writes an `op = hook` audit row (`via = webhook of repository NAME` when matched). Principals with `read` on any stack at that repository's current default branch can read its webhook rows; rows for earlier projects, unknown webhooks, or missing project identities require global `admin`.

Every `401` returns the same message; inspect `check` in the audit row (`writ audit --remote --op hook`) to diagnose failures:

| `check` | Reason |
| --- | --- |
| `hook-body` | Body exceeds `1 MiB` or failed to read |
| `hook-unknown` | No pinned repository with a webhook matches that forge and repo name |
| `hook-no-token` | Missing `X-Gitlab-Token` header |
| `hook-token` | `X-Gitlab-Token` doesn't match the secret |
| `hook-secret-file` | Secret file is unreadable, not a regular file `<= 4 KiB`, or has invalid base64 after `whsec_` (see server log) |
| `hook-no-signature` | Missing `webhook-id`, `webhook-timestamp`, or `webhook-signature` under a signing token, or GitHub delivery without `X-Hub-Signature-256` |
| `hook-timestamp` | `webhook-timestamp` is more than 5 minutes from server time |
| `hook-signature` | Signature doesn't match the raw body |

GitLab and GitHub treat any `4xx` response as a failure. Normal project traffic stays far below these rate limits, so `429` indicates unexpected traffic.

### Webhook security

- Secret tokens compare in constant time via SHA-256 digests, hiding value and length.
- Secrets and failed candidate tokens never appear in logs, audit rows, API responses, or the control UI.
- Per-IP rate limiting runs before reading the body; bodies cap at `1 MiB` and are never stored or logged.
- The newest 4,096 delivery IDs (for GitHub, signed body SHA-256 digests) are deduplicated in memory; after a restart, a resent delivery triggers at most one extra head read.
- Deliveries never start plans or applies and never choose what to fetch; `writ serve` always reads the stored project ID and default branch with the forge's read token.

## Token checks

Compact JWS tokens signed with `RS256` or `ES256`, checked in order. The first failure returns `401 auth`:

| # | Check | Rule |
| --- | --- | --- |
| 1 | Shape | 3 strict base64url segments, at most `16 KiB`. JWE refused. |
| 2 | Header | `alg` is `RS256` or `ES256`. `kid` required. `jku`, `jwk`, `x5u`, `x5c`, `crit`, `b64`, `enc`, `zip`, `epk`, and duplicate JSON keys refused. |
| 3 | Issuer | `iss` equals a configured issuer's `url` exactly. |
| 4 | Signature | Verified against the issuer's cached JWKS. Key `kid`, type, and `alg` must match. |
| 5 | Times | `exp` and `iat` required, `nbf` optional, 60s leeway. |
| 6 | Audience | `aud` is `writ serve`'s `url` alone. |
| 7 | Claims | Non-empty `sub` and `jti`, plus required claims for the issuer kind. GitHub Actions: `repository`, `repository_id`, `repository_owner_id`, `run_id`, `ref`, `sha`, `event_name`, `workflow_ref`, `actor`, `actor_id`. GitLab CI: `project_id`, `project_path`, `namespace_id`, `pipeline_id`, `pipeline_source`, `job_id`, `ref_path`, `ref_protected`, `sha`, `user_id`, `user_login`. |
| 8 | Replay | Each CI token `jti` allows one write, recorded until `exp`. |

JWKS refreshes hourly, or per `Cache-Control: max-age` clamped to `5m` to `1h`, and at most once a minute on an unknown `kid`. On fetch failure, `writ serve` falls back to the stale set for `24h`. Fetch bounds: `10s` timeout, `1 MiB`, at most 100 keys, RSA 2048 to 8192 with `e=65537`, EC P-256, HTTPS on the issuer's host, no redirects.

### Identity provider refusals

Writ never echoes raw text from identity provider responses or tokens. Every failure maps to a fixed stage/check refusal carrying only Writ-computed counts, positions, or known RFC 6749 codes:

| Stage | When | Reported detail |
| --- | --- | --- |
| `config` | startup | Non-HTTPS issuer URL or missing client ID/secret |
| `discovery` | startup | HTTP status, redirect, unreadable body, issuer mismatch, non-HTTPS endpoint |
| `key set` | startup / refresh | HTTP status, size, key count, or out-of-bounds key index |
| `device authorization` | `POST /v1/auth/device` | HTTP status/RFC error code or unusable response fields |
| `token endpoint` | code exchange / device poll | HTTP status/RFC error code, missing `id_token`, refusal, or expiry |
| `userinfo` | `groups = "userinfo"` | HTTP status/RFC error code or non-object JSON |
| `authorization endpoint` | `/ui/callback` error | Known RFC error code |
| `shape`, `header`, `issuer`, `signature`, `times`, `audience`, `claims`, `nonce` | CI / ID tokens | Failing field and check name |

```
{"format":"writ.remote-plan/v0","ok":false,"diagnostics":[{"severity":"error","class":"auth","message":"the token failed a check: audience: aud is not writ serve's URL"}]}
{"format":"writ.session/v0","ok":false,"diagnostics":[{"severity":"error","class":"auth","message":"the sign-in failed: audience: aud does not name the issuer's client id"}]}
level=WARN msg=auth request=RZ4BUB5QEUPBUFHMPEIRJOB2XL issuer=sso check=audience remote=127.0.0.1 reason="audience: aud does not name the issuer's client id"
issuer gitlab: discovery: the discovery document names another issuer than the configured URL
```

Output of a real run, 2026-11-10.

## Every answer waits for its audit row

Every HTTP response across `/v1/`, `/ui/`, and `/v1/tfstate/` waits for its audit row to commit (`5s` timeout; failure returns `503 state-io` in the route's format with no cookies or redirects).

Exempt from audit rows:

- Exact paths `GET /healthz` and `GET /v1/server`.
- Requests rejected with `429` by per-client-address rate limits (server-wide or webhook per-address).

State-changing operations (plans, approvals, applies, adoptions, migrations, repo adds, sessions, state writes, locks, unlocks) commit their audit row in the same database transaction as the mutation. Because states can reach `64 MiB`, `GET /v1/tfstate/{stack}` commits its `200` audit row before streaming decrypted state (a subsequent read failure returns `500` and logs the version). `POST /v1/state/pull` also commits its `200` audit row before it sends the state.

For `GET /v1/audit` query parameters, authorization, and sanitization rules, see [Read the audit log](../use/audit-log.md).

## Rate limits

Two token-bucket limiters, each with a 1-second burst and up to 10,000 buckets:

| Limiter | Default | Checked | Excess |
| --- | --- | --- | --- |
| Per client address, `limits.requests_per_address` | `20`/s; IPv6 grouped by `/64` | Before routing, auth, or body reads | `429` (`Retry-After: 1`), no audit row, server log throttled to once per 10s |
| Per principal, `limits.requests_per_second` | `10`/s | After auth | `429`, with an audit row |

- Webhooks also enforce 10/s per IP (no audit row) and 5/s per repository (audited).
- `X-Forwarded-For` is honored only when the TCP peer is inside `trusted_proxies`; Writ takes the rightmost untrusted IP.
- `writ serve --dev` uses 100/s for both limits.

## Time limits

| Limit | Default | Covers | On expiry |
| --- | --- | --- | --- |
| `limits.plan_timeout` | `30m` | Commit fetch, UID wait, `init`, `plan` | Kills the process group and marks the plan `failed`. |
| `limits.apply_start_timeout` | `10m` | Wait before an apply's first change: commit fetch, provider install, saved plan, role credentials, and a provider UID | Fails the apply as `usage` before any change starts, leaving state unchanged. |
| `limits.apply_timeout` | `4h` | `tofu apply` | Sends OpenTofu `SIGINT` so running changes finish and no new ones start, fails the run, and kills OpenTofu if still alive 2 hours later. |

If a run's processes don't exit after termination, its UID is withheld until restart:

```
the plan ran past limits.plan_timeout, 500ms, while it waited for a provider uid: 2 of the 2 provider_uids are withheld because their processes did not end, and the others serve running plans and applies
```

```
error: the apply ran past limits.apply_timeout, 1s: OpenTofu was interrupted, started no more changes, and wrote the state it reached; plan again
```

## What the API refuses

| Threat | Defense |
| --- | --- |
| Forged JWT, `alg: none`, algorithm confusion | Strict `RS256`/`ES256`, issuer JWKS only, no header keys (`jku`/`jwk`/`x5u`/`x5c`) |
| Cross-service or replayed CI token | Single-audience `url` check; `jti` recorded until `exp` |
| Oversized tokens, headers, or gzip bombs | `16 KiB` token, `64 KiB` headers, auth before body read, `16 MiB` post-gzip stream cap |
| Request or audit floods | Per-IP `429` before auth with no audit row; per-principal rate and plan/apply concurrency caps |
| Unpinned providers or server disk reads | Commits fetched from Git host and blob-verified; providers installed offline/read-only from `.terraform.lock.hcl` |
| Provider reading keys, other runs, or metadata | Per-run `provider_uids`, Linux namespaces, seccomp, cgroups, `nftables` metadata drop, short-lived loopback credential tokens |
| Secret leaks via IdP errors, audit reads, or run output | Fixed OIDC refusals, sanitized `/v1/audit`, single mask over all run outputs |

**Limits.** A pinned provider can still exercise its run's assumed role for the duration of the run.
