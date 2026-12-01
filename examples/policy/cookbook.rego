package main

import rego.v1

created_or_updated contains rc if {
	some rc in input.resource_changes
	some action in rc.change.actions
	action in {"create", "update"}
}

# 1. Require Owner and Environment tags on AWS resources.
tagged_aws_types := {"aws_db_instance", "aws_ebs_volume", "aws_instance", "aws_s3_bucket"}

required_tags := {"Environment", "Owner"}

resource_tags(rc) := tags if {
	tags := object.get(rc.change.after, "tags_all", null)
	is_object(tags)
} else := tags if {
	tags := object.get(rc.change.after, "tags", null)
	is_object(tags)
} else := {}

# METADATA
# title: Require Owner and Environment tags on AWS resources
# description: Blocks creating or updating AWS databases, volumes, instances, and S3 buckets without non-empty Owner and Environment tags.
deny_missing_tags contains msg if {
	some rc in created_or_updated
	rc.type in tagged_aws_types
	tags := resource_tags(rc)
	some key in required_tags
	object.get(tags, key, "") == ""
	msg := sprintf("%s: missing required tag %q", [rc.address, key])
}

# 2. Block public S3 access blocks and public canned ACLs.
s3_public_flags := {
	"block_public_acls",
	"block_public_policy",
	"ignore_public_acls",
	"restrict_public_buckets",
}

# METADATA
# scope: document
# title: Block public S3 buckets
# description: Blocks S3 public access blocks with any protection flag disabled and S3 bucket ACLs set to public canned values.
deny_public_s3 contains msg if {
	some rc in created_or_updated
	rc.type == "aws_s3_bucket_public_access_block"
	some flag in s3_public_flags
	object.get(rc.change.after, flag, false) != true
	msg := sprintf("%s: %s must be true", [rc.address, flag])
}

deny_public_s3 contains msg if {
	some rc in created_or_updated
	rc.type == "aws_s3_bucket_acl"
	object.get(rc.change.after, "acl", "") in {"authenticated-read", "public-read", "public-read-write"}
	msg := sprintf("%s: acl is %q; S3 buckets may not use a public ACL", [rc.address, rc.change.after.acl])
}

# 5. Cap EC2 instance size by environment.
non_prod_sizes := {"nano", "micro", "small", "medium"}

prod_sizes := {"nano", "micro", "small", "medium", "large", "xlarge", "2xlarge"}

instance_size(instance_type) := parts[1] if {
	parts := split(instance_type, ".")
	count(parts) == 2
}

# METADATA
# scope: document
# title: Cap EC2 instance size by environment
# description: Limits EC2 instances to medium outside prod and 2xlarge in prod.
deny_instance_size contains msg if {
	environment != "prod"
	some rc in created_or_updated
	rc.type == "aws_instance"
	it := object.get(rc.change.after, "instance_type", "")
	not instance_size(it) in non_prod_sizes
	msg := sprintf("%s: instance_type %q is too large outside prod; use nano, micro, small, or medium", [rc.address, it])
}

deny_instance_size contains msg if {
	environment == "prod"
	some rc in created_or_updated
	rc.type == "aws_instance"
	it := object.get(rc.change.after, "instance_type", "")
	not instance_size(it) in prod_sizes
	msg := sprintf("%s: instance_type %q exceeds the 2xlarge ceiling in prod", [rc.address, it])
}

# 6. Restrict AWS availability zones to approved regions.
approved_regions := {"eu-west-1", "us-east-1"}

in_approved_region(az) if {
	some prefix in approved_regions
	startswith(az, prefix)
}

# METADATA
# title: Restrict AWS availability zones to approved regions
# description: Blocks creating or updating EBS volumes, EC2 instances, or subnets outside eu-west-1 and us-east-1.
deny_region contains msg if {
	some rc in created_or_updated
	rc.type in {"aws_ebs_volume", "aws_instance", "aws_subnet"}
	az := object.get(rc.change.after, "availability_zone", "")
	az != ""
	not in_approved_region(az)
	msg := sprintf("%s: availability_zone %q is outside approved regions (eu-west-1, us-east-1)", [rc.address, az])
}

# 7. Warn on IAM wildcard actions.
# METADATA
# title: Warn on IAM wildcard actions
# description: Flags IAM policies and inline role policies that grant Action "*".
warn_iam_wildcard contains msg if {
	some rc in created_or_updated
	rc.type in {"aws_iam_policy", "aws_iam_role_policy"}
	policy_json := object.get(rc.change.after, "policy", "")
	regex.match(`"Action"\s*:\s*(\[\s*)?"\*"`, policy_json)
	msg := sprintf("%s: IAM policy grants wildcard Action \"*\"", [rc.address])
}
