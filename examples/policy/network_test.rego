package main

import rego.v1

created(address, type, after) := {"resource_changes": [{
	"address": address,
	"type": type,
	"change": {"actions": ["create"], "after": after},
}]}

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

test_rdp_world_rule_all_protocols_denied if {
	plan := created("aws_security_group_rule.any", "aws_security_group_rule", {
		"type": "ingress",
		"cidr_blocks": null,
		"ipv6_cidr_blocks": ["::/0"],
		"from_port": 0,
		"to_port": 0,
		"protocol": "-1",
	})
	deny_admin_port_world == {
		"aws_security_group_rule.any: opens port 22 to the internet; reach hosts through SSM Session Manager or a VPN, and allow only their CIDR",
		"aws_security_group_rule.any: opens port 3389 to the internet; reach hosts through SSM Session Manager or a VPN, and allow only their CIDR",
	} with input as plan
}

test_ssh_from_office_allowed if {
	plan := created("aws_vpc_security_group_ingress_rule.ssh", "aws_vpc_security_group_ingress_rule", {
		"cidr_ipv4": "203.0.113.0/24",
		"from_port": 22,
		"to_port": 22,
		"ip_protocol": "tcp",
	})
	count(deny_admin_port_world) == 0 with input as plan
}

test_public_https_allowed if {
	plan := created("aws_vpc_security_group_ingress_rule.https", "aws_vpc_security_group_ingress_rule", {
		"cidr_ipv4": "0.0.0.0/0",
		"from_port": 443,
		"to_port": 443,
		"ip_protocol": "tcp",
	})
	count(deny_public_ingress_port) == 0 with input as plan
}

test_public_app_port_denied if {
	plan := created("aws_vpc_security_group_ingress_rule.app", "aws_vpc_security_group_ingress_rule", {
		"cidr_ipv4": "0.0.0.0/0",
		"from_port": 8080,
		"to_port": 8090,
		"ip_protocol": "tcp",
	})
	deny_public_ingress_port == {"aws_vpc_security_group_ingress_rule.app: opens ports 8080 to 8090 to the internet; open only 80 or 443, on a load balancer's security group"} with input as plan
}

test_instance_public_ip_denied if {
	plan := created("aws_instance.web", "aws_instance", {"associate_public_ip_address": true})
	deny_instance_public_ip == {"aws_instance.web: associate_public_ip_address is true; set it to false and serve traffic through an aws_lb"} with input as plan
}

test_default_vpc_denied if {
	plan := created("aws_default_subnet.a", "aws_default_subnet", {"availability_zone": "eu-west-1a"})
	deny_default_vpc == {"aws_default_subnet.a: manages the default VPC, so resources land in it; create an aws_vpc and aws_subnet for the stack instead"} with input as plan
}
