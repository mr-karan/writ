package main

import rego.v1

# Cost and hygiene recipes. created_or_updated and resource_tags are in
# cookbook.rego, and environment in writ.rego. Under conftest the
# environment is "", so these rules use their default limits.

# allowed_families lists the instance families each environment may run.
allowed_families := {
	"prod": {"c7i", "m7i", "r7i"},
	"staging": {"m7i", "t3", "t4g"},
}

default_families := {"t3", "t4g"}

# max_volume_gib is the largest EBS volume, in GiB, by environment.
max_volume_gib := {"prod": 4096}

default_max_volume_gib := 1024

# METADATA
# title: Allowed instance families per environment
# description: Denies an EC2 instance or launch template whose instance family isn't on its environment's list.
# custom:
#   severity: medium
deny_instance_family contains msg if {
	some rc in created_or_updated
	rc.type in {"aws_instance", "aws_launch_template"}
	instance_type := object.get(rc.change.after, "instance_type", null)
	is_string(instance_type)
	families := object.get(allowed_families, environment, default_families)
	not split(instance_type, ".")[0] in families
	msg := sprintf("%s: instance_type %s isn't allowed in %s; use a family from %s", [rc.address, instance_type, env_name, concat(", ", sort(families))])
}

env_name := environment if {
	environment != ""
} else := "this environment"

# METADATA
# title: CostCenter tag
# description: Warns on a taggable AWS resource without a CostCenter tag, so its cost lands on a team's bill.
# custom:
#   severity: low
warn_missing_cost_center contains msg if {
	some rc in created_or_updated
	startswith(rc.type, "aws_")
	"tags" in object.keys(rc.change.after)
	not object.get(rc.change, ["after_unknown", "tags_all"], false) == true
	object.get(resource_tags(rc), "CostCenter", "") == ""
	msg := sprintf("%s: has no CostCenter tag; add it to the resource's tags or the provider's default_tags", [rc.address])
}

# METADATA
# title: Maximum EBS volume size
# description: Denies an EBS volume larger than its environment's limit.
# custom:
#   severity: medium
deny_volume_size contains msg if {
	some rc in created_or_updated
	rc.type == "aws_ebs_volume"
	size := object.get(rc.change.after, "size", 0)
	is_number(size)
	limit := object.get(max_volume_gib, environment, default_max_volume_gib)
	size > limit
	msg := sprintf("%s: size is %d GiB and %s allows %d GiB; use a smaller volume, or S3 for bulk data", [rc.address, size, env_name, limit])
}
