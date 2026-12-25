# How Writ works

Writ plans stacks by Git commit and applies only a [sealed](glossary.md) (encrypted with the environment's key) saved plan of the default branch. See [Plan and apply](../use/plan-and-apply.md) for CLI commands and [Control UI](../use/control-ui.md) for browser review.

## End-to-end flow

1. CI requests a preview plan on a PR or MR.
2. You review and merge on the Git host.
3. Writ plans changed stacks on the default branch.
4. A person with an apply grant applies the saved plan after Writ checks the live default branch.

## Planning

Planning starts from `writ plan --remote` in a clean worktree or a CI job sending a commit SHA, so clients never upload stack files to a team server.

1. **Fetch and verify.** Writ checks the caller's token and `plan` grant, confirms the commit is on the claimed ref, fetches uncached stack and local module (`./`, `../`) files with Git SHA-1 verification, and enforces [repository rules](../server/repositories.md).
2. **Isolate and plan.** Writ populates `tofu.plugin_cache` from the lock file, runs `tofu init -lockfile=readonly` without credentials inside read-only Linux namespaces (`provider_uids`, seccomp, cgroups; [Run isolation](../server/run-isolation.md)), then assumes `plan_role` for `tofu plan -lock=false` with read-only state access.
3. **Mask.** Writ passes both plan JSON and plan text through its [mask](../server/secrets.md) using sensitive marks, learned values and encodings, `provider_env`, STS credentials, and the prior state's sealed [secret set](glossary.md).
4. **Evaluate policy and seal.** If `policy` is set, Rego evaluates in a bounded subprocess with `input.writ.decision == "plan"` ([Write a policy](../policies/write-a-policy.md)). Mandatory denies end `refused`, empty diffs end `no-changes`, non-default refs end `preview` (unsaved), and default-branch changes get a [plan ID](#what-the-plan-id-covers) and a sealed saved plan.

## Plan statuses

Inspect transitions in `history` on `GET /v1/plans/{id}`. Every status except `planning`, `ready`, and `applying` is terminal.

| Status | Meaning | Transitions from |
| --- | --- | --- |
| `planning` | Running `tofu plan`. | start |
| `ready` | Sealed default-branch plan with changes. | `planning` |
| `preview` | Non-default ref with changes; never saved or applied. | `planning` |
| `applying` | Run is executing the saved plan. | `ready` |
| `applied` | Apply succeeded. | `applying` |
| `no-changes` | No resource, move, import, output, or drift changes; never expires, refuses apply (`state`). | `planning` |
| `refused` | Failed validation or policy; not saved. | `planning` |
| `failed` | Plan or apply execution failed. | `planning`, `applying` |
| `expired` | `plan_ttl` elapsed before apply. | `ready` |
| `superseded` | Another run ran, or code/state moved (`superseded_why`). | `planning`, `ready` |

Anything that writes state (such as output changes, moves, apply-time data sources, or drift reconciliation) ends `ready` or `preview` rather than `no-changes`.

## What the plan ID covers

A plan ID is the first 32 hex characters of SHA-256 over the masked plan, saved plan digest, commit SHA, stack, and environment (plus request binding on default-branch plans so fast-forward merges keep preview and default-branch IDs distinct). Writ seals `tofu plan -out` with AES-256-GCM under the environment's key, never serves it over the API, and deletes it once the plan leaves live status.

## How a change gets its risk class

| OpenTofu actions | Risk class |
| --- | --- |
| `create` / `import` | `create` |
| `update` | `update` |
| `delete` / `forget` | `delete` |
| `delete, create`, `create, delete`, `forget, create` | `replace` |
| `no-op` / `read` | none |

Deleting or replacing a [stateful resource type](../server/config.md#data-loss-resource-types) adds `data-loss`, `forget` counts as `delete` because the stack gives up control of the object, and unknown actions are refused so new OpenTofu actions can't bypass checks.

## Why a ready plan can still be refused

Before apply starts, Writ verifies the plan still matches current code and state:

| Check | Class | Result |
| --- | --- | --- |
| Expired | `state` | `plan_ttl` elapsed; marks `expired`. |
| State changed | `state` | Another run overlapped or finished on `stack@env`; marks `superseded`. |
| Default branch moved | `state` | Stack sources at default-branch head changed; plan again. |
| Newer plan exists | `state` | Only the newest default-branch plan for `stack@env` can apply. |
| State version moved | `state` | HTTP state version must match what the plan read (on S3, `tofu apply` checks serial/lineage). |
| OpenTofu check | run fails | OpenTofu refuses the saved plan if state changed after planning. |

Run start is atomic: Writ allows at most one run per plan and one active apply per `stack@env`.

## Apply-point checks and execution

1. **Check freshness and policy.** Verify the default-branch head, expiry, newest plan, and state, then re-evaluate Rego with `input.writ.decision == "apply"` and the caller (`403 policy` leaves the plan `ready`; an `override` grant with a reason bypasses overridable denies).
2. **Claim the slot.** Atomically set the plan to `applying` and insert the run row.
3. **Run OpenTofu in the sandbox.** Digest-verify the commit, unseal the saved plan, run `tofu init -input=false -lockfile=readonly` without credentials inside the [run sandbox](../server/run-isolation.md), seed the mask from the state's secret set and plan, then run `tofu apply -input=false -json PLAN` with `provider_env` and `apply_role`. HTTP state gets a single-run `LOCK`/`POST`/`UNLOCK` token revoked on exit; S3 runs an offline `init` with `apply_role` and records the new serial via `tofu state pull` ([AWS credentials](../server/aws-credentials.md)).

```
OpenTofu apply of app@prod
  terraform_data.note: create complete
  terraform_data.secret: create complete
  module.cert.tls_private_key.key: create complete
  random_pet.name: create complete
Apply: 4 added, 0 changed, 0 destroyed.
State version 1 of app@prod.
```

Local GitLab stand-in, 2026-11-16. Past `limits.apply_timeout`, or when `writ serve` [stops](../server/deploy.md#stop-during-an-apply), Writ sends `SIGINT` so running operations finish without starting new ones, fails the run, and kills OpenTofu 2 hours later if still running.

## After an apply

- Seals the new HTTP state and secret set (HTTP and S3), deletes the saved plan, and records audit rows (`state-write`, lock/unlock, `apply-finished`).
- Refreshes the [state index](#the-state-index) offline with no credentials (failures retry within 5 minutes).
- Refuses later plans against any state missing a sealed secret set until adopted with `writ state adopt` and a 10 to 500 character reason ([Adopt state](../use/adopt-state.md)).

## The state index

Served at `GET /v1/index` and `/ui/stack` (Resources tab), storing only `address`, `type`, `provider`, and allow-listed identifiers (`id`, `arn`, `identifier`, `region`, plus `namespace` and `modify_index` for `nomad_job`), with sensitive values empty. It refreshes offline after applies and every 5 minutes (up to 50 lagging stacks per sweep), skipping unadopted state.

Refreshing an S3 stack runs OpenTofu to read its state. While the state stays the same and holds resources, Writ doubles the wait between reads, from 5 up to 30 minutes, so it can take 30 minutes to notice a write made outside Writ. A plan or drift check that runs sooner notices it then. A new serial, an apply, or an [adoption](../use/adopt-state.md) sets the wait back to 5 minutes.

## What a run records

Runs store plan ID, actor, override reason, role session, structured document, and masked output, readable via `writ show --remote RUN`, `GET /v1/runs/{id}`, or `writ runs --remote`:

```
$ writ runs --remote --stack app
RUN                         STARTED               STACK  STATUS   BY           PLAN
TBQ5JOKPJRPUKH36ZGJQ6FYV3O  2026-11-16T03:29:54Z  app    applied  alice (dev)  f4d5e74e89b204ae4f1d53b2aef1441d
```

Local GitLab stand-in, 2026-11-16.

### What the run's document contains

- **Completed (`writ.tofu-apply/v0`):** `ok`, `applied`, `status` (`applied`/`apply-failed`), `state_version`, `summary`, and masked `events` (`apply_start`, `apply_complete`, `apply_errored`, no provider resource IDs).
- **Failed:** adds masked diagnostic summaries and source locations (never detail text or code snippets).
- **Unstarted or lost (`writ.apply/v0`):** `status: "apply-failed"`.

### When writ serve stops during an apply

OpenTofu keeps completed work while HTTP locks stay held because locks never self-expire. At startup and every minute, `writ serve` marks `applying` runs from other process IDs as `failed`, fails their plans, supersedes sibling live plans, revokes tokens, and releases HTTP locks with `state-unlock` audit rows. Run only one `writ serve` per database ([Platforms and limits](../get-started/limits.md)).

## Apply limits

| Limit | Default |
| --- | --- |
| `limits.applies` | `4` concurrent applies (`429` above cap); shares `provider_uids` with plans. |
| Failed state commit | Holds slot up to 2m (5s retries). |
| `limits.apply_start_timeout` | `10m` before first change ([API](../server/api.md)). |
| `limits.apply_timeout` | `4h`, then `SIGINT` ([API](../server/api.md)). |
| Request keys | 24h TTL (5m clock skew); closed `none` keys pruned at 25h. |
| `writ apply --remote` | 30s per request, up to 5 attempts and 5 checks (2s-16s backoff), follows up to 30m. |
| Override & adoption reasons | 10 to 500 characters. |

## Next steps

- [Plan and apply](../use/plan-and-apply.md)
- [Control UI](../use/control-ui.md)
- [Security model](security-model.md)
- [Glossary](glossary.md)
