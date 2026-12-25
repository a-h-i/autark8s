# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# One cluster's resources on one host: the factory ISO, the way-out network and
# the VMs placed on that host. Each VM's node NIC attaches to the cluster's host
# bridge, which Ansible creates; its way-out NIC attaches to the network.

locals {
  vms = { for name, vm in var.vms : name => vm if vm.host == var.host.name }
}

# The name is stable, so a version bump replaces the volume without touching the domains.
resource "libvirt_volume" "talos_iso" {
  name = "talos-${var.cluster.name}.iso"
  pool = var.host.iso_pool
  # libvirt detects an ISO file's format as `iso`.
  target = {
    format = { type = "iso" }
  }
  create = {
    content = { url = var.factory_iso_url }
  }
}

# The host is the way-out gateway; libvirt adds no firewall rule, DNS or DHCP.
resource "libvirt_network" "out" {
  name      = var.cluster.network.out_name
  autostart = true
  forward   = { mode = "open" }
  dns       = { enable = "no" }
  ips       = [{ address = var.cluster.network.out_gateway, prefix = 24 }]
  bridge    = { name = var.cluster.network.out_bridge, stp = "off" }
  mtu       = { size = var.cluster.network.mtu }
}

module "vm" {
  source   = "../talos-vm"
  for_each = local.vms

  vm = each.value
  talos_iso = {
    pool = libvirt_volume.talos_iso.pool
    name = libvirt_volume.talos_iso.name
  }
  machine_config = var.machine_configs[each.key]
  libvirt_uri    = var.host.libvirt_uri
  build_dir      = var.build_dir
  bridge         = var.cluster.network.bridge
  network        = libvirt_network.out.name
  mtu            = var.cluster.network.mtu
}
