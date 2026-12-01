package main

import rego.v1

# Data recipes: storage that holds data stays private, encrypted, and in
# place. created_or_updated is in cookbook.rego, and environment in
# writ.rego.

# stateful_types hold data that a delete destroys. change.rego reads it too.
stateful_types := {
	"aws_db_instance",
	"aws_dynamodb_table",
	"aws_ebs_volume",
	"aws_efs_file_system",
	"aws_rds_cluster",
	"aws_s3_bucket",
}

# encryption_attribute is the attribute that turns on encryption at rest,
# by resource type.
encryption_attribute := {
	"aws_db_instance": "storage_encrypted",
	"aws_ebs_volume": "encrypted",
	"aws_efs_file_system": "encrypted",
	"aws_rds_cluster": "storage_encrypted",
}

# statements(doc) splits an IAM policy document's JSON text at each "}".
# Writ has no json.unmarshal, so the rules match statements as text. A
# statement without nested objects stays in one piece.
statements(doc) := split(doc, "}") if {
	is_string(doc)
} else := []

allows(statement) if regex.match(`"Effect"\s*:\s*"Allow"`, statement)

# METADATA
# title: No delete or replace of stateful resources in prod
# description: Denies a plan that deletes or replaces a database, volume, file system, table, or bucket in prod.
# custom:
#   severity: critical
deny_stateful_destroy contains msg if {
	environment == "prod"
	some rc in input.resource_changes
	rc.type in stateful_types
	"delete" in rc.change.actions
	msg := sprintf("%s: the plan deletes this %s in prod, and its data with it; revert the change that forces the replace, or ask the platform team to exempt it in this policy", [rc.address, rc.type])
}

# METADATA
# title: Encryption at rest
# description: Denies a database, volume, or file system that doesn't turn on encryption at rest.
# custom:
#   severity: high
deny_unencrypted_at_rest contains msg if {
	some rc in created_or_updated
	attribute := encryption_attribute[rc.type]
	object.get(rc.change.after, attribute, false) != true
	msg := sprintf("%s: set %s = true; AWS can't encrypt it in place later", [rc.address, attribute])
}

# METADATA
# title: No public bucket policy
# description: Denies an S3 bucket policy with a statement that allows the principal "*".
# custom:
#   severity: critical
deny_public_bucket_policy contains msg if {
	some rc in created_or_updated
	rc.type == "aws_s3_bucket_policy"
	some statement in statements(object.get(rc.change.after, "policy", ""))
	allows(statement)
	regex.match(`"Principal"\s*:\s*("\*"|\{\s*"AWS"\s*:\s*(\[\s*)?"\*")`, statement)
	msg := sprintf("%s: a statement allows the principal \"*\"; name the account or role ARNs that need access, or serve the objects through CloudFront", [rc.address])
}

# METADATA
# title: Deletion protection on RDS in prod
# description: Denies a prod RDS instance or cluster without deletion_protection, or one that skips its final snapshot.
# custom:
#   severity: high
deny_rds_unprotected contains msg if {
	environment == "prod"
	some rc in created_or_updated
	rc.type in {"aws_db_instance", "aws_rds_cluster"}
	object.get(rc.change.after, "deletion_protection", false) != true
	msg := sprintf("%s: set deletion_protection = true in prod", [rc.address])
}

deny_rds_unprotected contains msg if {
	environment == "prod"
	some rc in created_or_updated
	rc.type in {"aws_db_instance", "aws_rds_cluster"}
	object.get(rc.change.after, "skip_final_snapshot", false) == true
	msg := sprintf("%s: set skip_final_snapshot = false in prod, so a delete keeps a final snapshot", [rc.address])
}
