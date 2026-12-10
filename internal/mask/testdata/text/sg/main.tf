terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "6.75.0"
    }
  }
}

provider "aws" {
  region                      = "us-east-1"
  access_key                  = "test"
  secret_key                  = "test"
  skip_credentials_validation = true
  skip_metadata_api_check     = true
  skip_requesting_account_id  = true
  skip_region_validation      = true
}

# Four inline ingress rules. 203.0.113.118/32 moves from the port 443 rule
# to the port 22 rule, and the other two rules stay as they are.
resource "aws_security_group" "edge" {
  name        = "edge"
  description = "Edge load balancer"
  vpc_id      = "vpc-0a1b2c3d4e5f67890"

  ingress {
    description = "Allow HTTPS from the deploy hosts"
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["198.51.100.75/32"]
  }

  ingress {
    description = "Allow SSH from the deploy hosts"
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = ["198.51.100.75/32", "203.0.113.118/32"]
  }

  ingress {
    description = "Allow HTTP from the office"
    from_port   = 80
    to_port     = 80
    protocol    = "tcp"
    cidr_blocks = ["192.0.2.0/24"]
  }

  ingress {
    description = "Allow metrics from the monitors"
    from_port   = 9100
    to_port     = 9100
    protocol    = "tcp"
    cidr_blocks = ["192.0.2.0/24", "198.51.100.0/24"]
  }
}
