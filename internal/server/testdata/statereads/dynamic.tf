resource "terraform_data" "db" {
  input = { user = "app", password = sensitive("dyn-secret-pw-7f3a"), pool = 10 }
}
resource "terraform_data" "pools" {
  input = [for i in range(4) : { name = "pool-${i}", size = i * 2, tags = { team = "core" } }]
}
resource "terraform_data" "labels" {
  input = tomap({ app = "web", "kubernetes.io/name" = "web" })
}
resource "terraform_data" "odd" {
  input = { "my-key" = "a", type = "t", value = "v", kind = "object", str = "string", nested = { inner = tomap({ k = 1 }) } }
}
resource "terraform_data" "coll" {
  input = { set = toset(["b", "a"]), tuple = ["x", 1, true], list = tolist(["p", "q"]), empty = {}, none = null }
}
resource "terraform_data" "whole" {
  input = sensitive({ zq = "dyn-secret-whole-2c9e" })
}
resource "terraform_data" "str" {
  input = "plain"
}
