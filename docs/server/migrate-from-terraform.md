# Migrate from Terraform

Move an existing Terraform stack onto Writ and OpenTofu 1.13.9 without rewriting the repository first. Each stack needs `.tf` or `.tofu` files, a committed `.terraform.lock.hcl`, and either `backend "http" {}` or `backend "s3"` ([Add a repository](repositories.md#repository-stack-and-prefix-rules)).

## Before you begin

- [OpenTofu 1.13.9](https://opentofu.org/docs/intro/install/) installed locally if you want to refresh `.terraform.lock.hcl` now.
- Stack backend configured as `backend "s3"` (literal attributes only, with `use_lockfile = true` or `dynamodb_table`) or ready to switch to `backend "http" {}`.
- A signed-in person with `adopt` on `stack@env` if keeping existing state.

## Steps

### 1. Check your provider sources

Omit the registry host on `hashicorp/` providers (write `source = "hashicorp/aws"`, not `"registry.terraform.io/hashicorp/aws"`). Writ refuses explicit `registry.terraform.io/hashicorp/...` sources because OpenTofu can't initialize them with `-lockfile=readonly`. Third-party providers outside `hashicorp/` can keep `registry.terraform.io` sources.

### 2. Keep or refresh `.terraform.lock.hcl`

You can keep Terraform's existing lock file while migrating. For each run, `writ serve` translates a temporary copy of `.terraform.lock.hcl` from `registry.terraform.io` to `registry.opentofu.org` at the same versions, leaving Git untouched and noting translated providers in plan warnings:

- **Non-`hashicorp/` providers:** Keep their committed hashes (OpenTofu serves the same author archives).
- **`hashicorp/` providers:** Drop Terraform's hashes (OpenTofu builds differ), verify OpenTofu registry signatures on install, and pin the installed hashes in memory for later runs and applies (re-fetched once after server restart).
- **State reads:** State adoption and index refreshes remap `registry.terraform.io` provider addresses on a temporary state copy for `tofu show -json`.

When you're ready to pin OpenTofu's own build hashes in Git, run `tofu init` with OpenTofu 1.13.9 and commit `.terraform.lock.hcl`:

```
Initializing provider plugins...
- Reusing previous version of hashicorp/random from the dependency lock file
- Installing hashicorp/random v3.6.3...
- Installed hashicorp/random v3.6.3 (signed, key ID 0C0AF313E5FD9F80)

Providers are signed by their developers.
If you'd like to know more about provider signing, you can read about it here:
https://opentofu.org/docs/cli/plugins/signing/

OpenTofu has made some changes to the provider dependency selections recorded
in the .terraform.lock.hcl file. Review those changes and commit them to your
version control system if they represent changes you intended to make.


Warning: Dependency lock file entries automatically updated

OpenTofu automatically rewrote some entries in your dependency lock file:
  - registry.terraform.io/hashicorp/random => registry.opentofu.org/hashicorp/random

The version selections were preserved, but the hashes were not because the
OpenTofu project's provider releases are not byte-for-byte identical.

OpenTofu has been successfully initialized!
```

Output of `tofu init -backend=false` with OpenTofu 1.13.9, 2026-11-17, in a stack requiring `hashicorp/random` 3.6.3 with a lock file written by Terraform 1.17.1 (closing lines omitted).

### 3. Plan the stack and adopt its existing state

OpenTofu 1.13.9 plans cleanly against state written by Terraform (providers at `registry.terraform.io` stay unchanged in backend state until the first OpenTofu apply).

1. Confirm the stack uses `backend "http" {}` or `backend "s3"`.
2. Register the repository and run `writ plan --remote`. On S3, this records the current serial and fails because no [secret set](../concepts/glossary.md) exists yet.
3. Run [`writ state adopt`](../use/adopt-state.md) with that serial or version and a reason.
4. Run `writ plan --remote` again to confirm `No changes` (or expected diffs) and a default-branch plan.

### 4. Move the state into Writ's `http` backend

Keep each stack's state in Writ's `http` backend when you can: Writ [seals](../concepts/glossary.md) (encrypts with the environment's key) it in the control database, keeps its versions, and records every write as an audited apply. A stack on S3 keeps working, but anyone with access to the bucket can write its state outside Writ.

Don't switch the code to `backend "http" {}` first. Writ would see no state there and plan to create every resource again, so it refuses that plan. Instead:

1. With the default branch still on `backend "s3"`, run [`writ state migrate`](../use/migrate-state.md) with a reason. It copies the newest serial into the `http` backend as state version 1.
2. Switch the stack's code to `backend "http" {}` and merge it.
3. Run `writ plan --remote` to confirm `No changes`.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Refused for `source = "registry.terraform.io/hashicorp/..."` | Remove the `registry.terraform.io/` prefix so the source is `hashicorp/NAME`. |
| Refused for unsupported backend or `cloud` block | Migrate from `cloud {}`, `local`, or other backends to `backend "http" {}` or `backend "s3"` with literal attributes and locking. |
| Refused for `.tf.json` or `.terraform/` | Remove committed `.terraform/` directories and convert `.tf.json` to HCL `.tf` or `.tofu`. |
| First plan fails with `no secret set for state version N` | Expected for pre-existing state Writ didn't write; follow [Adopt existing state](../use/adopt-state.md). If the error says no default branch has the stack yet, merge first: Writ adopts the state once the stack is on the default branch. |
| A plan fails with `run writ state migrate STACK --env ENV` | The code switched to `backend "http" {}` before the state moved; follow [Move a stack's state from S3 to Writ](../use/migrate-state.md). |

## Next steps

- [Adopt existing state](../use/adopt-state.md): seal a secret set for existing state.
- [Move a stack's state from S3 to Writ](../use/migrate-state.md): copy the S3 state into the `http` backend.
- [AWS roles, credentials, and S3 state](aws-credentials.md): configure `plan_role` and `apply_role` for S3 state.
- [Add a repository](repositories.md): stack file and module-source rules.
