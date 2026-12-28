variable "disks" { type = list(string) }
resource "terraform_data" "system" {}
resource "terraform_data" "data" { for_each = toset(var.disks) }
