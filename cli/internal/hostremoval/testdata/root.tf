terraform {
  backend "local" {}
}
variable "build_dir" { type = string }
locals {
  file = yamldecode(file("${path.module}/../../../topology/clusters/${basename(abspath(path.module))}.yaml"))
  vms  = merge([for p in values(try(local.file.node_pools, {})) : p.nodes]...)
}
module "host" {
  source   = "./host"
  for_each = toset([for vm in values(local.vms) : vm.host])
  vms      = { for name, vm in local.vms : name => vm if vm.host == each.key }
}
