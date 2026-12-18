# JSON output

Every `writ` command except `writ serve`, `writ ci`, `writ status`, and `writ help` accepts `--json` and writes exactly one JSON document to stdout on exit codes 0, 1, and 2 (`--help` and `-h` print plain usage text and exit 0). Logs go to stderr.

## Rules for every document

- `format` identifies the document schema and version (for example `writ.remote-plan/v0`). Within a version, fields are only added, never removed or retyped; ignore unknown fields.
- `ok` matches the exit code: `true` exits 0; `false` exits 1 or 2.
- Failed documents explain why in `diagnostics` (and `status` for applies).
- Writ-owned arrays are always `[]` when empty, never `null` or omitted. The embedded masked OpenTofu plan document always includes `errored`, `variables` (names only), `configuration`, and `resource_changes`, and inner values or lists may be `null`.
- [The mask](../server/secrets.md) replaces known secrets with `(sensitive)` across plans, runs, state index rows, and diagnostics. See [Secrets and the mask](../server/secrets.md) for limits.

## Exit codes, and one document always

| Exit code | `ok` | Diagnostic `class` |
| --- | --- | --- |
| `0` | `true` | Warnings only, if any |
| `1` | `false` | Any class |
| `2` | `false` | `usage` |

What each exit code means, including signal exit `130`, is in [Errors: Exit codes](errors.md#exit-codes).

Pre-start failures emit an empty document with `ok: false` and one diagnostic (their own format for `plan`, `apply`, `state adopt`, `state migrate`, `state pull`, `state list`, `state show`, `output`, `plans`, `runs`, `audit`, `import`, `login`, `logout`; `writ.error/v0` for `whoami`, `show`, `repo`, `ui`, and unknown commands):

```json
{"format":"writ.remote-plan/v0","ok":false,"plan":null,"document":null,"text":"","policy":null,"network":null,"diagnostics":[{"severity":"error","class":"usage","message":"plan runs on the control plane: writ plan --remote"}]}
```

Output of a real run, 2026-11-20.

- `--json` is detected from raw `argv`, so parse errors still emit JSON (and mirror the error to stderr as `writ: <message>`).
- `usage` exits 2 on bad CLI invocation/preconditions (with `run writ help for usage` on stderr), and exits 1 on server refusals, failed OpenTofu steps, or apply timeouts. `usage` warnings never fail a command.
- `internal` indicates I/O failures or bugs (bugs also print a stack trace to stderr).

## Diagnostic

```json
{"severity":"error","class":"usage","message":". is not an OpenTofu stack: writ import bulk needs .tf files, a .terraform.lock.hcl, and no .writ file; run tofu init first","fix":{"message":"run writ help for usage","safe":false,"edits":[]}}
```

Output of a real run, 2026-11-16 (`writ import bulk SELECTION.json --json` without a lock file).

- `severity`: `error` or `warning` (only errors fail).
- `class`: `syntax`, `provider`, `state`, `state-io`, `saved-plan`, `usage`, `internal`, `auth`, `denied`, or `policy` ([Errors](errors.md)).
- `file`, `line`, `col`, `end_line`, `end_col`: omitted when there's no source location (always omitted in `writ serve` responses).
- `fix`: omitted when none exists; `fix.message` gives advice (`fix.safe` is always `false` and `fix.edits` is always `[]` for compatibility).

## `writ import bulk --json` (`writ.import-bulk/v0`)

- `file`, `imports_file`: generated `.tf` path (`""` if nothing written) and companion manifest path. `imported` is `false`, `run` is `""`, `plan` is `null`.
- `objects`: declared objects in file order (`addr`, `type`, `id`, `origin`; sensitive import IDs set `id: ""` and `secret_id: true`).
- `groups`, `singles`, `linked`, `literals`: counts of `for_each` groups, single resources, resolved references, and unlinked typed literals.
- `params`: generated sensitive variable names (never values).
- `problems`: `kind` (`not imported`, `skipped`, `imported, needs attention`), `from`, `reason`. Any `not imported` aborts without writing.

## `writ import accept --imports FILE PLAN --json` (`writ.import-accept/v0`)

```json
{"format":"writ.import-accept/v0","ok":true,"objects":1,"imports":1,"refusals":[],"settings":[{"address":"nomad_job.nomad_job_import_web_default","attribute":"deregister_on_destroy","value":true,"provider":"registry.opentofu.org/hashicorp/nomad","version":"2.6.1"}],"diagnostics":[]}
```

- `objects`, `imports`: manifest object count and accepted import count.
- `refusals`: list of `{address, reason}` (`ok` is true when empty; JSON plan inputs refuse any in-place update; attribute names containing secrets appear as `(sensitive)`).
- `settings`: accepted allow-listed provider-only settings (`address`, `attribute`, `value`, `provider`, `version`); empty when refused.

A `writ import` command line that fails before the command reports prints `writ.import-bulk/v0` when its first non-flag argument is `bulk` and the next is a `.json` file, `-`, or nothing; `writ.import-accept/v0` when it's `accept` and one more argument follows; and `writ.error/v0` otherwise. So `writ import bulk wrong.txt --json` exits 2 with `writ.error/v0`.

## `writ plans --remote --json` (`writ.remote-plans/v0`)

Returns `GET /v1/plans` (`plans` with `started_by` `person`, `ci`, or `writ`, plus `next` cursor). With `policy_set`, each plan also has `policy_outcome`: `deny` or `warn`, the worst result that set gave the plan at the plan point.

## `writ runs --remote --json` (`writ.remote-runs/v0`)

Returns `GET /v1/applies` (`runs`, `more`, and `next` cursor; [API](../server/api.md)).

## `writ audit --remote --json` (`writ.audit/v0`)

Returns `GET /v1/audit` ([Audit log](../use/audit-log.md)).

## `writ version --json` (`writ.version/v0`)

```json
{"format":"writ.version/v0","ok":true,"version":"v0.1.12"}
```

## Documents of `writ serve`

Remote plan `document` contains the masked OpenTofu plan ([Policy reference](../policies/reference.md)), or `writ.plan.json/v2` (`ok: false`) if planning failed before producing one. Remote run `document` contains `writ.tofu-apply/v0` ([What the run's document contains](../concepts/how-writ-works.md#what-the-runs-document-contains)), or `writ.apply/v0` (`status: "apply-failed"`) if the run couldn't start or was lost.

| Format | Route | CLI command |
| --- | --- | --- |
| `writ.server/v0` | `GET /v1/server` | |
| `writ.health/v0` | `GET /healthz` | |
| `writ.whoami/v0` | `GET /v1/whoami` | `writ whoami --json` |
| `writ.device/v0` | `POST /v1/auth/device` | |
| `writ.browser/v0` | `POST /v1/auth/browser` | |
| `writ.session/v0` | `POST /v1/auth/device/token`, `POST /v1/auth/browser/token`, `DELETE /v1/auth/session` | |
| `writ.sessions/v0` | `GET /v1/sessions`, `DELETE /v1/sessions/{id}` | |
| `writ.login/v0` | | `writ login --json` |
| `writ.logout/v0` | | `writ logout --json` |
| `writ.plan-request/v1` | `POST /v1/plans` request | |
| `writ.remote-plan/v0` | `POST /v1/plans`, `GET /v1/plans/{id}` | `writ plan --remote --json`, `writ show --remote --json` |
| `writ.remote-plans/v0` | `GET /v1/plans` | `writ plans --remote --json` |
| `writ.run-request/v1` | `POST /v1/runs` request | |
| `writ.remote-run/v0` | `POST /v1/runs`, `GET /v1/runs/{id}` | `writ apply --remote --json`, `writ show --remote RUN --json` |
| `writ.run-log/v0` | `GET /v1/runs/{id}/log` | |
| `writ.remote-runs/v0` | `GET /v1/applies` | `writ runs --remote --json` |
| `writ.audit/v0` | `GET /v1/audit` | `writ audit --remote --json` |
| `writ.config/v0` | `GET /v1/config` | |
| `writ.notification/v0` | Outbound `webhook` notifier `POST` ([Notification payload](#notification-payload-writnotificationv0)) | |
| `writ.policy/v0` | `GET /v1/policy` | |
| `writ.repo-request/v0` | `POST /v1/repos` request | |
| `writ.repo/v0` | `POST /v1/repos`, `GET /v1/repos/{name}` | `writ repo add --json`, `writ repo show --json` |
| `writ.merge-request/v0` | `GET /v1/repos/{name}/merge-requests/{number}` | |
| `writ.repos/v0` | `GET /v1/repos` | `writ repo list --json` |
| `writ.ui-link/v0` | `POST /v1/dev/ui-link` | `writ ui --json` |
| `writ.drift/v0` | `GET /v1/drift` | |
| `writ.drift-check/v0` | `GET /v1/drift/{id}` | |
| `writ.state-index/v0` | `GET /v1/index` | |
| `writ.overview/v0` | `GET /v1/overview` | |
| `writ.state-adopt-request/v0` | `POST /v1/state/adopt` request | |
| `writ.state-adopt/v0` | `POST /v1/state/adopt` | `writ state adopt --json` |
| `writ.state-migrate-request/v0` | `POST /v1/state/migrate` request | |
| `writ.state-migrate/v0` | `POST /v1/state/migrate` | `writ state migrate --json` |
| `writ.state-move-request/v0` | `POST /v1/state/move` request | |
| `writ.state-move/v0` | `POST /v1/state/move` | `writ state move --json` |
| `writ.state-pull-request/v0` | `POST /v1/state/pull` request | |
| `writ.state-pull/v0` | `POST /v1/state/pull` | `writ state pull --json` |
| `writ.state-resources/v0` | `GET /v1/state/resources` | `writ state list --json` |
| `writ.state-resource/v0` | `GET /v1/state/resources?address=` | `writ state show --json` |
| `writ.state-outputs/v0` | `GET /v1/state/outputs` | `writ output --json` |
| `writ.policy-decision/v1` | `policy` in `writ.remote-plan/v0` and `writ.remote-run/v0` | |
| `writ.network/v1` | `network` in `writ.remote-plan/v0` and `writ.remote-run/v0` | |
| `writ.tofu-apply/v0` | `document` in completed `writ.remote-run/v0` | |
| `writ.apply/v0` | `document` in failed-to-start/lost `writ.remote-run/v0` | |
| `writ.plan.json/v2` | `document` in failed `writ.remote-plan/v0` | |
| `writ.error/v0` | Unknown routes or pre-handler `/v1/policy` refusals | CLI pre-start errors without a dedicated format |

Refusals use the route's format with `ok: false` and one diagnostic (except policy refusals on `POST /v1/runs`, which return `403` with one summary diagnostic plus one `policy` diagnostic per result: `OUTCOME: [SET] MESSAGE`). Audit write failures always return `503` with one `state-io` diagnostic.

Fields by format:

- `writ.server/v0`: `version`, `url`, `dev`, `issuers` (`name`, `kind`, `url`, `identity`), `login`, `device_issuers`.
- `writ.whoami/v0`: `principal` (`kind`, `issuer`, `subject`, `display`, `person`, `expires_at`, optional `session`), `teams`, `grants`.
- `writ.device/v0`: `issuer`, `user_code`, `verification_uri`, optional `verification_uri_complete`, `handle`, `interval_seconds`, `expires_at`.
- `writ.browser/v0`: `issuer`, `auth_url`, `handle`, `expires_at`.
- `writ.session/v0`: `status` (`pending`, `signed-in`, `ended`), `interval_seconds` (when `pending`), `session`, and `token` (set only on the response that creates the session).
- `writ.sessions/v0`: `sessions` (`id`, `carrier`, `person`, `display`, `issuer`, `subject`, `teams`, `created_at`, `ends_at`, `last_seen_at`; never tokens).
- `writ.login/v0`: `server` and `session`, an object as in `writ.session/v0` without the token. Login prompts go to stderr.
- `writ.logout/v0`: `server`, `session` (the session id, a string), and `ended` (`false` when the session had already ended on the server).
- `writ.config/v0`: `url`, `issuers`, `teams`, `grants`, `envs` (`name`, `preview_provider_env`: `false` when the environment sets `preview_provider_env` to `false` or a map, `preview_provider_env_names`: a map's names, omitted otherwise, and `preview_refresh`: `false` when a preview runs with `-refresh=false`), `forges` (`name`, `kind`, `url`, `merge_request_labels`, `write_back`: `delivered`, `failed`, `last_event`, `last_ok_at`, `last_error_at`, `error`, or `null` with no `write_token_file`), `notifiers` (`name`, `kind`, `events`, `envs`, `stacks`, `drift_mode`, `delivered`, `failed`, `last_event`, `last_ok_at`, `last_error_at`, `error`; no URLs/paths/secrets), `poll_every`, `plan_ttl`, `session_ttl`, `ui`, and `admin` (`limits` and `retention` for admins, else `null`).
- `writ.policy/v0`: `sets` (`name`, `level`, `files` with relative `name` and `.rego` `text`; no host paths).
- `writ.plan-request/v1`: `env`, `stacks` (one stack), `hints`, `source` (`repo`, `ref`, `commit`; `{}` allowed in CI; or `default_branch: true` from a person, with an optional `repo`, for the newest commit of the repository's default branch), and `skip_merge_gate` (plan a merge request's commit that the merge gate would hold). Unknown fields are refused.
- `writ.remote-plan/v0`: `plan` (`ref`, `id`, `status`, `started_by`, `env`, `stacks`, `author`, `origin`, `source` with `ref_check`, `risks`, `superseded_by`, `superseded_why`, `newer_plan` (while the plan is ready, when a newer plan of its stack@env makes it stale; also on each plan of `writ.remote-plans/v0` and `writ.overview/v0`), `merged_plan` (on `GET /v1/plans/{id}`, the plan linked to the merge for the same stack and environment), `apply_blocked` (the apply refusal text on `GET /v1/plans/{id}`, omitted for a `no-changes` plan), `apply_verdict` (the structured decision), `override` (the recorded reason, when the plan's run used an override), `no_refresh` (`true` for a preview that ran with `-refresh=false` and none of the environment's `provider_env`, in an environment with `preview_provider_env = false`, or a map and `preview_refresh = false`; omitted otherwise), `preview_provider_env` (`true` for a preview in an environment whose `preview_provider_env` is a map, which ran with the map's values in place of `provider_env`; omitted otherwise), `yours` (`true` when the caller started the plan, opened its merge request, or merged it; also on each plan of `writ.remote-plans/v0` and `writ.overview/v0`; omitted otherwise), `merge` (the merge request or pull request that changed a default-branch plan's stack, when Writ knows it: `number`, `title`, `url`, `display` for the person who merged it, and `author_display` for the person who opened it when known), `run`, and `history` on `GET /v1/plans/{id}`), `document`, `text`, `tofu_text` (on `GET /v1/plans/{id}`, OpenTofu's own text of the plan after the mask; omitted when the plan has none), `tofu_text_note` (why the plan has no `tofu_text`; omitted for a plan created before Writ kept the text), `policy` (`writ.policy-decision/v1` or `null`), `shared` (on `GET /v1/plans/{id}` of a plan not applied, the resources it would change or import that another stack also manages, as in `writ.state-index/v0`), `network` (`writ.network/v1` or `null`), `diagnostics`, and `merge_gate` with a `null` `plan` when the [merge gate](../ci/gitlab-ci.md#the-merge-gate) started no plan (`outcome`: `unchanged`, `closed`, `planning`, or `applying`; `env`, `stack`, `head`, and for a held plan `plan` and `url`).
  On a plan started by Writ, `origin.merged_request` is the merge request or pull request number when known. A CI plan from a merge request pipeline uses `origin.merge_request`.
- `writ.policy-decision/v1`: `format`, `point` (`plan`/`apply`), `outcome` (`pass`/`warn`/`deny`), `at`, `input` (SHA-256), `results` (`set`, `level`, `rule`, `outcome`, masked `message` <= 1,000 bytes).
- `writ.network/v1`: `format`, `mode` (`report`/`enforce`), `egress`, `destinations` (`step`, masked `host` or `(withheld)`, `port`, `verdict` `allowed`/`unlisted`/`refused`/`unresolved`, `reason`, `count`), `unrecorded` (overflow past 256 per phase).
- `writ.run-request/v1` / `writ.remote-run/v0`: request sets `plan` (+ optional `override`). Response contains `run` (`id`, `plan`, `status`, `env`, `stack`, `actor`, `override`, `named_by`, `merged_commit`, `role_session`, `started_at`, `ended_at`), `document`, `text`, `policy`, `network`. A request for a plan that has a run answers with that run, with a `warning` diagnostic when another person started it.

  `GET /v1/plans/{id}` puts the viewer's decision in `plan.apply_verdict`. When the apply gate refuses `POST /v1/runs`, the response includes `apply_verdict` at the top level. An empty verdict object allows an apply. A blocked verdict has a `reason` kind and a human-readable `sentence`, with a `fix` and `diagnostics` when available, plus `policy` (`writ.policy-decision/v1`) when an apply-time policy blocks the apply. `fix_plan` is the ID or ref of the plan to open in the control UI. `overridable: true` identifies an eligible refusal. `can_override: true` means the caller has the required grants.
- `writ.audit/v0`: `rows` (`at`, `request`, optional `parent_request`, `kind`, `method`, `route`, `status`, `principal`, `principal_kind`, `person`, `issuer`, `subject`, `via`, `teams`, `op`, `env`, `stacks`, `plan`, `run`, optional `run_status` for requests that started a run, `risks`, `decision` (`allowed`, `denied`, `auth-failed`, `refused`, `error`, or `none`), `check`, `reason`, optional `summary`, `reason_withheld`, `grants`, `elapsed_ms`; no client IP or state SHA-256) and `next`.
- `writ.repo/v0`: `repo`, `commit`, `stacks`, `diagnostics`. `repo` has `name`, `forge`, `kind` (`github`, `gitlab`, or `dir`), `forge_url`, `project`, `project_id`, `path`, `prefix`, `default_branch`, `web_url`, `origin` (`api` or `config`), `added_by`, `added_at`, `head`, `head_read_at`, `polled_at`, and `error`. `commit` is the head read (`sha`, `read_at`, `files`, `bytes`) or `null`. Each of `stacks` has `stack`, `dir`, `served`, `not_served`, and `providers` (`source`, `version`, `runs`).
- `writ.merge-request/v0`: `repo`, `project`, `kind` (`gitlab`, `github`, or `dir`), `number`, optional `title`, `url`, `merged`, `merged_by`, and `newest_commit`, plus `current` (actionable stacks newest plan per `stack@env`, ordered by action priority), `unchanged` (stacks with no changes), `dropped` (stacks planned on earlier commits that the newest commit didn't plan), and `commits` (history grouped by commit, newest first). Each stack includes `stack`, `env`, `ref`, `id`, `status`, `stale`, `merged`, `commit`, `changes`, optional `counts` (`create`, `update`, `replace`, `delete`, `import`, `forget`), `risks`, `policy`, `warnings`, `next`, optional `compare`, `newer_plan`, and `run`.
- `writ.repos/v0` / `writ.ui-link/v0`: repository list and dev UI sign-in links (`url`, `expires_at`).
- `writ.drift/v0`: `every`, `stacks`, `more`, and `checks`. Each of `stacks` has `stack`, `env`, `backend`, `resources`, `indexed_version`, `indexed_at`, `outside_write` (`serial`, `seen_at`, or `null`), `checking`, and `check`, the newest check that ended, or `null`. `check` has `ref`, `started_by`, `plan`, `status` (`clean`, `drifted`, `unapplied`, `failed`), `started_at`, `checked_at`, `repo`, `commit`, `outside`, `code`, `drifted_since`, `changes` (at most 200, each `address`, `kind`, `action`, optional `attributes`; never values), and `error`. A failed check includes the one-line `reason`. A check is `unapplied`, not `drifted`, when it found only `code` changes, and its `drifted_since` is empty. `checks` (`ref`, `plan`, `status`, `started_at`, `checked_at`, `commit`, `outside`, `code`) lists the kept checks newest first, and appears only when the request specifies both `env` and `stack`.
- `writ.drift-check/v0`: top-level `env`, `stack`, `backend`, `every`, and `check`, shaped as in `writ.drift/v0`, except each change in `check.changes` may include masked before and after attribute `values` when stored (list responses in `writ.drift/v0` omit `values`). A failed check adds a `fix` when Writ knows one.
- `writ.state-index/v0`: `stack`, `env`, `backend`, `indexed_version`, `lineage`, `indexed_at`, `outside_write`, `resources` (`address`, `type`, `provider`, plus allow-listed `id`, `arn`, `identifier`, `region`, `namespace`, `modify_index`), and `shared`, the resources another stack also manages (`address`, `with` listing each other owner's `stack`, `env`, and `address`, and `hidden`, the number of owners the caller can't read); omitted when there are none.
- `writ.overview/v0`: authorized per-environment counts (`envs`; when `plans_more` is true, the plan counts are lower bounds), up to 200 stacks (`stacks`, `stacks_more`), the plans that wait for an apply (`pending`, as `GET /v1/plans?pending=true` lists them), plans in progress (`applying`, `planning`), `alerts` (drift alerts add `outside` and `code` counts, and leave out an `unapplied` check; `alerts_more`), and `repos`.
- `writ.state-adopt-request/v0` / `writ.state-adopt/v0`: request (`env`, `stack`, `reason`, `version` or `serial`); response (`stack`, `env`, `backend`, `version`, `serial`, `lineage`, `repo`, `commit`, `resources`, `indexed`, plus warning diagnostic).
- `writ.state-migrate-request/v0` / `writ.state-migrate/v0`: request (`env`, `stack`, `reason`); response (`stack`, `env`, `version`, the state version on the `http` backend, always `1`; `serial`, `lineage`, `repo`, `commit`, `resources`, plus the adoption's warning diagnostic).
- `writ.state-move-request/v0` / `writ.state-move/v0`. The request takes `env`, `from`, `to`, and `reason`. The response includes `env`, `from`, `to`, and the newest moved version's `version`, `serial`, and `lineage`.
- `writ.state-pull-request/v0` / `writ.state-pull/v0`: request (`env`, `stack`, `reason`); response (`stack`, `env`, `version`, `serial`, `lineage`, `state`, the state JSON unsealed with every secret it contains). With `--out`, `writ state pull --json` prints the response with `state: null` and writes the state to the file.
- `writ.state-resources/v0`: `stack`, `env`, `version`, `serial`, `lineage`, and `resources`, one per address in the newest `http` backend state (`address`, `mode`, `type`, `name`, `module`, `provider`, `tainted`, and `deposed`, the number of deposed objects).
- `writ.state-resource/v0`: `stack`, `env`, `version`, `serial`, `lineage`, `address`, and `objects`, the current object first and then each deposed one. It never describes a data source. Each object has `address`, `mode`, `type`, `name`, `provider`, and `values` (the attributes, masked), plus, when set, `module`, `index`, `deposed` (the deposed key), `tainted`, and `sensitive`, true when the whole object is hidden. A hidden value is the string `(sensitive)`.
- `writ.state-outputs/v0`: `stack`, `env`, `version`, `serial`, `lineage`, and `outputs`, a map from each output's name to `sensitive`, `type`, and `value`. Of a sensitive output, `value` is `(sensitive)` and `type` is only the kind, such as `"object"`.
- `writ.tofu-apply/v0`: `format`, `ok`, `applied`, `status` (`applied`/`apply-failed`), `summary` (`add`, `change`, `import`, `remove`), masked `events` (`type`, `address`, `action`, `elapsed_seconds`), masked `diagnostics`.
- `writ.run-log/v0`: `run`, `status` (the run's), `lines` (the masked log lines past the request's `after`, one per `events` entry, such as `random_pet.p: create complete after 2s`), `next` (the number of lines the log has, to pass as the next `after`), `diagnostics`. While the run is applying, the lines are the events `writ serve` has read from OpenTofu so far; after it ends, they are the events of its `writ.tofu-apply/v0`.

## Notification payload (`writ.notification/v0`)

A `webhook` notifier sends a JSON `POST` with headers `X-Writ-Event`, `X-Writ-Delivery`, `X-Writ-Timestamp`, and, when `secret_file` is set, `X-Writ-Signature-256` ([Notifications](../ci/notifications.md)).

| Field | Meaning |
| --- | --- |
| `format` | `writ.notification/v0`. |
| `id` | Stable delivery ID across retries (use for deduplication; trust the signed body over `X-Writ-Delivery`). |
| `event` | One of the [notification events](../ci/notifications.md) (trust the signed body over `X-Writ-Event`). |
| `at` | Event timestamp (UTC). |
| `server` | Server config's `url`. |
| `stack`, `env` | Target `stack@env`. |
| `status` | `ready`, `failed`, `refused`, `applied`, `drifted`, `clean`, `unapplied`, or `outside-write`. A `drift` event with `unapplied` clears drift: nothing changed outside OpenTofu, and merged code waits to apply. |
| `summary` | One-line Writ summary. |
| `started_by` | `kind` (`person`, `ci`, `writ`, `drift`, or `outside`), plus `display` and `person`. |
| `merged_by` | The merger's `display` and, when an issuer identifies them, `person`. Present on `ready-to-apply` and default branch `plan-failed` or `apply-failed` when the Git host identifies the merger. |
| `plan`, `run` | Plan ID (or ref if failed before save) and run ID. |
| `counts` | Non-zero event counts (`changes` for `ready-to-apply`; `added`/`changed`/`destroyed`/`imported` for `applied`; `outside`/`code` for `drift`; `serial` for `outside-write`). |
| `error_class` | Class of the first error of a failed plan or apply, such as `provider` or `tofu-error` (omitted when it has none). |
| `reason` | A one-line masked diagnostic on a failed plan, apply, or drift check. Writ shortens it to 300 characters. |
| `fix` | A recovery command or action when Writ knows one (omitted otherwise). |
| `resources` | What the plan does, counted from its masked plan (`ready-to-apply`, and `applied`): `create`, `update`, `replace`, `delete`, `forget`, and `import` counts, `changes` (the first five changes, each `address` and `action`), and `more` (how many `changes` leaves out). A change that imports counts toward `import`, and toward its action when it also changes the object. `replace` isn't counted again in `create` or `delete`. |
| `drift` | What a drift check found (`drift` with status `drifted`): up to five changes made outside OpenTofu, then up to five changes of merged code not applied yet, each `address`, `kind` (`outside` or `code`), `action`, and `attributes` (the top-level attributes it changes). Code changes are left out when a `ready-to-apply` notification already covers them. |
| `source` | The commit the plan was created from (`ready-to-apply`, and `applied`): `repo`, full `commit`, `forge` (`gitlab` or `github`), and `merge_request` and `merge_request_url` when the plan is linked to a merge request. For `ready-to-apply`, `merge_request_title` is present when Writ has the title of the merge that changed the stack. Omitted for a plan of sources a client sent. |
| `url` | Control UI link (omitted when the control UI is disabled). |

## On-disk JSON files

- `writ.import-selected/v0` (`imported.imports.json`): `format`, `imports` (`type`, `name`, `key`, `id`).
- `writ.sessions-file/v0` (`$XDG_CONFIG_HOME/writ/sessions.json`, mode `0600`): `format`, `sessions` keyed by server URL.
- `writ.dev-client/v0` (`$XDG_DATA_HOME/writ/dev/client.json`, mode `0600`): `format`, `server`, `token`, `pid`.
