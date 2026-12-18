# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# One cluster's host-independent parts: its topology, Talos image and machine
# configs, the Talos bootstrap and the DNS records it needs. The VMs are built
# by the cluster-host module, once per host, from this module's outputs.

locals {
  talos_dir = "${var.project_dir}/talos/${var.cluster}"

  # Every host that runs a control plane, by name: each proxies the API ports.
  controlplane_hosts = sort(distinct([for vm in values(module.topology.vms) : vm.host if vm.role == "controlplane"]))
}

module "topology" {
  source       = "../topology"
  topology_dir = "${var.project_dir}/topology"
  cluster      = var.cluster
}

data "sops_file" "talos_secrets" {
  source_file = "${local.talos_dir}/secrets.sops.yaml"
}

# --- Image Factory: metal, the cluster's extensions, config from the metal-iso volume.

resource "talos_image_factory_schematic" "this" {
  schematic = yamlencode({
    customization = {
      # console=ttyS0: boot and Talos logs on the serial console, the only console a headless VM has.
      extraKernelArgs = ["talos.config=metal-iso", "console=ttyS0"]
      systemExtensions = {
        officialExtensions = module.topology.cluster.extensions
      }
    }
  })
}

data "talos_image_factory_urls" "this" {
  talos_version = module.topology.cluster.talos_version
  schematic_id  = talos_image_factory_schematic.this.id
  platform      = "metal"
}

# --- Machine configs and the cluster.

module "talos_config" {
  source            = "../talos-config"
  cluster           = module.topology.cluster
  vms               = module.topology.vms
  secrets_bundle    = data.sops_file.talos_secrets.raw
  installer_image   = data.talos_image_factory_urls.this.urls.installer
  extra_patches_dir = "${local.talos_dir}/patches"
  oidc              = yamldecode(file("${var.project_dir}/talos/oidc.yaml"))
  trust_roots       = module.topology.trust_roots
}

module "talos_cluster" {
  source               = "../talos-cluster"
  cluster              = module.topology.cluster
  vms                  = module.topology.vms
  machine_configs      = module.talos_config.machine_configs
  machine_secrets      = module.talos_config.machine_secrets
  installer_image      = data.talos_image_factory_urls.this.urls.installer
  client_configuration = var.talos_client
  vm_ids               = var.vm_ids
}
