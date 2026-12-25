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
| `POST /v1/plans` | `plan` | `202` and `writ.remote-plan/v0` for a new or reused plan. For a merge request's pipeline, `200` with `merge_gate` and no plan when the merge request leaves the stack unchanged, and `409` with `merge_gate` while the default branch has merged changes to the stack that aren't applied |
| `GET /v1/plans?env=&stack=&stack_contains=&mine=&status=&started_by=&hide_stale=&policy_set=&limit=&cursor=` | `read` | `writ.remote-plans/v0`, newest first, across every environment the token can read when `env` is omitted (`stack_contains` matches part of a stack name case-insensitively and can't be combined with `stack`; `mine=true` keeps plans the caller started, opened the merge request for, or merged; `status` uses current plan statuses, including `ready`; `started_by` is `person`, `ci`, or `writ`; `hide_stale=true` leaves out the ready plans that carry `newer_plan` or whose `superseded_by` names another plan, before the page is cut, so a page stays full; `policy_set` lists only the plans that set denied or warned on at the plan point, each with `policy_outcome`, and takes no `status`, `started_by`, `hide_stale`, `stack_contains`, or `mine`) |
| `GET /v1/plans?pending=true&env=&stack=` | `read` | `writ.remote-plans/v0` with the plans that wait for an apply: for each readable `stack@env`, its default branch's newest plan while it is `planning`, `ready`, or `applying`. Takes only `env` and `stack`, and has no cursor |
| `GET /v1/plans/{id}?wait=60s` | `read` | `writ.remote-plan/v0` by ID or ref (`wait` up to `120s`) |
| `GET /v1/plans/{id}/status?wait=60s` | `read` | `writ.plan-status/v0`: only the plan's `status` and `newer_plan`, read from the database without calling the Git host or evaluating a policy. With `wait` (up to `120s`), a read of a plan that is `planning` waits until the plan ends |
| `POST /v1/state/adopt` | `adopt` (person) | `writ.state-adopt/v0` ([Adopt existing state](../use/adopt-state.md)) |
| `POST /v1/state/migrate` | `adopt` (person) | `writ.state-migrate/v0`: copies the newest S3 state into the `http` backend ([Move a stack's state from S3 to Writ](../use/migrate-state.md)) |
| `POST /v1/state/move` | `adopt` and `admin` on both stacks (person) | `writ.state-move/v0`. Moves retained HTTP state between stack names and supersedes live plans for both names. [Move a stack to another repository](../use/migrate-state.md#move-a-stack-to-another-repository). |
| `POST /v1/state/pull` | `admin` (person) | `writ.state-pull/v0`: the newest `http` backend state, unsealed; the audit row commits before the state is sent |
| `GET /v1/config` | `read` on any stack | `writ.config/v0` (adds `limits` and `retention` for `admin`; no paths or secrets) |
| `GET /v1/policy` | `read` or `admin` on any stack | `writ.policy/v0`: active policy sets and `.rego` text ([Policy reference](../policies/reference.md)) |
| `POST /v1/repos` | global `admin` | `201` and `writ.repo/v0` ([Repository routes](#repository-routes)) |
| `GET /v1/repos`, `GET /v1/repos/{name}` | `read` on any stack | `writ.repos/v0`, `writ.repo/v0` |
| `GET /v1/repos/{name}/merge-requests/{number}` | `read` | `writ.merge-request/v0`: all readable plans of one merge or pull request, with current stacks, unchanged stacks, dropped stacks, and commit history (`404` when unknown or no plan is readable) |
| `POST /v1/dev/ui-link` | dev token | `writ.ui-link/v0` (`writ serve --dev` only) |
| `GET /v1/drift?env=&stack=&limit=` | `read` | `writ.drift/v0` (up to `limit`, default 50, max 200; adds `checks` history when both `env` and `stack` are set) |
| `GET /v1/drift/{id}` | `read` | `writ.drift-check/v0` by check `ref` or plan ID (`404` once pruned past 20 kept checks) |
| `GET /v1/index?env=&stack=` | `read` | `writ.state-index/v0` (`404` if unindexed) |
| `GET /v1/state/resources?env=&stack=&address=` | `read` (with `address`, a person) | `writ.state-resources/v0`, the resource instances of the newest `http` backend state; with `address`, `writ.state-resource/v0`, that instance's masked attributes, for a signed-in person only (`403` for a CI job's token or another token) and never of a data source (`400`). `404` for a stack with no `http` state or an unknown address, `409` for a version with no secret set, `503` with `Retry-After` while other reads hold every slot or an apply writes a new version |
| `GET /v1/state/outputs?env=&stack=&name=` | `read` | `writ.state-outputs/v0`: the outputs of the newest `http` backend state, masked; `name` keeps one. `404`, `409`, and `503` as for `/v1/state/resources` |
| `GET /v1/overview` | any token | `writ.overview/v0`: authorized counts, stacks, plans that wait for an apply, plans in progress, alerts, and repo poll status |
| `POST /v1/runs` | Signed-in person with `apply` for the risk classes | `202` and `writ.remote-run/v0` (`applying`), or the plan's run when it has one |
| `GET /v1/runs/{id}?wait=60s` | `read` | `writ.remote-run/v0` (`wait` up to `120s`) |
| `GET /v1/runs/{id}/log?after=N&wait=25s` | `read` | `writ.run-log/v0`: the run's masked log lines past the first `N`. With `wait` (up to `120s`), a read of a run that is applying waits for a new line, gathers more for up to half a second, and returns sooner when the run ends or `wait` passes |
| `GET /v1/applies?env=&stack=&stack_contains=&status=&mine=&override=&limit=&cursor=` | `read` | `writ.remote-runs/v0`, newest first, across every environment the token can read when `env` is omitted (`stack_contains` matches part of a stack name case-insensitively and can't be combined with `stack`; `status` is `applying`, `applied`, or `failed`; `mine=true` keeps runs the caller started; `override=true` keeps runs applied with an override; `cursor` pages with `next`) |
| `GET /v1/audit?plan=&run=&env=&stack=&person=&op=&result=&changes=&since=&until=&limit=&cursor=` | any token | `writ.audit/v0` (`result` is `all`, `done`, or `refused`; [Read the audit log](../use/audit-log.md)) |
| `GET`, `POST`, `LOCK`, `UNLOCK /v1/tfstate/{stack}` (and `/lock`) | run state token | OpenTofu `http` backend (`plan` tokens: `GET` only; `apply` tokens: `GET`/`POST`/`LOCK`/`UNLOCK`) |
| `GET`, `POST /ui/...` | browser session | [Control UI](../use/control-ui.md) (`/ui/`, `/ui/stack?stack=&env=`, `/ui/plans`, `/ui/plans/{id}`, `POST /ui/plans/{id}/apply`, `/ui/runs`, `/ui/runs/{id}`, `/ui/drift/{id}`, `/ui/access`, `/ui/whoami`, `/ui/audit`, `/ui/repos`, `/ui/repos/new`, `/ui/repos/{name}`, `/ui/repos/{name}/merge-requests/{number}`, `/ui/settings`, `/ui/start`, `/ui/login`, `/ui/login/dev`, `/ui/callback`, `/ui/logout`) |

### Error classes

Each error's class, HTTP status, and exit code are in [Errors](../cli/errors.md#classes-at-a-glance).

### Plans

A saved plan started by Writ has `started_by: "writ"`. When Writ knows which merge changed the stack, `origin.merged_request` gives its merge request or pull request number. A CI plan from a merge request pipeline uses `origin.merge_request`.

A plan receives its hash `id` after OpenTofu finishes. The `202` response identifies the request by `ref` and the `Location` header.

Use `status=ready` to find saved plans with changes. An unknown status returns `400 usage`.

`POST /v1/plans` takes `writ.plan-request/v1` (`env`, single-element `stacks`, `hints`, `source`); unknown fields are refused. A person can send `"source": {"default_branch": true}` in place of a ref and a commit: writ serve reads the default branch's newest commit from the Git host at that moment and plans it. It finds the repository by the stack, or takes `repo` when several repositories contain a stack with that name. A CI job always plans its own commit. A completed plan adds its `id`, final `status`, each stack's `changes` and `source_digest`, and the masked `document`.

For a CI job of a GitLab merge request's pipeline, `POST /v1/plans` first runs the [merge gate](../ci/gitlab-ci.md#the-merge-gate). It reads the default branch's head from the Git host, asks for a poll when the head moved, and compares the stack's source digest at the job's commit with the head's:

- Equal: `200`, `ok: true`, no `plan`, and `merge_gate.outcome` `unchanged`. Writ makes no plan.
- The default branch's newest plan of the head's sources is `ready`: `409` with `merge_gate.outcome` `closed`, and `merge_gate.plan` and `merge_gate.url` for that plan.
- That plan is `applying`, or Writ hasn't planned the head's sources yet or plans them again after the plan expired: `409` with `merge_gate.outcome` `applying` or `planning`, `X-Writ-Retry: merge-gate`, and `Retry-After: 20`.
- Otherwise the job plans: when the job's copy of the stack matches the newest default-branch plan that applied or found no changes, when the head's copy does, when that plan failed or was refused, or when Writ has no default-branch plan of the stack.

`merge_gate` also has `env`, `stack`, and `head`, the default branch's head commit. `"skip_merge_gate": true` skips the gate and records `"merge_gate": "skipped"` in the plan's `origin`.

A request for a default branch commit reuses an in-progress or live plan of the same stack, environment, commit, and source digest. The `Location` header and `plan.ref` identify the existing plan. The caller needs the `read` grant to receive its details.

`superseded_by` links to a newer plan in the same merge request:

```
$ curl -sS "$SERVER/v1/plans?env=prod&stack=network" -H "Authorization: Bearer $WRIT_ID_TOKEN" | jq -c '.plans[] | {id, superseded_by}'
{"id":"03bd0af91430f472335c13a6cd274a61","superseded_by":""}
{"id":"5f5963813d1e23e5d72d59f6d3570457","superseded_by":"03bd0af91430f472335c13a6cd274a61"}
```

Output of a real run, 2026-11-10. `document` is the masked plan ([Policy reference](../policies/reference.md)); the [sealed](../concepts/glossary.md) (encrypted with the environment's key) saved plan is never served. `source_digest` hashes the stack's files, local modules, and `.terraform.lock.hcl`. Failed or refused plans store `{"format":"writ.plan.json/v2","ok":false,"diagnostics":[...]}` in `document`.

A ready plan can carry `newer_plan` in `GET /v1/plans/{id}`, lists, and the overview. It points to the newer plan for that stack and environment. Only a newer default-branch plan can displace a default-branch plan.

A ready plan is stale when it carries `newer_plan`, or when its `superseded_by` names another plan, a newer plan of its own merge request. The control UI's lists, `hide_stale=true`, and the overview's plan counts and expiry alerts all use that rule.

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

## Apply and state routes

| Method and path | Grant | Body | Response |
| --- | --- | --- | --- |
| `POST /v1/runs` | Signed-in person with `apply` for the risk classes (+ `override` if overriding) | `writ.run-request/v1` | `202` `writ.remote-run/v0` |
| `POST /v1/state/adopt` | `adopt` (person) | `writ.state-adopt-request/v0` | `writ.state-adopt/v0` |
| `POST /v1/state/migrate` | `adopt` (person) | `writ.state-migrate-request/v0` | `writ.state-migrate/v0` |
| `POST /v1/state/move` | `adopt` and `admin` on both stacks (person) | `writ.state-move-request/v0` | `writ.state-move/v0` |
| `POST /v1/state/pull` | `admin` (person) | `writ.state-pull-request/v0` | `writ.state-pull/v0` |
| `GET /v1/state/resources?env=&stack=&address=` | `read` (with `address`, a person) | none | `writ.state-resources/v0`, or `writ.state-resource/v0` with `address` |
| `GET /v1/state/outputs?env=&stack=&name=` | `read` | none | `writ.state-outputs/v0` |
| `GET /v1/runs/{id}?wait=` | `read` | none | `writ.remote-run/v0` |
| `GET /v1/runs/{id}/log?after=&wait=` | `read` | none | `writ.run-log/v0` |

`POST /v1/runs` takes the default-branch plan ID. Writ reads the environment and stack from the plan. A request for a plan that already has a run returns that run ([Repeating an apply request](#repeating-an-apply-request)).

```json
{"format": "writ.run-request/v1", "plan": "d3f700d860a97483a7ad509c31fe9e28"}
```

Applying a `no-changes` plan returns `409 state`.

## Repeating an apply request

A plan applies at most once, so `POST /v1/runs` is safe to send again. When the plan already has a run, `writ serve` returns `202` with that run and starts none. When another person started the run, the response carries a `warning` diagnostic with that person's name. The run is shown only to a principal with `read` on the stack; anyone else gets `403 denied`.

After a transport error, a timeout, a `429`, or a `503`, `writ apply --remote` sends the same request again, up to 5 times, and follows the returned run.

When the commit of a run's start returns an error, `writ serve` reads whether the run began. A run that began goes on. Otherwise it returns `503 state-io`, and the same request sent again either starts the run or returns the one that began. A run that began while `writ serve` could not tell is marked `failed` by the minute sweep ([How Writ works](../concepts/how-writ-works.md)).

## Repository routes

| Method and path | Grant | Response |
| --- | --- | --- |
| `POST /v1/repos` | global `admin` | `201` `writ.repo/v0` (`409` if pinned or colliding; `404` if missing on Git host) |
| `GET /v1/repos`, `GET /v1/repos/{name}` | `read` on any stack | `writ.repos/v0`, `writ.repo/v0` |
| `GET /v1/repos/{name}/merge-requests/{number}` | `read` | `writ.merge-request/v0` (`404` when unknown or no plan is readable) |
| `POST /v1/dev/ui-link` | dev token | `writ.ui-link/v0` (`--dev` only) |

```json
{"format": "writ.repo-request/v0", "name": "infra", "forge": "github", "project": "acme/infra", "path": "infra", "prefix": ""}
```

Unknown fields (such as tokens) are refused; Git host tokens never appear in responses, logs, audit rows, or UI pages.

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
- Requests rejected with `429` by the per-client-address rate limit.

State-changing operations (plans, applies, adoptions, migrations, repo adds, sessions, state writes, locks, unlocks) commit their audit row in the same database transaction as the mutation. Because states can reach `64 MiB`, `GET /v1/tfstate/{stack}` commits its `200` audit row before streaming decrypted state (a subsequent read failure returns `500` and logs the version). `POST /v1/state/pull` also commits its `200` audit row before it sends the state.

For `GET /v1/audit` query parameters, authorization, and sanitization rules, see [Read the audit log](../use/audit-log.md).

## Rate limits

Two token-bucket limiters, each with a 1-second burst and up to 10,000 buckets:

| Limiter | Default | Checked | Excess |
| --- | --- | --- | --- |
| Per client address, `limits.requests_per_address` | `20`/s; IPv6 grouped by `/64` | Before routing, auth, or body reads | `429` (`Retry-After: 1`), no audit row, server log throttled to once per 10s |
| Per principal, `limits.requests_per_second` | `10`/s | After auth | `429`, with an audit row |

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
