# Write and test a policy

Write a Rego [policy](../concepts/glossary.md), test it with `conftest`, and load it in `writ serve`. Writ evaluates policies against each masked plan at plan creation and again before apply ([Policy reference](reference.md#how-policy-decisions-work)).

> **Warning:** Mandatory denies block apply even with `--override`. Policies load only from server config directories, never from stack repos. Never put secrets in Rego files; policy text isn't masked and any reader can fetch `GET /v1/policy`.

## Before you begin

- [`conftest`](https://www.conftest.dev/) and OpenTofu 1.13.9 installed locally, plus a stack to plan.

## 1. Write a rule

Create a policy directory (e.g. `policy/baseline`) in `package main`. `deny*`/`violation*` rules block in `mandatory` sets; `warn*` rules warn ([naming and refusal rules](reference.md#rules-a-policy-set-must-follow)).

```rego
package main

import rego.v1

deny_rsa contains msg if {
	some rc in input.resource_changes
	rc.type == "tls_private_key"
	"create" in rc.change.actions
	rc.change.after.algorithm == "RSA"
	rc.change.after.rsa_bits < 4096
	msg := sprintf("%s: an RSA key needs 4096 bits, and this one has %d", [rc.address, rc.change.after.rsa_bits])
}

warn_file_permission contains msg if {
	some rc in input.resource_changes
	rc.type in {"local_file", "local_sensitive_file"}
	"create" in rc.change.actions
	rc.change.after.file_permission != "0600"
	msg := sprintf("%s: file_permission is %s; set 0600, so only its owner reads it", [rc.address, rc.change.after.file_permission])
}
```

## 2. Unit-test with `conftest verify`

Put unit tests in `*_test.rego` beside your rules (`writ serve` ignores them):

```rego
package main

import rego.v1

rsa_key(bits) := {"resource_changes": [{
	"address": "tls_private_key.k",
	"type": "tls_private_key",
	"change": {"actions": ["create"], "after": {"algorithm": "RSA", "rsa_bits": bits}},
}]}

test_rsa_2048_denied if {
	deny_rsa == {"tls_private_key.k: an RSA key needs 4096 bits, and this one has 2048"} with input as rsa_key(2048)
}

test_rsa_4096_allowed if {
	count(deny_rsa) == 0 with input as rsa_key(4096)
}
```

```
$ conftest verify --policy examples/policy
57 tests, 57 passed, 0 warnings, 0 failures, 0 exceptions, 0 skipped
```

Output of `conftest verify` 0.71.0, 2026-12-01.

## 3. Test against an OpenTofu plan

```sh
tofu show -json plan.out > plan.json
conftest test --policy policy/baseline plan.json
```

For non-secret fields kept by the mask, `conftest` and `writ serve` return identical verdicts:

```
writ serve: deny local_file.key: file_permission is 0777; set 0600, so only its owner reads it | tls_private_key.key: an RSA key needs 4096 bits, and this one has 2048
conftest:   deny local_file.key: file_permission is 0777; set 0600, so only its owner reads it | tls_private_key.key: an RSA key needs 4096 bits, and this one has 2048
```

Real run, 2026-11-15. `writ serve` masks secrets, adds `input.writ`, and enforces stricter built-ins ([differences](reference.md#writ-serve-and-conftest)).

## 4. Load in `writ serve`

1. Copy the policy directory onto the server (e.g. `/etc/writ/policy/baseline`) and add a `policy` block to your [server config](../server/config.md):

   ```hcl
   policy {
     set "baseline" {
       dir   = "policy/baseline"
       level = "mandatory"
     }
   }
   ```

2. Validate against Writ's input schema, restart `writ serve` (or use `--dev --config FILE`), and verify with `GET /v1/policy`:

   ```sh
   writ serve --config /etc/writ/serve --check
   ```

## 5. See a plan denied and a warning shown

Planning a 2048-bit RSA key and a `0777` file triggers `deny` and `warn`, exits 1, sets `status = "refused"`, and discards the saved plan:

```
OpenTofu 1.13.9 plan of net@dev

  + local_file.note (create)
  + random_id.id (create)
  + tls_private_key.key (create)

Plan: 3 to add, 0 to change, 0 to destroy.

  deny: [examples] tls_private_key.key: an RSA key needs 4096 bits, and this one has 2048
  warn: [examples] local_file.note: file_permission is 0777; set 0600, so only its owner reads it
```

Excerpt from a real run, 2026-11-15. Raising `rsa_bits` to `4096` leaves only the warning and produces a `ready` plan.

## Start from examples

Copy tested rules for network, data, identity, cost, change safety, and `input.writ` scoping from `examples/policy` ([Policy cookbook](cookbook.md), [file list](cookbook.md#files-in-examplespolicy)).

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `rego_type_error: undefined ref: input.planned_values` | Writ omits `planned_values` and `prior_state`. Read `input.resource_changes`, `input.resource_drift`, and `input.output_changes` ([Input](reference.md#input)). |
| `undefined function ...` on `--check` | Disallowed built-in (`http.send`, `time.now_ns`, `print`). Use `input.writ.now` ([Built-ins](reference.md#built-ins)). |
| Passes in `conftest`, denies in `writ serve` | Rule reads a masked value (`"(sensitive)"`), hits a strict built-in error, or reads `input.writ`. |
| Rule never fires | Check exact strings (`input.writ.environment == "prod"`) and test with `conftest verify`. |

## Next steps

- [Policy cookbook](cookbook.md): tested rules to copy.
- [Policy reference](reference.md): config, input schema, built-ins, and limits.
- [Server config](../server/config.md): full server configuration.
