# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Test-only root: renders one cluster's machine configs from a given secrets
# bundle into files, for tests/talos/validate.sh. Never used against a cluster.

terraform {
  required_version = ">= 1.11"

  required_providers {
    talos = {
      source  = "siderolabs/talos"
      version = "0.12.0"
    }
    local = {
      source  = "hashicorp/local"
      version = "2.9.1"
    }
  }
}

variable "cluster" {
  description = "Name of the cluster in topology/clusters/ to render."
  type        = string
}

variable "bundle_file" {
  description = "Path to a `talosctl gen secrets` bundle (plain YAML)."
  type        = string
}

variable "out_dir" {
  description = "Folder to write <vm>.yaml machine configs into."
  type        = string
}

variable "oidc_file" {
  description = "The OIDC settings file to render with; the reference project's talos/oidc.yaml when null."
  type        = string
  default     = null
}

module "topology" {
  source       = "../../modules/topology"
  topology_dir = "${path.module}/../../../fixture-projects/forgejo/topology"
  cluster      = var.cluster
}

module "talos_config" {
  source            = "../../modules/talos-config"
  cluster           = module.topology.cluster
  vms               = module.topology.vms
  secrets_bundle    = file(var.bundle_file)
  installer_image   = "factory.talos.dev/metal-installer/376567988ad370138ad8b2698212367b8edcb69b5fd68c80be1f2ec7d603b4ba:${module.topology.cluster.talos_version}"
  extra_patches_dir = "${path.module}/../../../fixture-projects/forgejo/talos/${var.cluster}/patches"
  oidc              = yamldecode(file(coalesce(var.oidc_file, "${path.module}/../../../fixture-projects/forgejo/talos/oidc.yaml")))
  trust_roots       = module.topology.trust_roots
}

resource "local_sensitive_file" "config" {
  for_each        = module.topology.vms
  filename        = "${var.out_dir}/${each.key}.yaml"
  content         = module.talos_config.machine_configs[each.key]
  file_permission = "0600"
}
