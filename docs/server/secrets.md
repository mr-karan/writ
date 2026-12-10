# Secrets and the mask

`tofu plan` and `tofu apply` can emit sensitive variable values in plan JSON and provider errors. `writ serve` never stores raw OpenTofu output; every document leaving a run passes through Writ's mask.

The mask hides what OpenTofu marks sensitive and the secrets Writ knows, wherever they appear. A value OpenTofu doesn't mark shows to anyone who can read the plan, as it would to anyone holding the state, whatever its attribute is named.

> **Warning:** read [Limits](#limits) before relying on the mask for sensitive stacks.

## Keep secrets out of output

1. Declare every secret variable `sensitive = true`. The mask learns every string value and every number of 6 or more characters, and scrubs them in plain and encoded forms. Shorter numbers and booleans are hidden only where marked, and strings under 6 bytes are replaced only on a whole-value match.
2. Pass provider credentials and other secrets through `provider_env` files, not HCL literals ([AWS roles, credentials, and S3 state](aws-credentials.md)). The mask learns `provider_env` values on every run.
3. Don't wrap hashed, encoded, or derived secret values in `nonsensitive()`. The mask can't invert them.
4. Review plans normally: known secrets display as `(sensitive)`, and changed sensitive paths are listed so reviewers know a secret changed without seeing its value.

## How it works

The mask produces every output stored or displayed from an OpenTofu run:

- Masked plan documents (API, control UI, CLI, and policy input).
- Plan text, [OpenTofu's text of each plan](#opentofus-plan-text), apply text, and apply events.
- [State index](../concepts/how-writ-works.md) rows.
- State that `writ state list`, `writ state show`, `writ output`, and the control UI's resource page print ([State reads](#state-reads)).
- Failure diagnostics from plans and applies.
- Recorded hostnames under [egress](run-isolation.md#configure-egress-filtering).

Each run creates its own mask loaded with:

- the run's environment values (`provider_env`, or `TF_VAR_*` under `--dev`);
- the state version's [sealed](../concepts/glossary.md) (encrypted with the environment's key) secret set;
- every temporary AWS `SecretAccessKey` and `SessionToken` issued by the [credential broker](aws-credentials.md#loopback-credential-endpoint-and-cloudtrail), refreshed before each sweep (`AccessKeyId` stays visible for CloudTrail lookups, and temporary credentials are never saved in state secret sets).

The mask then applies three rules.

### Rule 1: OpenTofu's marks

Any value under a `sensitive` mark (before or after) becomes `(sensitive)`. The mask learns those values and every variable declared `sensitive = true` (all strings, and numbers of 6 or more characters; booleans and shorter numbers are hidden only where marked). Changed sensitive paths are listed so reviewers see that a secret changed.

### Rule 2: value sweep

The mask sweeps every string, map key, and number for every learned secret in plain form plus URL-escaped, JSON-escaped, hex, and base64 encodings, catching values unmarked with `nonsensitive()` (for example `nonsensitive(base64encode(var.token))`). Strings shorter than 6 bytes are replaced only when they match an entire value.

Structural fields set only by HCL config (versions, variable and output names, provider and module definitions, resource types, names, actions, action reasons, and the first step of replace paths) are excluded from value sweeping so a secret spelling `delete` can't corrupt policy inputs or risk classes. Resource instance index keys are parsed and swept as decoded values (`["(sensitive)"]`), because data can populate them.

### Rule 3: key allow-list

Masked plan documents keep only explicitly allow-listed keys; unknown keys are dropped.

### State reads

A state read hides what OpenTofu marks sensitive and the secrets Writ knows, and nothing else. Its mask knows the environment's values and the state version's secret set. It hides each path the state's `sensitive_attributes` lists and each sensitive output, then sweeps every secret it knows from the rest. A sensitive output shows only the kind of its type, such as `object`, and never the names of its attributes.

A value OpenTofu doesn't mark shows to anyone with `read` on the stack, as it would to anyone holding the state. Some providers keep a secret unmarked, such as the `result` of a `random_string`. Mark such a value `sensitive` where the stack uses it, or keep it out of state.

Two rules keep a read narrower than the state:

- A read lists a data source's address and shows none of its attributes, and `writ state show` refuses its address. OpenTofu marks nothing a data source read, so `data.terraform_remote_state` holds another stack's sensitive outputs in plain text. A copy of such a value in a resource or an output shows.
- A person reads a resource's attributes. A CI job's token reads the list of addresses and the outputs, and is refused an address's attributes.

### OpenTofu's plan text

Writ keeps the text `tofu show` prints for each OpenTofu plan and shows it on the plan page and in `writ plan --remote` and `writ show ID`. OpenTofu already prints `(sensitive value)` there for every value under a `sensitive` mark. Writ adds one step: it sweeps every line for the secrets the mask knows, as Rule 2 does for the masked plan. It has no rule of its own for what counts as a secret.

OpenTofu prints a secret wherever its mark is gone. This `terraform_data` resource takes a variable declared `sensitive = true`, and OpenTofu prints the prior value of its `output` in full:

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

Writ compares the raw plan with the masked plan, value by value. Where the line sweep alone can't hide what the masked plan hides, the whole attribute reads `(sensitive)`:

- a secret of several lines, which OpenTofu prints as a heredoc;
- a secret inside a JSON string, which OpenTofu prints through `jsonencode`;
- a secret shorter than 6 bytes that is a whole value.

An attribute hidden this way reads `(sensitive)` everywhere that attribute name appears in the plan's text. Control characters in a value are written as escapes, so a value can't act on your terminal.

OpenTofu's comments write a value three ways, and Writ rewrites each one as OpenTofu wrote it:

- a resource address, as the plan's JSON has it;
- an import ID, with no escaping at all, in `# (imported from "ID")`;
- an instance key in the reason for a change, as JSON, so `a&b` prints as `a\u0026b` in `# (because key ["a\u0026b"] is not in for_each map)`.

A second pass then reads the result without trusting the first. It looks in every line for three things: each value the first pass hid under an attribute, each import ID it rewrote, and each instance key it rewrote. It doesn't look for the values the line sweep hides, because every line is swept.

For each of the three, it looks for the value, each line of a value with several lines, each string and key inside a JSON value, and each string and key under a map key the mask rewrote. It looks for them as OpenTofu, Go, JSON, and HCL write a string. HCL is how OpenTofu writes an instance key in an address, where `${` prints as `$${` and `%{` as `%%{`.

A value of 6 bytes or more can't appear anywhere in a line. A shorter value can't appear in two places:

- between quotes, which is how OpenTofu prints a whole string;
- first on a line, after the change symbol and before `=`, which is how OpenTofu prints a map key that reads as a name, as in `+ zq7   = "value"`.

Shorter values are checked only there because the masked plan also replaces a short secret only where it is a whole value: three bytes are part of many ordinary words. If the first pass misreads a line, the second pass drops the text.

The step fails closed. Writ withholds the whole text of a plan when:

- the text isn't in the form OpenTofu 1.13 writes, is not UTF-8, or is larger than 16 MiB;
- the masked plan hides something with no attribute to hide it under, such as an attribute's own name;
- an import ID has a line break or another control character, whether or not it is a secret, because OpenTofu prints it raw and its lines could read as anything;
- the plan imports by resource identity, which OpenTofu prints and the masked plan doesn't contain;
- the second pass finds a hidden value, a rewritten address, or a rewritten key.

The plan page and the CLI then show a diff Writ builds from the masked plan, and say why. The plan itself is unaffected: its masked plan, policy decision, and saved plan don't depend on the text.

The `tofu show` step that prints the text runs in the [run sandbox](run-isolation.md) on the same sealed copy of the saved plan as `tofu show -json`. Like `tofu init`, it runs without the run's cloud credentials.

### Why Writ masks when OpenTofu already hides sensitive values

OpenTofu hides a `sensitive` value only in the text it prints for people. `tofu show -json` and the state contain the same value in plain text, with the mark stored next to it. Writ stores and serves the JSON as the masked plan, runs policy on it, and builds the state index from state, so Writ has to hide those values itself.

OpenTofu's marks also miss secrets Writ knows. A value passed through `nonsensitive()`, a `provider_env` value, and a prior value that lost its mark all print in full, as the example above shows. The sweep hides them because the mask learned the value, not because OpenTofu marked the place.

### Fail-closed bounds and early failures

Two fail-closed limits drop the entire document rather than risk a leak:

- distinct learned secrets exceeding `4 MiB`;
- decoding or matching a single string costing over `32 MiB`.

If a plan fails before JSON output exists, Writ keeps only masked diagnostic severity, summary, file, line, and column, never details or snippets (which `error_message` with `nonsensitive()` can populate). On S3 stacks, a refused plan saved no plan so Writ doesn't know which serial it read: its mask loads every secret set Writ keeps for that `stack@env` (failing the plan if distinct secrets exceed `4 MiB`), and quoted instance keys (`["KEY"]` and `[\"KEY\"]`) in failure summaries become `["(sensitive)"]`.

## Limits

The mask is an output filter. It catches a secret only if OpenTofu marks it or the mask learned its value. An attribute's name never hides its value. Seven cases remain outside its reach:

- **Unmarked secret in an unmarked attribute:** A non-sensitive variable written to a non-sensitive attribute looks like plain text, even under a name such as `password`. So does a secret a provider computes but doesn't mark, such as the `result` of a `random_string`. Mark such a value `sensitive` where the stack uses it.
- **Transformed secret passed to `nonsensitive()`:** `nonsensitive(sha256(var.token))` produces a derived value the mask can't invert.
- **Line-wrapped base64:** Base64 decoding runs per line; secrets of 6 bytes or more whose base64 wraps across lines (such as a 64-column PEM body) aren't matched unless marked.
- **Reformatted numbers:** Numbers match by literal text (`150000` matches `150000.0`, not `1.5e5` or `150,000`).
- **Prior value of an unmarked `nonsensitive()` attribute:** On update, `before` is swept only against known secrets (the state's secret set, values marked in the plan, and run env).
- **Unmarked provider return value after apply:** Sealed in state, but visible in the state index if the provider puts it in an indexed attribute such as `id`, and in any attribute that `writ state show` and the control UI's resource page print. So is a copy of a data source's value in a resource's unmarked attribute.
- **Refused S3 plan against a state with no secret set:** The mask knows nothing of a state with no secret set. If a refused plan's summary quotes a value from such a state outside a quoted instance key (for example an attribute set through `nonsensitive()`, an attribute marked sensitive in state, or a name built from `each.key`), or quotes a key three times or more, that value shows.

The mask is checked by differential and fuzz tests, not formally proven, and those tests don't cover policy messages, notifications, or control UI HTML. The mask of OpenTofu's plan text is checked against recorded `tofu show` output of OpenTofu 1.13.9: each kind of secret (several lines, a backslash, a quote, `&`, `<`, `>`, control characters, short) in each place the text prints a value. A fuzz target mutates those recordings and checks that a text is either refused or free of the plan's secrets.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| A plan or run stores no document | Distinct learned secrets exceeded `4 MiB`, or one string cost over `32 MiB` to decode, so the mask failed closed. Move large sensitive blobs out of inline variables. |
| A non-secret field shows `(sensitive)` | OpenTofu marks it, or its value matches a secret the mask knows: a sensitive variable, a `provider_env` value, or the state's secret set. A secret shorter than 6 bytes hides only values equal to it. |
| A secret field shows its value | OpenTofu doesn't mark it and the mask doesn't know it. Declare the variable it comes from `sensitive = true`, or mark the output or the value with `sensitive()`. |
| A plan page says Writ withheld OpenTofu's text | The mask couldn't hide a value in the text safely, so it kept the text back ([OpenTofu's plan text](#opentofus-plan-text)). Review the diff the page shows. It comes from the masked plan. |
| `no secret set for state version N` | The state was written outside Writ, before secret sets, or by an apply whose mask couldn't read its plan. Inspect the stack code and run [`writ state adopt`](../use/adopt-state.md). |
| A derived secret appeared in output | Remove `nonsensitive()` around hashed or multi-line base64 values, and mark source variables `sensitive = true`. |

## Next steps

- [Adopt existing state](../use/adopt-state.md): seal secret sets for externally written state.
- [Security model](../concepts/security-model.md): how masking pairs with credential isolation and audit logging.
- [Run isolation and egress](run-isolation.md): run sandbox and filesystem view.
- [How Writ works](../concepts/how-writ-works.md): masked plan review and apply-point checks.
