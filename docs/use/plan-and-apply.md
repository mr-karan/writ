# Plan and apply

Plan a change before you merge it. After the merge, Writ plans the default branch. A person with an apply grant opens the plan and applies the [saved plan](../concepts/glossary.md).

See [How Writ works](../concepts/how-writ-works.md) for plan statuses, staleness checks, and risk classes.

## Before you begin

- A running `writ serve` (or `writ serve --dev`) with your [repository added](../server/repositories.md).
- A [`writ login`](../cli/using-the-cli.md) session, a dev server, or a GitHub Actions or GitLab CI ID token.
- Grants for the action (`plan`, `apply`, or `override`) and for the plan's [risk classes](../concepts/glossary.md). Check your grants with `writ whoami`.

## 1. Plan a commit

1. From a clean Git working tree of a registered repository, run:

   ```sh
   writ plan --remote --env prod
   ```

   Run it from the stack's directory. Writ sends the checked-out commit when:

   - the repository is registered and the stack sits under its `path`;
   - no file under the repository's `path` differs from `HEAD`;
   - for a remote Git host, a remote branch in your clone contains the commit (`git branch -r --contains HEAD`). Push the commit, or run `git fetch` if someone else pushed it.

   Writ works out the repository and the stack from the directory. If you pass `--stack`, it must match the stack's name there. Don't pass `--repo` or `--commit`: either one selects a commit to plan, which only a CI job can do. You can leave out `--env` when exactly one environment has state you can read for the stack. Under `writ serve --dev`, `--env` defaults to `dev`.

   A plan of a branch is a preview. Writ applies only plans of the default branch.

2. In CI, with no checkout, pass `--stack` and `--commit`:

   ```sh
   writ plan --remote --env prod --stack app --repo infra --commit "$GITHUB_SHA" --slot-wait 15m
   ```

   On GitLab CI, pass `--commit "$CI_COMMIT_SHA"` (`--repo` is optional in GitLab CI).

3. To plan what's merged, from anywhere, pass `--default-branch`:

   ```sh
   writ plan --remote --env prod --stack app --repo infra --default-branch
   ```

   `writ serve` reads the newest commit of the repository's default branch from the Git host itself, so you send no commit and it never plans a stale one. The plan records that branch as its ref. `--repo` is optional when one repository has the stack. **Plan again** in the [control UI](control-ui.md) sends the same request. A CI job always plans its own commit and can't use the flag.

`writ serve` fetches the commit from the Git host, runs `tofu plan -lock=false`, masks secrets, evaluates policies, and returns the plan ID.

## 2. Apply a plan

Applying requires `apply` on the plan's `stack@env` and on every risk class in the plan, from one grant or several. `writ serve` decrypts the [sealed](../concepts/glossary.md) (encrypted with the environment's key) saved plan and runs `tofu apply` with `apply_role` and its own UID from `provider_uids`.

### Apply by ID

```
$ writ apply --remote 931d8c004160c9e54cd554d70d1df149
Run VL7RNRTHG3SYT7GRXC5O23VWV6 of plan 931d8c004160c9e54cd554d70d1df149 for dev (app), by alice (dev).
Apply: 1 added, 0 changed, 0 destroyed.
Run VL7RNRTHG3SYT7GRXC5O23VWV6 of plan 931d8c004160c9e54cd554d70d1df149 for dev (app), by alice (dev): applied at 2026-11-16T03:29:49Z.
```

Excerpt under `writ serve --dev`, 2026-11-16.

The CLI follows the run until it finishes, and writes the run's log to stderr as it goes: one line when OpenTofu starts, completes, or fails each resource, such as `random_pet.p: create complete after 2s`. Stdout still gets the run once it ends, so `--json` output is unchanged.

Each poll asks `writ serve` to hold the request for at most 25 seconds, under the 60 seconds after which a load balancer commonly ends a request. When a poll gets no answer, or a `502`, `503`, or `504` page from a proxy, the CLI says so on stderr and polls again after 2 to 16 seconds; it stops after 10 such polls in a row. It exits 0 when the run applied and 1 when it failed. One Ctrl-C detaches without stopping the run on the server; inspect it later with `writ show --remote RUN`.

