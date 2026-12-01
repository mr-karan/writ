package main

import rego.v1

test_instance_family_denied_in_staging if {
	plan := created("aws_instance.api", "aws_instance", {"instance_type": "c7i.large"})
	deny_instance_family == {"aws_instance.api: instance_type c7i.large isn't allowed in staging; use a family from m7i, t3, t4g"} with input as in_env(plan, "staging")
	count(deny_instance_family) == 0 with input as in_env(plan, "prod")
}

test_instance_family_default_under_conftest if {
	plan := created("aws_launch_template.api", "aws_launch_template", {"instance_type": "m7i.large"})
	deny_instance_family == {"aws_launch_template.api: instance_type m7i.large isn't allowed in this environment; use a family from t3, t4g"} with input as plan
}

test_missing_cost_center_warns if {
	plan := created("aws_sqs_queue.jobs", "aws_sqs_queue", {"tags": null, "tags_all": {"Owner": "platform"}})
	warn_missing_cost_center == {"aws_sqs_queue.jobs: has no CostCenter tag; add it to the resource's tags or the provider's default_tags"} with input as plan
}

test_cost_center_from_default_tags_allowed if {
	plan := created("aws_sqs_queue.jobs", "aws_sqs_queue", {"tags": null, "tags_all": {"CostCenter": "acme-web"}})
	count(warn_missing_cost_center) == 0 with input as plan
}

test_untaggable_resource_skipped if {
	plan := created("aws_iam_role_policy_attachment.a", "aws_iam_role_policy_attachment", {"policy_arn": "arn:aws:iam::aws:policy/ReadOnlyAccess"})
	count(warn_missing_cost_center) == 0 with input as plan
}

test_volume_size_by_environment if {
	plan := created("aws_ebs_volume.data", "aws_ebs_volume", {"size": 2000, "encrypted": true})
	deny_volume_size == {"aws_ebs_volume.data: size is 2000 GiB and dev allows 1024 GiB; use a smaller volume, or S3 for bulk data"} with input as in_env(plan, "dev")
	count(deny_volume_size) == 0 with input as in_env(plan, "prod")
}
