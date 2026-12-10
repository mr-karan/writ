# What the second stage moves: a resource that changes with the stage, and
# one that stays as it is.

resource "terraform_data" "old" {
  for_each = toset([for k, v in local.kinds : v if contains(var.moved, k)])
  input    = "stage ${var.stage}"
}

resource "terraform_data" "still" {
  for_each = toset([for k, v in local.kinds : v if contains(var.moved, k)])
  input    = "kept"
}
