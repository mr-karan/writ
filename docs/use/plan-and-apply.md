# Plan and apply

Plan a change before you merge it. After merging, Writ plans the default branch so someone with an `apply` grant can apply the [saved plan](../concepts/glossary.md). See [How Writ works](../concepts/how-writ-works.md) for plan statuses, staleness checks, and risk classes.

## Before you begin

- Running `writ serve` (or dev server from [Quick start](../get-started/quick-start.md)) with a [registered repository](../server/repositories.md).
- A [`writ login`](../cli/using-the-cli.md) session, dev server, or GitHub Actions / GitLab CI ID token.
- Grants for `plan`, `apply`, or `override` plus the plan's [risk classes](../concepts/glossary.md) (`writ whoami`).

## 1. Plan a commit

- **Local checkout** (from the stack's directory):

  ```sh
  writ plan --remote --env prod
  ```

  Writ derives repo and stack from the directory; omit `--env` when one readable environment has state (defaults to `dev` under `--dev`). The working tree must be clean under the repo's `path` with `HEAD` on a remote branch (`git branch -r --contains HEAD`). Don't pass `--repo` or `--commit` locally. Branch plans end `preview` and never apply.

- **In CI** (no checkout needed; on GitLab CI pass `--commit "$CI_COMMIT_SHA"`, `--repo` optional):

  ```sh
  writ plan --remote --env prod --stack app --repo infra --commit "$GITHUB_SHA" --slot-wait 15m
  ```

- **Default branch** from anywhere (same as **Plan again** in the [control UI](control-ui.md); CI can't use `--default-branch`):

  ```sh
  writ plan --remote --env prod --stack app --repo infra --default-branch
  ```

  `writ serve` reads the default branch's head from the Git host (`--repo` is optional when one repo has the stack).

Every plan fetches the commit, runs `tofu plan -lock=false`, masks secrets, evaluates policies, and returns a plan ID.

## 2. Apply a plan

After merging, Writ plans each changed stack (including local modules) in environments with state or a prior successful plan; for a new environment, run `writ plan --remote --default-branch` ([Add a repository](../server/repositories.md#default-branch-planning)).

Apply from the [control UI](control-ui.md) (**Apply this plan**) or by ID from a signed-in CLI:

```
$ writ apply --remote 931d8c004160c9e54cd554d70d1df149
Run VL7RNRTHG3SYT7GRXC5O23VWV6 of plan 931d8c004160c9e54cd554d70d1df149 for dev (app), by alice (dev).
Apply: 1 added, 0 changed, 0 destroyed.
Run VL7RNRTHG3SYT7GRXC5O23VWV6 of plan 931d8c004160c9e54cd554d70d1df149 for dev (app), by alice (dev): applied at 2026-11-16T03:29:49Z.
```

Excerpt under `writ serve --dev`, 2026-11-16.

- **Grants and isolation:** Needs `apply` on `stack@env` and every plan risk class. Writ decrypts the [sealed](../concepts/glossary.md) (encrypted with the environment's key) saved plan and runs `tofu apply` with `apply_role` and a `provider_uids` UID.
- **Default branch only:** Review-branch plans save no plan and never apply; sources must still match the default branch's head.
- **Follow, detach, retry:** Progress streams to stderr (keeping stdout clean for `--json`), exiting `0` on apply or `1` on failure. Ctrl-C detaches without stopping the run (`writ show --remote RUN` inspects it). Polls wait at most 25s and retry up to 10 consecutive `502`/`503`/`504` or dropped responses (2s to 16s backoff). A plan applies at most once: if a connection drops or hits the 30s timeout mid-request, re-running `writ apply --remote` returns the started run ([API](../server/api.md#repeating-an-apply-request)).

## Apply with an override

When an [overridable policy](../policies/reference.md#how-policy-decisions-work) denies an apply, a person holding `apply` and `override` grants for the target and risk classes can give a 10 to 500 character reason via **Apply with override** or the CLI:

```sh
writ apply --remote ID --override "Emergency certificate rotation, OPS-112"
```

Mandatory denies and evaluation errors can't be overridden. The reason appears on plan/run pages, in the audit log, and in run notifications.

## Two stacks manage one resource

A plan page and a stack's **Resources** tab warn when another stack's state holds the same resource. Each stack can undo or destroy what the other sets. It happens when a resource is imported into a new stack and never removed from the old one.

Keep the resource in one stack. In the other, delete its `resource` block and forget it, which leaves the real object in place:

```hcl
removed {
  from = aws_security_group.web

  lifecycle {
    destroy = false
  }
}
```

A `removed` block can't name one key of `for_each` or `count`. To forget one instance, first move it to its own address with a `moved` block, then forget that address. The plan then says `forget`, not `delete`.

Writ compares ARNs, AWS resource IDs, Route 53 record IDs, and S3 bucket names in each stack's [state index](../concepts/glossary.md). It can't detect shared resources of other providers, or AWS resources known only by a name, such as an attached IAM policy, because two accounts or clusters can each have one of that name. It names only stacks you can read, and counts the others.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `no-changes` plan | Nothing to apply. |
| Stale or expired plan | Newer plan exists, state moved, or `plan_ttl` elapsed; plan again. |
| `... is not in a Git work tree` | Run `writ plan` from the stack directory in a Git clone. |
| `... not in a Git work tree that git will read` | Follow git's message (for `dubious ownership`, run `git config --global --add safe.directory PATH`). |
| `commit ... is on no remote branch; push it` | Push the commit or run `git fetch`. |
| `the work tree differs from commit ...` | Commit or stash changes under the repo's `path`. |
| `--commit is for CI jobs` | Omit `--repo` and `--commit` locally, or use `--default-branch`. |
| Review-branch plan refused | Merge first, then apply the default-branch plan. |
| Default branch changed after planning | Open the newer plan, click **Plan again**, or run the refusal's command. |
| `answered 504; following run ID again` | A proxy ended a poll; the CLI keeps following. |
| Policy denies apply | Fix mandatory denies and plan again, or override eligible denies. |
| Historical `rejected` plan | Read the plan timeline and plan again. |
| `429` on apply | `limits.applies` concurrent applies are running ([API](../server/api.md)). |
| Connection dropped mid-request | Re-run `writ apply --remote PLAN_ID`; it returns the started run. |

## Next steps

- [Control UI](control-ui.md): review masked diffs and apply in a browser.
- [How Writ works](../concepts/how-writ-works.md): plan statuses, staleness, risk classes, and runs.
- [Errors](../cli/errors.md): error classes and exit codes.
