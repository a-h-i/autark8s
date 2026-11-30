# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

output "domain_id" {
  description = "The libvirt domain's UUID: it identifies the VM across restarts. (The domain's `id` is a runtime number that changes on every start.)"
  value       = libvirt_domain.this.uuid
}

output "ip" {
  description = "The VM's address on the node network."
  value       = var.vm.ip
}

output "data_volume_ids" {
  description = "The data volumes' IDs, keyed by disk name."
  value       = { for name, v in libvirt_volume.data : name => v.id }
}

output "interfaces" {
  description = "What the VM's NICs attach to, node NIC first: a host `bridge` or a libvirt `network`, the other null."
  value = [
    for i in libvirt_domain.this.devices.interfaces : {
      bridge  = try(i.source.bridge.bridge, null)
      network = try(i.source.network.network, null)
    }
  ]
}
