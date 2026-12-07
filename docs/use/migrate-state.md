# Move a stack's state from S3 to Writ

`writ state migrate` copies a stack's newest state from its S3 bucket into Writ's own `http` backend, where it's [sealed](../concepts/glossary.md) (encrypted with the environment's key) in the control database. After it, you switch the stack's code to `backend "http" {}`, and every plan, apply, and drift check reads the state from Writ.

Use it to move a stack off S3. Switching the code alone doesn't work: Writ would see an empty state on the `http` backend and plan to create every resource again, so Writ refuses that plan until the state is migrated.

## Before you begin

- You're a signed-in person (not a CI job) with `adopt` on `stack@env`. CI tokens are refused.
- The stack's code on the repository's default branch still has its `backend "s3"` block. The migration pulls the S3 object that this block points to.
- Writ has read the stack's newest serial: run `writ plan --remote` once if Writ never planned the stack.
- The newest serial has a [secret set](../concepts/glossary.md). A serial that an apply of Writ wrote has one. A serial written outside Writ, or before Writ planned the stack, needs [`writ state adopt`](adopt-state.md) first.
- No apply of the stack runs in that environment.

## 1. Run `writ state migrate`

```sh
writ state migrate app --env prod --reason "move app to the http backend, OPS-412"
```

The reason is 10 to 500 characters and goes into the [audit log](audit-log.md).

```
Migrated serial 6 of app@prod, lineage L, from S3 to state version 1 on writ serve's http backend, read with the backend block of infra at 4b825dc6.
The state index holds its 3 resources.
warning: the secret set holds each value the state marks sensitive and the environment's provider_env values; a secret the state holds where nothing marks it, as an address keyed by nonsensitive() of a variable before writ serve planned the stack, is not in it, and later plans and drift checks may show it
Next: switch the stack's code to backend "http" {} and merge it: writ serve now refuses each plan of the stack@env whose code keeps its state on S3, and never writes or deletes the S3 object.
```

Output of TestStateMigrate, 2026-12-03.

From this moment, Writ refuses each plan and apply of `app@prod` whose code still says `backend "s3"`.

## 2. Switch the code to `backend "http" {}`

Replace the stack's `backend "s3"` block with an empty `http` backend and merge it:

```hcl
terraform {
  backend "http" {}
}
```

The next `writ plan --remote` reads state version 1 and shows `No changes` when the objects match the state. The drift check of the default branch's head reads it too.

## 3. Retire the S3 object

Writ never writes or deletes the S3 object. It stays as it was at the migration, and Writ stops reading it. Once the stack plans cleanly on the `http` backend, you can archive or delete the object, and remove the stack's S3 permissions from the environment's `plan_role` and `apply_role`.

## What a migration does

The migration runs the same read as an [S3 adoption](adopt-state.md#what-an-adoption-does): in a `provider_uids` sandbox that takes a plan slot, `tofu state pull` with the `plan_role`, then `tofu show -json` with no credentials. The pulled serial and lineage must match the newest serial Writ recorded.

The mask starts from the serial's secret set and the environment's `provider_env`, and learns each value the state marks sensitive. In one transaction, Writ then:

- stores the pulled state, byte for byte, as the stack@env's state version 1, sealed exactly as the `http` backend seals a state an apply writes;
- seals the secret set for version 1;
- replaces the [state index](../concepts/glossary.md) with the state's resources;
- marks the stack@env as migrated, which also takes it off the timer that reads S3 states;
- writes a `state-migrate` audit row with the person, the stack@env, the serial, the lineage, and the reason.

Nothing commits when a newer serial was read, a state version, a migration, or an apply of the stack@env arrived while the migration ran. The request times out after 120 seconds.

## Move a stack to another repository

Use `writ state move` to keep a stack's HTTP state when you copy its code to a new repository or rename its directory in the same repository. Repeat the move for each environment where Writ keeps the stack's state. Sign in with `adopt` and `admin` on both stack names.

Choose an unused destination or a name that Writ previously moved state away from. Writ refuses destinations with HTTP state or with state it has read from a live S3 backend. Wait for running plans, applies, and locks on both names to end.

1. Copy the stack's code and lock file to the new directory. Keep `backend "http" {}` and the same resource addresses. Register the destination repository with Writ if needed and merge the copy. Leave the old directory in place. Hold applies for both names until you verify the move.
2. Move the state. Use each stack's full name, including its repository prefix when set.

   ```sh
   writ state move infra/app platform/app --env prod --reason "Move the app directory to the platform repository"
   ```

   Writ keeps the state version numbers, serials, and lineage. It supersedes live plans for both names and refuses new plans and applies under the old name. The audit log records the move and your reason.
3. Run `writ plan --remote` for the destination in that environment. Writ refuses plans that declare `backend "s3"` after the move. Check that the plan shows `No changes` before you proceed. If the plan shows changes, check your code and inputs before applying it.
4. Remove the old directory after the destination plans cleanly in every environment you moved.

To undo a move, reverse the two stack names and give a reason. Writ restores the state under the original name and refuses plans and applies under the name you moved it back from. That name stays disabled until you move state into it again. If the name you moved back from is a stack whose code keeps its state on S3, it cannot plan under that name again; rename its directory and Writ plans it under the new name.

## Get the state back out

`writ state pull` reads the newest state of a stack@env on the `http` backend, unsealed. It's the way out when Writ can't run the stack, for example to hand the state to `tofu` directly during an incident.

```sh
writ state pull app --env prod --reason "incident OPS-413, run tofu by hand" --out app.tfstate
```

```
Wrote state version 1 of app@prod, serial 6 of lineage L, to app.tfstate. It holds every secret of the state: delete it when you're done.
```

Output of TestStatePull, 2026-12-03.

- It needs `admin` on `stack@env` and a signed-in person. CI tokens are refused.
- The output holds every secret in the state, unmasked. `--out` creates a new file that only you can read (mode `0600`) and never replaces an existing file. Without `--out`, the state goes to stdout.
- Writ commits a `state-pull` audit row, with your reason, before it sends the state.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `409 state: serial N of the state of STACK@ENV on S3 has no secret set` | Run the `writ state adopt STACK --env ENV --serial N` command the error prints, then migrate again. |
| `409 state: the bucket holds serial N ... not serial M` | Someone wrote the S3 state since Writ last read it. Run `writ plan --remote`, adopt the new serial if the plan says it has no secret set, and migrate again. |
| `409 state: stack STACK keeps its state on backend http at the head of REPO` | The default branch already switched to `backend "http" {}`. Revert that switch, migrate, and switch again. |
| `409 state: STACK@ENV was migrated already` | Nothing to do: the state lives on the `http` backend. |
| `404 state: writ serve has read no serial` | Run `writ plan --remote` with the `backend "s3"` code, then migrate. |
| A plan fails with `run writ state migrate STACK --env ENV` | The code switched to `backend "http" {}` before the migration. Migrate first, with the default branch still on `backend "s3"`. |

## Next steps

- [Adopt a state](adopt-state.md): seal a secret set for a state Writ didn't write.
- [AWS roles, credentials, and S3 state](../server/aws-credentials.md): the `plan_role` that reads the S3 state.
- [Audit log](audit-log.md): find `state-migrate` and `state-pull` rows.
