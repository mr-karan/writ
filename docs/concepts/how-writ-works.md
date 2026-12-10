# How Writ works

Writ applies a [sealed](glossary.md) saved plan for a repository's default branch. The environment's key encrypts the saved plan.

For commands, see [Plan and apply](../use/plan-and-apply.md). To review plans in a browser, see [Control UI](../use/control-ui.md).

## End-to-end flow

1. CI requests a preview plan for the merge request.
2. Review and merge the change on the Git host.
3. Writ plans changed stacks on the default branch.
4. A person with the apply grant applies the saved plan. Writ checks the live default branch and runs the plan with the environment's apply role.

## Planning

### 1. Commit fetch and verification

Planning starts from `writ plan --remote` in a clean Git working tree, or from a CI job that sends a commit SHA. Clients never upload stack files to a team's `writ serve`.

1. Verify the caller's OIDC token or session, and its `plan` grant on `stack@env`.
2. Confirm with the Git host that the commit is on the claimed ref.
3. Fetch the stack and local module (`./`, `../`) files not already cached, and verify each file's Git SHA-1 blob ID.
4. Enforce the [stack structure and module-source rules](../server/repositories.md) before OpenTofu runs.

### 2. Isolated planning and masking

1. Install lock-file providers into `tofu.plugin_cache` from a synthetic config. Stack code never gets write access to the cache.
2. Take a free `provider_uids` UID and start Linux user, mount, PID, and IPC namespaces with a read-only filesystem view, the seccomp filter, and per-step cgroup limits ([Run isolation and egress](../server/run-isolation.md)).
3. Run `tofu init -lockfile=readonly` with no cloud credentials.
4. Assume `plan_role` through STS and run `tofu plan -lock=false`, with a read-only state token on the HTTP backend or a read-only role on S3. Copy the saved plan at once into a sealed in-memory file and run `tofu show -json` on that copy, so the plan document, policy input, plan ID, and sealed plan share the same bytes. A second `tofu show` on the same copy, without the run's cloud credentials, prints the plan's text for people.
5. Pass the plan JSON and [the plan's text](../server/secrets.md#opentofus-plan-text) through Writ's mask: sensitive marks, learned values and their encodings, `provider_env`, the assumed STS credentials, and the prior state's sealed [secret set](glossary.md).

### 3. Policy evaluation and sealing

If `policy` is configured, Writ evaluates every Rego set in a bounded child process with `input.writ.decision == "plan"` ([Write and test policies](../policies/write-a-policy.md)).

- A mandatory deny sets `refused` and discards the saved plan.
- A plan that changes nothing becomes [`no-changes`](#a-plan-that-changes-nothing): no saved plan, nothing to apply.
- A plan with changes of any ref but the default branch becomes `preview`: no saved plan, nothing to apply.
- Otherwise Writ computes the [plan ID](#what-the-plan-id-covers) and seals the saved plan, bound to the plan ID, stack, and env.

## Plan statuses

Read lifecycle transitions in `history` on `GET /v1/plans/{id}`.

| Status | Meaning |
| --- | --- |
| `planning` | `writ serve` is running `tofu plan`. |
| `ready` | Saved plan with changes of the default branch. The apply checks still enforce the source, grants, freshness, and policy. |
| `preview` | Plan with changes of a merge request, another branch, or a commit with no branch. Not saved, never applies. |
| `applying` | A run is applying the plan. |
| `applied` | The run succeeded. |
| `no-changes` | Nothing to change or apply. |
| `refused` | Failed validation or policy. Not saved. |
| `failed` | Plan execution or apply failed. |
| `expired` | `plan_ttl` elapsed before apply. |
| `superseded` | State, a newer plan, or the source branch moved (`superseded_why` explains). |
| `rejected` | A plan rejected in an older version. Open the plan timeline to see its history. |

`applied`, `preview`, `no-changes`, `refused`, `failed`, `expired`, `superseded`, and `rejected` are terminal.

Stored live plans from older versions read as `ready` until they expire. An upgrade moves a live plan of a branch other than the default branch to `preview`, and the plan timeline shows that move with the original audit rows.

| From | To | When |
| --- | --- | --- |
| `planning` | `ready`, `preview`, `no-changes`, `refused`, `failed` | The plan finishes. |
| `planning` | `superseded` | Another apply ran on the same `stack@env` during planning. |
| `ready` | `applying` | A person starts a run after the apply checks pass. |
| `ready` | `expired` | `plan_ttl` elapsed. |
| `ready` | `superseded` | Another run ended, or the apply found the plan stale. |
| `applying` | `applied`, `failed` | The run ends. |

### A plan that changes nothing

A plan is `no-changes` only when every resource change is a no-op with no move or import, no output changes, and no drift from outside OpenTofu. A plan that changes an output, moves a resource, reads an apply-time data source, or reconciles drift still writes state and ends `ready`, or `preview` when it is not of the default branch.

A `no-changes` plan:

- never expires and stores no saved plan.
- refuses apply by ID with `state`.

## What the plan ID covers

A plan ID is the first 32 hex characters of SHA-256 over the masked plan document, the SHA-256 of the saved plan file, the commit SHA, the stack name, and the env. Writ also binds new default-branch plans to their request. A fast-forward merge keeps the preview and default-branch plan IDs distinct.

Writ seals the `tofu plan -out` file with AES-256-GCM under a key derived from the env's `key` file, with an HKDF label separate from state's and the plan ID, stack, and env as associated data. No API route serves the saved plan, and Writ deletes it when the plan leaves live status.

## How a change gets its risk class

| OpenTofu actions | Shown as | Risk class |
| --- | --- | --- |
| `create` | create | `create` |
| `update` | update | `update` |
| `delete` | delete | `delete` |
| `delete, create` or `create, delete` | replace | `replace` |
| `forget` | forget | `delete` |
| `forget, create` | replace | `replace` |
| `no-op` or `read` | nothing | none |

- `forget` (`removed { lifecycle { destroy = false } }`) counts as `delete`, because the stack gives up control of the object.
- Deleting a [stateful resource type](../server/config.md#data-loss-resource-types) adds `data-loss`, including when the delete is part of a replacement.
- An import adds `create`, because it brings an unmanaged object into state.
- Unknown actions are refused, so a new action type never bypasses the apply checks.

## Why a ready plan can still be refused

Before an apply starts, Writ checks that the plan still matches current code and state:

| Check | Class | Result |
| --- | --- | --- |
| Expired | `state` | `plan_ttl` elapsed. The plan becomes `expired`. |
| State changed | `state` | A run was applying on `stack@env` at or after the plan's request time. The plan becomes `superseded`. Finishing any run also supersedes every other live plan of that `stack@env`. |
| Default branch sources changed | `state` | Apply the current default branch's plan. |
| A newer plan exists | `state` | Only the newest default-branch plan of a `stack@env` can apply, ordered by a per-stack sequence number. |
| State version moved | `state` | On Writ's HTTP backend, the newest state version must match what the plan read. On S3, `tofu apply` itself refuses if the serial or lineage moved. |
| OpenTofu's own check | run fails | If state changed after planning, OpenTofu refuses the saved plan: `OpenTofu refused plan ID: the state of STACK@ENV changed after the plan was made; plan again`. |

Starting a run is atomic. Writ checks status, expiry, state, and active runs before it sets `applying`. At most one run executes per plan. Only one run can be `applying` per stack and environment.

## Apply-point checks and execution

1. Confirm the plan came from the repository's default branch and its sources match the stack at the branch's current head.
2. Check the plan's expiry, newer default-branch plans, and state changes.
3. Re-evaluate each Rego set with `input.writ.decision == "apply"` and the person applying. A deny returns `403 policy` and leaves the saved plan ready for review. A person with an override grant can give a reason for applying despite an overridable deny.
4. In one transaction, enforce one run per plan and one active apply per `stack@env`, set the plan to `applying`, and insert the run.
5. Run OpenTofu:
   1. Fetch the commit's files from the Git host, verify them against the plan's source digest, and write them to a fresh scratch directory.
   2. Decrypt the sealed saved plan into a sealed in-memory file.
   3. Run `tofu init -input=false -lockfile=readonly` and `tofu show -json PLAN` without cloud credentials inside the [run sandbox](../server/run-isolation.md).
   4. Load the mask with the state's [secret set](../server/secrets.md) plus secrets learned from `tofu show -json PLAN`, so unmarked values (such as `nonsensitive()` `for_each` keys or rotated secrets) are still scrubbed.
   5. Run `tofu apply -input=false -json PLAN` with `provider_env` and `apply_role`, as an isolated UID. On the HTTP backend it gets a single-run token scoped to `LOCK`, `POST`, and `UNLOCK` for that `stack@env`, revoked when the run ends. On S3, Writ runs a second offline `init` with `apply_role`, lets `tofu apply` manage the bucket lock file, and runs `tofu state pull` to record the new serial ([AWS roles and credentials](../server/aws-credentials.md)).

```
OpenTofu apply of app@prod
  terraform_data.note: create complete
  terraform_data.secret: create complete
  module.cert.tls_private_key.key: create complete
  random_pet.name: create complete
Apply: 4 added, 0 changed, 0 destroyed.
State version 1 of app@prod.
```

Real run against a local GitLab stand-in, 2026-11-16.

Past `limits.apply_timeout`, Writ sends OpenTofu `SIGINT`, so running operations finish and write state and no new ones start, then fails the run. If OpenTofu hasn't exited 2 hours later, Writ kills it.

## After an apply

- Writ seals the resulting state (HTTP backend) and secret set (HTTP and S3) under the env key.
- An offline `tofu show -json` with no cloud credentials updates the [state index](#the-state-index) through the mask. A refresh error doesn't fail the apply; the background refresh retries within 5 minutes.
- The audit log records every state backend read, write (`state-write` with version, serial, lineage, and SHA-256), lock, and unlock, plus `apply-finished`.
- Once the plan leaves live status, Writ deletes the sealed saved plan.
- A plan against a state version without a sealed secret set fails, so it can't be applied. Run `writ state adopt` with an `adopt` grant and a reason of 10 to 500 characters to create one ([Adopt existing state](../use/adopt-state.md)).
- For crash recovery, see [When writ serve stops during an apply](#when-writ-serve-stops-during-an-apply).

## The state index

Writ keeps a resource index per `stack@env`, served at `GET /v1/index` and shown in the `/ui/stack` Resources tab.

- It stores only `address`, `type`, `provider`, and the allow-listed columns `id`, `arn`, `identifier`, `region`, plus `namespace` and `modify_index` for `nomad_job`. Sensitive or masked values are stored empty.
- It refreshes after each successful apply (offline `tofu show -json`, with no cloud credentials or `provider_env`) and every 5 minutes in the background, up to 50 lagging stacks per sweep.
- A state without a sealed secret set isn't indexed until it's adopted with [`writ state adopt`](../use/adopt-state.md) or overwritten by a Writ apply.

## What a run records

Each run stores the plan ID, actor, override reason, role session, structured document, and masked output in the control database. Read a run with `writ show --remote RUN` or `GET /v1/runs/{id}`, or list runs newest first with `writ runs --remote`:

```
$ writ runs --remote --stack app
RUN                         STARTED               STACK  STATUS   BY           PLAN
TBQ5JOKPJRPUKH36ZGJQ6FYV3O  2026-11-16T03:29:54Z  app    applied  alice (dev)  f4d5e74e89b204ae4f1d53b2aef1441d
```

Writ writes synchronous audit rows for run start and `apply-finished`, and JSON log lines for `apply started`, `apply ended`, and overrides (`WARN`).

### What the run's document contains

- A completed apply stores `writ.tofu-apply/v0`: `ok`, `applied`, `status` (`applied` or `apply-failed`), `state_version`, `summary`, and masked `events` (`apply_start`, `apply_complete`, `apply_errored`, without provider-chosen resource IDs).
- A failed apply adds masked diagnostic summaries and source locations, never detail text or code snippets.
- An apply that never started, or was lost to a restart, stores `writ.apply/v0` with `status: "apply-failed"`.

### When writ serve stops during an apply

OpenTofu's state keeps whatever finished before the exit, and the state lock stays held until recovery. State locks never expire on their own.

- Each `writ serve` process stores a unique process ID on its runs. At startup and every minute, it marks any `applying` run of another process (or with no active local work) `failed`, marks its plan `failed`, supersedes the other live plans of that `stack@env`, and revokes its state tokens and releases its HTTP state locks in one transaction.
- When a run or plan ends, Writ revokes its state tokens and deletes its locks in one transaction, and again inside the transaction that records the run's end.
- The sweep also cleans tokens and locks of any run no longer planning or applying, and writes a `state-unlock` audit row for each lock it releases.

Run only one `writ serve` process per database ([Supported platforms and limits](../get-started/limits.md)).

## Apply limits

| Limit | Value |
| --- | --- |
| `limits.applies` | Default `4` concurrent applies. Excess requests get `429`. Applies share `provider_uids` with plans and wait for a free UID. |
| Settling a failed state commit | Holds an apply slot for at most 2 minutes (5-second retries). |
| `limits.apply_start_timeout` | Default `10m`: bounds the wait for the commit fetch, the provider install, the saved plan, the role's credentials, and a free provider UID before the first change ([API](../server/api.md)). |
| `limits.apply_timeout` | Default `4h`: then OpenTofu gets `SIGINT`, so running changes finish and no new ones start ([API](../server/api.md)). |
| Request keys | Live 24 hours, at most 5 minutes ahead of server time. Closed `none` keys are pruned after 25 hours. |
| `writ apply --remote` | 30-second timeout per request, up to 5 apply attempts and 5 outcome queries (backoff 2s, 4s, 8s, 16s). Follows a run for up to 30 minutes from attach. |
| Override and adoption reasons | 10 to 500 characters. |

## Next steps

- [Plan and apply](../use/plan-and-apply.md): CLI and CI commands.
- [Control UI](../use/control-ui.md): review and apply default-branch plans in a browser.
- [Security model](security-model.md): trust boundaries at every stage.
- [Glossary](glossary.md): Writ terms and Terraform equivalents.
