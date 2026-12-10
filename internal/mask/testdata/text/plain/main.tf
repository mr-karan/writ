terraform {
  required_providers {
    random = {
      source  = "hashicorp/random"
      version = "3.9.1"
    }
    local = {
      source  = "hashicorp/local"
      version = "2.9.1"
    }
    tls = {
      source  = "hashicorp/tls"
      version = "4.4.2"
    }
  }
}

variable "stage" {
  type = number
}

variable "db_password" {
  type      = string
  sensitive = true
}

locals {
  second = var.stage == 2
}

# A map that gains a key, loses a key, and changes a value.
resource "terraform_data" "tags" {
  input = tomap(local.second ? {
    env   = "production"
    owner = "platform"
    tier  = "edge"
    } : {
    env   = "staging"
    owner = "platform"
    cost  = "shared"
  })
}

# A change to a map that forces a replace.
resource "random_pet" "name" {
  length = 2
  keepers = {
    release = local.second ? "2026.12" : "2026.11"
  }
}

resource "tls_private_key" "ca" {
  algorithm = "ED25519"
}

# Nested blocks: a change inside subject replaces the certificate.
resource "tls_self_signed_cert" "ca" {
  private_key_pem       = tls_private_key.ca.private_key_pem
  validity_period_hours = 24
  allowed_uses          = local.second ? ["cert_signing", "crl_signing"] : ["cert_signing"]

  subject {
    common_name  = "example.test"
    organization = local.second ? "Example Platform" : "Example"
  }
}

# A file the second stage finds deleted outside OpenTofu. Another
# resource reads its id, so OpenTofu reports the drift.
resource "local_file" "motd" {
  filename = "${path.module}/motd.txt"
  content  = "Welcome.\n"
}

resource "terraform_data" "motd" {
  input = local_file.motd.id
}

# A multi-line value and a JSON value that change.
resource "terraform_data" "config" {
  input = {
    script = local.second ? "#!/bin/sh\nset -eu\nexec serve --port 8443\n" : "#!/bin/sh\nset -eu\nexec serve --port 8080\n"
    policy = jsonencode({
      Version = "2012-10-17"
      Statement = [{
        Effect   = "Allow"
        Action   = local.second ? ["s3:GetObject", "s3:ListBucket"] : ["s3:GetObject"]
        Resource = "*"
      }]
    })
  }
}

# A value under OpenTofu's sensitive mark.
resource "local_sensitive_file" "credentials" {
  filename = "${path.module}/credentials.txt"
  content  = "password=${var.db_password}\n"
}

resource "terraform_data" "retired" {
  count = local.second ? 0 : 1
  input = "retired in the second stage"
}

resource "terraform_data" "added" {
  count = local.second ? 1 : 0
  input = "added in the second stage"
}

output "pet" {
  value = random_pet.name.id
}

output "db_password" {
  value     = var.db_password
  sensitive = true
}
