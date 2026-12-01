package main

import rego.v1

deleted contains rc if {
	some rc in input.resource_changes
	rc.change.actions == ["delete"]
}

# METADATA
# title: Block resource deletions in prod
# description: Stops plans from deleting resources in prod so removals go through a dedicated, reviewed change.
deny_delete contains msg if {
	environment == "prod"
	some rc in deleted
	msg := sprintf("%s: a plan deletes nothing in prod; remove the object from the code in a change of its own, reviewed by the owning team", [rc.address])
}

# METADATA
# title: Warn on resource deletions outside prod
# description: Flags resources scheduled for deletion in non-prod environments.
warn_delete contains msg if {
	environment != "prod"
	some rc in deleted
	msg := sprintf("%s is deleted", [rc.address])
}
