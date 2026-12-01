package main

import rego.v1

# Writ-aware recipes read input.writ: the environment, the stack, and the
# actor, who is the plan's author at the plan point and the caller at the
# apply point. Under conftest input.writ is absent, so each value has a
# default. environment is in writ.rego and created_or_updated in
# cookbook.rego.

stack := object.get(input, ["writ", "stack"], "")

actor_teams := object.get(input, ["writ", "actor", "teams"], [])

actor_display := object.get(input, ["writ", "actor", "display"], "")

changes(rc) if {
	not rc.change.actions in [["no-op"], ["read"]]
}

# METADATA
# title: Only the dba team changes prod databases
# description: Denies a plan or apply that changes an RDS instance or cluster in prod unless its actor is in the dba team.
# custom:
#   severity: high
deny_db_change_by_team contains msg if {
	environment == "prod"
	not "dba" in actor_teams
	some rc in input.resource_changes
	rc.type in {"aws_db_instance", "aws_rds_cluster"}
	changes(rc)
	msg := sprintf("%s: only the dba team changes databases in prod, and %s isn't in it; ask the dba team to plan or apply this change", [rc.address, actor_display])
}

public_lb(rc) if {
	rc.type == "aws_lb"
	object.get(rc.change.after, "internal", false) != true
}

edge_stack if glob.match("edge/**", ["/"], stack)

# METADATA
# title: Public load balancers only in edge stacks, strict in prod
# description: Denies an internet-facing aws_lb in prod outside stacks under edge/.
# custom:
#   severity: high
deny_public_lb contains msg if {
	environment == "prod"
	not edge_stack
	some rc in created_or_updated
	public_lb(rc)
	msg := sprintf("%s: internet-facing load balancers in prod live in stacks under edge/, and this stack is %s; set internal = true or move it to an edge stack", [rc.address, stack])
}

# METADATA
# title: Public load balancers only in edge stacks, a warning outside prod
# description: Warns on an internet-facing aws_lb outside prod in a stack not under edge/, so the stack is fixed before it reaches prod.
# custom:
#   severity: low
warn_public_lb contains msg if {
	environment != "prod"
	not edge_stack
	some rc in created_or_updated
	public_lb(rc)
	msg := sprintf("%s: internet-facing load balancers live in stacks under edge/; prod denies this, so set internal = true or move it to an edge stack", [rc.address])
}
