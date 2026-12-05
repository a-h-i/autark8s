# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The example-forgejo cluster. Run it through autark8s-tofu, which supplies
# state encryption, the state bucket's credentials, a short-lived Talos client
# certificate and the build folder on tmpfs.

variable "talos_client" {
  description = "Short-lived Talos client certificate from autark8s-talosconfig --print-client-json."
  type = object({
    ca_certificate     = string
    client_certificate = string
    client_key         = string
  })
  ephemeral = true
}

variable "build_dir" {
  description = "Folder on tmpfs for config ISOs ($XDG_RUNTIME_DIR/autark8s/example-forgejo/build)."
  type        = string
}

module "cluster" {
  source       = "../../modules/cluster"
  project_dir  = "${path.module}/../../.."
  cluster      = local.cluster
  talos_client = var.talos_client
  vm_ids       = merge([for h in module.host : h.vm_ids]...)
}

module "host" {
  source   = "../../modules/cluster-host"
  for_each = module.cluster.hosts
  providers = {
    libvirt = libvirt.host[each.key]
  }

  cluster         = module.cluster.cluster
  host            = each.value
  vms             = module.cluster.vms
  machine_configs = module.cluster.machine_configs
  factory_iso_url = module.cluster.factory_iso_url
  build_dir       = var.build_dir
}
