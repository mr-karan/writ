package main

import rego.v1

# Identity recipes. IAM policies arrive as JSON text, so these rules
# match each statement's text with statements(doc) and allows(statement)
# from data.rego. A policy built from a value OpenTofu learns only at
# apply, such as a new bucket's ARN, is unknown at plan and these rules
# can't read it. created_or_updated is in cookbook.rego.

iam_policy_types := {"aws_iam_group_policy", "aws_iam_policy", "aws_iam_role_policy", "aws_iam_user_policy"}

policy_attachment_types := {
	"aws_iam_group_policy_attachment",
	"aws_iam_policy_attachment",
	"aws_iam_role_policy_attachment",
	"aws_iam_user_policy_attachment",
}

any_resource(statement) if regex.match(`"Resource"\s*:\s*(\[[^\]]*)?"\*"`, statement)

# allowed_statements has [address, statement] for each Allow statement of
# an IAM policy the plan creates or updates.
allowed_statements contains [rc.address, statement] if {
	some rc in created_or_updated
	rc.type in iam_policy_types
	some statement in statements(object.get(rc.change.after, "policy", ""))
	allows(statement)
}

# METADATA
# title: No administrator policies
# description: Denies an IAM policy that allows every action on every resource, or an attachment of AdministratorAccess.
# custom:
#   severity: critical
deny_iam_admin contains msg if {
	some [address, statement] in allowed_statements
	regex.match(`"Action"\s*:\s*(\[[^\]]*)?"\*(:\*)?"`, statement)
	any_resource(statement)
	msg := sprintf("%s: allows every action on every resource; list the actions and resource ARNs the role needs", [address])
}

deny_iam_admin contains msg if {
	some rc in created_or_updated
	rc.type in policy_attachment_types
	endswith(object.get(rc.change.after, "policy_arn", ""), ":policy/AdministratorAccess")
	msg := sprintf("%s: attaches AdministratorAccess; attach a policy that lists the actions the role needs", [rc.address])
}

# METADATA
# title: No IAM users or access keys
# description: Denies IAM users, their access keys, and console passwords; people sign in through SSO and workloads assume roles.
# custom:
#   severity: high
deny_iam_user contains msg if {
	some rc in input.resource_changes
	rc.type in {"aws_iam_access_key", "aws_iam_user", "aws_iam_user_login_profile"}
	"create" in rc.change.actions
	msg := sprintf("%s: IAM users and access keys are long-lived credentials; give people SSO access and give workloads an IAM role", [rc.address])
}

# METADATA
# title: No "*" principal in trust policies
# description: Denies an IAM role whose trust policy lets any AWS principal assume it.
# custom:
#   severity: critical
deny_trust_any_principal contains msg if {
	some rc in created_or_updated
	rc.type == "aws_iam_role"
	some statement in statements(object.get(rc.change.after, "assume_role_policy", ""))
	allows(statement)
	regex.match(`"Principal"\s*:\s*("\*"|\{\s*"AWS"\s*:\s*(\[[^\]]*)?"\*")`, statement)
	msg := sprintf("%s: the trust policy lets any principal assume the role; name the account, role, or service that assumes it", [rc.address])
}

# METADATA
# title: Limit iam:PassRole
# description: Denies an IAM policy that allows iam:PassRole on every role, which lets its holder hand any role to a service.
# custom:
#   severity: high
deny_passrole_any contains msg if {
	some [address, statement] in allowed_statements
	regex.match(`(?i)"iam:(PassRole|\*)"`, statement)
	any_resource(statement)
	msg := sprintf("%s: allows iam:PassRole on every role; set Resource to the ARNs of the roles it passes", [address])
}
