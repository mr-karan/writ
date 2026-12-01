package main

import rego.v1

# in_env adds the input.writ that writ serve gives a plan of env.
in_env(plan, env) := object.union(plan, {"writ": {"environment": env, "decision": "plan"}})

replaced_db := {"resource_changes": [{
	"address": "aws_db_instance.main",
	"type": "aws_db_instance",
	"change": {"actions": ["delete", "create"], "after": {}},
}]}

test_stateful_replace_in_prod_denied if {
	deny_stateful_destroy == {"aws_db_instance.main: the plan deletes this aws_db_instance in prod, and its data with it; revert the change that forces the replace, or ask the platform team to exempt it in this policy"} with input as in_env(replaced_db, "prod")
}

test_stateful_replace_in_staging_allowed if {
	count(deny_stateful_destroy) == 0 with input as in_env(replaced_db, "staging")
}

test_unencrypted_efs_denied if {
	plan := created("aws_efs_file_system.shared", "aws_efs_file_system", {})
	deny_unencrypted_at_rest == {"aws_efs_file_system.shared: set encrypted = true; AWS can't encrypt it in place later"} with input as plan
}

test_encrypted_cluster_allowed if {
	plan := created("aws_rds_cluster.main", "aws_rds_cluster", {"storage_encrypted": true})
	count(deny_unencrypted_at_rest) == 0 with input as plan
}

public_read := `{"Statement":[{"Action":"s3:GetObject","Effect":"Allow","Principal":"*","Resource":"arn:aws:s3:::acme-assets/*"}],"Version":"2012-10-17"}`

deny_insecure := `{"Statement":[{"Action":"s3:*","Condition":{"Bool":{"aws:SecureTransport":"false"}},"Effect":"Deny","Principal":"*","Resource":"arn:aws:s3:::acme-assets/*"}],"Version":"2012-10-17"}`

test_public_bucket_policy_denied if {
	plan := created("aws_s3_bucket_policy.assets", "aws_s3_bucket_policy", {"policy": public_read})
	deny_public_bucket_policy == {`aws_s3_bucket_policy.assets: a statement allows the principal "*"; name the account or role ARNs that need access, or serve the objects through CloudFront`} with input as plan
}

test_deny_statement_for_everyone_allowed if {
	plan := created("aws_s3_bucket_policy.assets", "aws_s3_bucket_policy", {"policy": deny_insecure})
	count(deny_public_bucket_policy) == 0 with input as plan
}

test_rds_unprotected_in_prod_denied if {
	plan := created("aws_db_instance.main", "aws_db_instance", {"deletion_protection": false, "skip_final_snapshot": true, "storage_encrypted": true})
	deny_rds_unprotected == {
		"aws_db_instance.main: set deletion_protection = true in prod",
		"aws_db_instance.main: set skip_final_snapshot = false in prod, so a delete keeps a final snapshot",
	} with input as in_env(plan, "prod")
	count(deny_rds_unprotected) == 0 with input as in_env(plan, "dev")
}
