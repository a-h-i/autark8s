# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# One libvirt provider per host in the topology's `hosts` list (OpenTofu
# provider iteration). A provider's for_each is evaluated before any module, so
# the list comes straight from the topology files, not from module.cluster.
#
# A provider must outlive its resources by one apply. module.host iterates
# module.cluster.hosts instead: only the listed hosts that have VMs. To retire a
# host, move its VMs off it in the topology and apply. That destroys its VMs
# and ISO, while its provider still exists. Then remove it from `hosts`.
locals {
  cluster      = "example-forgejo"
  topology_dir = "${path.module}/../../../topology"
  topo_cluster = yamldecode(file("${local.topology_dir}/clusters/${local.cluster}.yaml"))
  host_uris = {
    for h in try(local.topo_cluster.hosts, []) :
    h => yamldecode(file("${local.topology_dir}/hosts/${h}.yaml")).libvirt_uri
  }
}

provider "libvirt" {
  alias    = "host"
  for_each = local.host_uris
  uri      = each.value
}

provider "talos" {}

provider "sops" {}
