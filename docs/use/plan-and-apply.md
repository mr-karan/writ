# Plan and apply

Plan a commit on `writ serve`, approve that exact plan, and apply it by ID or after a merge. Approving a merge request authorizes merging code; approving a Writ plan authorizes applying that exact [saved plan](../concepts/glossary.md), which `writ serve` runs with the environment's `apply_role`.

For plan statuses, staleness checks, risk classes, and how a merged apply picks a plan, see [How Writ works](../concepts/how-writ-works.md).

## Before you begin

- A running `writ serve` (or `writ serve --dev`) with your [repository added](../server/repositories.md).
- A [`writ login`](../cli/using-the-cli.md) session, a dev server, or a GitHub Actions or GitLab CI ID token.
- Grants for the action (`plan`, `approve`, `apply`, or `override`) and for the plan's [risk classes](../concepts/glossary.md). Check your grants with `writ whoami`.

## 1. Plan a commit

1. From a clean Git working tree of a registered repository, run:

   ```sh
   writ plan --remote --env prod
   ```

   Writ sends the checked-out commit when the repository is registered, the stack sits under `path`, no file under `path` differs from `HEAD`, and, for remote Git hosts, the commit is pushed to a remote branch. Under `writ serve --dev`, `--env` defaults to `dev`.

2. In CI, with no checkout, pass `--stack` and `--commit`:

   ```sh
   writ plan --remote --env prod --stack app --repo infra --commit "$GITHUB_SHA" --slot-wait 15m
   ```

   On GitLab CI, pass `--commit "$CI_COMMIT_SHA"` (`--repo` is optional in GitLab CI).

3. To plan what is merged, from anywhere, pass `--default-branch`:

   ```sh
   writ plan --remote --env prod --stack app --repo infra --default-branch
   ```

   `writ serve` reads the newest commit of the repository's default branch from the Git host itself, so you send no commit and it never plans a stale one. The plan records that branch as its ref. `--repo` is optional when one repository has the stack. **Plan again** in the [control UI](control-ui.md) sends the same request. A CI job always plans its own commit and can't use the flag.

`writ serve` fetches the commit from the Git host, runs `tofu plan -lock=false`, masks secrets, evaluates policies, and returns the plan ID.

## 2. Approve a plan

Approve a plan through any of these paths:

