package main

import rego.v1

# at_apply adds the input.writ that writ serve gives an apply of a prod
# plan with these approvals.
at_apply(plan, approvals) := object.union(plan, {"writ": {
	"environment": "prod",
	"decision": "apply",
	"approvals": approvals,
}})

deleted_volume := {"resource_changes": [{
	"address": "aws_ebs_volume.data",
	"type": "aws_ebs_volume",
	"change": {"actions": ["delete"], "after": null},
}]}

alice := {"person": "github/user/1001", "display": "alice", "via": "ui"}

bob := {"person": "github/user/1002", "display": "bob", "via": "cli"}

test_destroy_with_one_approval_denied if {
	deny_destroy_approvals == {"aws_ebs_volume.data: the plan deletes this aws_ebs_volume, so it needs 2 approvals and has 1; ask a second reviewer to run writ approve --remote"} with input as at_apply(deleted_volume, [alice])
}

test_destroy_with_two_approvals_allowed if {
	count(deny_destroy_approvals) == 0 with input as at_apply(deleted_volume, [alice, bob])
}

test_destroy_at_plan_point_allowed if {
	count(deny_destroy_approvals) == 0 with input as in_env(deleted_volume, "prod")
}
