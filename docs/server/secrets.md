# Secrets and the mask

`writ serve` never stores raw OpenTofu output. Every document leaving a run passes through Writ's mask, which hides OpenTofu `sensitive` marks and every secret Writ knows. Unmarked values show to anyone who can read the plan or state, whatever the attribute name.

> **Warning:** Read [Limits](#limits) before relying on the mask for sensitive stacks.

## Keep secrets out of output

1. Mark every secret variable `sensitive = true`.
2. Pass provider credentials through `provider_env` files instead of HCL literals ([AWS roles, credentials, and S3 state](aws-credentials.md)).
3. Don't wrap hashed, encoded, or derived secrets in `nonsensitive()`, since the mask can't invert them.
4. Review plans normally: known secrets show as `(sensitive)`, while changed sensitive paths stay listed.

## How it works

The mask filters masked plans (API, UI, CLI, policy input), plan and apply text/events, [state index](../concepts/how-writ-works.md) rows, [state reads](#state-reads), failure diagnostics, and [egress](run-isolation.md#configure-egress-filtering) hostnames.

Each run seeds a fresh mask with `provider_env` (or `TF_VAR_*` under `--dev`), the state version's [sealed](../concepts/glossary.md) (encrypted with the environment's key) secret set, and temporary AWS `SecretAccessKey`/`SessionToken` values from the [credential broker](aws-credentials.md#loopback-credential-endpoint-and-cloudtrail) (`AccessKeyId` stays visible for CloudTrail; STS credentials aren't saved in secret sets).

The mask then applies three rules:

| Rule | Behavior |
| --- | --- |
| 1. OpenTofu's marks | Replaces `sensitive` values (before/after) with `(sensitive)` and learns them plus every `sensitive = true` variable (all strings, numbers >= 6 chars; booleans and shorter numbers hide only where marked). |
| 2. Value sweep | Sweeps strings, map keys, and numbers for learned secrets in plain, URL, JSON, hex, and base64 forms (catching `nonsensitive(base64encode(var.token))`). Strings < 6 bytes match whole values only. Skips HCL-only structural fields (versions, variable/output names, provider/module blocks, resource types, names, actions, reasons, first replace-path step) so secrets can't skew policy or risk classes; sweeps instance keys as `["(sensitive)"]`. |
| 3. Key allow-list | Drops plan JSON keys not on Writ's allow-list. |

OpenTofu hides `sensitive` values only in human text, leaving `tofu show -json` and state in plain text. Its marks also miss `nonsensitive()`, `provider_env`, and prior values that lost their mark, which Rule 2 catches.

### Fail-closed bounds and early failures

- The mask drops the entire document if distinct learned secrets exceed `4 MiB` or decoding/matching one string costs over `32 MiB`.
- If a plan fails before JSON exists, Writ keeps only masked severity, summary, file, line, and column (no details or snippets). On S3 stacks, a refused plan loads every secret set Writ keeps for `stack@env` (failing above `4 MiB`) and rewrites quoted instance keys (`["KEY"]`, `[\"KEY\"]`) to `["(sensitive)"]`.

### State reads

`writ state list`, `writ state show`, `writ output`, and the UI resource page seed the mask with `provider_env` and the state version's secret set. They hide `sensitive_attributes` and sensitive outputs (showing only the output's type kind, such as `object`, never attribute names), then sweep the rest.

- **Data sources:** Addresses list, but attributes never show and `writ state show` refuses them (OpenTofu leaves data sources like `data.terraform_remote_state` unmarked; copies in resources or outputs still show).
- **CI tokens:** Can read addresses and outputs only; resource attributes require a signed-in person.

### OpenTofu's plan text

Writ runs `tofu show` inside the [run sandbox](run-isolation.md) on the sealed saved plan (without cloud credentials) for the UI, `writ plan --remote`, and `writ show ID`, then sweeps every line for learned secrets.

When a prior value loses its mark, OpenTofu prints it in full:

```text
      ~ output = {
          - api_key = "sk-canary-sensitive-var-4f81c2"
          - region  = "eu-central-1"
          - stage   = 1
        } -> (known after apply)
```

`tofu show -no-color` from OpenTofu 1.13.9, recorded in `internal/mask/testdata/text/secrets.txt`, 2026-12-10. The value is a test canary.

Writ stores and shows:

```text
      ~ output = {
          - api_key = "(sensitive)"
          - region  = "eu-central-1"
          - stage   = 1
        } -> (known after apply)
```

The same lines after the mask, in `TestPlanTextHidesWhatTheDocumentHides`, 2026-12-10.

Writ also compares raw and masked plans value by value and runs a second verification pass:

- **Whole-attribute hiding:** Multiline heredoc secrets, secrets inside `jsonencode` strings, and whole-value secrets under 6 bytes replace the entire attribute with `(sensitive)` everywhere it appears. Control characters are escaped.
- **Comment rewrites:** Masked addresses, raw `# (imported from "ID")` import IDs, and JSON-escaped keys in change reasons (like `a\u0026b`) are rewritten as OpenTofu formats them.
- **Second pass:** Checks every line (OpenTofu, Go, JSON, and HCL encodings, including `$${` / `%%{`, multiline lines, and JSON strings/keys) for hidden attribute values, rewritten import IDs, and rewritten keys. Values >= 6 bytes can't appear anywhere; shorter values can't appear quoted or as a map key before `=`.

Writ fails closed and withholds the entire plan text (falling back to a diff from the masked plan, without affecting policy or the saved plan) if the output isn't valid OpenTofu 1.13 UTF-8 or exceeds `16 MiB`, hides something with no enclosing attribute (such as an attribute name), contains a newline or control character in an import ID, imports by resource identity, or fails the second pass.

## Limits

The mask is an output filter: it catches only marked or learned values. Seven cases stay outside its reach:

- **Unmarked secrets:** Non-sensitive variables and unmarked provider outputs (like `random_string.result`) show in plain text regardless of attribute name. Mark them `sensitive`.
- **Transformed secrets in `nonsensitive()`:** Derived values like `nonsensitive(sha256(var.token))` can't be inverted.
- **Line-wrapped base64:** Matching runs per line, missing wrapped base64 (like 64-column PEM bodies) unless marked.
- **Reformatted numbers:** Match literal text only (`150000` matches `150000.0`, not `1.5e5` or `150,000`).
- **Prior unmarked `nonsensitive()` values:** On update, `before` sweeps only against known secrets (secret set, plan marks, run env).
- **Unmarked provider return values:** Sealed in state, but visible in the state index (if placed in an indexed field like `id`) and in state reads, along with data source copies in unmarked attributes.
- **Refused S3 plans without a secret set:** Failure summaries can expose unadopted values outside a quoted instance key, or keys quoted three or more times.

Differential and fuzz tests verify the mask and plan-text filter against OpenTofu 1.13.9 recordings, not formal proof, and don't cover policy messages, notifications, or UI HTML.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| Plan/run stores no document | Learned secrets exceeded `4 MiB` or one string cost > `32 MiB` to decode. Move large secrets out of inline variables. |
| Non-secret shows `(sensitive)` | Marked by OpenTofu or matches a learned secret (secrets < 6 bytes match whole values only). |
| Secret shows in plain text | Set `sensitive = true` on its variable or wrap it in `sensitive()`. |
| Plan text withheld | Text filter failed closed ([OpenTofu's plan text](#opentofus-plan-text)); review the masked-plan diff instead. |
| `no secret set for state version N` | State came from outside Writ, before secret sets, or a failed mask. Inspect the stack and run [`writ state adopt`](../use/adopt-state.md). |
| Derived secret leaked | Remove `nonsensitive()` around hashed or multiline base64 values; mark source variables `sensitive = true`. |

## Next steps

- [Adopt existing state](../use/adopt-state.md)
- [Security model](../concepts/security-model.md)
- [Run isolation and egress](run-isolation.md)
- [How Writ works](../concepts/how-writ-works.md)
