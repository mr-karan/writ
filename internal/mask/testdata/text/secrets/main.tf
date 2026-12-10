# Every way a plan's text can hold a secret the mask knows where OpenTofu
# prints it. The values are canaries that the tests look for.

variable "stage" {
  type = number
}

# Declared sensitive, so OpenTofu marks it and the mask learns it.
variable "api_key" {
  type      = string
  sensitive = true
}

# A secret of several lines.
variable "pem" {
  type      = string
  sensitive = true
}

# Too short to sweep out of a longer string.
variable "pin" {
  type      = string
  sensitive = true
}

# Not declared sensitive. The run's environment names its value a secret,
# as a provider_env value is.
variable "label" {
  type = string
}

locals {
  second = var.stage == 2
}

# Under OpenTofu's own mark.
resource "terraform_data" "marked" {
  input = {
    api_key = var.api_key
    region  = "eu-central-1"
    stage   = var.stage
  }
}

# The sensitive variable with its mark removed, inside a longer string and
# encoded.
resource "terraform_data" "unmarked" {
  input = {
    note    = "the key is ${nonsensitive(var.api_key)} today"
    encoded = nonsensitive(base64encode(var.api_key))
    plain   = local.second ? "second" : "first"
  }
}

# A value the run's environment holds.
resource "terraform_data" "env" {
  input = {
    label = var.label
    url   = "https://example.test/?k=${var.label}"
    stage = var.stage
  }
}

# A learned secret where OpenTofu prints a heredoc, and where it prints
# through jsonencode.
resource "terraform_data" "reformatted" {
  input = {
    script = nonsensitive("line one\n${var.pem}\nline ${var.stage}\n")
    policy = nonsensitive(jsonencode({ key = var.api_key, stage = var.stage }))
    plain  = "stays"
  }
}

# A short secret as a whole value. The longer string that holds it stays.
resource "terraform_data" "short" {
  input = {
    mode   = nonsensitive(var.pin)
    longer = "${nonsensitive(var.pin)}-and-more"
    stage  = var.stage
  }
}

# A learned secret as an instance key.
resource "terraform_data" "keyed" {
  for_each = toset([nonsensitive(var.api_key)])
  input    = "stage ${var.stage}"
}

output "greeting" {
  value = "stage ${var.stage} for ${var.label}"
}

output "label" {
  value = var.label
}

output "api_key" {
  value     = var.api_key
  sensitive = true
}
