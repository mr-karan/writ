package main

import rego.v1

# Change safety recipes. decision is in writ.rego and stateful_types in
# data.rego. The change window is window.rego, and "deny deletes in prod,
# warn elsewhere" is deletes.rego.

# METADATA
# title: Two approvals to destroy data
# description: At apply, denies a plan that deletes or replaces a stateful resource unless two people approved it, even under writ apply --remote --override.
# custom:
#   severity: high
deny_destroy_approvals contains msg if {
	decision == "apply"
	some rc in input.resource_changes
	rc.type in stateful_types
	"delete" in rc.change.actions
	have := count(input.writ.approvals)
	have < 2
	msg := sprintf("%s: the plan deletes this %s, so it needs 2 approvals and has %d; ask a second reviewer to run writ approve --remote", [rc.address, rc.type, have])
}