- **CLI:** run `writ approve --remote ID` with a [`writ login`](../cli/using-the-cli.md) session. Writ prints `Approved plan ID for ENV (STACK): N of M approvals (WHO), STATUS.` and records your stable [person ID](../concepts/glossary.md) (such as `gitlab/user/2002`) with auth `person`.
- **Control UI:** click **Approve this plan** on the [plan page](control-ui.md#approvals-and-plans).
- **GitLab CI:** a maintainer runs the manual `writ-approve` job (`writ approve --remote --pipeline`), which approves every live plan of the pipeline atomically. If the plan's author runs it, Writ refuses with exit code 1 and the plan stays `pending`. On GitHub, people approve through the CLI or control UI.

To withdraw your approval before an apply starts, run:

```sh
writ approve --remote --withdraw ID
```

Track a plan's status and full transition `history` on `GET /v1/plans/{id}` or on its page in the [control UI](control-ui.md).

### Who can approve a plan?

Any person with `approve` on the plan's `stack@env`, except the plan's author.

- **No cross-channel self-approval:** Writ identifies a person as `IDENTITY/user/ID` (for example `gitlab/user/2002`), combining the issuer's configured `identity` with the user ID. Issuers that share an `identity`, such as GitLab login and GitLab CI, map to the same person, so you can't approve your own CI plan from the CLI or browser. See [Sign in and access](../server/sign-in-and-access.md).
- **Idempotent extra approvals:** Once a plan has enough approvals, more approve requests succeed as no-ops so a rerun pipeline approve job passes.
- **CI jobs:** A CI job token approves only plans of its own pipeline: same issuer, project, and pipeline ID. Project and pipeline IDs are per GitLab instance, so a job on one trusted instance can't approve a plan from another. Which CI teams can hold `approve` is in [Sign-in and access](../server/sign-in-and-access.md#grants-and-admin).
- **Deduplicated plans:** If two pipelines produce byte-identical saved plans for the same commit and state, Writ deduplicates them and links the plan to both pipelines.
- **Personal plans:** A plan created from a personal session belongs to no pipeline, and no CI job can approve it.
- **Whole pipelines:** `writ approve --remote --pipeline` approves every live plan of the pipeline atomically. If any plan fails validation, none is approved. Each CI token can approve once.
- **Approval counts:** Configure how many approvals a plan needs with `approval` blocks in [Approval rules](../server/approval-rules.md). On a team's `writ serve`, a plan with changes that no rule matches needs 1 approval. An approved plan can still be refused if it goes stale or if rules tighten; see [How Writ works](../concepts/how-writ-works.md).

## Reject a plan

A reviewer who disagrees with a plan can end it rather than leave it unapproved. Run `writ reject --remote ID --reason TEXT`, or use **Reject this plan** on the plan's page in the [control UI](control-ui.md#approvals-and-plans). The reason is required, 10 to 500 characters.

```
$ writ reject --remote b2db475f9ed7a4a2050e9cd2b8e9eb12 --reason "the pet name needs three words, not two"
Rejected plan b2db475f9ed7a4a2050e9cd2b8e9eb12 for dev (app): the pet name needs three words, not two.
$ writ apply --remote b2db475f9ed7a4a2050e9cd2b8e9eb12
error: state: plan b2db475f9ed7a4a2050e9cd2b8e9eb12 was rejected by karan (dev): the pet name needs three words, not two: plan again
```

Excerpt under `writ serve --dev`, 2026-12-01.

The plan's author and anyone with `approve` on the plan's `stack@env` may reject it. No new grant is needed. Only a `pending` or `approved` plan can be rejected: once a run starts applying it, it can't. What Writ refuses for a rejected plan is in [How Writ works](../concepts/how-writ-works.md#a-rejected-plan).

## 3. Apply a plan

Applying requires `apply` on the plan's `stack@env` and on every risk class in the plan, from one grant or several. `writ serve` decrypts the [sealed](../concepts/glossary.md) (encrypted with the environment's key) saved plan and runs `tofu apply` with `apply_role` and its own UID from `provider_uids`.

### Apply by ID

```
$ writ apply --remote 931d8c004160c9e54cd554d70d1df149
Run VL7RNRTHG3SYT7GRXC5O23VWV6 of plan 931d8c004160c9e54cd554d70d1df149 for dev (app), by alice (dev).
Apply: 1 added, 0 changed, 0 destroyed.
Run VL7RNRTHG3SYT7GRXC5O23VWV6 of plan 931d8c004160c9e54cd554d70d1df149 for dev (app), by alice (dev): applied at 2026-11-16T03:29:49Z.
```

Excerpt under `writ serve --dev`, 2026-11-16.

The CLI follows the run until it finishes, and writes the run's log to stderr as it goes: one line when OpenTofu starts, completes, or fails each resource, such as `random_pet.p: create complete after 2s`. Stdout still gets the run once it ends, so `--json` output is unchanged. Each poll asks `writ serve` to hold the request for at most 25 seconds, under the 60 seconds after which a load balancer commonly ends a request. When a poll gets no answer, or a `502`, `503`, or `504` page from a proxy, the CLI says so on stderr and polls again after 2 to 16 seconds; it stops after 10 such polls in a row. It exits 0 when the run applied and 1 when it failed. One Ctrl-C detaches without stopping the run on the server; inspect it later with `writ show --remote RUN`. A CI job can apply by ID only a plan of its own pipeline (same issuer, project, and pipeline, or a deduplicated plan shared with it), which enables pre-merge applies such as to staging.

### Apply after a merge

```sh
writ apply --remote --merged --env ENV --stack NAME --repo REPO --commit MERGED_SHA
```

