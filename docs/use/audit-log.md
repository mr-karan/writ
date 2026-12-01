# Audit log

Query Writ's [audit log](../concepts/glossary.md) from `/ui/audit`, the CLI, or `GET /v1/audit` to trace any change from plan through approvals, apply, and state writes without querying Postgres directly.

## Before you begin

- A running `writ serve` (or `writ serve --dev`) and a token from `writ login` or CI.
- Grants matching the rows you want to read:
  - Rows listing stacks require `read` on every stack in the row.
  - Environment-only rows require `read` on at least one stack in that environment.
  - [Webhook](../ci/webhooks.md) delivery rows require `read` on at least one stack of that pinned repository's current default branch (matching Git host and project ID).
  - Server-wide rows (server starts, sign-ins and sign-outs, `GET /v1/whoami`, failed auth, repository additions, and unmatched webhooks) require global `admin` (`envs = ["*"]`, `stacks = ["**"]`).

## 1. List the newest audit rows

```sh
writ audit --remote
```

Prints the newest 50 rows your token can read.

## 2. Narrow the log with filters

```sh
# Follow one plan through approvals, apply, and state writes
writ audit --remote --plan 927b69ec7af23641c68c3ce3cce370ec

# Follow one apply run
writ audit --remote --run I3EP3I6DTYNC5PMVULSW6JYINL

# Filter by stack and environment (--stack requires --env)
writ audit --remote --env prod --stack app

# Filter by person ID (from writ whoami)
writ audit --remote --person gitlab/user/1001

# Filter by operation and RFC 3339 time window
writ audit --remote --op apply --since 2026-11-19T00:00:00Z --until 2026-11-19T23:59:59Z
```

Pass `--changes` to hide routine reads (`op` of `read` or `state-read`, allowed/no-decision `GET`/`HEAD` requests without an op such as `/v1/whoami` or UI page loads, and sign-ins and sign-outs that succeeded) while keeping all writes, webhooks, failed sign-ins, server starts, and refused requests:

```sh
writ audit --remote --changes
```

`--changes` can't be combined with `--op read` or `--op state-read`. Valid `--op` values are `read`, `plan`, `apply`, `approve`, `override`, `adopt`, `admin`, `state-read`, `state-write`, `state-lock`, `state-unlock`, and `hook`.

## 3. Page through older rows

Set `--limit` (1 to 200, default 50). When more rows match, the last line prints a `--cursor` value for the next page:

```sh
writ audit --remote --limit 2
writ audit --remote --limit 2 --cursor CURSOR_FROM_PREVIOUS_OUTPUT
```

## 4. Read the audit log in the control UI

Open `/ui/audit` from the sidebar. It displays the same rows `GET /v1/audit` authorizes, newest first:

