# Drift checks

Schedule drift checks to detect out-of-band cloud changes and unapplied default-branch commits, surfaced in the control UI, `GET /v1/drift`, and optional Slack or webhook notifications.

## Before you begin

- A team `writ serve` with a [`tofu` block](../server/config.md), `provider_uids`, and a registered repository.
- `limits.plans` of `2` or higher (drift checks never take the last free plan slot).
- For S3 stacks, a `plan_role` with read access to the state bucket and cloud resources.

## 1. Configure and validate

With `tofu` configured and `limits.plans >= 2`, Writ checks every `24h` by default (below `2`, drift checks stay off). Override `drift.every` (`1m` minimum, or `"off"` to disable) in `/etc/writ/serve`:

```hcl
limits {
  plans = 8
}

drift {
  every = "6h"
}
```

Each check refreshes every resource with `plan_role` (200 resources every 6h is about 800 reads/day). Add a [`notify` block](../ci/notifications.md) for alerts, then validate and restart:

```sh
writ serve --config /etc/writ/serve --check
```

`--check` prints the interval or `drift: off`, failing if `every` is below `1m`, `tofu` is missing, or `limits.plans < 2`.

## 2. Read drift results

Checks run at startup and on schedule ([When drift checks run](#when-drift-checks-run)):

- **Control UI:** **Overview** (`/ui/`), **Drift** (`/ui/drift`), stack tab (`/ui/stack?stack=STACK&env=ENV&view=drift`), or one check at `/ui/drift/REF` (`/ui/plans/PLAN` redirects there; requires `read`).
- **API:** `GET /v1/drift` (`writ.drift/v0`) or `GET /v1/drift/REF` (`writ.drift-check/v0`), requiring `read`:

```sh
curl -sS "https://writ.example.com/v1/drift?env=prod&stack=app" \
  -H "Authorization: Bearer $TOKEN"
```

- **Notifications:** Slack or webhook alerts for `drift` and `outside-write` ([Notifications](../ci/notifications.md)).

Changes are classified as:

- **`outside`:** Modified or deleted outside OpenTofu, counted only when the plan changes the resource or config relies on the changed attribute (`relevant_attributes`), ignoring provider-moved fields like an autoscaling `start_time`.
- **`code`:** Unapplied default-branch commits or external S3 writes. Changes that only undo an outside edit count once under `outside`; values or map keys hidden by [the mask](../server/secrets.md) stay `code` because Writ can't compare them.

A check that finds an `outside` change is `drifted`. A check that finds only `code` changes is `unapplied`: merged code waits to apply, and nothing changed outside OpenTofu. Writ stores it as drifted and reads it as `unapplied`, so it needs no migration. An unapplied stack isn't drift: the Drift page, the overview's alerts, and `drift` notifications leave it out, and the Stacks page lists it as `waiting`.

Results store only masked addresses, actions, and top-level attribute names, never attribute values:

```json
{"format":"writ.drift/v0","ok":true,"stacks":[{"stack":"app","env":"prod","backend":"http", ...,"check":{ ...,"status":"unapplied", ...,"outside":0,"code":2,"drifted_since":"","changes":[{"address":"terraform_data.keyed[\"(sensitive)\"]","kind":"code","action":"create"}, ...]}}]}
```

Excerpt of the document `TestTofuPlanMasksPastSecrets` read, 2026-12-18; every field is in [JSON output](../cli/json-output.md).

A clean or unapplied check clears the drifted flag. Writ keeps the newest 20 checks per `stack@env` (under `checks`, each with a `ref`).

## When drift checks run

Writ checks every OpenTofu `stack@env` with HTTP state, a [state index](../concepts/glossary.md), or tracked S3 state (tracked once a plan, apply, or adoption reads it on a default branch; branch-only S3 stacks aren't tracked).

- **Schedule:** Scans at startup and every quarter of `every` (at most every 30s), plus after an apply, outside S3 write, or [`writ state adopt`](adopt-state.md). When more checks are due than it has plan slots for, Writ starts the next one as soon as a slot frees.
- **New commits:** A commit on the default branch makes a check due at once for each stack whose sources it changed (the stack's directory, its lock file, and the local modules it calls) and each stack it removed. Other stacks wait for the schedule, and their last check keeps showing the older commit it planned. A stack Writ can't compare with the previous head is checked too.
- **Concurrency and retries:** Skips active applies; checks interrupted by an apply or restart requeue. Failed checks retry after 15m (or `every`, if shorter); `drift` notifiers alert on first failure, then only if the reason changes or after a clean check.
- **Automatic stop:** Stops without alerting if you remove a stack from every default branch once its newest indexed state has zero resources (keeping state versions/serials, showing **not checked**, and resuming if re-added), or if its newest S3 lineage and serial match a [migration](migrate-state.md) to an HTTP stack in the same environment.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| State version lacks a secret set | Run the [`writ state adopt`](adopt-state.md) command shown in the check. |
| Stack missing from every default branch | Restore it on the default branch; Writ retries after 15m (or `every`). |
| `local_file` / `local_sensitive_file` shows deleted | Each run uses a fresh temp dir, so earlier files aren't on disk. |
| `409 state` applying a drift check plan | Drift checks save no plan; run `writ plan --remote`. |
| No check starts during an apply | Active applies block checks; interrupted checks requeue. |
| Empty `GET /v1/drift` after config edit | Restart `writ serve` and verify `read` on the environment. |

## Limits

- Built-in alerts are Slack and signed HTTP webhooks ([Notifications](../ci/notifications.md)); email isn't built. Findings also appear in the UI, `GET /v1/drift`, and server JSON logs (`drift found` at `WARN`).
- [Policies](../policies/write-a-policy.md) don't evaluate drift checks, and checks don't record per-run egress lists.
- Checks read the Git host's default-branch head directly, falling back to the last indexed head on error.

## Next steps

- [Notifications](../ci/notifications.md): alert on drift and outside writes.
- [Adopt a state](adopt-state.md): recover state changed outside Writ.
- [Audit log](audit-log.md): trace who changed a stack and when.
- [AWS credentials](../server/aws-credentials.md): configure read-only `plan_role` permissions.
