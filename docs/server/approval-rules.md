# Configure approval rules

Require teammates to approve a plan before `writ serve` applies it. Approving a merge request authorizes merging code; approving a Writ plan authorizes applying that exact plan with the environment's `apply_role`.

For approving plans, self-approval rules, withdrawing approvals, and overrides, see [Plan and apply](../use/plan-and-apply.md).

## Before you begin

- A team's `writ serve` with teams and grants ([Sign in and access](sign-in-and-access.md)).
- Reviewers granted `approve` on the stacks and environments they review.

## Set how many approvals a plan needs

1. Add `approval` blocks to `/etc/writ/serve`, matched by stack pattern, environment, and risk class:

   ```hcl
   approval {
     stacks = ["*"]
     envs   = ["prod"]
     risks  = ["create", "update", "replace", "delete", "data-loss"]
     need   = 1
   }

   approval {
     stacks = ["*"]
     envs   = ["*"]
     risks  = ["delete", "data-loss"]
     need   = 1
   }
   ```

2. Validate the rules with `writ serve --check`, which prints each rule:

   ```
   approvals: rule 1: app in prod with create update replace delete data-loss needs 1
   ```

3. Restart `writ serve`.

## How rules combine

- Writ takes the highest `need` (`0` to `10`) among all matching rules, even when it's `0`.
- A plan with changes that no rule matches needs 1 approval from someone other than its author. With no `approval` blocks, every plan with changes needs 1.
- A plan with no risk classes needs no approval. A plan that changes nothing ends `no-changes` ([How Writ works](../concepts/how-writ-works.md)).
- `stacks` uses [stack patterns](config.md#stack-patterns) (`*` matches within one path segment; `**` matches any number of segments, so `data/**` matches `data` and everything under it). `envs` lists configured environment names or `["*"]`.
- `risks` lists one or more risk classes: `create`, `update`, `replace`, `delete`, `data-loss`. See [How Writ works](../concepts/how-writ-works.md) for how OpenTofu actions map to risk classes.
- Writ records the required count at plan time, re-evaluates current rules at apply time, and takes the larger. Stricter rules apply immediately to existing plans.

## Let a stack apply without approval

A rule with `need = 0` lets the plans it matches apply with no approval, for example a sandbox environment:

```hcl
approval {
  stacks = ["**"]
  envs   = ["sandbox"]
  risks  = ["create", "update", "replace", "delete", "data-loss"]
  need   = 0
}
```

A stricter rule that matches the same plan still wins. With `envs = ["*"]`, this rule lets every plan that no stricter rule matches apply with no approval.

`writ serve --check` lists each environment where a plan with changes can match no rule, because no rule for every stack (`**`) covers all of `create`, `update`, `replace`, and `delete` there:

```
approvals: rule 1: * in prod with create update replace delete data-loss needs 1
approvals: rule 2: * in * with delete data-loss needs 1
approvals: in env prod, staging, a plan with changes that no rule matches needs 1 approval from someone other than its author; earlier versions needed none, and an approval rule with need = 0 keeps that
```

Output of `writ serve --check` on the [sample config](config.md#sample-config), 2026-12-01. In `prod`, a stack under a slash, such as `data/pg`, matches no rule, since `*` matches one path segment.

## Grants for approvers and CI

A person with an `override` grant can apply a plan that lacks approvals. The grant must cover the stack, environment, and each risk class. Writ counts the approvals the plan already has and evaluates the apply policy with those approvals. Use a mandatory policy when the approvals it requires must hold during an override. See [Apply with an override](../use/plan-and-apply.md#apply-with-an-override).

Which teams can hold `approve`, `override`, and `adopt` is in [Sign-in and access: Grants and admin](sign-in-and-access.md#grants-and-admin). Give issuers for the same Git host or IdP the same `identity` so a plan author can't approve their own CI plan ([Who a person is](sign-in-and-access.md#who-a-person-is)).

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `--check` refuses an `approve` grant to a CI team | Match the team on a user claim (`user_access_level`, `user_id`, or `user_login`). |
| `--check` refuses `override` or `adopt` on a CI team | Grant `override` and `adopt` only to teams on a `people` issuer. |

For approval and apply errors when approving a plan, see [Plan and apply](../use/plan-and-apply.md).

## Next steps

- [Plan and apply](../use/plan-and-apply.md): approve, withdraw, apply, and override plans.
- [How Writ works](../concepts/how-writ-works.md): plan statuses, risk classes, and stale-plan checks.
- [Sign in and access](sign-in-and-access.md): issuers, person IDs, teams, and grants.
- [Server config](config.md#team-grant-and-approval): complete `approval` key reference.
