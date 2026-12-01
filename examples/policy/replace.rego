package main

import rego.v1

# Replacing an object of these types loses what it holds or restarts what
# it runs, so a person replaces it by hand.
protected := {"tls_private_key", "nomad_job"}

replaced contains rc if {
	some rc in input.resource_changes
	"delete" in rc.change.actions
	"create" in rc.change.actions
}

# METADATA
# title: Block replacement of protected resources
# description: Prevents plans from replacing tls_private_key or nomad_job resources in place of updating them.
deny_replace contains msg if {
	some rc in replaced
	rc.type in protected
	msg := sprintf("%s: a %s is never replaced by a plan; change the code so OpenTofu updates it in place", [rc.address, rc.type])
}

# METADATA
# title: Warn on resource replacements
# description: Flags resources that OpenTofu will delete and recreate.
warn_replace contains msg if {
	some rc in replaced
	not rc.type in protected
	msg := sprintf("%s is replaced: OpenTofu deletes it and creates it again", [rc.address])
}
