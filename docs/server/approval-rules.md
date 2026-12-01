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

- Writ takes the highest `need` (`1` to `10`) among all matching rules.
- A plan with no risk classes needs no approval. A plan that changes nothing ends `no-changes` ([How Writ works](../concepts/how-writ-works.md)).
- With no `approval` blocks, no plan needs approval.
- `stacks` uses [stack patterns](config.md#stack-patterns) (`*` matches within one path segment; `**` matches any number of segments, so `data/**` matches `data` and everything under it). `envs` lists configured environment names or `["*"]`.
- `risks` lists one or more risk classes: `create`, `update`, `replace`, `delete`, `data-loss`. See [How Writ works](../concepts/how-writ-works.md) for how OpenTofu actions map to risk classes.
- Writ records the required count at plan time, re-evaluates current rules at apply time, and takes the larger. Stricter rules apply immediately to existing plans.

## Grants for approvers and CI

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
