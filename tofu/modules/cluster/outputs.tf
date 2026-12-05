# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

output "cluster" {
  description = "The topology module's `cluster` output."
  value       = module.topology.cluster
}

output "hosts" {
  description = "The hosts the cluster's VMs use, keyed by name (the topology module's `hosts` output)."
  value       = module.topology.hosts
}

output "vms" {
  description = "The cluster's VMs, keyed by name (the topology module's `vms` output)."
  value       = module.topology.vms
}

output "machine_configs" {
  description = "Each VM's machine config, keyed by VM name."
  sensitive   = true
  value       = module.talos_config.machine_configs
}

output "factory_iso_url" {
  description = "The Image Factory ISO URL."
  value       = data.talos_image_factory_urls.this.urls.iso
}

output "api_endpoint" {
  description = "The Kubernetes API endpoint."
  value       = module.topology.cluster.api_endpoint
}

output "node_ips" {
  description = "Each node's address, keyed by VM name."
  value       = { for name, vm in module.topology.vms : name => vm.ip }
}

output "schematic_id" {
  description = "The Image Factory schematic ID."
  value       = talos_image_factory_schematic.this.id
}

output "installer_image" {
  description = "The installer image for upgrades."
  value       = data.talos_image_factory_urls.this.urls.installer
}

output "dns_records" {
  description = "The DNS records a root creates, as a list of {name, type, value, ttl}: name is a fully qualified name without a trailing dot, type the record type, value one value and ttl seconds. Several entries can share a name and type: a root puts their values in one record set. One A record on the API hostname (api_hostname in the topology) per host that runs a control plane, by host name, whose value is the host's public address, where its API proxy listens."
  value = [
    for h in local.controlplane_hosts : {
      name  = module.topology.cluster.api_host
      type  = "A"
      value = module.topology.hosts[h].address
      ttl   = 300
    }
  ]

  precondition {
    condition     = alltrue([for h in local.controlplane_hosts : module.topology.hosts[h].address != null])
    error_message = "Hosts that run a control plane have no address: ${join(", ", [for h in local.controlplane_hosts : h if module.topology.hosts[h].address == null])}."
  }
}
