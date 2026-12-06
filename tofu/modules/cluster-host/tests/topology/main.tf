# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Test helper: one cluster's real topology. It declares libvirt only so the
# test file's mocked libvirt provider resolves here too.

terraform {
  required_providers {
    libvirt = {
      source  = "dmacvicar/libvirt"
      version = "0.9.9"
    }
  }
}

variable "cluster" {
  description = "Name of the cluster in topology/clusters/."
  type        = string
}

module "topology" {
  source       = "../../../topology"
  topology_dir = "${path.module}/../../../../../fixture-projects/forgejo/topology"
  cluster      = var.cluster
}

output "cluster" {
  value = module.topology.cluster
}

output "hosts" {
  value = module.topology.hosts
}

output "vms" {
  value = module.topology.vms
}
