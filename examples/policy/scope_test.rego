package main

import rego.v1

# by(plan, env, stack, teams) adds the input.writ that writ serve gives a
# plan of stack@env by alice, a member of teams.
by(plan, env, stack_name, teams) := object.union(plan, {"writ": {
	"environment": env,
	"stack": stack_name,
	"decision": "plan",
	"actor": {"person": "github/user/1001", "display": "alice", "kind": "person", "teams": teams},
}})

resized_db := {"resource_changes": [{
	"address": "aws_db_instance.main",
	"type": "aws_db_instance",
	"change": {"actions": ["update"], "after": {"instance_class": "db.r7g.xlarge"}},
}]}

test_db_change_outside_dba_denied if {
	deny_db_change_by_team == {"aws_db_instance.main: only the dba team changes databases in prod, and alice isn't in it; ask the dba team to plan or apply this change"} with input as by(resized_db, "prod", "data/orders", ["web"])
}

test_db_change_by_dba_allowed if {
	count(deny_db_change_by_team) == 0 with input as by(resized_db, "prod", "data/orders", ["dba", "web"])
}

test_db_change_in_staging_allowed if {
	count(deny_db_change_by_team) == 0 with input as by(resized_db, "staging", "data/orders", ["web"])
}

public_alb := created("aws_lb.web", "aws_lb", {"internal": false, "load_balancer_type": "application"})

test_public_lb_in_prod_app_stack_denied if {
	deny_public_lb == {"aws_lb.web: internet-facing load balancers in prod live in stacks under edge/, and this stack is apps/shop; set internal = true or move it to an edge stack"} with input as by(public_alb, "prod", "apps/shop", [])
}

test_public_lb_in_staging_app_stack_warns if {
	count(deny_public_lb) == 0 with input as by(public_alb, "staging", "apps/shop", [])
	warn_public_lb == {"aws_lb.web: internet-facing load balancers live in stacks under edge/; prod denies this, so set internal = true or move it to an edge stack"} with input as by(public_alb, "staging", "apps/shop", [])
}

test_public_lb_in_edge_stack_allowed if {
	count(deny_public_lb) == 0 with input as by(public_alb, "prod", "edge/web", [])
}

test_internal_lb_allowed if {
	plan := created("aws_lb.api", "aws_lb", {"internal": true})
	count(deny_public_lb) == 0 with input as by(plan, "prod", "apps/shop", [])
}