Pass `--repo` and `--commit` from a `writ login` session (such as after merging a GitHub pull request). In GitLab CI, the commit comes from the token's `sha` and `--repo` is optional.

Writ applies the newest approved plan whose stack sources match the merged commit, and exits 0 with nothing to apply when a current `no-changes` plan matches. Under `apply_from = "default-branch"`, only a plan of the default branch matches, and a person applies it rather than a CI job; see [Apply only the default branch's plan](#apply-only-the-default-branchs-plan). The control plane enforces this gate, not the CI YAML: without an approved plan, the command refuses even if someone removed the approve job. Matching rules are in [How Writ works](../concepts/how-writ-works.md).

### Apply only the default branch's plan

Set `apply_from = "default-branch"` in `/etc/writ/serve`, or on one `repo` block ([Server config](../server/config.md#top-level-settings-and-blocks)), when your team's process is:

1. Any branch, merge request, or CLI session plans, and reviewers approve.
2. After the merge, plan the default branch. Writ does this automatically with `plan_default_branch = true`. CI can also plan the merged commit, and a person can use `writ plan --remote --default-branch` or **Plan again** in the control UI.
3. A person applies that plan with **Apply this plan** on its page in the [control UI](control-ui.md), or with `writ apply --remote ID`. CI never applies.

Under the setting, `writ serve` applies a plan only when it was planned from the repository's default branch and its commit is the branch head Writ last read, or a later head whose sources of the stack are the same. Applies by ID, `--merged`, `--yes`, and the control UI's button all follow the rule. `--merged` then matches only plans of the default branch, never the merge request's plan of the same sources.

Writ refuses any other plan with `409` `state`, and the plan page shows **Apply this plan** disabled with the same reason:

| Plan | Error |
| --- | --- |
| A branch's plan | `plan ID is of branch feat/y; repository infra applies only plans of its default branch, main: merge the change, then apply the plan of the merged commit` |
| A plan of a commit a person named with `--commit`, which records no branch | `plan ID is of a commit with no branch; repository infra applies only plans of its default branch, main: merge the change, then apply the plan of the merged commit` |
| A plan of the default branch after it moved | `plan ID is of main at abc1234, and main is now at def5678, whose sources of STACK differ: apply the plan of def5678` |
| A plan of files a client sent, such as under `writ serve --dev` | `plan ID is of files a client sent; this control plane applies only plans of a repository's default branch: merge the change, then apply the plan of the merged commit` |

A plan from `writ plan --remote --commit SHA` is refused even when `SHA` is the default branch's head, because the plan records the commit and no branch. Plan with `--default-branch` instead: Writ reads the head itself and records the branch, so the plan applies.

Under the setting, only a newer plan of the default branch makes a default branch plan stale. A merge request plan made after the merge leaves the merged commit's plan applicable. A plan from another branch only becomes stale when a newer plan of the same stack and environment comes from that branch. When Writ has linked a merge request to its merged plan, the review plan page links to the merged plan.

Set `plan_default_branch = true` at the top of the server config or in a `repo` block to enable automatic planning. It defaults to `false`. After a poll or a webhook sees a new default branch head, Writ saves a plan for each changed stack in each environment the stack lives in: one where Writ holds the stack's state, or where a plan of the stack that a person or CI started succeeded. A new stack gets its first default branch plan from CI or `writ plan --remote --default-branch`. It uses the stack's plan role and records Writ as the starter. The comparison includes local modules the stack uses.

Writ plans again when a tracked stack's live plan expires or an apply ends. When the result has no changes, Writ waits for another source change or apply. A refused plan is not retried until the next default branch head; a failed one is retried at most 3 times, 5 minutes apart, and only the first failure sends a `plan-failed` notification. A newer CI plan for the default branch supersedes the automatic plan.

When a plan needs approvals, the person who merged the change cannot approve it if Writ can identify them from the forge. Use the same issuer identity for sign-in and CI on that forge. On GitHub, give the forge's read token **Pull requests: read** to record the merger.

Merged code that nobody applied shows up in the next [drift check](drift.md): the overview's drift alert and the `drift` notification say "merged code not applied yet: apply the default branch's plan".

### Plan and apply in one command

On `writ serve --dev`, `writ apply --remote --yes` plans the current commit and applies it at once if it needs no approval. If approvals are required, it prints the plan and exits 1. With `--json`, stdout contains one document: the plan if nothing ran, or the run. A `no-changes` plan prints and exits 0 without a run. Interrupting while following leaves the run running and exits 1 with a failure document listing the run.

## When an answer is lost

A network drop or the 30-second request timeout can cut off an apply request after the server starts the run. `writ apply --remote` sends an idempotency key, so it asks the server what happened and attaches to the run on its own. If it can't reach the server, it prints the key and a follow-up command:

```sh
writ show --remote --request KEY
```

That command asks whether a run started, and closes the key if none did. Run it before you retry. Key and retry rules are in [API](../server/api.md).

## Override the approval rules

In an emergency, a person with `override` can apply without approvals by giving a reason of 10 to 500 characters:

```sh
writ apply --remote ID --override "bob on leave, rotate leaked key, OPS-112"
```

- `--override` skips approval rules only. You still need `apply` and every risk class of the plan, and mandatory Rego policy denies still block the apply.
- CI jobs can't use `--override`. If the plan already has its approvals, Writ refuses `--override` as `usage`.
- Writ records the reason on the run, the plan history, the audit log, the server log (`WARN`), and the stack state.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `403 denied: PRINCIPAL made plan ID and cannot approve it` | Authors can't approve their own plans. Ask a teammate with `approve`. |
| `403 denied: ... needs 1 approval` on a merged apply | The matching plan lacks approvals. Approve it, then rerun the job. |
| `409 state: plan ID changes no resource; there is nothing to approve or apply` | The plan is `no-changes`. Nothing needs approval or apply. |
| `409 state: plan ID is stale` or `expired` | A newer plan exists, state moved, or `plan_ttl` elapsed. Plan and approve again. |
| `409 saved-plan: no approved plan matches` | The stack files of the merged commit match no live approved plan. Plan the latest commit and approve it. |
| `409 state: plan ID is of branch ...; repository REPO applies only plans of its default branch` | The server sets `apply_from = "default-branch"`. Merge the change, then apply the default branch's plan of the merged commit. |
| `409 state: plan ID is of a commit with no branch; repository REPO applies only plans of its default branch` | You planned with `--commit` on a server that sets `apply_from = "default-branch"`. Plan with `writ plan --remote --stack NAME --default-branch`, or **Plan again** in the control UI, and apply that plan. |
| `409 state: plan ID is of main at ..., and main is now at ...` | The default branch moved on with other sources of the stack. Apply the plan of the newer commit. |
| `writ serve, or a proxy before it, answered 504; following run ID again in 4s.` on stderr | A load balancer ended a poll. The CLI keeps following the run; nothing to do. |
| `403 policy: policy refuses the apply` | A mandatory Rego policy denied it. `--override` doesn't bypass policy. Fix the code and plan again. |
| An approved plan returned to `pending` | An approval was withdrawn, a stricter approval rule now applies, or the issuer's `identity` was renamed. |
| `409 state: plan ID was rejected by WHO: REASON: plan again` | Someone rejected the plan. Read the reason, change the code if needed, and plan again. |
| `429` on apply | `limits.applies` concurrent applies are running ([API](../server/api.md)). |
| Connection dropped mid-request | Run the printed `writ show --remote --request KEY` before you retry. |

## Next steps

- [Control UI](control-ui.md): review masked plan diffs and approve plans in a browser.
- [Approval rules](../server/approval-rules.md): configure how many approvals a plan needs.
- [How Writ works](../concepts/how-writ-works.md): plan statuses, staleness checks, risk classes, and run records.
- [Errors](../cli/errors.md): error classes and exit codes.
