# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Test-only root: every cluster's network as the topology module derives it,
# for scripts/check.d/network-agreement.sh. Needs no provider; never used against a cluster.

terraform {
  required_version = ">= 1.11"
}

variable "topology_dir" {
  description = "Path to the topology/ folder to read."
  type        = string
}

module "topology" {
  source       = "../../modules/topology"
  for_each     = toset([for f in fileset("${var.topology_dir}/clusters", "*.yaml") : trimsuffix(f, ".yaml")])
  topology_dir = var.topology_dir
  cluster      = each.key
}

output "clusters" {
  description = "Per cluster: the node network and its prefix, bridge, MTU, VLAN, first control plane, and each VM's host, role, node address and way-out address."
  value = {
    for c, m in module.topology : c => {
      cidr                  = m.cluster.network.cidr
      bridge                = m.cluster.network.bridge
      mtu                   = m.cluster.network.mtu
      vlan                  = m.cluster.network.vlan
      first_controlplane_ip = m.cluster.first_controlplane_ip
      vms                   = { for n, vm in m.vms : n => { host = vm.host, role = vm.role, ip = vm.ip, out_ip = vm.out_ip } }
    }
  }
}
