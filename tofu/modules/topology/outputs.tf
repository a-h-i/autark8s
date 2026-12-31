# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

output "cluster" {
  description = "Cluster-wide settings, normalised."
  value = {
    name               = local.raw.name
    id                 = local.id
    pod_cidr           = local.pod_cidr
    talos_version      = local.raw.talos_version
    talos_contract     = try(regex("^v[0-9]+\\.[0-9]+", local.raw.talos_version), "")
    kubernetes_version = local.raw.kubernetes_version
    extensions         = local.raw.extensions
    api_host           = local.api_host
    api_endpoint       = "https://${local.api_host}:6443"
    network = {
      bridge      = local.network.bridge
      cidr        = local.network.cidr
      out_name    = local.network.out_name
      out_bridge  = local.network.out_bridge
      out_cidr    = local.network.out_cidr
      out_gateway = local.network.out_gateway
      prefix_len  = try(tonumber(split("/", local.network.cidr)[1]), null)
      mtu         = local.network.mtu
      vlan        = local.vswitch_vlan
      nameservers = local.network.nameservers
      # Per IPv4 subnet holding one of the cluster's address blocks: the subnet, its gateway, Talos table and rule priority.
      public_routes = local.public_routes
    }
    controlplane_ips      = local.controlplane_ips
    first_controlplane_ip = try(local.controlplane_ips[0], null)
    # Whether the cluster takes etcd snapshots on a schedule.
    etcd_backups = try(local.raw.etcd.backups, null) != null
  }

  precondition {
    condition     = length(local.dns_problems) == 0
    error_message = "Cluster ${var.cluster} has bad resolvers: ${join("; ", local.dns_problems)}."
  }
  precondition {
    condition     = length(local.same_id_clusters) == 0
    error_message = "Cluster ${var.cluster} has the same id as: ${join(", ", local.same_id_clusters)}."
  }
  precondition {
    condition     = length(local.vswitches) <= 1
    error_message = "Cluster ${var.cluster} is in more than one vSwitch file: ${join(", ", local.vswitch_names)}."
  }
  precondition {
    condition     = local.vswitch == null || local.vswitch_vlan != null
    error_message = "Cluster ${var.cluster} is on vSwitch ${try(local.vswitch.name, "")}, which has no vlan."
  }
  precondition {
    condition     = length(local.shared_vlans) == 0
    error_message = "More than one vSwitch file has the vlan ${join(", ", local.shared_vlans)}."
  }
  precondition {
    condition     = length(local.address_problems) == 0
    error_message = "vSwitch ${try(local.vswitch.name, "")} has bad address blocks: ${join("; ", local.address_problems)}."
  }
  precondition {
    condition     = length(local.port_problems) == 0
    error_message = "vSwitch ${try(local.vswitch.name, "")} breaks Hetzner's per-port limits: ${join("; ", local.port_problems)}."
  }
}

output "port_problems" {
  description = "Every per-port limit the vSwitch's clusters break on a host, one message each."
  value       = tolist(local.port_problems)
}

output "address_problems" {
  description = "Every rule the vSwitch file's address blocks break, one message each."
  value       = tolist(local.address_problems)
}

# The per-host resources iterate these: the listed hosts that have VMs. The
# providers iterate every listed host, so each provider outlives its resources.
output "hosts" {
  description = "The hosts this cluster's VMs use, keyed by name."
  value = {
    for h in local.known_hosts : h => {
      name               = h
      address            = try(local.all_hosts[h].address, null)
      libvirt_uri        = local.all_hosts[h].libvirt_uri
      preallocate_memory = try(local.all_hosts[h].preallocate_memory, true)
      shared_cpuset      = local.shared_cpuset[h]
      iso_pool           = "images"
    }
  }

  precondition {
    condition     = length(local.unlisted_host_vms) == 0
    error_message = "VMs on a host the cluster doesn't list in `hosts`: ${join(", ", local.unlisted_host_vms)}."
  }
  precondition {
    condition     = length(local.unknown_hosts) == 0
    error_message = "Hosts listed in `hosts` with no file in hosts/: ${join(", ", local.unknown_hosts)}."
  }
  # br-local-<id> is local to a host; only a vSwitch joins the hosts into one L2.
  precondition {
    condition     = length(local.vswitches) > 0 || length(local.known_hosts) <= 1
    error_message = "Cluster ${var.cluster} has VMs on ${length(local.known_hosts)} hosts but is in no vSwitch file, so its nodes on different hosts can't reach each other."
  }
  precondition {
    condition     = length(local.repeated_hosts) == 0
    error_message = "Cluster ${var.cluster} lists a host more than once in `hosts`: ${join(", ", local.repeated_hosts)}."
  }
}

output "vms" {
  description = "The cluster's VMs, keyed by name, with pinning and addresses resolved."
  value       = local.vms

  precondition {
    condition     = length(local.controlplane_names) > 0
    error_message = "Cluster ${var.cluster} has no VM with role controlplane."
  }
  precondition {
    condition     = length(local.overcommitted_hosts) == 0
    error_message = "VMs plus the reserve exceed the memory of host(s): ${join(", ", local.overcommitted_hosts)}."
  }
  precondition {
    condition     = length(local.overclaimed_hosts) == 0
    error_message = "Exclusive vCPUs exceed the exclusive cores of host(s): ${join(", ", local.overclaimed_hosts)}."
  }
  precondition {
    condition     = length(local.overlapping_hosts) == 0
    error_message = "Exclusive and shared cores overlap on host(s): ${join(", ", local.overlapping_hosts)}."
  }
  precondition {
    condition     = length(local.duplicate_ips) == 0
    error_message = "IP addresses used by more than one VM (the same ip_last_octet): ${join(", ", local.duplicate_ips)}."
  }
  precondition {
    condition     = length(local.unknown_pool_vms) == 0
    error_message = "VMs using a storage pool their host doesn't offer: ${join(", ", local.unknown_pool_vms)}."
  }
  precondition {
    condition     = length(local.bad_disk_names) == 0
    error_message = "Data disk names must match ^[a-z][a-z0-9-]*$ and not be `system`: ${join(", ", local.bad_disk_names)}."
  }
}

output "trust_roots" {
  description = "The CERTIFICATE blocks of every file autark8s.yaml lists in trust.roots, in the order listed, as PEM text; empty when it lists none."
  value       = local.trust_roots

  precondition {
    condition     = length(local.trust_root_problems) == 0
    error_message = "trust.roots has bad files: ${join("; ", local.trust_root_problems)}."
  }
}
