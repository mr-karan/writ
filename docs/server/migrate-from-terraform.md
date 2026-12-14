# Migrate from Terraform

Move a Terraform stack onto Writ and OpenTofu 1.13.9 without rewriting the repository first.

## Before you begin

- `.tf` or `.tofu` files with a committed `.terraform.lock.hcl` ([Add a repository](repositories.md#repository-stack-and-prefix-rules)), using `backend "http" {}` or `backend "s3"` (literal attributes, `use_lockfile = true` or `dynamodb_table`).
- A signed-in person with `adopt` on `stack@env` if keeping state.
- [OpenTofu 1.13.9](https://opentofu.org/docs/intro/install/) locally if refreshing `.terraform.lock.hcl` now.

## Steps

### 1. Check provider sources

Omit `registry.terraform.io/` on `hashicorp/` providers (`source = "hashicorp/aws"`). Writ refuses explicit `registry.terraform.io/hashicorp/...` sources because OpenTofu can't run `-lockfile=readonly` on them; third-party providers can keep `registry.terraform.io`.

### 2. Keep or refresh `.terraform.lock.hcl`

`writ serve` translates a temporary copy of Terraform's lock file to `registry.opentofu.org` per run, leaving Git untouched and warning in the plan:

- **Non-`hashicorp/`:** Keeps committed hashes.
- **`hashicorp/`:** Drops Terraform hashes, verifies OpenTofu signatures on install, and pins hashes in memory until restart.
- **State reads:** Adoption and index refreshes remap `registry.terraform.io` addresses on a temporary state copy for `tofu show -json`.

To pin OpenTofu hashes in Git, run `tofu init` with OpenTofu 1.13.9 and commit `.terraform.lock.hcl`:

```
Warning: Dependency lock file entries automatically updated

OpenTofu automatically rewrote some entries in your dependency lock file:
  - registry.terraform.io/hashicorp/random => registry.opentofu.org/hashicorp/random

OpenTofu has been successfully initialized!
```

Excerpt of `tofu init -backend=false` with OpenTofu 1.13.9, 2026-11-17, on a Terraform 1.17.1 lock file (`hashicorp/random` 3.6.3).

### 3. Plan and adopt existing state

OpenTofu 1.13.9 plans cleanly against Terraform state (`registry.terraform.io` stays until the first apply).

1. Register the repo and run `writ plan --remote` (on S3, this records the serial and fails without a [secret set](../concepts/glossary.md)).
2. Run [`writ state adopt`](../use/adopt-state.md) with that serial or version and a reason.
3. Re-run `writ plan --remote` to confirm `No changes` (or expected diffs).

### 4. Move state into Writ's `http` backend

Writ's `http` backend [seals](../concepts/glossary.md) (encrypts with the environment's key) state in the control database with version history and audited writes. S3 works, but anyone with bucket access can write outside Writ.

Don't switch to `backend "http" {}` first, or Writ refuses the plan:

1. While the default branch uses `backend "s3"`, run [`writ state migrate`](../use/migrate-state.md) with a reason to copy the newest serial to `http` version 1.
2. Switch to `backend "http" {}`, merge, and run `writ plan --remote`.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Refused `registry.terraform.io/hashicorp/...` | Use `hashicorp/NAME`. |
| Unsupported backend or `cloud` block | Use `backend "http" {}` or `backend "s3"` with literal attributes and locking. |
| Refused `.tf.json` or `.terraform/` | Remove `.terraform/`; convert `.tf.json` to `.tf`/`.tofu`. |
| `no secret set for state version N` | Run [Adopt existing state](../use/adopt-state.md) (merge first if needed). |
| `run writ state migrate STACK --env ENV` | Revert `backend "http" {}` and run [Move a stack's state from S3 to Writ](../use/migrate-state.md). |

## Next steps

- [Adopt existing state](../use/adopt-state.md)
- [Move a stack's state from S3 to Writ](../use/migrate-state.md)
- [AWS roles, credentials, and S3 state](aws-credentials.md)
- [Add a repository](repositories.md)
