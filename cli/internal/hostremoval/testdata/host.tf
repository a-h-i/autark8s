variable "vms" { type = any }
resource "terraform_data" "out" {}
module "vm" {
  source   = "./vm"
  for_each = var.vms
  disks    = keys(try(each.value.data_disks, {}))
}
