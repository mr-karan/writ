package main

import rego.v1

# Network recipes. They read the security group rules a plan creates or
# updates, in all three shapes the AWS provider has: aws_security_group
# with inline ingress blocks, aws_security_group_rule, and
# aws_vpc_security_group_ingress_rule. created_or_updated is in
# cookbook.rego.

world_cidrs := {"0.0.0.0/0", "::/0"}

admin_ports := {22, 3389}

listed(x) := x if {
	is_array(x)
} else := []

port_range(proto, rule) := [0, 65535] if {
	proto in {"-1", "all"}
} else := [rule.from_port, rule.to_port]

# world_ingress has one [address, from_port, to_port] for each ingress
# rule open to the internet.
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
