# Plan and apply

Preview a change before you merge it. After the merge, Writ plans the default branch. A person with an apply grant opens the plan and applies the [saved plan](../concepts/glossary.md).

See [How Writ works](../concepts/how-writ-works.md) for plan statuses, staleness checks, and risk classes.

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
- **Deduplicated plans:** Writ can link two preview pipelines to the same plan when they produce identical saved plans for the same commit and state.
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

The CLI follows the run until it finishes, and writes the run's log to stderr as it goes: one line when OpenTofu starts, completes, or fails each resource, such as `random_pet.p: create complete after 2s`. Stdout still gets the run once it ends, so `--json` output is unchanged. Each poll asks `writ serve` to hold the request for at most 25 seconds, under the 60 seconds after which a load balancer commonly ends a request. When a poll gets no answer, or a `502`, `503`, or `504` page from a proxy, the CLI says so on stderr and polls again after 2 to 16 seconds; it stops after 10 such polls in a row. It exits 0 when the run applied and 1 when it failed. One Ctrl-C detaches without stopping the run on the server; inspect it later with `writ show --remote RUN`.

### Apply only the default branch's plan

Merge the reviewed change. Writ plans each changed stack in the environments where it has state or a prior successful plan. This includes changes to local modules.

Open the default-branch plan in the [control UI](control-ui.md) and choose **Apply this plan**. From a signed-in CLI, run `writ apply --remote PLAN_ID`. The stack's sources must still match the default branch's current head. Writ treats review branch plans as previews. A newer preview leaves the default-branch plan applicable.

If an environment has no prior plan or state, choose **Plan again** or run `writ plan --remote --default-branch`. Writ also plans again when a tracked plan expires or an apply ends. See [Add a repository](../server/repositories.md#default-branch-planning).

When a plan needs approvals, the person who merged the change can't approve it if Writ identifies them from the Git host. Use the same issuer identity for sign-in and CI on that host. On GitHub, give the forge's read token **Pull requests: read** to record the merger.

## When an answer is lost

A network drop or the 30-second request timeout can cut off an apply request after the server starts the run. `writ apply --remote` sends an idempotency key, so it asks the server what happened and attaches to the run on its own. If it can't reach the server, it prints the key and a follow-up command:

```sh
writ show --remote --request KEY
```

That command asks whether a run started, and closes the key if none did. Run it before you retry. Key and retry rules are in [API](../server/api.md).

<a id="override-the-approval-rules"></a>

## Apply with an override

Use an [override](../concepts/glossary.md) when an [overridable policy](../policies/reference.md#how-policy-decisions-work) denies the apply. Your `apply` and `override` grants must each cover the stack, environment, and every risk class of the plan. Only people can use an override.

On the plan page, enter a reason of 10 to 500 characters and choose **Apply with override**. From the CLI, use the plan ID and pass the reason.

```sh
writ apply --remote ID --override "Emergency certificate rotation, OPS-112"
```

Mandatory policy denies and policy evaluation errors block an override. A plan that is ready to apply needs the normal apply action.

Writ shows the reason on the plan and run pages, records it in the audit log, and includes it in configured run notifications.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `403 denied: PRINCIPAL made plan ID and cannot approve it` | Authors can't approve their own plans. Ask a teammate with `approve`. |
| Plan status is `no-changes` | Nothing needs approval or apply. |
| A plan is stale or expired | A newer plan exists, state moved, or `plan_ttl` elapsed. Plan and approve again. |
| The server refuses a review branch plan | Merge the change and apply the plan Writ makes from the default branch. |
| The default branch moved after planning | The default branch moved on with other sources of the stack. Apply the plan of the newer commit. |
| `writ serve, or a proxy before it, answered 504; following run ID again in 4s.` on stderr | A load balancer ended a poll. The CLI keeps following the run; nothing to do. |
| A policy denies the apply | Read the policy results. Fix a mandatory deny and plan again. For eligible denies, use an override with a reason. |
| An approved plan returned to `pending` | An approval was withdrawn, a stricter approval rule now applies, or the issuer's `identity` was renamed. |
| A plan was rejected | Read the reason, change the code if needed, and plan again. |
| `429` on apply | `limits.applies` concurrent applies are running ([API](../server/api.md)). |
| Connection dropped mid-request | Run the printed `writ show --remote --request KEY` before you retry. |

## Next steps

- [Control UI](control-ui.md): review masked plan diffs and approve plans in a browser.
- [Approval rules](../server/approval-rules.md): configure how many approvals a plan needs.
- [How Writ works](../concepts/how-writ-works.md): plan statuses, staleness checks, risk classes, and run records.
- [Errors](../cli/errors.md): error classes and exit codes.
