# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Hetzner's per-port limit on a host's vSwitch port (rule A9): 32 MACs.

locals {
  other_by_name = { for c in local.other_clusters : try(c.name, "") => c }

  # Per cluster of the vSwitch file: the hosts it lists, and the host of each of its VMs.
  vswitch_members = local.vswitch == null ? {} : {
    for c in keys(try(local.vswitch.clusters, {})) : c => {
      hosts = c == var.cluster ? local.listed_hosts : try(tolist(local.other_by_name[c].hosts), [])
      vm_hosts = c == var.cluster ? [for n in local.vm_names : local.raw_vms[n].host] : flatten([
        for p in values(try(local.other_by_name[c].node_pools, {})) : [for vm in values(try(p.nodes, {})) : try(vm.host, "")]
      ])
    }
  }

  vswitch_hosts = distinct(flatten([for m in values(local.vswitch_members) : m.hosts]))

  # A host's port carries the uplink's MAC, the bridge's and one per VM of the vSwitch's clusters.
  port_macs = {
    for h in local.vswitch_hosts : h => 2 + length(flatten([for m in values(local.vswitch_members) : [for x in m.vm_hosts : x if x == h]]))
  }

  port_problems = [
    for h, n in local.port_macs : "${h}: its port on the vSwitch carries ${n} MACs (the uplink, the bridge and ${n - 2} VMs), at most 32 (A9)"
    if n > 32
  ]
}
