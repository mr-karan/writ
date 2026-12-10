# A module whose instance key is in the address of what it holds.

variable "stage" {
  type = number
}

resource "terraform_data" "in" {
  input = "stage ${var.stage}"
}