- Defaults to **Changes** (`writ audit --remote --changes`); click **Show reads** (`?reads=1`) to include read requests. Selecting a specific **Operation** shows all rows for that operation.
- The filter bar has pickers for **Environment**, **Operation**, and **Time**. **More filters** adds Stack, Person, Plan, Run, Since, and Until.
- Filters use GET query parameters (`?env=prod&stack=app`, `?person=...`, `?since=...`), work without JavaScript, and produce shareable URLs.
- Plan and run pages include an **Audit trail** link to `/ui/audit?plan=ID` or `/ui/audit?run=ID`.
- Each row is one sentence led by who acted, such as `alice requested plan b0d1a40a`, `alice rejected plan 931d8c00 for prod (app): REASON` (op `approve`, with the person's reason), or `GitLab push queued a read of the default branch`. **Details** under it lists the request's method, path, and status, the person ID, plan and run links, the state version, serial, and lineage, and the reason.
- Refused rows show their decision and a `reason withheld` chip; client IPs and state hashes aren't displayed.

## 5. Query JSON or the HTTP API

```sh
writ audit --remote --env prod --stack app --json
```

```sh
curl -sS "https://writ.example.com/v1/audit?env=prod&stack=app&limit=50" \
  -H "Authorization: Bearer $TOKEN"
```

`GET /v1/audit` returns `writ.audit/v0` newest first and accepts these query parameters:

| Parameter | Filter |
| --- | --- |
| `plan` | Plan (by ID or ref) plus its approvals, run, and run state requests |
| `run` | Single apply run |
| `env`, `stack` | Environment and stack (`stack` requires `env`) |
| `person` | Stable person ID (for example `gitlab/user/1001`) |
| `op` | `read`, `plan`, `apply`, `approve`, `override`, `adopt`, `admin`, `state-read`, `state-write`, `state-lock`, `state-unlock`, `hook` |
| `changes` | `true` hides routine reads (`read`, `state-read`, allowed read-only `GET`/`HEAD`); incompatible with `op=read` or `op=state-read` |
| `since`, `until` | RFC 3339 inclusive start and exclusive end |
| `limit` | `1` to `200` (default `50`) |
| `cursor` | Opaque encrypted cursor from `next` (invalidated on server restart) |

### Expected output

```
$ writ audit --remote
AT                    BY          OP    ON       WHAT                    DECISION  PLAN  RUN  REASON
2026-11-19T15:54:09Z  root (dev)  read  app@dev  GET /v1/applies 200     allowed   -     -    -
2026-11-19T15:54:09Z  root (dev)  -     -        GET /v1/runs/{id} 404   refused   -     -    (withheld)
2026-11-19T15:54:09Z  root (dev)  -     -        GET /v1/plans/{id} 404  refused   -     -    (withheld)
2026-11-19T15:54:09Z  root (dev)  read  dev      GET /v1/applies 200     allowed   -     -    -
2026-11-19T15:54:09Z  -           -     -        started                 none      -     -    writ v0.1.5-0.20261119155342-d29b2589f15f
$ writ audit --remote --limit 2
AT                    BY          OP    ON       WHAT                 DECISION  PLAN  RUN  REASON
2026-11-19T15:54:09Z  root (dev)  read  -        GET /v1/audit 200    allowed   -     -    -
2026-11-19T15:54:09Z  root (dev)  read  app@dev  GET /v1/applies 200  allowed   -     -    -
More rows match: run the command again with --cursor 6sr58zWuNIVX3X5Gw2cVNdiLek78Ux4205UfZEcxsaffry8riQ9m31WxXzEpRCUA
$ curl -sS "$SERVER/v1/audit?env=dev&stack=app&limit=1" -H "Authorization: Bearer $TOKEN" | jq -c '{format, ok, rows: [.rows[] | {at, kind, route, status, principal, op, env, stacks, decision, reason, reason_withheld}], next}'
{"format":"writ.audit/v0","ok":true,"rows":[{"at":"2026-11-19T15:54:09Z","kind":"request","route":"/v1/applies","status":200,"principal":"root (dev)","op":"read","env":"dev","stacks":["app"],"decision":"allowed","reason":"","reason_withheld":false}],"next":""}
```

Output under `writ serve --dev` in a loopback-only user namespace, 2026-11-19.

## What every row guarantees

`writ serve` commits an audit row before it sends any response. The timeout, the few requests that write no row, and which rows commit with their change are in [API: Every answer waits for its audit row](../server/api.md#every-answer-waits-for-its-audit-row).

To avoid echoing untrusted input or leaking state:

- Refused rows (`refused`, `denied`, `auth-failed`, `error`) return `reason: ""` and `reason_withheld: true` in the API (the full reason stays in Postgres).
- Non-standard HTTP methods are reported as `OTHER`.
- `state-write` rows omit the state SHA-256 hash from API responses.
- Client IP addresses are omitted from API responses.
- Filtering on an unauthorized `env` or `stack` returns an empty page immediately without scanning.
- Reading the audit log writes its own `read` audit row.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Empty result when filtering by `--env` or `--stack` | Your token lacks `read` on that target. Check `writ whoami`. |
| `400 usage` on `--cursor` | Cursors are encrypted with an ephemeral per-process key. Restart queries without `--cursor` after a server restart. |
| Fewer rows than `--limit` with `--cursor` returned | Each request scans at most 5,000 database rows and skips unauthorized rows. Pass `--cursor` to continue scanning. |
| `--stack` rejected without `--env` | Always pass `--env` with `--stack`. |
| Missing `/healthz` or per-IP `429` rows | Exempt by design so floods can't fill the audit table. |

## Limits

- `/ui/audit` displays 50 rows per page; `writ audit --remote` supports up to `--limit 200`.
- Full refusal reasons, client IPs, and state SHA-256 hashes require querying Postgres `writ_control.audit` directly. HTTP state backend operations (`state-read`, `state-lock`, `state-unlock`, `state-write`) generate roughly 2 rows per plan and 7 per apply.
- Audit rows are kept indefinitely unless `retention.audit` is configured ([Server config](../server/config.md)).

## Next steps

- [Control UI](control-ui.md): browse the audit log and other operational views in a browser.
- [API](../server/api.md): full HTTP API, rate limits, and audit commit rules.
- [Deploy and upgrade](../server/deploy.md): retention and Postgres backups.
- [Security model](../concepts/security-model.md): how audit logging pairs with secret masking.
