# Import existing objects

Generate `resource` and `import` blocks with `writ import bulk`, then verify the plan with `writ import accept`.

```sh
writ import bulk SELECTION.json [--out FILE] [--max-objects N] [--max-bytes N] [--json]
writ import bulk --type TYPE --id ID... [--provider ADDR] [--out FILE] [--max-objects N] [--max-bytes N] [--json]
writ import accept --imports FILE PLAN [--json]
```

## Before you begin

- Stack dir with `.terraform.lock.hcl` and `.tf`/`.tofu` files (no `.writ`, `.tf.json`, `.tofu.json`, or symlinked `.tf`/`.tofu`).
- Literal-only `provider` blocks; pass credentials and dynamic settings through env vars (forwarded to providers).
- Run `tofu init` before checking a saved plan.

## 1. Select objects and generate code

Pass `--type TYPE --id ID...` or a [selection file](#selection-files) (shown for `aws_subnet` in `hashicorp/aws` 6.70.0):

```json
{
  "objects": [
    { "type": "aws_subnet", "list": { "filter": [{ "name": "vpc-id", "values": ["vpc-00000000000000001"] }] } }
  ]
}
```

`writ import bulk` writes `imported.tf` (or `--out`) and `imported.imports.json` without touching state:

```
$ writ import bulk select.json
+ random_uuid.random_uuid["378c806e-ce8f-66fe-532b-b6ff92fd129f"]                 random_uuid     "378c806e-ce8f-66fe-532b-b6ff92fd129f"
+ random_string.random_string_x4yq6cmdasfw                                        random_string   "x4yq6cMdaSFW"
wrote imported.tf: 2 resources with for_each, 1 single resource, 2 references in place of literals, 0 typed references left as literals
wrote imported.imports.json: the objects that tofu plan should import
Read 5 objects and wrote no state. tofu plan should show 5 to import, 0 to add, 0 to change, 0 to destroy; save it with tofu plan -out=PLAN and check it with writ import accept --imports imported.imports.json PLAN.
```

Excerpt of a real run. Secret attributes become `sensitive` variables (`TF_VAR_*`).

## 2. Check and apply the import plan

```
$ tofu plan -out import.plan
$ writ import accept --imports imported.imports.json import.plan
Accepted: the plan imports 5 objects and changes nothing else.
```

`writ import accept` refuses errored plans, missing/extra imports, and unapproved changes ([What `writ import accept` checks](#what-writ-import-accept-checks)). Apply once accepted.

## Selection files

Pass JSON (or `-` on stdin) with an ordered `objects` array; each entry sets `type` and optional `provider` alias (`aws.west`):

| Field | Selects |
| --- | --- |
| `ids` | Explicit import IDs. |
| `values` + `id` | One object per record (`{field}` template). |
| `from` + `id` (with `over`) | One object per earlier `from` object (`{parent.ATTR}`) or `over` element (`{item.ATTR}`). |
| `list` | Provider `ListResource` RPC results ([Listing objects](#listing-objects)). |

Templates escape `{{`/`}}`, skip null/missing placeholders, refuse secrets, and cap templates/IDs at 2,048 bytes and expansions at `10 * --max-objects`.

### Listing objects

`list` calls `ListResource` with the type's list schema (unknown fields or `ValidateListResourceConfig` errors fail pre-list), reads the single required string identity (`id`, `name`, `bucket`), skips duplicates, and re-reads each object by ID.

- Enforces `--max-objects` (new IDs only), deduplicates up to `4 * needed + 16` items before marking `not imported`, fails on item errors, caps warnings (20 / 16 KiB), identities (16 KiB), and IDs (2,048 bytes), and masks `list` secrets (withholding refusal details).
- Types lacking `ListResource` (`random`, `tls`, `local`) or one required string identity (`aws_ecs_service`, `aws_route53_record`) report `not imported`:

```json
{"kind":"not imported","from":"objects[0]","reason":"provider hashicorp/random does not list objects of random_uuid; select them by ids, values, or from"}
```

In `hashicorp/aws` 6.70.0, 259 types implement `ListResource`; 179 have one required string identity.

## How `writ import bulk` generates code

- Runs exact `.terraform.lock.hcl` versions (checking `zh:` hashes, caching missing binaries) using OpenTofu type names and `NAME.ALIAS` configs.
- Makes at most 10 provider calls at once, to read objects and then to validate and plan their code.
- Groups identical shapes into `for_each` blocks (differing nested blocks stay separate), adds `lifecycle { ignore_changes = [...] }` for runtime-owned fields, and uses heredocs for multiline strings (like Nomad jobspecs).
- Turns secrets into `sensitive = true` variables (`TF_VAR_*`), marking sensitive import IDs (`random_password`) and non-NFC IDs/strings `not imported`.
- Requires `--out` to be a new `.tf` file (not `override.tf`/`*_override.tf`) with no existing `--out`, `.imports.json`, `.tofu`, `.tf.json`, or `.tofu.json` sibling.

### Resource naming

Names come from `name`, `Name` tag, or import ID. ARN-ID types without `name` use config and same-run parents (`aws_lb_listener` -> `aws_lb_listener_web_http_80`, `aws_lb_listener_rule` -> `aws_lb_listener_rule_web_http_80_priority_10`, `aws_acm_certificate` -> `aws_acm_certificate_example_com`).

Labels with `arn:` or standalone 12-digit AWS account IDs are rejected (except a 36-char UUID's final 12-hex group), falling back to numbered names (`aws_acm_certificate_1`).

## What `writ import accept` checks

On a saved plan, `writ import accept` runs `tofu show -json PLAN` in the imports file's dir (or `--dir`), withholding stderr on failure. JSON plans or `-` on stdin (masked plan, `writ plan --remote --json`, or raw `tofu show -json` masked first) work for no-op imports only.

A plan passes only with no errors, every `--imports` object imported once at its exact address (including module instance) and ID as a no-op or allow-listed update, and no extra imports or changes. Mismatches fail with the offending address.

### Provider-only settings

Saved plans allow in-place updates (no replace path) when every changed attribute is known, non-sensitive, and allow-listed:

| Provider | Version | Type | Settings |
| --- | --- | --- | --- |
| `registry.opentofu.org/hashicorp/nomad` | 2.6.1 | `nomad_job` | `deregister_on_destroy`, `deregister_on_id_change`, `detach`, `preserve_counts`, `read_allocation_ids`, `rerun_if_dead` |

Writ compares raw diffs before masking (distinct secrets never match) and lists allowed settings in output and `settings` (`--json`). Launch templates with `update_default_version = true` aren't allow-listed since they move the live default version.

### Imports into module calls

`writ import bulk` targets root-module resources only. For module calls, set `module` to OpenTofu's module instance (omit for root; nested: `module.a.module.b`; `count`: `module.app[0]`):

```json
{
  "format": "writ.import-selected/v0",
  "imports": [
    { "module": "module.zone[\"example\"]", "type": "aws_route53_zone", "name": "this", "key": null, "id": "Z0000000000000000001" }
  ]
}
```

## Troubleshooting

| Outcome or error | Cause and fix |
| --- | --- |
| `. is not an OpenTofu stack` | Run in a stack dir with `.tf` files and `.terraform.lock.hcl` after `tofu init`. |
| `usage` error (nothing written) | Existing `--out`/sibling, empty/> 2,048-byte ID, duplicate in `ids`/`values`, zero objects left, or past `--max-objects` (`500`) / `10 * --max-objects`. |
| `not imported` (nothing written) | Missing object, rejected/sensitive/non-NFC ID, or unlistable type. |
| `skipped` | `from` hit an already-selected object, missing placeholder, or empty parent. |
| `accept` refuses update / `tofu show` fails | Only allow-listed [provider-only settings](#provider-only-settings) pass on saved plans; run `tofu show` directly for stderr. |

## Limits

- **Bounds:** `--max-objects` `500` (pre-read), `--max-bytes` `1 MiB`, selection file `4 MiB`, RPC value `64 MiB`, `10` concurrent reads, secret comparison index `64 MiB` of secrets >= 8 bytes (~5 bytes RAM/byte + PEM index).
- **Scope:** `list` re-reads each object by ID; no multi-attribute identity; `from` sees same-run objects only; unsupported types (`local_file`, `tls_*`) can't import.
- **JSON:** `writ.import-bulk/v0` and `writ.import-accept/v0` ([JSON output](../cli/json-output.md)).

## Next steps

- [Plan and apply](plan-and-apply.md)
- [CLI commands](../cli/commands.md)
- [JSON output](../cli/json-output.md)
