# Each kind of secret in each place where OpenTofu's text prints a value.
# The values are canaries that the tests look for. Every resource is a
# terraform_data, so a recording needs no provider.

variable "stage" {
  type = number
}

# The kinds this plan has.
variable "on" {
  type = set(string)
}

# The kinds it holds inside a JSON text, as instance keys of a resource
# and of a module, as keys of what moved.tf moves, and as import ids.
variable "json" {
  type = set(string)
}

variable "keys" {
  type = set(string)
}

variable "modules" {
  type = set(string)
}

variable "moved" {
  type = set(string)
}

variable "imports" {
  type = set(string)
}

# A secret of one line, long enough to sweep out of a longer string.
variable "long" {
  type      = string
  sensitive = true
}

# One of several lines.
variable "multi" {
  type      = string
  sensitive = true
}

# One that holds a backslash, which %q doubles.
variable "slash" {
  type      = string
  sensitive = true
}

# One that holds the characters JSON writes as \u escapes for HTML.
variable "html" {
  type      = string
  sensitive = true
}

# One that holds control characters.
variable "ctl" {
  type      = string
  sensitive = true
}

# One that holds a quote.
variable "quote" {
  type      = string
  sensitive = true
}

# Ones that hold what starts a template, which OpenTofu doubles where it
# writes an instance key.
variable "tmpl" {
  type      = string
  sensitive = true
}

variable "pct" {
  type      = string
  sensitive = true
}

# The same kinds, too short to sweep out of a longer string.
variable "short" {
  type      = string
  sensitive = true
}

variable "sslash" {
  type      = string
  sensitive = true
}

variable "shtml" {
  type      = string
  sensitive = true
}

variable "sctl" {
  type      = string
  sensitive = true
}

variable "squote" {
  type      = string
  sensitive = true
}

variable "stmpl" {
  type      = string
  sensitive = true
}

variable "spct" {
  type      = string
  sensitive = true
}

locals {
  all = {
    long   = nonsensitive(var.long)
    multi  = nonsensitive(var.multi)
    slash  = nonsensitive(var.slash)
    html   = nonsensitive(var.html)
    ctl    = nonsensitive(var.ctl)
    quote  = nonsensitive(var.quote)
    tmpl   = nonsensitive(var.tmpl)
    pct    = nonsensitive(var.pct)
    short  = nonsensitive(var.short)
    sslash = nonsensitive(var.sslash)
    shtml  = nonsensitive(var.shtml)
    sctl   = nonsensitive(var.sctl)
    squote = nonsensitive(var.squote)
    stmpl  = nonsensitive(var.stmpl)
    spct   = nonsensitive(var.spct)
  }
  kinds = { for k, v in local.all : k => v if contains(var.on, k) }
}

# A whole value, part of a longer string, a line of a text of several
# lines, an element of a list, and a key of a map.
resource "terraform_data" "place" {
  for_each = local.kinds
  input = {
    ("whole_${each.key}")  = each.value
    ("inside_${each.key}") = "before ${each.value} after"
    ("text_${each.key}")   = "first line\n${each.value}\nlast line\n"
    ("list_${each.key}")   = [each.value, "plain"]
    ("map_${each.key}")    = { (each.value) = "value", plain = "kept" }
    stage                  = var.stage
  }
}

# Inside a JSON text, which OpenTofu prints through jsonencode.
resource "terraform_data" "json" {
  for_each = { for k, v in local.kinds : k => v if contains(var.json, k) }
  input = {
    ("doc_${each.key}") = jsonencode({ k = each.value, n = var.stage })
    stage               = var.stage
  }
}

# An instance key, in the comment that names the resource and, when the
# key goes, in the reason of the change.
resource "terraform_data" "keyed" {
  for_each = toset([for k, v in local.kinds : v if contains(var.keys, k)])
  input    = "stage ${var.stage}"
}

# The instance key of a module, in the address of what the module holds
# and, when the key goes, in the reason of the change.
module "m" {
  source   = "./m"
  for_each = toset([for k, v in local.kinds : v if contains(var.modules, k)])
  stage    = var.stage
}

# An import id.
import {
  for_each = { for k, v in local.kinds : k => v if contains(var.imports, k) }
  to       = terraform_data.imported[each.key]
  id       = each.value
}

resource "terraform_data" "imported" {
  for_each = { for k, v in local.kinds : k => v if contains(var.imports, k) }
  input    = "imported ${each.key}"
}

output "whole" {
  value = var.stage == 2 ? local.kinds : null
}

output "inside" {
  value = { for k, v in local.kinds : k => "stage ${var.stage} holds ${v}" }
}
