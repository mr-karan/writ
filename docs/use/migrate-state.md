# Move a stack's state from S3 to Writ

`writ state migrate` copies a stack's newest S3 state into Writ's `http` backend, [sealed](../concepts/glossary.md) (encrypted with the environment's key) in the control database. Don't switch code to `backend "http" {}` first, or Writ refuses the plan until you migrate.

## Before you begin

- Sign in as a person with `adopt` on `stack@env` (CI tokens refused), with no apply running.
- Keep `backend "s3"` on the default branch.
- Record the newest serial (`writ plan --remote`) and ensure it has a [secret set](../concepts/glossary.md) (run [`writ state adopt`](adopt-state.md) first if written outside Writ).

## 1. Run `writ state migrate`

Pass a 10 to 500 character `--reason` (recorded in the [audit log](audit-log.md)):

```sh
writ state migrate app --env prod --reason "move app to the http backend, OPS-412"
```

```
Migrated serial 6 of app@prod, lineage L, from S3 to state version 1 on writ serve's http backend, read with the backend block of infra at 4b825dc6.
The state index holds its 3 resources.
warning: the secret set holds each value the state marks sensitive and the environment's provider_env values; a secret the state holds where nothing marks it, as an address keyed by nonsensitive() of a variable before writ serve planned the stack, is not in it, and later plans and drift checks may show it
Next: switch the stack's code to backend "http" {} and merge it: writ serve now refuses each plan of the stack@env whose code keeps its state on S3, and never writes or deletes the S3 object.
```

Output of TestStateMigrate, 2026-12-03.

Writ now refuses plans or applies of `app@prod` declaring `backend "s3"`.

## 2. Switch the code to `backend "http" {}`

```hcl
terraform {
  backend "http" {}
}
```

Merge this change and run `writ plan --remote` to read version 1 and confirm `No changes`. Drift checks also read from Writ.

## 3. Retire the S3 object

Writ never modifies or deletes the S3 object and stops reading it. Once `http` plans succeed, archive or delete the object and drop its S3 permissions from `plan_role` and `apply_role`.

## What a migration does

Migration runs the same sandboxed S3 read as [adoption](adopt-state.md#what-an-adoption-does) (120s timeout), seeding the mask with the serial's secret set and `provider_env`. In one transaction, Writ stores the pulled state byte-for-byte as sealed version 1, seals its secret set, replaces the [state index](../concepts/glossary.md), marks `stack@env` migrated (stopping S3 polling), and writes a `state-migrate` audit row. Concurrent writes, migrations, or applies abort the commit.

## Move a stack to another repository

Use `writ state move` to keep HTTP state when moving or renaming a stack directory (repeat per environment; requires a person with `adopt` and `admin` on both names). The destination must be unused or previously vacated by a move (no HTTP or recorded S3 state), with no active plans, applies, or locks on either name.

1. Copy stack code and lock file (keeping `backend "http" {}` and resource addresses), register the destination repo if needed, merge, leave the old directory in place, and hold applies on both names.
2. Move state with full stack names (including repo prefix):

   ```sh
   writ state move infra/app platform/app --env prod --reason "Move the app directory to the platform repository"
   ```

   Writ keeps versions, serials, and lineage, supersedes live plans on both names, blocks plans/applies under the old name, and audits the move.
3. Run `writ plan --remote` on the destination (`backend "s3"` is refused) and verify `No changes`.
4. Delete the old directory once every moved environment plans cleanly.

To undo, swap the names with a `--reason`. The vacated name stays disabled until state moves back into it; an S3 stack can't reuse that name and must be renamed.

## Get the state back out

`writ state pull` exports the newest `http` state unsealed (for manual `tofu` during incidents):

```sh
writ state pull app --env prod --reason "incident OPS-413, run tofu by hand" --out app.tfstate
```

```
Wrote state version 1 of app@prod, serial 6 of lineage L, to app.tfstate. It holds every secret of the state: delete it when you're done.
```

Output of TestStatePull, 2026-12-03.

- Requires a signed-in person with `admin` (no CI tokens); commits a `state-pull` audit row before sending state.
- Output contains unmasked secrets. `--out` writes a new `0600` file without overwriting; omit for stdout.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `409 state: serial N ... has no secret set` | Run the printed `writ state adopt` command, then retry. |
| `409 state: the bucket holds serial N ... not M` | Run `writ plan --remote`, adopt if needed, then retry. |
| `409 state: stack STACK keeps its state on backend http` | Revert `backend "http" {}`, migrate, then switch again. |
| `409 state: STACK@ENV was migrated already` | State is already on `http`. |
| `404 state: writ serve has read no serial` | Plan on `backend "s3"`, then retry. |
| `run writ state migrate STACK --env ENV` | Migrate while default branch still uses `backend "s3"`. |

## Next steps

- [Adopt a state](adopt-state.md)
- [AWS roles, credentials, and S3 state](../server/aws-credentials.md)
- [Audit log](audit-log.md)
