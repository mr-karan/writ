# Import existing objects

Generate `resource` and `import` blocks for existing infrastructure with `writ import bulk`, then verify the import plan with `writ import accept` before applying.

```sh
writ import bulk SELECTION.json [--out FILE] [--max-objects N] [--max-bytes N] [--json]
writ import bulk --type TYPE --id ID... [--provider ADDR] [--out FILE] [--max-objects N] [--max-bytes N] [--json]
writ import accept --imports FILE PLAN [--json]
```

## Before you begin

- A stack directory with `.terraform.lock.hcl`, `.tf` or `.tofu` files, no `.writ` file, and no `.tf.json`, `.tofu.json`, or symlinked `.tf` or `.tofu` files.
- Provider blocks with literal values only. Pass dynamic settings, such as credentials, through provider environment variables: `writ import bulk` passes your environment to providers.
- For `writ import accept` on a saved plan: an initialized stack (`tofu init`).

## 1. Select objects and generate code

For a few objects, pass `--type TYPE --id ID...`. For more, write a [selection file](#selection-files):

```json
{
  "objects": [
    { "type": "aws_subnet", "list": { "filter": [{ "name": "vpc-id", "values": ["vpc-00000000000000001"] }] } }
  ]
}
```

Run `writ import bulk` to write `imported.tf` (or `--out`) and its manifest, `imported.imports.json`. It neither plans nor writes state:

```
$ writ import bulk select.json
+ random_uuid.random_uuid["378c806e-ce8f-66fe-532b-b6ff92fd129f"]                 random_uuid     "378c806e-ce8f-66fe-532b-b6ff92fd129f"
+ random_string.random_string_x4yq6cmdasfw                                        random_string   "x4yq6cMdaSFW"
wrote imported.tf: 2 resources with for_each, 1 single resource, 2 references in place of literals, 0 typed references left as literals
wrote imported.imports.json: the objects that tofu plan should import
Read 5 objects and wrote no state. tofu plan should show 5 to import, 0 to add, 0 to change, 0 to destroy; save it with tofu plan -out=PLAN and check it with writ import accept --imports imported.imports.json PLAN.
```

Excerpt of a real run. Secret attributes become `sensitive` variables: set them through `TF_VAR_*`.

## 2. Check and apply the import plan

Save a plan and verify it with `writ import accept`:

```
$ tofu plan -out import.plan
$ writ import accept --imports imported.imports.json import.plan
Accepted: the plan imports 5 objects and changes nothing else.
```

`writ import accept` refuses a plan that errored, imports anything else, misses an object, or changes anything else, and prints the offending address ([What writ import accept checks](#what-writ-import-accept-checks)).

Apply the plan once accepted. The next plan shows no changes.

## Selection files

Pass a JSON selection file (or `-` for stdin) with an `objects` array. Each entry targets one `type` (plus an optional `provider` alias such as `aws.west`):

| Field | Selects |
| --- | --- |
| `ids` | Explicit import IDs. |
| `values` and `id` | One object per record in `values`, expanding template `id` (`{field}`). |
| `from` and `id` (with `over`) | One object per earlier `from` object (`{parent.ATTR}`), or per element of its `over` list (`{item.ATTR}`). |
| `list` | Objects returned by the provider's `ListResource` call ([Listing objects](#listing-objects)). |

Template rules: escape braces with `{{` and `}}`; null or missing placeholders skip that object; secret placeholders are refused; templates and built IDs cap at 2,048 bytes; total expansions cap at `10 * --max-objects`. Entries run in order.

### Listing objects

`list` entries call the plugin protocol's `ListResource` RPC using the resource type's list configuration schema. Example for `aws_subnet` in `hashicorp/aws` 6.70.0:

```json
{
  "objects": [
    { "type": "aws_subnet", "list": { "filter": [{ "name": "vpc-id", "values": ["vpc-00000000000000001"] }] } }
  ]
}
```

- Unknown fields or `ValidateListResourceConfig` errors refuse the entry before listing.
- Writ extracts the single required string import attribute from each returned identity (for example `id` for `aws_subnet`, `name` for `aws_iam_role`, `bucket` for `aws_s3_bucket`), skips already-selected IDs, and reads each object through the entry's provider configuration.
- Listings respect `--max-objects` (counting only newly selected IDs), deduplicate up to `4 * needed + 16` raw items before marking `not imported`, fail the whole entry on any item error, cap warnings at 20 or 16 KiB, and cap identities at 16 KiB and IDs at 2,048 bytes.
- Secrets inside a `list` query are masked and withhold provider refusal details.
- Types without a `ListResource` implementation (such as `random`, `tls`, `local`), or with zero or multiple required identity attributes (such as `aws_ecs_service` or `aws_route53_record`), report `not imported`:

```json
{"kind":"not imported","from":"objects[0]","reason":"provider hashicorp/random does not list objects of random_uuid; select them by ids, values, or from"}
```

In `hashicorp/aws` 6.70.0, 259 types implement `ListResource` and 179 have a single required string identity attribute.

## How `writ import bulk` generates code

- **Lock-file verified providers:** Runs the exact provider versions pinned in `.terraform.lock.hcl`, verifying `zh:` archive hashes before starting (downloading into Writ's cache if absent).
- **Regular HCL files only:** Refuses stacks containing `.tf.json`, `.tofu.json`, or symlinked `.tf` or `.tofu` files to prevent declaration clashes.
- **Literal provider blocks:** Provider configuration blocks must contain literal values only; supply dynamic settings through provider environment variables.
- **OpenTofu naming:** Resource types use OpenTofu names (`random_uuid`), and alternate provider configurations use `NAME.ALIAS` (`aws.west`).
- **Grouping:** Objects of identical shape share one `for_each` `resource` and `import` block; objects with differing nested blocks stay separate.
- **Sensitive attributes:** Secrets become `variable` blocks with `sensitive = true` (set via `TF_VAR_*`). Objects whose import ID is itself sensitive (such as `random_password`) are marked `not imported` and skipped because OpenTofu refuses sensitive import IDs.
- **Runtime fields and heredocs:** Runtime-owned attributes go into `lifecycle { ignore_changes = [...] }`; multiline strings (such as Nomad jobspecs) format as heredocs.
- **Unicode NFC required:** OpenTofu normalizes strings to NFC; non-NFC import IDs or attribute strings are marked `not imported` to avoid replacement diffs.
- **Safe output target:** `--out` must be a new `.tf` file. Writ refuses if `--out`, its `.imports.json`, `X.tofu`, `X.tf.json`, or `X.tofu.json` exists, or if it's named `override.tf` or `*_override.tf`.

### Resource naming

Resource names and `for_each` keys come from `name`, then the `Name` tag, then the import ID. Types whose import ID is an ARN without a `name` attribute derive names from configuration (and their parent if imported in the same run):

| Type | Built from | Example |
| --- | --- | --- |
| `aws_lb_listener` | load balancer, protocol, port | `aws_lb_listener_web_http_80` |
| `aws_lb_listener_rule` | listener, then `Name` tag or priority | `aws_lb_listener_rule_web_http_80_priority_10` |
| `aws_acm_certificate` | domain name | `aws_acm_certificate_example_com` |

Labels containing `arn:` or standalone 12-digit runs (AWS account IDs) are rejected, except for the 12-hex-digit final group of a standalone 36-character UUID. Fallback names use a sequence number (`aws_acm_certificate_1`).

## What `writ import accept` checks

When `PLAN` is a saved OpenTofu plan file, `writ import accept` runs `tofu show -json PLAN` in the imports file's directory (or `--dir`), which must already be initialized. If `tofu show` fails, stderr is withheld so unmasked secrets don't leak; run `tofu show` directly to diagnose.

You can also pass a JSON plan file or `-` on stdin (a masked plan, `writ plan --remote --json`, or raw `tofu show -json`, which Writ masks first). Because JSON doesn't prove which saved plan will apply, JSON input accepts no-op imports only and refuses plans with provider-only in-place updates.

A plan is accepted only when:

- The plan didn't error.
- Every object in `--imports` is imported once at its exact address and import ID, as a no-op or an allow-listed provider-only update. The address includes the module instance, so an import into one key of a module call is not an import into another.
- No extra imports or resource changes exist (existing state resources must be `no-op`).

Any mismatch (wrong address, duplicate import, wrong ID, missing object, or non-allow-listed change) is refused with the offending address.

### Provider-only settings

Some providers leave provider-local settings out of an import, so the first plan updates them in place. `writ import accept` keeps a measured allow-list:

| Provider | Version | Type | Settings |
| --- | --- | --- | --- |
| `registry.opentofu.org/hashicorp/nomad` | 2.6.1 | `nomad_job` | `deregister_on_destroy`, `deregister_on_id_change`, `detach`, `preserve_counts`, `read_allocation_ids`, `rerun_if_dead` |

For a saved plan file, Writ accepts an in-place update (no replace path) when every changed attribute is on that list for the provider address and resource type, with known, non-sensitive values.

Each setting prints one line, such as `~ nomad_job.nomad_job_import_web_default: sets deregister_on_destroy = true, a setting that registry.opentofu.org/hashicorp/nomad 2.6.1 keeps and the cloud does not return`, and the summary reads `Accepted: the plan imports 1 object, sets 6 provider-only settings that the cloud does not return, and changes nothing else.`

- `--json` lists each setting under `settings` (`address`, `attribute`, `value`, `provider`, `version`).
- Writ compares raw `tofu show -json` diffs before masking so two different sensitive values can't look equal, then masks everything it prints.
- After the apply, the next plan shows no changes.
- Launch templates with `update_default_version = true` aren't allow-listed, because the update moves the live default version.


### Imports into module calls

`writ import bulk` writes imports of root-module resources. To import into a resource inside a module call, write the imports file yourself and give each import its `module`, the module instance as OpenTofu writes it:

```json
{
  "format": "writ.import-selected/v0",
  "imports": [
    { "module": "module.zone[\"example\"]", "type": "aws_route53_zone", "name": "this", "key": null, "id": "Z0000000000000000001" }
  ]
}
```

Leave `module` out for a root-module resource. A nested call is `module.a.module.b`; a call with `count` uses its index, such as `module.app[0]`.

## Refusals and skips

| Case | Result |
| --- | --- |
| `--out` exists before or appears during the run | `usage` error; nothing written |
| Empty ID or ID > 2,048 bytes | `usage` error before reads |
| Provider finds no object or rejects ID | `not imported`; nothing written |
| Template expansions exceed `10 * --max-objects` | `usage` error; nothing written |
| Duplicate object in `ids` or `values` (by ID or resolved object) | `usage` error naming both entries; nothing written |
| `from` derives an already-selected object | `skipped` |
| Missing placeholder or empty `from` parent type | `skipped` |
| Zero objects left to import | `usage` error; nothing written |

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `. is not an OpenTofu stack` | Run in a stack directory with `.tf` files and a `.terraform.lock.hcl`, after `tofu init`. |
| `--out` refused | `--out` must point to a new `.tf` file, not `override.tf` or `*_override.tf`, and none of its sibling files can exist. |
| `not imported` for an object | The provider found no object, the ID is sensitive or not NFC, or the type can't be listed. Nothing is written. |
| `usage` past `--max-objects` | Raise `--max-objects` (default `500`) or narrow the selection. |
| `writ import accept` refuses an in-place update | Only allow-listed provider-only settings pass, and only on a saved plan ([Provider-only settings](#provider-only-settings)). |
| `tofu show` failed under `writ import accept` | Its stderr is withheld so secrets can't leak. Run `tofu show` yourself to see why. |

## Limits

- `--max-objects` (default `500`): max expanded objects per run (checked before reads; excess aborts without writing).
- `--max-bytes` (default `1 MiB`): max formatted output size.
- Selection file max: `4 MiB`.
- Secret comparison index max: `64 MiB` of distinct secrets >= 8 bytes (about 5 bytes memory per byte of secret, plus a second index for PEM keys).
- Provider message max: `64 MiB` per value; up to `10` concurrent reads.
- Doesn't import by multi-attribute resource identity (`ids`, `values`, or `from` required).
- Re-reads each listed object by ID (50 listed objects = 1 list call + 50 reads).
- `from` references only objects read in the same run, not existing stack state.
- Doesn't merge objects with differing nested block shapes into one `for_each`.
- Can't import types whose provider doesn't support import (`local_file`, `tls_*`).

For machine-readable output, `writ import bulk --json` outputs `writ.import-bulk/v0` and `writ import accept --json` outputs `writ.import-accept/v0` ([JSON output](../cli/json-output.md)).

## Next steps

- [Plan and apply](plan-and-apply.md): plan and apply generated imports on the control plane.
- [CLI commands](../cli/commands.md): full command and flag reference.
- [JSON output](../cli/json-output.md): output document schemas.