### Apply only the default branch's plan

Review and merge the change on the Git host. Writ plans each changed stack in the environments where it has state or a prior successful plan. This includes changes to local modules.

Open the default-branch plan in the [control UI](control-ui.md) and choose **Apply this plan**. From a signed-in CLI, run `writ apply --remote PLAN_ID`. The stack's sources must still match the default branch's current head. Writ won't apply a review-branch plan: it ends `preview` and keeps no saved plan. A newer review-branch plan leaves the default-branch plan applicable.

If an environment has no prior plan or state, choose **Plan again** or run `writ plan --remote --default-branch`. Writ also plans again when a tracked plan expires or an apply ends. See [Add a repository](../server/repositories.md#default-branch-planning).

## When an answer is lost

A network drop or the 30-second request timeout can cut off an apply request after the server starts the run. A plan applies at most once, so `writ apply --remote` sends the same request again and follows the run the server answers with. If it still gets no answer, run the same command again: it starts no second run. The retry rules are in [API](../server/api.md#repeating-an-apply-request).

## Apply with an override

Use an [override](../concepts/glossary.md) when an [overridable policy](../policies/reference.md#how-policy-decisions-work) denies the apply. Your `apply` and `override` grants must each cover the stack, environment, and every risk class in the plan. Only people can use an override.

On the plan page, enter a reason of 10 to 500 characters and choose **Apply with override**. From the CLI, use the plan ID and pass the reason.

```sh
writ apply --remote ID --override "Emergency certificate rotation, OPS-112"
```

Mandatory policy denies and policy evaluation errors block an override. A plan that is ready to apply needs the normal apply action.

Writ shows the reason on the plan and run pages, records it in the audit log, and includes it in configured run notifications.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Plan status is `no-changes` | Nothing to apply. |
| A plan is stale or expired | A newer plan exists, state moved, or `plan_ttl` elapsed. Plan again. |
| `... is not in a Git work tree` | The directory isn't inside a Git clone. Run `writ plan` from the stack's directory in your clone. |
| `... is not in a Git work tree that git will read: ...` | The error ends with what git printed. For `detected dubious ownership`, such as a repository on a container mount that another user owns, run `git config --global --add safe.directory PATH`. |
| `commit 1a2b3c4d is on no remote branch; push it` | Push the commit. If it is pushed already, run `git fetch` so a remote branch in your clone contains it. |
| `the work tree differs from commit ...` | Commit or stash the changes under the repository's `path`. |
| `--commit is for CI jobs` | Leave out `--repo` and `--commit`, and run `writ plan` from the stack's directory, or plan the default branch with `--default-branch`. |
| The server refuses a review branch plan | Merge the change and apply the plan Writ creates from the default branch. |
| The default branch changed the stack's sources after planning | In the control UI, follow the link to the current plan or choose **Plan again**. In the CLI, use the command in the refusal. |
| A branch plan failed in CI | Fix the cause and rerun the plan on the branch. The CLI suggests `--default-branch` when retrying a plan of the default branch. |
| `writ serve, or a proxy before it, answered 504; following run ID again in 4s.` on stderr | A load balancer ended a poll. The CLI keeps following the run; nothing to do. |
| A policy denies the apply | Read the policy results. Fix a mandatory deny and plan again. For eligible denies, use an override with a reason. |
| A historical plan has status `rejected` | Read the plan timeline for the reason and plan again. |
| `429` on apply | `limits.applies` concurrent applies are running ([API](../server/api.md)). |
| Connection dropped mid-request | Run the same `writ apply --remote PLAN_ID` again. It returns the plan's run if one started. |

## Next steps

- [Control UI](control-ui.md): review masked plan diffs and apply merged changes in a browser.
- [How Writ works](../concepts/how-writ-works.md): plan statuses, staleness checks, risk classes, and runs.
- [Errors](../cli/errors.md): error classes and exit codes.
