# Policy reference

Server configuration, input schema, allowed Rego built-ins, decision rules, and process bounds for `writ serve` policies. See [Write and test a policy](write-a-policy.md) and the [Policy cookbook](cookbook.md).

## Server configuration

`policy` loads host-side Rego directories at startup (never from stack commits). `writ serve --dev --config FILE` accepts the same block.

```hcl
policy {
  timeout = "10s"
  memory  = "1GiB"

  set "baseline" {
    dir = "policy/baseline"
  }

  set "advice" {
    dir   = "policy/advice"
    level = "advisory"
  }
}
```

Each key, its default, and its limits are in [Server config: policy](../server/config.md#policy). A set's `level` can be `"mandatory"`, `"advisory"`, or `"overridable"`. The default is `"mandatory"`. An `overridable` set must deny at the apply point too: a rule that checks `input.writ.decision == "plan"` does not refuse the plan, so it never needs an override.

`writ serve` and `writ serve --check` compile every set against Writ's input schema at startup and fail with exact locations on type or built-in errors:

```
policy set baseline: iam.rego:6:12: rego_type_error: undefined ref: input.planned_values.root_module.resources[__local0__]
```

## How policy decisions work

| Result | Mandatory set | Advisory set | Overridable set |
| --- | --- | --- | --- |
| `deny` or `violation` | Blocks | Warns | Keeps the plan for review. At apply, requires an override if the set still denies. |
| `warn` | Warns | Warns | Warns |
| Evaluation error | Blocks | Warns on an ordinary apply. Blocks an override. | Blocks |

A mandatory deny at plan time sets the plan to `refused` and discards the saved plan. Writ keeps the masked document and the policy decision. Replan a refused change after moving its rule to an overridable set.

At apply time, Writ evaluates the live plan against the current sets with `decision = "apply"`, the applicant, and the approvals that count. A policy deny returns `403` with its masked results and leaves the plan available for review. Writ checks the approvals again when it starts the run. A change to the approvals since evaluation returns `409`.

One [override](../use/plan-and-apply.md#apply-with-an-override) can cover missing approvals and policy denies. Every deny must come from an overridable set. Every set must finish evaluation successfully. Put rules that must always hold in mandatory sets.

Writ skips policy evaluation on [drift checks](../use/drift.md).

- **Reading active policies:** `GET /v1/policy` (and the `policy` tool in [`writ mcp`](../agents/agents.md)) returns the active sets as [`writ.policy/v0`](../cli/json-output.md) to any principal with `read` or `admin` on any `stack@env`. **Warning:** never put secrets in Rego files. Policy text isn't masked, and anyone who can read any stack can read it.
- **Secrets in messages:** policies receive only the masked plan document, and their messages pass through the mask before storage or display. **Limit:** a secret hardcoded in a rule's own message text isn't scrubbed unless it's in the run's mask. Outcomes are decided before masking, so a secret that spells `deny` can't change the verdict.

## Rules a policy set must follow

Rules live in `package main` of a policy set directory:

- `deny`, `violation`, `deny_*`, and `violation_*` follow the set's [level](#how-policy-decisions-work).
- `warn` and `warn_*` attach warnings without blocking approval or apply.
- Each rule returns a set of strings or objects with a string `msg` field.

`package main` can import helper packages. Each set compiles and evaluates in isolation, so one set can't alter another's rules. Writ refuses:

- A set with no `deny*`, `violation*`, or `warn*` rule in `package main`.
- Any `exception` rule (encode exceptions directly in the rule condition).
- `print` or any built-in outside the [allowed built-ins list](#built-ins).

### Rule metadata annotations

Each rule can carry an OPA `# METADATA` comment block immediately above it. Writ parses these annotations at startup and returns them in `GET /v1/policy` and on `/ui/policies`:

```rego
# METADATA
# title: Require 4096-bit RSA keys
# description: Blocks creating tls_private_key resources with RSA keys shorter than 4096 bits.
# custom:
#   severity: high
deny_rsa contains msg if {
	...
}
```

- `title` and `description` label the rule in the control UI's rule table. Rules without annotations fall back to the Rego rule name and `file:line`.
- `custom.severity` (string, optional) renders as a tag beside the rule title.
- For a partial rule with multiple clauses in the same file, add `# scope: document` to a single `# METADATA` block above the first clause.
- Keep regular comments separate from `# METADATA` blocks with a blank line, because OPA parses consecutive `#` lines as YAML inside the annotation block. Invalid annotation YAML fails compilation at startup.
- Annotations never change a verdict. `opa inspect -a DIR` lists them.

## `writ serve` and `conftest`

For rules that read non-secret fields the mask keeps, `conftest` and `writ serve` return the same verdicts and messages. Expected differences:

- Sensitive values become `"(sensitive)"` in `writ serve`, while `conftest` sees cleartext.
- `input.writ` (`decision`, `now`, `environment`, `stack`, `actor`, `approvals`) exists only in `writ serve`. Read it with `object.get(input, ["writ", "environment"], "")` so rules work in both.
- Built-in runtime errors are strict in `writ serve` (triggering a deny) and silent in `conftest`.
- Rules referencing dropped keys (`planned_values`, `prior_state`) or disallowed built-ins fail `writ serve` startup.
- `writ serve` doesn't load `exception` rules or external `--data` documents.

## Input

`input` is the masked plan document stored by `writ serve`, matching `tofu show -json` keys (`format_version`, `terraform_version`, `timestamp`, `errored`, `resource_changes`, `resource_drift`, `output_changes`, `checks`, `relevant_attributes`) with four differences from [the mask](../server/secrets.md):

- Sensitive values become `"(sensitive)"`.
- `planned_values` and `prior_state` are omitted.
- `variables` lists variable names only, with no values.
- `configuration` includes only `providers` (`key`, `name`, `full_name`, `alias`, `version_constraint`, `module_address`) and `modules` (`address`, `source`, `version_constraint`).

Writ type-checks every policy against this schema at startup. Referencing an absent key such as `input.planned_values` fails startup so broken rules can't silently pass.

`input.writ`:

| Key | At the plan point | At the apply point |
| --- | --- | --- |
| `decision` | `"plan"` | `"apply"` |
| `now` | Evaluation timestamp (RFC 3339, UTC) | Apply request timestamp (RFC 3339, UTC) |
| `environment` | Plan environment | Same |
| `stack` | Plan stack | Same |
| `actor` | Plan author (`person`, `display`, `kind`, `teams`) | Caller requesting apply |
| `approvals` | `[]` | Counting approvals (`person`, `display`, `via`) |

Under `conftest`, `input.writ` is absent. Use `object.get` for defaults, as in `examples/policy/writ.rego`:

```rego
environment := object.get(input, ["writ", "environment"], "")
```

## Built-ins

Policies can call only the built-ins below. Calling any other built-in fails compilation at startup.

| Family | Built-ins | Purpose |
| --- | --- | --- |
| Operators | `eq`, `assign`, `equal`, `neq`, `gt`, `gte`, `lt`, `lte`, `plus`, `minus`, `mul`, `div`, `rem`, `and`, `or`, `internal.member_2`, `internal.member_3` | Comparisons, arithmetic, set operations, and `in` |
| Numbers | `abs`, `round`, `ceil`, `floor`, `to_number`, `format_int` | Counts and limits |
| Aggregates | `count`, `sum`, `max`, `min`, `sort` | Summarizing plan changes |
| Collections | `array.concat`, `array.slice`, `array.reverse`, `intersection`, `union`, `object.get`, `object.keys`, `object.union` | Reading lists, objects, and optional `input.writ` fields |
| Types | `is_string`, `is_number`, `is_boolean`, `is_array`, `is_set`, `is_object`, `is_null`, `type_name` | Type guards on dynamic attribute values |
| Strings | `concat`, `contains`, `startswith`, `endswith`, `lower`, `upper`, `split`, `replace`, `trim`, `trim_space`, `trim_prefix`, `trim_suffix`, `indexof`, `substring`, `sprintf` | Addresses, resource types, and messages |
| Patterns | `regex.match`, `glob.match` | Linear-time Go `regexp` and glob matching |
| Time | `time.parse_rfc3339_ns`, `time.parse_ns`, `time.parse_duration_ns`, `time.date`, `time.clock`, `time.weekday`, `time.add_date`, `time.diff`, `time.format` | Change windows over `input.writ.now` (`"Local"` is UTC) |
| Encoding | `json.marshal`, `json.unmarshal`, `json.is_valid` | Formatting values in messages, and reading JSON documents held in strings, such as an IAM policy's `policy` or `assume_role_policy` |
| Networks | `net.cidr_contains`, `net.cidr_intersects`, `net.cidr_is_valid` | CIDR arithmetic on security group and network rules, with no DNS lookups |

All other OPA v1.22.4 built-ins are excluded:

- `http.send`, `net.lookup_ip_addr`, `providers.aws.sign_req`, and `opa.runtime`: access network, host, or environment.
- `time.now_ns`, `rand.intn`, and `uuid.rfc4122`: non-deterministic (use `input.writ.now`).
- `json.verify_schema` and `json.match_schema`: can resolve `file://` references on disk.
- `strings.render_template`, `net.cidr_expand`, `bits.*`, `numbers.range`, and `numbers.range_step`: unbounded CPU or memory allocation.
- `print` and `trace`: leak raw input.
- `walk`, `yaml.*`, `graphql.*`, `rego.*`, and remaining built-ins: unused here.

## Bounds and failures

`writ serve` evaluates every set for a decision in an isolated child process with `TZ=UTC`, an empty environment, closed inherited file descriptors, and stdin/stdout only. Memory is soft-limited from half of `memory`, and on Linux address space above the startup mapping is capped at `memory`; execution is killed at `timeout`, and input is capped at 16 MiB.

Each set keeps up to 100 messages. Messages are masked whole and truncated to 1,000 bytes (cutting before any `(sensitive)` marker that would be split).

Evaluation failures block in mandatory or overridable sets. Any evaluation failure blocks an override.

- Process timeout, OOM, crash, or invalid protocol output (errors all sets).
- Strict built-in error (such as `to_number("seven")`) or panic.
- Rule returns a non-set or non-string message.
- Input construction failure or size over 16 MiB.

**Limits:** Logic bugs that evaluate cleanly to false (for example `input.writ.environment == "production"` when the environment is `"prod"`) can't be detected automatically. Cover them with `conftest verify` unit tests.
