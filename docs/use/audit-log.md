# Audit log

Query Writ's [audit log](../concepts/glossary.md) from `/ui/audit`, the CLI, or `GET /v1/audit` to trace plans, applies, and state writes without querying Postgres directly.

## Before you begin

- Running `writ serve` (or dev server from [Quick start](../get-started/quick-start.md)) with a `writ login` or CI token.
- Grants: stack rows need `read` on every listed stack; env-only rows need `read` on one stack in that env; server-wide rows (starts, auth events, `/v1/whoami`, repo additions, older webhooks) need global `admin` (`envs = ["*"]`, `stacks = ["**"]`).

## 1. Query from the CLI

```sh
writ audit --remote                                              # newest 50 readable rows
writ audit --remote --changes                                    # hide routine reads
writ audit --remote --plan 927b69ec7af23641c68c3ce3cce370ec      # plan through apply & state
writ audit --remote --run I3EP3I6DTYNC5PMVULSW6JYINL             # single apply run
writ audit --remote --env prod --stack app                       # --stack requires --env
writ audit --remote --person gitlab/user/1001                    # stable person ID
writ audit --remote --op apply --since 2026-11-19T00:00:00Z --until 2026-11-19T23:59:59Z
```

`--changes` hides `read`, `state-read`, allowed read-only `GET`/`HEAD`, and successful sign-ins/sign-outs; it can't combine with `--op read` or `--op state-read`. Valid `--op` values are `read`, `plan`, `apply`, `approve` (historical approvals/rejections), `override`, `adopt`, `admin`, `state-read`, `state-write`, `state-lock`, `state-unlock`, and `hook`.

## 2. Page through older rows

Pass `--limit` (`1` to `200`, default `50`) and re-run with the printed `--cursor` to fetch the next page.

## 3. Query JSON or the HTTP API

```sh
writ audit --remote --env prod --stack app --json
curl -sS "https://writ.example.com/v1/audit?env=prod&stack=app&limit=50" \
  -H "Authorization: Bearer $TOKEN"
```

`GET /v1/audit` returns `writ.audit/v0`, newest first by default:

| Parameter | Filter |
| --- | --- |
| `plan`, `run` | Plan (ID or ref, plus run and state ops) or single apply run |
| `env`, `stack` | Environment and stack (`stack` requires `env`) |
| `person`, `op` | Stable person ID (`gitlab/user/1001`) or operation (same values as `--op`) |
| `changes` | `true` hides routine reads (incompatible with `op=read` or `op=state-read`) |
| `since`, `until` | RFC 3339 inclusive start and exclusive end |
| `order`, `fold` | `newest` (default) or `oldest`; `fold=true` omits browser plan rows when their API row matches |
| `limit`, `cursor` | `1` to `200` (default `50`); encrypted cursor from `next` (invalidated on restart) |

### Expected output

```
$ writ audit --remote --limit 2
AT                    BY          OP    ON       WHAT                 DECISION  PLAN  RUN  REASON
2026-11-19T15:54:09Z  root (dev)  read  -        GET /v1/audit 200    allowed   -     -    -
2026-11-19T15:54:09Z  root (dev)  read  app@dev  GET /v1/applies 200  allowed   -     -    -
More rows match: run the command again with --cursor 6sr58zWuNIVX3X5Gw2cVNdiLek78Ux4205UfZEcxsaffry8riQ9m31WxXzEpRCUA
$ curl -sS "$SERVER/v1/audit?env=dev&stack=app&limit=1" -H "Authorization: Bearer $TOKEN" | jq -c '{format, ok, rows: [.rows[] | {at, kind, route, status, principal, op, env, stacks, decision, reason, reason_withheld}], next}'
{"format":"writ.audit/v0","ok":true,"rows":[{"at":"2026-11-19T15:54:09Z","kind":"request","route":"/v1/applies","status":200,"principal":"root (dev)","op":"read","env":"dev","stacks":["app"],"decision":"allowed","reason":"","reason_withheld":false}],"next":""}
```

Output under `writ serve --dev` in a loopback-only user namespace, 2026-11-19.

## 4. Read the audit log in the control UI

Open **Audit** (`/ui/audit`) for newest changes first (toggle **Show reads** to include reads; **More filters** adds stack, person, plan, run, and time range with shareable URLs). **Plan timeline** shows a plan's rows oldest first, and **Audit trail** on a run filters to that run. Browser plan actions fold with their API row; expand any row for details.

## What every row guarantees

`writ serve` commits each audit row before responding ([API](../server/api.md#every-answer-waits-for-its-audit-row)).

- Refusals (`refused`, `denied`, `auth-failed`, `error`) return a safe `summary` in `reason` (`reason_withheld: true`) unless you are the principal or `admin` on every listed stack.
- UI calls carry `parent_request`; non-standard HTTP methods record as `OTHER`; reading the log writes its own `read` row.
- API responses omit client IPs and `state-write` SHA-256 hashes (both stay in Postgres); unauthorized `env`/`stack` filters return an empty page without scanning.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Empty result for `--env`/`--stack` | Token lacks `read`; check `writ whoami`. |
| `400 usage` on `--cursor` | Cursors use a per-process key; restart without `--cursor` after a restart. |
| Fewer rows than `--limit` with `--cursor` | Scans at most 5,000 rows per request; pass `--cursor` to continue. |
| `--stack` rejected without `--env` | Pass `--env` with `--stack`. |
| Missing `/healthz` or per-IP `429` rows | Exempt so floods can't fill the audit table. |

## Limits

- `/ui/audit` shows 50 rows/page; CLI and API allow up to `200`.
- HTTP state ops (`state-read`, `state-lock`, `state-unlock`, `state-write`) write roughly 2 rows per plan and 7 per apply.
- Rows stay indefinitely unless `retention.audit` is configured ([Server config](../server/config.md)).

## Next steps

- [Control UI](control-ui.md): browse the audit log in a browser.
- [API](../server/api.md): full HTTP API, rate limits, and audit commit rules.
- [Deploy and upgrade](../server/deploy.md): retention and Postgres backups.
- [Security model](../concepts/security-model.md): audit logging and secret masking.
