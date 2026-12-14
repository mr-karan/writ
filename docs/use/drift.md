# Drift checks

Schedule drift checks to find cloud changes made outside OpenTofu and default-branch commits not yet applied. Results appear in the control UI, the API, and optional Slack or webhook notifications.

## Before you begin

- A team's `writ serve` with a [`tofu` block](../server/config.md) and `provider_uids`.
- At least one registered repository so Writ knows each stack's default branch.
- `limits.plans` set to `2` or higher (drift checks never take the last free plan slot).
- For S3 stacks, an environment `plan_role` with read access to the state bucket and cloud resources.

## 1. Set how often drift checks run

With a `tofu` block and `limits.plans` of `2` or higher, Writ checks each stack every `24h` with no `drift` block. Below `2`, drift checks are off. To check more or less often, add `drift` alongside `limits` in `/etc/writ/serve` (`every` must be at least `1m`):

```hcl
limits {
  plans = 8
}

drift {
  every = "6h"
}
```

Each check refreshes every resource in the stack with `plan_role`. Size `every` for your cloud API budget: 200 resources every 6 hours is about 800 reads a day. For alerts, add a [`notify` block](../ci/notifications.md).

To turn drift checks off, set `every = "off"`:

```hcl
drift {
  every = "off"
}
```

## 2. Validate the config and restart `writ serve`

```sh
writ serve --config /etc/writ/serve --check
```

`--check` prints how often drift checks run, or `drift: off`. It fails if `every` is missing or below `1m`, or if `every` sets an interval and no `tofu` block is configured or `limits.plans < 2`. Restart `writ serve` once it passes.

## 3. Read drift results

Checks run at startup and then on schedule ([When drift checks run](#when-drift-checks-run)). Read results in:

- **Control UI:** **Overview** (`/ui/`) shows drifted stack counts and alerts; `/ui/stack?stack=STACK&env=ENV&view=drift` lists recent checks.
- **API:** `GET /v1/drift` with `read` on the stack:

```sh
curl -sS "https://writ.example.com/v1/drift?env=prod&stack=app" \
  -H "Authorization: Bearer $TOKEN"
```

- **Notifications:** Slack or webhook alerts for `drift` and `outside-write` events ([Notifications](../ci/notifications.md)).

### Expected output

`GET /v1/drift` returns `writ.drift/v0` with the latest completed check per readable stack, separating changes into:

- **`outside`**: resources modified or deleted outside OpenTofu. A modification counts only when the plan also changes the resource or the configuration relies on a changed attribute (OpenTofu's `relevant_attributes`), so a value the provider moves on its own, such as a recurring autoscaling schedule's next `start_time`, is not drift.
- **`code`**: changes applying the default branch head would make because the code differs from the state the last apply left, such as unapplied merges or external S3 state writes. A change that only sets attributes back to what the last apply left undoes an outside change, so that resource counts once, under `outside`. A change still counts as `code` when the [mask](../server/secrets.md) hides a value or a map key on the resource, because Writ can't compare hidden values.

Drift results never store attribute values, only resource addresses, actions, and changed top-level attribute names passed through [the mask](../server/secrets.md):

```json
{"format":"writ.drift/v0","ok":true,"stacks":[{"stack":"app","env":"prod","backend":"http","check":{"status":"drifted","outside":0,"code":2,"changes":[{"action":"create","address":"terraform_data.keyed[\"(sensitive)\"]","kind":"code"}, ...]}}]}
```

Excerpt of a real run, 2026-11-15; every field is in [JSON output](../cli/json-output.md).

A clean check clears the drifted flag. Writ keeps the newest 20 checks per `stack@env`; `GET /v1/drift?env=ENV&stack=STACK` returns them under `checks`, each with a `ref`.

### Open one drift check

`/ui/drift/REF` shows a single check's timing, `stack@env`, default-branch commit, and outside and code changes. A failed check shows the diagnostic and any known fix. If the diagnostic spans more than one line, open **Error details** for the rest. `/ui/plans/PLAN` for a drift check redirects here. Both `/ui/drift/REF` and `GET /v1/drift/REF` (`writ.drift-check/v0`) require `read` on the stack.

## When drift checks run

While drift checks are on, Writ checks every OpenTofu `stack@env` that has HTTP state, a [state index](../concepts/glossary.md), or S3 state that Writ tracks. Writ starts tracking a stack's S3 state when a plan, an apply, or an adoption reads it while a default branch has the stack. A merge request's plan of a stack that isn't on the default branch yet doesn't make it a drift target. If only such plans read a stack's S3 state, its next drift check stops tracking the stack and sends no alert.

If you remove a stack from every default branch, Writ stops checking it without an alert when its newest state is indexed and has no resources. Writ keeps its state versions and S3 serials. It removes the stack from the stack lists in **Overview**, **Stacks**, and the command palette. Its stack page shows **not checked**. Writ stops detecting outside writes to its old S3 key.

Writ resumes checks when a repository poll finds the stack back on a default branch. A plan that finds it at the default head or an apply can resume checks sooner.

Writ also stops checking the old stack without an alert when its newest known S3 lineage and serial match a [migration](migrate-state.md) to another stack in the same environment. The destination must still have state of that lineage on Writ's HTTP backend. The server log and audit log name the destination when Writ drops the old S3 tracking rows.

- Writ looks for due checks at startup and every quarter of `every` (at most every 30 seconds).
- Writ also queues a check after an apply finishes, after it detects an outside S3 write, and after [`writ state adopt`](adopt-state.md).
- Each check refreshes every resource with `plan_role`, never takes the last free plan slot, and skips stacks with an active apply.
- If an apply starts mid-check, Writ discards the check result and queues it again.
- If Writ stops mid-check, it discards the interrupted check and retries it after startup.
- A failed check is due again 15 minutes after it ends, or sooner if its regular interval comes due. A `drift` notifier alerts on the first failure. It alerts again when the reason changes or a successful check breaks the series.
- Writ keeps the newest 20 checks per `stack@env`.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| The check reports a state version with no secret set | Run the [`writ state adopt`](adopt-state.md) command from the check. |
| The check fails because no repository has the stack at the head of its default branch | Add the stack back to the default branch so Writ can check its state. Writ retries the check after 15 minutes, or after `every` when that's shorter. |
| `local_file` or `local_sensitive_file` always shows as deleted outside OpenTofu | Each run uses a fresh temporary directory, so files from earlier applies aren't on disk. |
| `409 state` when applying a drift check plan | Drift checks keep no saved plan. Run `writ plan --remote` for a default-branch plan. |
| No check starts during an apply | Writ skips stacks with active applies. If an apply starts mid-check, Writ discards the result and queues it again. |
| Empty `GET /v1/drift` after a config edit | Restart `writ serve`, and check that your token has `read` on the stack's env. |

## Limits

- Built-in alert channels are Slack and signed HTTP webhooks ([Notifications](../ci/notifications.md)); email isn't built. Drift findings also appear in the control UI, `GET /v1/drift`, and server JSON logs (`drift found` at `WARN`).
- [Policies](../policies/write-a-policy.md) don't evaluate drift checks.
- Drift checks read the Git host's current default-branch head, even before the next repository poll. If that read fails, Writ checks the last indexed head when it has the stack.
- Drift checks don't record per-run egress network lists.

## Next steps

- [Notifications](../ci/notifications.md): send Slack or webhook alerts on drift and outside writes.
- [Adopt a state](adopt-state.md): recover a stack whose state changed outside Writ.
- [Audit log](audit-log.md): trace who changed a stack and when.
- [AWS credentials](../server/aws-credentials.md): configure read-only `plan_role` permissions.
