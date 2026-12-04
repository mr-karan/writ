# Policy cookbook

Tested Rego rules for a [policy set](../concepts/glossary.md), grouped by what they protect. Every rule lives in `examples/policy/` with unit tests beside it, and each Rego block on this page is checked against those files by `TestCookbookMatchesExamples`, so the page and the files can't drift.

Run every test locally:

```sh
conftest verify --policy examples/policy
```

To load a set into `writ serve`, see [Write and test a policy](write-a-policy.md). For `input`, `input.writ`, and the allowed built-ins, see [Policy reference](reference.md).

| Group | Recipes |
| --- | --- |
| [Network](#network) | No SSH or RDP from the internet, public ingress only on 80 and 443, no public IP on instances, no default VPC |
| [Data](#data) | No public S3, encryption at rest, no delete or replace of stateful resources in prod, deletion protection on RDS |
| [Identity](#identity) | No administrator policies, no IAM users or access keys, no `*` principal in trust policies, limit `iam:PassRole` |
| [Cost and hygiene](#cost-and-hygiene) | Instance families and sizes per environment, approved regions, required tags, maximum EBS size |
| [Change safety](#change-safety) | Change windows, deletes in prod, two approvals to destroy data, and when to use an approval rule instead |
| [Writ-aware rules](#writ-aware-rules) | Rules scoped by environment, stack, and the actor's teams |
| [Keys and files](#keys-and-files) | RSA key size, local file modes, replacements of protected resources |

## Use the recipes

Copy `examples/policy` as one set, or copy the files for the groups you want. Every file is in `package main` and some share helpers, so copy a file's dependencies with it:

| File | Group | Needs |
| --- | --- | --- |
| `writ.rego` | Helpers | |
| `cookbook.rego` | Data, Cost and hygiene | `writ.rego` |
| `network.rego` | Network | `cookbook.rego` |
| `data.rego` | Data | `cookbook.rego`, `writ.rego` |
| `identity.rego` | Identity | `cookbook.rego`, `data.rego` |
| `cost.rego` | Cost and hygiene | `cookbook.rego`, `writ.rego` |
| `change.rego` | Change safety | `data.rego`, `writ.rego` |
| `deletes.rego`, `window.rego` | Change safety | `writ.rego` |
| `scope.rego` | Writ-aware rules | `cookbook.rego`, `writ.rego` |
| `tls.rego`, `files.rego`, `replace.rego` | Keys and files | |

The rules in `network.rego`, `data.rego`, `identity.rego`, `cost.rego`, `change.rego`, and `scope.rego` carry an [OPA METADATA block](reference.md#rule-metadata-annotations) with a `title`, a `description`, and `custom.severity` (`critical`, `high`, `medium`, or `low`). Change the lists at the top of a file (ports, families, sizes, regions, team and stack names) to match your estate.

Messages start with the resource's address and, where there's a fix, say what it is.

**Limits:** the AWS recipes read the plan document, so they see only values OpenTofu knows at plan time. An attribute the provider computes, such as `vpc_id` left unset or a policy built from a new bucket's ARN, is unknown at plan and the rules can't read it. Writ has no `json.unmarshal`, so the IAM rules match each policy statement as JSON text. A statement with a nested `Condition` object is split there, so the rules can miss or flag it. Cover your own policy shapes with unit tests.

## Shared helpers

`writ.rego` reads `input.writ`, which `writ serve` adds and `conftest` doesn't, so each value defaults to `""`:

```rego
environment := object.get(input, ["writ", "environment"], "")

decision := object.get(input, ["writ", "decision"], "")
```

`cookbook.rego` lists the resources a plan creates or updates, and reads a resource's tags:

```rego
created_or_updated contains rc if {
	some rc in input.resource_changes
	some action in rc.change.actions
	action in {"create", "update"}
}

resource_tags(rc) := tags if {
	tags := object.get(rc.change.after, "tags_all", null)
	is_object(tags)
} else := tags if {
	tags := object.get(rc.change.after, "tags", null)
	is_object(tags)
} else := {}
```

The tests build plans with two helpers, `created` in `network_test.rego` and `in_env` in `data_test.rego`:

```rego
created(address, type, after) := {"resource_changes": [{
	"address": address,
	"type": type,
	"change": {"actions": ["create"], "after": after},
}]}
```

```rego
in_env(plan, env) := object.union(plan, {"writ": {"environment": env, "decision": "plan"}})
```

The sample messages below are the exact strings the named tests assert.

## Network

The network rules read security group rules in all three shapes the AWS provider has: `aws_security_group` with inline `ingress` blocks, `aws_security_group_rule`, and `aws_vpc_security_group_ingress_rule`. `world_ingress` turns each one open to `0.0.0.0/0` or `::/0` into an address and a port range, and protocol `-1` into every port:

```rego
world_cidrs := {"0.0.0.0/0", "::/0"}

admin_ports := {22, 3389}

listed(x) := x if {
	is_array(x)
} else := []

port_range(proto, rule) := [0, 65535] if {
	proto in {"-1", "all"}
} else := [rule.from_port, rule.to_port]

world_ingress contains [rc.address, ports[0], ports[1]] if {
	some rc in created_or_updated
	rc.type == "aws_vpc_security_group_ingress_rule"
	rule := rc.change.after
	some cidr in [object.get(rule, "cidr_ipv4", ""), object.get(rule, "cidr_ipv6", "")]
	cidr in world_cidrs
	ports := port_range(object.get(rule, "ip_protocol", ""), rule)
}

world_ingress contains [rc.address, ports[0], ports[1]] if {
	some rc in created_or_updated
	rc.type == "aws_security_group_rule"
	rule := rc.change.after
	rule.type == "ingress"
	some cidr in array.concat(listed(object.get(rule, "cidr_blocks", [])), listed(object.get(rule, "ipv6_cidr_blocks", [])))
	cidr in world_cidrs
	ports := port_range(object.get(rule, "protocol", ""), rule)
}

world_ingress contains [rc.address, ports[0], ports[1]] if {
	some rc in created_or_updated
	rc.type == "aws_security_group"
	some rule in listed(object.get(rc.change.after, "ingress", []))
	some cidr in array.concat(listed(object.get(rule, "cidr_blocks", [])), listed(object.get(rule, "ipv6_cidr_blocks", [])))
	cidr in world_cidrs
	ports := port_range(object.get(rule, "protocol", ""), rule)
}

opens_admin_port(from, to) if {
	some port in admin_ports
	from <= port
	to >= port
}
```

### No SSH or RDP from the internet

Stops an ingress rule that opens port 22 or 3389 to the internet, including a range or protocol `-1` that covers them.

```rego
# METADATA
# title: No SSH or RDP from the internet
# description: Denies an ingress rule that opens port 22 or 3389 to 0.0.0.0/0 or ::/0.
# custom:
#   severity: critical
deny_admin_port_world contains msg if {
	some [address, from, to] in world_ingress
	some port in admin_ports
	from <= port
	to >= port
	msg := sprintf("%s: opens port %d to the internet; reach hosts through SSM Session Manager or a VPN, and allow only their CIDR", [address, port])
}
```

```rego
test_ssh_world_inline_denied if {
	plan := created("aws_security_group.bastion", "aws_security_group", {"ingress": [{
		"cidr_blocks": ["0.0.0.0/0"],
		"ipv6_cidr_blocks": [],
		"from_port": 22,
		"to_port": 22,
		"protocol": "tcp",
	}]})
	deny_admin_port_world == {"aws_security_group.bastion: opens port 22 to the internet; reach hosts through SSM Session Manager or a VPN, and allow only their CIDR"} with input as plan
	count(deny_public_ingress_port) == 0 with input as plan
}
```

```text
aws_security_group.bastion: opens port 22 to the internet; reach hosts through SSM Session Manager or a VPN, and allow only their CIDR
```

Asserted by `test_ssh_world_inline_denied`.

### Public ingress only on 80 and 443

Stops an ingress rule that opens any port but 80 or 443 to the internet, so only load balancers serve it.

```rego
# METADATA
# title: Public ingress only on 80 and 443
# description: Denies an ingress rule open to the internet on any port but 80 or 443, so only load balancers serve the internet.
# custom:
#   severity: high
deny_public_ingress_port contains msg if {
	some [address, from, to] in world_ingress
	not opens_admin_port(from, to)
	not web_port(from, to)
	msg := sprintf("%s: opens %s to the internet; open only 80 or 443, on a load balancer's security group", [address, ports_text(from, to)])
}

web_port(from, to) if {
	from == to
	from in {80, 443}
}

ports_text(from, to) := sprintf("port %d", [from]) if {
	from == to
} else := sprintf("ports %d to %d", [from, to])
```

```rego
test_public_app_port_denied if {
	plan := created("aws_vpc_security_group_ingress_rule.app", "aws_vpc_security_group_ingress_rule", {
		"cidr_ipv4": "0.0.0.0/0",
		"from_port": 8080,
		"to_port": 8090,
		"ip_protocol": "tcp",
	})
	deny_public_ingress_port == {"aws_vpc_security_group_ingress_rule.app: opens ports 8080 to 8090 to the internet; open only 80 or 443, on a load balancer's security group"} with input as plan
}
```

```text
aws_vpc_security_group_ingress_rule.app: opens ports 8080 to 8090 to the internet; open only 80 or 443, on a load balancer's security group
```

Asserted by `test_public_app_port_denied`.

### No public IP on instances

Stops an `aws_instance` with a public IP address, so traffic reaches it through a load balancer.

```rego
# METADATA
# title: No public IP on instances
# description: Denies an aws_instance with associate_public_ip_address = true; put it behind a load balancer.
# custom:
#   severity: high
deny_instance_public_ip contains msg if {
	some rc in created_or_updated
	rc.type == "aws_instance"
	object.get(rc.change.after, "associate_public_ip_address", false) == true
	msg := sprintf("%s: associate_public_ip_address is true; set it to false and serve traffic through an aws_lb", [rc.address])
}
```

```rego
test_instance_public_ip_denied if {
	plan := created("aws_instance.web", "aws_instance", {"associate_public_ip_address": true})
	deny_instance_public_ip == {"aws_instance.web: associate_public_ip_address is true; set it to false and serve traffic through an aws_lb"} with input as plan
}
```

```text
aws_instance.web: associate_public_ip_address is true; set it to false and serve traffic through an aws_lb
```

Asserted by `test_instance_public_ip_denied`.

### No resources in the default VPC

Stops a stack from managing `aws_default_vpc` or `aws_default_subnet`, which is how resources get placed in the default VPC. **Limit:** an instance with no `subnet_id` also lands there, but `subnet_id` is computed, so the plan shows it as unknown.

```rego
# METADATA
# title: No resources in the default VPC
# description: Denies adopting the default VPC or its subnets into a stack, which is how resources get placed in them.
# custom:
#   severity: medium
deny_default_vpc contains msg if {
	some rc in created_or_updated
	rc.type in {"aws_default_subnet", "aws_default_vpc"}
	msg := sprintf("%s: manages the default VPC, so resources land in it; create an aws_vpc and aws_subnet for the stack instead", [rc.address])
}
```

```rego
test_default_vpc_denied if {
	plan := created("aws_default_subnet.a", "aws_default_subnet", {"availability_zone": "eu-west-1a"})
	deny_default_vpc == {"aws_default_subnet.a: manages the default VPC, so resources land in it; create an aws_vpc and aws_subnet for the stack instead"} with input as plan
}
```

```text
aws_default_subnet.a: manages the default VPC, so resources land in it; create an aws_vpc and aws_subnet for the stack instead
```

Asserted by `test_default_vpc_denied`.

## Data

`data.rego` lists the resource types whose delete destroys data, and splits an IAM policy document into statements:

```rego
stateful_types := {
	"aws_db_instance",
	"aws_dynamodb_table",
	"aws_ebs_volume",
	"aws_efs_file_system",
	"aws_rds_cluster",
	"aws_s3_bucket",
}

statements(doc) := split(doc, "}") if {
	is_string(doc)
} else := []

allows(statement) if regex.match(`"Effect"\s*:\s*"Allow"`, statement)
```

### No public S3

Stops a public access block with any flag off, a public canned ACL (in `cookbook.rego`), and a bucket policy that allows the principal `"*"` (in `data.rego`). A `Deny` statement for `"*"`, such as one that refuses plain HTTP, passes.

```rego
s3_public_flags := {
	"block_public_acls",
	"block_public_policy",
	"ignore_public_acls",
	"restrict_public_buckets",
}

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
```

```rego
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
```

```rego
public_read := `{"Statement":[{"Action":"s3:GetObject","Effect":"Allow","Principal":"*","Resource":"arn:aws:s3:::acme-assets/*"}],"Version":"2012-10-17"}`

test_public_bucket_policy_denied if {
	plan := created("aws_s3_bucket_policy.assets", "aws_s3_bucket_policy", {"policy": public_read})
	deny_public_bucket_policy == {`aws_s3_bucket_policy.assets: a statement allows the principal "*"; name the account or role ARNs that need access, or serve the objects through CloudFront`} with input as plan
}
```

```text
aws_s3_bucket_policy.assets: a statement allows the principal "*"; name the account or role ARNs that need access, or serve the objects through CloudFront
```

Asserted by `test_public_bucket_policy_denied`.

### Encryption at rest

Stops an RDS instance or cluster, EBS volume, or EFS file system without encryption at rest. Add a type and its attribute to `encryption_attribute` to cover more.

```rego
encryption_attribute := {
	"aws_db_instance": "storage_encrypted",
	"aws_ebs_volume": "encrypted",
	"aws_efs_file_system": "encrypted",
	"aws_rds_cluster": "storage_encrypted",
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
```

```rego
test_unencrypted_efs_denied if {
	plan := created("aws_efs_file_system.shared", "aws_efs_file_system", {})
	deny_unencrypted_at_rest == {"aws_efs_file_system.shared: set encrypted = true; AWS can't encrypt it in place later"} with input as plan
}
```

```text
aws_efs_file_system.shared: set encrypted = true; AWS can't encrypt it in place later
```

Asserted by `test_unencrypted_efs_denied`.

### No delete or replace of stateful resources in prod

Stops a prod plan that deletes or replaces a database, volume, file system, table, or bucket. A replace is usually an accident: a changed attribute that forces a new resource.

```rego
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
```

```rego
replaced_db := {"resource_changes": [{
	"address": "aws_db_instance.main",
	"type": "aws_db_instance",
	"change": {"actions": ["delete", "create"], "after": {}},
}]}

test_stateful_replace_in_prod_denied if {
	deny_stateful_destroy == {"aws_db_instance.main: the plan deletes this aws_db_instance in prod, and its data with it; revert the change that forces the replace, or ask the platform team to exempt it in this policy"} with input as in_env(replaced_db, "prod")
}
```

```text
aws_db_instance.main: the plan deletes this aws_db_instance in prod, and its data with it; revert the change that forces the replace, or ask the platform team to exempt it in this policy
```

Asserted by `test_stateful_replace_in_prod_denied`.

### Deletion protection on RDS

Stops a prod RDS instance or cluster without `deletion_protection`, or one that would skip its final snapshot.

```rego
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
```

```rego
test_rds_unprotected_in_prod_denied if {
	plan := created("aws_db_instance.main", "aws_db_instance", {"deletion_protection": false, "skip_final_snapshot": true, "storage_encrypted": true})
	deny_rds_unprotected == {
		"aws_db_instance.main: set deletion_protection = true in prod",
		"aws_db_instance.main: set skip_final_snapshot = false in prod, so a delete keeps a final snapshot",
	} with input as in_env(plan, "prod")
	count(deny_rds_unprotected) == 0 with input as in_env(plan, "dev")
}
```

```text
aws_db_instance.main: set deletion_protection = true in prod
aws_db_instance.main: set skip_final_snapshot = false in prod, so a delete keeps a final snapshot
```

Asserted by `test_rds_unprotected_in_prod_denied`.

## Identity

The identity rules read IAM policy JSON with `statements` and `allows` from `data.rego`:

```rego
iam_policy_types := {"aws_iam_group_policy", "aws_iam_policy", "aws_iam_role_policy", "aws_iam_user_policy"}

policy_attachment_types := {
	"aws_iam_group_policy_attachment",
	"aws_iam_policy_attachment",
	"aws_iam_role_policy_attachment",
	"aws_iam_user_policy_attachment",
}

any_resource(statement) if regex.match(`"Resource"\s*:\s*(\[[^\]]*)?"\*"`, statement)

allowed_statements contains [rc.address, statement] if {
	some rc in created_or_updated
	rc.type in iam_policy_types
	some statement in statements(object.get(rc.change.after, "policy", ""))
	allows(statement)
}
```

### No administrator policies

Stops an IAM policy that allows every action (`*` or `*:*`) on every resource, and an attachment of `AdministratorAccess`.

```rego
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
```

```rego
admin_policy := `{"Statement":[{"Action":"*","Effect":"Allow","Resource":"*"}],"Version":"2012-10-17"}`

test_admin_policy_denied if {
	plan := created("aws_iam_policy.ops", "aws_iam_policy", {"policy": admin_policy})
	deny_iam_admin == {"aws_iam_policy.ops: allows every action on every resource; list the actions and resource ARNs the role needs"} with input as plan
}
```

```text
aws_iam_policy.ops: allows every action on every resource; list the actions and resource ARNs the role needs
```

Asserted by `test_admin_policy_denied`.

### No IAM users or access keys

Stops IAM users, access keys, and console passwords. People sign in through SSO, and workloads assume roles.

```rego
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
```

```rego
test_iam_user_denied if {
	plan := created("aws_iam_access_key.ci", "aws_iam_access_key", {"user": "ci"})
	deny_iam_user == {"aws_iam_access_key.ci: IAM users and access keys are long-lived credentials; give people SSO access and give workloads an IAM role"} with input as plan
}
```

```text
aws_iam_access_key.ci: IAM users and access keys are long-lived credentials; give people SSO access and give workloads an IAM role
```

Asserted by `test_iam_user_denied`.

### No `*` principal in trust policies

Stops an IAM role that any AWS principal can assume. The rule flags `"*"` even when the statement has a `Condition`.

```rego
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
```

```rego
test_trust_any_principal_denied if {
	trust := `{"Statement":[{"Action":"sts:AssumeRole","Effect":"Allow","Principal":{"AWS":"*"}}],"Version":"2012-10-17"}`
	plan := created("aws_iam_role.app", "aws_iam_role", {"assume_role_policy": trust})
	deny_trust_any_principal == {"aws_iam_role.app: the trust policy lets any principal assume the role; name the account, role, or service that assumes it"} with input as plan
}
```

```text
aws_iam_role.app: the trust policy lets any principal assume the role; name the account, role, or service that assumes it
```

Asserted by `test_trust_any_principal_denied`.

### Limit `iam:PassRole`

Stops a policy that allows `iam:PassRole` (or `iam:*`) on every role, which lets its holder hand any role to a service it launches.

```rego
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
```

```rego
test_passrole_any_denied if {
	policy := `{"Statement":[{"Action":["ecs:RunTask","iam:PassRole"],"Effect":"Allow","Resource":"*"}],"Version":"2012-10-17"}`
	plan := created("aws_iam_role_policy.deployer", "aws_iam_role_policy", {"policy": policy})
	deny_passrole_any == {"aws_iam_role_policy.deployer: allows iam:PassRole on every role; set Resource to the ARNs of the roles it passes"} with input as plan
}
```

```text
aws_iam_role_policy.deployer: allows iam:PassRole on every role; set Resource to the ARNs of the roles it passes
```

Asserted by `test_passrole_any_denied`.

## Cost and hygiene

Under `conftest`, `environment` is `""`, so these rules use their default limits.

### Allowed instance families per environment

Stops an EC2 instance or launch template whose family (the part of `instance_type` before the dot) isn't on its environment's list.

```rego
allowed_families := {
	"prod": {"c7i", "m7i", "r7i"},
	"staging": {"m7i", "t3", "t4g"},
}

default_families := {"t3", "t4g"}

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
```

```rego
test_instance_family_denied_in_staging if {
	plan := created("aws_instance.api", "aws_instance", {"instance_type": "c7i.large"})
	deny_instance_family == {"aws_instance.api: instance_type c7i.large isn't allowed in staging; use a family from m7i, t3, t4g"} with input as in_env(plan, "staging")
	count(deny_instance_family) == 0 with input as in_env(plan, "prod")
}
```

```text
aws_instance.api: instance_type c7i.large isn't allowed in staging; use a family from m7i, t3, t4g
```

Asserted by `test_instance_family_denied_in_staging`.

`deny_instance_size` in `cookbook.rego` caps the size instead: `nano` to `medium` outside prod, up to `2xlarge` in prod.

```rego
non_prod_sizes := {"nano", "micro", "small", "medium"}

prod_sizes := {"nano", "micro", "small", "medium", "large", "xlarge", "2xlarge"}

instance_size(instance_type) := parts[1] if {
	parts := split(instance_type, ".")
	count(parts) == 2
}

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
```

### Approved regions

Stops subnets, EBS volumes, and EC2 instances in an availability zone outside the approved regions.

```rego
approved_regions := {"eu-west-1", "us-east-1"}

in_approved_region(az) if {
	some prefix in approved_regions
	startswith(az, prefix)
}

deny_region contains msg if {
	some rc in created_or_updated
	rc.type in {"aws_ebs_volume", "aws_instance", "aws_subnet"}
	az := object.get(rc.change.after, "availability_zone", "")
	az != ""
	not in_approved_region(az)
	msg := sprintf("%s: availability_zone %q is outside approved regions (eu-west-1, us-east-1)", [rc.address, az])
}
```

```rego
test_region_constraint if {
	bad_az := {"resource_changes": [{
		"address": "aws_subnet.a",
		"type": "aws_subnet",
		"change": {"actions": ["create"], "after": {"availability_zone": "ap-south-1a"}},
	}]}
	count(deny_region) == 1 with input as bad_az

	good_az := {"resource_changes": [{
		"address": "aws_subnet.a",
		"type": "aws_subnet",
		"change": {"actions": ["create"], "after": {"availability_zone": "eu-west-1a"}},
	}]}
	count(deny_region) == 0 with input as good_az
}
```

### Required tags

`deny_missing_tags` in `cookbook.rego` denies four resource types without `Owner` and `Environment`. `warn_missing_cost_center` warns, without blocking, on any taggable AWS resource without `CostCenter`. Both read `tags_all`, which includes the provider's `default_tags`.

```rego
tagged_aws_types := {"aws_db_instance", "aws_ebs_volume", "aws_instance", "aws_s3_bucket"}

required_tags := {"Environment", "Owner"}

deny_missing_tags contains msg if {
	some rc in created_or_updated
	rc.type in tagged_aws_types
	tags := resource_tags(rc)
	some key in required_tags
	object.get(tags, key, "") == ""
	msg := sprintf("%s: missing required tag %q", [rc.address, key])
}
```

```rego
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
```

```rego
test_missing_cost_center_warns if {
	plan := created("aws_sqs_queue.jobs", "aws_sqs_queue", {"tags": null, "tags_all": {"Owner": "platform"}})
	warn_missing_cost_center == {"aws_sqs_queue.jobs: has no CostCenter tag; add it to the resource's tags or the provider's default_tags"} with input as plan
}
```

```text
aws_sqs_queue.jobs: has no CostCenter tag; add it to the resource's tags or the provider's default_tags
```

Asserted by `test_missing_cost_center_warns`.

To make a warning block, rename the rule from `warn_` to `deny_`, or keep it `warn_` and deny only in prod as in [Writ-aware rules](#writ-aware-rules).

### Maximum EBS size

Stops an EBS volume larger than its environment's limit.

```rego
max_volume_gib := {"prod": 4096}

default_max_volume_gib := 1024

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
```

```rego
test_volume_size_by_environment if {
	plan := created("aws_ebs_volume.data", "aws_ebs_volume", {"size": 2000, "encrypted": true})
	deny_volume_size == {"aws_ebs_volume.data: size is 2000 GiB and dev allows 1024 GiB; use a smaller volume, or S3 for bulk data"} with input as in_env(plan, "dev")
	count(deny_volume_size) == 0 with input as in_env(plan, "prod")
}
```

```text
aws_ebs_volume.data: size is 2000 GiB and dev allows 1024 GiB; use a smaller volume, or S3 for bulk data
```

Asserted by `test_volume_size_by_environment`.

## Change safety

### Change windows

Stops applies to prod from 09:00 to 16:00 `Asia/Kolkata`, Monday to Friday. Planning and approving still work. At apply, `POST /v1/runs` returns `403`, leaves the plan `approved`, and spends no CI token.

```rego
zone := "Asia/Kolkata"

deny_window contains msg if {
	decision == "apply"
	environment == "prod"
	now := time.parse_rfc3339_ns(input.writ.now)
	time.weekday([now, zone]) in {"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"}
	[hour, _, _] := time.clock([now, zone])
	hour >= 9
	hour < 16
	msg := sprintf("no applies to prod from 09:00 to 16:00 %s, Monday to Friday", [zone])
}
```

```rego
apply_at(now) := {"resource_changes": [], "writ": {"environment": "prod", "decision": "apply", "now": now}}

test_window_denies_wednesday_morning if {
	count(deny_window) == 1 with input as apply_at("2026-11-11T03:30:00Z")
}

test_window_allows_saturday if {
	count(deny_window) == 0 with input as apply_at("2026-11-14T04:30:00Z")
}
```

### Deny deletes in prod, warn elsewhere

Stops every delete in prod, and warns on deletes in other environments and under `conftest`.

```rego
deleted contains rc if {
	some rc in input.resource_changes
	rc.change.actions == ["delete"]
}

deny_delete contains msg if {
	environment == "prod"
	some rc in deleted
	msg := sprintf("%s: a plan deletes nothing in prod; remove the object from the code in a change of its own, reviewed by the owning team", [rc.address])
}

warn_delete contains msg if {
	environment != "prod"
	some rc in deleted
	msg := sprintf("%s is deleted", [rc.address])
}
```

```rego
deletion(env) := {
	"resource_changes": [{"address": "random_pet.p", "type": "random_pet", "change": {"actions": ["delete"]}}],
	"writ": {"environment": env, "decision": "plan"},
}

test_delete_in_prod_denied if {
	count(deny_delete) == 1 with input as deletion("prod")
}

test_delete_elsewhere_warns if {
	count(deny_delete) == 0 with input as deletion("staging")
	count(warn_delete) == 1 with input as deletion("staging")
}
```

### Two approvals to destroy data

Put this rule in a mandatory set to require two approvals even during an override. Writ evaluates it at the apply point, where `input.writ.approvals` lists the approvals that count.

```rego
# METADATA
# title: Two approvals to destroy data
# description: At apply, denies a plan that deletes or replaces a stateful resource unless two people approved it, even under writ apply --remote --override.
# custom:
#   severity: high
deny_destroy_approvals contains msg if {
	decision == "apply"
	some rc in input.resource_changes
	rc.type in stateful_types
	"delete" in rc.change.actions
	have := count(input.writ.approvals)
	have < 2
	msg := sprintf("%s: the plan deletes this %s, so it needs 2 approvals and has %d; ask a second reviewer to run writ approve --remote", [rc.address, rc.type, have])
}
```

```rego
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

test_destroy_with_one_approval_denied if {
	deny_destroy_approvals == {"aws_ebs_volume.data: the plan deletes this aws_ebs_volume, so it needs 2 approvals and has 1; ask a second reviewer to run writ approve --remote"} with input as at_apply(deleted_volume, [alice])
}
```

```text
aws_ebs_volume.data: the plan deletes this aws_ebs_volume, so it needs 2 approvals and has 1; ask a second reviewer to run writ approve --remote
```

Asserted by `test_destroy_with_one_approval_denied`.

Pair this rule with an [approval rule](../server/approval-rules.md) that needs 2 for the same plans. A plan stops taking approvals once it has the number its approval rules need, so with `need = 1` it never gets the second approval this rule requires:

```hcl
approval {
  stacks = ["**"]
  envs   = ["*"]
  risks  = ["replace", "delete", "data-loss"]
  need   = 2
}
```

### Allow a recorded policy exception

Put rules that can allow an exception in a separate Rego directory and set its level.

```hcl
policy {
  set "maintenance" {
    dir   = "policy/maintenance"
    level = "overridable"
  }
}
```

A deny keeps the plan available for review. If the rule still denies at apply time, an operator with the matching grant can [apply with an override](../use/plan-and-apply.md#apply-with-an-override). Keep rules that must always hold in mandatory sets.

### Rego or an approval rule?

| Use | When |
| --- | --- |
| An [approval rule](../server/approval-rules.md) | The question is how many people approve, by stack, environment, and [risk class](../concepts/glossary.md). A person with an `override` grant can apply without the approvals, with a recorded reason. |
| A Rego policy | The question depends on resource types or attributes, the time, or the actor, or the answer must hold under `writ apply --remote --override`, which never bypasses a mandatory deny. |
| Both | The approval rule collects the approvals; the policy checks them at apply so an override can't skip them, as in [Two approvals to destroy data](#two-approvals-to-destroy-data). |

`data-loss` matches deletes and replacements of resources listed under [Data loss resource types](../server/config.md#data-loss-resource-types). Keep `replace` and `delete` in the rule to cover other destructive changes.

## Writ-aware rules

`input.writ` has the `environment`, the `stack`, the `actor` (the plan's author at the plan point, the caller at the apply point, with `teams`), the `decision` point, `now`, and the counting `approvals` ([Input](reference.md#input)). It has no risk classes: read `rc.change.actions` instead. Under `conftest` it's absent, so read each value with a default:

```rego
stack := object.get(input, ["writ", "stack"], "")

actor_teams := object.get(input, ["writ", "actor", "teams"], [])

actor_display := object.get(input, ["writ", "actor", "display"], "")

changes(rc) if {
	not rc.change.actions in [["no-op"], ["read"]]
}
```

`deny_delete`, `deny_instance_family`, and `deny_volume_size` above already read `environment`.

### Only one team changes prod databases

Stops a plan or apply that changes an RDS instance or cluster in prod unless the actor is in the `dba` team. Teams come from your [team](../concepts/glossary.md) blocks.

```rego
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
```

```rego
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
```

```text
aws_db_instance.main: only the dba team changes databases in prod, and alice isn't in it; ask the dba team to plan or apply this change
```

Asserted by `test_db_change_outside_dba_denied`.

### Strict in prod, a warning elsewhere, scoped by stack

Denies an internet-facing `aws_lb` in prod unless its stack is under `edge/`, and warns on the same load balancer in other environments, so the stack is fixed before it reaches prod. `glob.match` with `/` as the delimiter matches [stack](../concepts/glossary.md) names.

```rego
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
```

```rego
public_alb := created("aws_lb.web", "aws_lb", {"internal": false, "load_balancer_type": "application"})

test_public_lb_in_prod_app_stack_denied if {
	deny_public_lb == {"aws_lb.web: internet-facing load balancers in prod live in stacks under edge/, and this stack is apps/shop; set internal = true or move it to an edge stack"} with input as by(public_alb, "prod", "apps/shop", [])
}

test_public_lb_in_staging_app_stack_warns if {
	count(deny_public_lb) == 0 with input as by(public_alb, "staging", "apps/shop", [])
	warn_public_lb == {"aws_lb.web: internet-facing load balancers live in stacks under edge/; prod denies this, so set internal = true or move it to an edge stack"} with input as by(public_alb, "staging", "apps/shop", [])
}
```

```text
aws_lb.web: internet-facing load balancers in prod live in stacks under edge/, and this stack is apps/shop; set internal = true or move it to an edge stack
```

Asserted by `test_public_lb_in_prod_app_stack_denied`.

## Keys and files

These rules need no cloud account. The policy parity test (`just policy-parity`) runs `tls.rego` and `files.rego` in `writ serve` and in `conftest` on real plans of `hashicorp/tls` and `hashicorp/local`, and requires the same verdicts.

### RSA key size

Stops a `tls_private_key` with an RSA key shorter than 4096 bits.

```rego
deny_rsa contains msg if {
	some rc in input.resource_changes
	rc.type == "tls_private_key"
	"create" in rc.change.actions
	rc.change.after.algorithm == "RSA"
	rc.change.after.rsa_bits < 4096
	msg := sprintf("%s: an RSA key needs 4096 bits, and this one has %d", [rc.address, rc.change.after.rsa_bits])
}
```

```rego
rsa_key(bits) := {"resource_changes": [{
	"address": "tls_private_key.k",
	"type": "tls_private_key",
	"change": {"actions": ["create"], "after": {"algorithm": "RSA", "rsa_bits": bits}},
}]}

test_rsa_2048_denied if {
	deny_rsa == {"tls_private_key.k: an RSA key needs 4096 bits, and this one has 2048"} with input as rsa_key(2048)
}

test_rsa_4096_allowed if {
	count(deny_rsa) == 0 with input as rsa_key(4096)
}
```

### Local file modes

Warns when `local_file` or `local_sensitive_file` sets a mode other than `0600`. Rename it to `deny_file_permission` to block.

```rego
warn_file_permission contains msg if {
	some rc in input.resource_changes
	rc.type in {"local_file", "local_sensitive_file"}
	"create" in rc.change.actions
	rc.change.after.file_permission != "0600"
	msg := sprintf("%s: file_permission is %s; set 0600, so only its owner reads it", [rc.address, rc.change.after.file_permission])
}
```

### Replacements of protected resources

Stops a replace of `tls_private_key` or `nomad_job`, and warns on every other replace.

```rego
protected := {"tls_private_key", "nomad_job"}

replaced contains rc if {
	some rc in input.resource_changes
	"delete" in rc.change.actions
	"create" in rc.change.actions
}

deny_replace contains msg if {
	some rc in replaced
	rc.type in protected
	msg := sprintf("%s: a %s is never replaced by a plan; change the code so OpenTofu updates it in place", [rc.address, rc.type])
}

warn_replace contains msg if {
	some rc in replaced
	not rc.type in protected
	msg := sprintf("%s is replaced: OpenTofu deletes it and creates it again", [rc.address])
}
```

```rego
test_replace_of_nomad_job_denied if {
	count(deny_replace) == 1 with input as {"resource_changes": [{"address": "nomad_job.api", "type": "nomad_job", "change": {"actions": ["delete", "create"]}}]}
}
```

## Try the recipes on a plan

`examples/plans/aws-cookbook.json` is a hand-written plan document with four AWS resources. `conftest` evaluates it with the whole set:

```
$ conftest test --policy examples/policy examples/plans/aws-cookbook.json
WARN - examples/plans/aws-cookbook.json - main - aws_efs_file_system.shared: has no CostCenter tag; add it to the resource's tags or the provider's default_tags
WARN - examples/plans/aws-cookbook.json - main - aws_lb.web: internet-facing load balancers live in stacks under edge/; prod denies this, so set internal = true or move it to an edge stack
FAIL - examples/plans/aws-cookbook.json - main - aws_security_group.bastion: opens port 22 to the internet; reach hosts through SSM Session Manager or a VPN, and allow only their CIDR
FAIL - examples/plans/aws-cookbook.json - main - aws_efs_file_system.shared: set encrypted = true; AWS can't encrypt it in place later
FAIL - examples/plans/aws-cookbook.json - main - aws_s3_bucket_policy.assets: a statement allows the principal "*"; name the account or role ARNs that need access, or serve the objects through CloudFront

40 tests, 35 passed, 2 warnings, 3 failures, 0 exceptions
```

Output of `conftest test` 0.71.0, 2026-12-01. Under `conftest` there's no `input.writ`, so the load balancer warns instead of denying. For a plan denied by `writ serve`, see [Write and test a policy](write-a-policy.md).

## Files in `examples/policy`

| File | Rules |
| --- | --- |
| `writ.rego` | Helpers `environment` and `decision` |
| `cookbook.rego` | `deny_missing_tags`, `deny_public_s3`, `deny_instance_size`, `deny_region`, `warn_iam_wildcard` |
| `network.rego` | `deny_admin_port_world`, `deny_public_ingress_port`, `deny_instance_public_ip`, `deny_default_vpc` |
| `data.rego` | `deny_stateful_destroy`, `deny_unencrypted_at_rest`, `deny_public_bucket_policy`, `deny_rds_unprotected` |
| `identity.rego` | `deny_iam_admin`, `deny_iam_user`, `deny_trust_any_principal`, `deny_passrole_any` |
| `cost.rego` | `deny_instance_family`, `warn_missing_cost_center`, `deny_volume_size` |
| `change.rego` | `deny_destroy_approvals` |
| `scope.rego` | `deny_db_change_by_team`, `deny_public_lb`, `warn_public_lb` |
| `deletes.rego` | `deny_delete`, `warn_delete` |
| `window.rego` | `deny_window` |
| `tls.rego` | `deny_rsa` |
| `files.rego` | `warn_file_permission` |
| `replace.rego` | `deny_replace`, `warn_replace` |

Each `NAME.rego` has its tests in `NAME_test.rego`, except `policy_test.rego`, which tests `tls.rego`, `deletes.rego`, `window.rego`, and `replace.rego`, and `cookbook_test.rego`, which tests `cookbook.rego`.

## Next steps

- [Write and test a policy](write-a-policy.md): write, test, and load a policy set.
- [Policy reference](reference.md): `input`, `input.writ`, built-ins, rule metadata, and process limits.
- [Configure approval rules](../server/approval-rules.md): how many approvals a plan needs.
