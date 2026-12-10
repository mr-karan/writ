# The second stage's names for what the first one made. OpenTofu writes the
# old address under the new one where the resource changes, and both on
# one line where it does not.

moved {
  from = terraform_data.old
  to   = terraform_data.renamed
}

resource "terraform_data" "renamed" {
  for_each = toset([for k, v in local.kinds : v if contains(var.moved, k)])
  input    = "stage ${var.stage}"
}

moved {
  from = terraform_data.still
  to   = terraform_data.stayed
}

resource "terraform_data" "stayed" {
  for_each = toset([for k, v in local.kinds : v if contains(var.moved, k)])
  input    = "kept"
}
