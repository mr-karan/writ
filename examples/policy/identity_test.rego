package main

import rego.v1

admin_policy := `{"Statement":[{"Action":"*","Effect":"Allow","Resource":"*"}],"Version":"2012-10-17"}`

read_policy := `{"Statement":[{"Action":["s3:GetObject"],"Effect":"Allow","Resource":["arn:aws:s3:::acme-logs/*"]}],"Version":"2012-10-17"}`

test_admin_policy_denied if {
	plan := created("aws_iam_policy.ops", "aws_iam_policy", {"policy": admin_policy})
	deny_iam_admin == {"aws_iam_policy.ops: allows every action on every resource; list the actions and resource ARNs the role needs"} with input as plan
}

test_scoped_policy_allowed if {
	plan := created("aws_iam_policy.reader", "aws_iam_policy", {"policy": read_policy})
	count(deny_iam_admin) == 0 with input as plan
	count(deny_passrole_any) == 0 with input as plan
}

test_admin_attachment_denied if {
	plan := created("aws_iam_role_policy_attachment.ops", "aws_iam_role_policy_attachment", {"policy_arn": "arn:aws:iam::aws:policy/AdministratorAccess"})
	deny_iam_admin == {"aws_iam_role_policy_attachment.ops: attaches AdministratorAccess; attach a policy that lists the actions the role needs"} with input as plan
}

test_iam_user_denied if {
	plan := created("aws_iam_access_key.ci", "aws_iam_access_key", {"user": "ci"})
	deny_iam_user == {"aws_iam_access_key.ci: IAM users and access keys are long-lived credentials; give people SSO access and give workloads an IAM role"} with input as plan
}

test_trust_any_principal_denied if {
	trust := `{"Statement":[{"Action":"sts:AssumeRole","Effect":"Allow","Principal":{"AWS":"*"}}],"Version":"2012-10-17"}`
	plan := created("aws_iam_role.app", "aws_iam_role", {"assume_role_policy": trust})
	deny_trust_any_principal == {"aws_iam_role.app: the trust policy lets any principal assume the role; name the account, role, or service that assumes it"} with input as plan
}

test_trust_one_account_allowed if {
	trust := `{"Statement":[{"Action":"sts:AssumeRole","Effect":"Allow","Principal":{"AWS":"arn:aws:iam::111111111111:root"}}],"Version":"2012-10-17"}`
	plan := created("aws_iam_role.app", "aws_iam_role", {"assume_role_policy": trust})
	count(deny_trust_any_principal) == 0 with input as plan
}

test_passrole_any_denied if {
	policy := `{"Statement":[{"Action":["ecs:RunTask","iam:PassRole"],"Effect":"Allow","Resource":"*"}],"Version":"2012-10-17"}`
	plan := created("aws_iam_role_policy.deployer", "aws_iam_role_policy", {"policy": policy})
	deny_passrole_any == {"aws_iam_role_policy.deployer: allows iam:PassRole on every role; set Resource to the ARNs of the roles it passes"} with input as plan
}

test_passrole_one_role_allowed if {
	policy := `{"Statement":[{"Action":"iam:PassRole","Effect":"Allow","Resource":"arn:aws:iam::111111111111:role/app-task"}],"Version":"2012-10-17"}`
	plan := created("aws_iam_role_policy.deployer", "aws_iam_role_policy", {"policy": policy})
	count(deny_passrole_any) == 0 with input as plan
}
