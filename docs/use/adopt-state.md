# Adopt a state

State written outside `writ serve` has no [secret set](../concepts/glossary.md), causing plans to fail with `no secret set for state version N of stack@env` and drift checks to report `drift unknown`. Run `writ state adopt` to [seal](../concepts/glossary.md) (encrypt with the environment's key) its secret set and populate the [state index](../concepts/glossary.md) after outside S3 applies, onboarding existing S3 state, or upgrading from pre-secret-set state. To leave S3 permanently, adopt if needed, then [migrate state to Writ](migrate-state.md).

## Before you begin

- Sign in as a person with `adopt` on `stack@env` (`writ serve --check` and `POST /v1/state/adopt` refuse CI tokens).
- Audit the stack for `nonsensitive()`, `external` data sources, and provisioners ([The risk you take](#the-risk-you-take)).
- For an unplanned S3 stack, merge to the default branch and run `writ plan --remote` once to record its serial (MR plans record nothing).

## 1. Run `writ state adopt`

Pass the newest HTTP `--version` or S3 `--serial` and a 10 to 500 character `--reason`:

```sh
writ state adopt app --env prod --serial 3 --reason "a tofu apply from a laptop, OPS-311"
writ state adopt app --env prod --version 7 --reason "state from before secret sets, OPS-312"
```

```
Adopted serial 3 of app@prod, lineage b7937cd1-a438-5711-a2f6-1ce954513d64: writ serve sealed a secret set with it, read with the providers of infra at 08d5592b.
The state index holds its 3 resources.
warning: the secret set holds each value the state marks sensitive and the environment's provider_env values; a secret the state holds where nothing marks it, as an address keyed by nonsensitive() of a variable before writ serve planned the stack, is not in it, and later plans and drift checks may show it
```

Output of a real run against a local S3 stand-in, 2026-11-15.

## 2. Re-plan the stack

Run `writ plan --remote` and apply the new plan (failed plans stay failed; the [control UI](control-ui.md) prints the exact adopt command). Writ refuses adoption if the version/serial isn't newest, already has a secret set, an apply is running, or no state is known.

## What an adoption does

Adoption reads default-branch head in a `provider_uids` sandbox (one plan slot, 120s timeout) without mutating state:

- **HTTP:** `tofu init -backend=false` + `tofu show -json` (no cloud credentials, `provider_env`, or state token).
- **S3:** offline `init`, `tofu state pull` via `plan_role` (matching serial/lineage), then `tofu show -json` without credentials.

Seeded with `provider_env`, the mask collects sensitive values/outputs and index rows. One serialized transaction seals the secret set, writes index rows, and logs a `state-adopt` audit row; concurrent writes or applies abort it. Failures log only step and exit code; success marks drift due.

## The risk you take

Adoption learns only values marked sensitive in state plus `provider_env`. Unmarked secrets (like an address keyed by `nonsensitive()` before Writ ran) aren't captured and can appear in later plans or drift checks.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `403 denied` from CI | Sign in (`writ login`) as a person with `adopt`. |
| `409 state: state version N is not its newest` | Plan to record the latest S3 serial (or check UI) and adopt it. |
| `409 state: an apply of STACK@ENV runs` | Wait for the apply to finish. |
| Timeout after 120 seconds | Check S3 and plugin cache reachability from `writ serve`. |

## Next steps

- [Secrets and the mask](../server/secrets.md)
- [Migrate from Terraform](../server/migrate-from-terraform.md)
- [Drift checks](drift.md)
- [Move a stack's state from S3 to Writ](migrate-state.md)
