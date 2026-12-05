# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Reads one cluster's topology file and the host files, and normalises them.
# Every lookup that bad input could break is wrapped in try(), so a broken
# topology fails a precondition on output.vms with a clear message instead of
# an evaluation error somewhere else.

locals {
  raw = yamldecode(file("${var.topology_dir}/clusters/${var.cluster}.yaml"))

  # The project file's settings; a missing or empty file means the built-in defaults.
  project_file = coalesce(var.project_file, "${var.topology_dir}/../autark8s.yaml")
  project      = fileexists(local.project_file) ? yamldecode(file(local.project_file)) : null

  # The resolvers of every node: the cluster file's `dns`, else the project file's
  # `dns.default.cluster`, else Quad9's. A tier gives both addresses or none.
  builtin_dns = { primary = "9.9.9.9", secondary = "149.112.112.112" }
  project_dns = try({
    primary   = tostring(local.project.dns.default.cluster.primary)
    secondary = tostring(local.project.dns.default.cluster.secondary)
  }, null)
  cluster_dns = try({
    primary   = tostring(local.raw.dns.primary)
    secondary = tostring(local.raw.dns.secondary)
  }, null)
  dns = local.cluster_dns != null ? local.cluster_dns : (local.project_dns != null ? local.project_dns : local.builtin_dns)
  dns_problems = concat(
    try(local.raw.dns, null) != null && local.cluster_dns == null ? ["the cluster file's dns needs a primary and a secondary"] : [],
    try(local.project.dns.default.cluster, null) != null && local.project_dns == null ? ["${local.project_file}: dns.default.cluster needs a primary and a secondary"] : [],
  )

  # Every host file, keyed by its `name`.
  all_hosts = {
    for f in fileset("${var.topology_dir}/hosts", "*.yaml") :
    yamldecode(file("${var.topology_dir}/hosts/${f}")).name => yamldecode(file("${var.topology_dir}/hosts/${f}"))
  }

  # Every VM, keyed by name, with its pool's settings. A VM name used in two
  # pools fails here with "Duplicate object key".
  raw_vms = {
    for e in flatten([
      for p, pool in try(local.raw.node_pools, {}) : [
        for n, vm in try(pool.nodes, {}) : {
          name = n
          vm = merge(vm, {
            pool     = p
            role     = try(pool.role, "")
            labels   = merge(try(pool.labels, {}), { "autark8s.org/pool" = p })
            taints   = try(pool.taints, [])
            max_pods = try(pool.max_pods, try(local.raw.max_pods, null))
            # The address is 10.32.<id>.<ip_last_octet>, and the MAC is QEMU's prefix plus its last three octets.
            ip  = try("10.32.${local.id}.${vm.ip_last_octet}", "")
            mac = try(format("52:54:00:20:%02x:%02x", local.id, vm.ip_last_octet), "")
            # The way-out NIC: 10.33.<id>.<ip_last_octet>, and MAC 52:54:00:21:<id>:<octet>.
            out_ip  = try("10.33.${local.id}.${vm.ip_last_octet}", "")
            out_mac = try(format("52:54:00:21:%02x:%02x", local.id, vm.ip_last_octet), "")
          })
        }
      ]
    ]) : e.name => e.vm
  }
  vm_names = sort(keys(local.raw_vms))

  # Cluster Mesh needs a unique ID and pod range per cluster.
  id       = try(local.raw.id, null)
  pod_cidr = local.id == null ? null : "10.${128 + local.id}.0.0/16"

  # Every other cluster file, for the rules across clusters.
  other_clusters = [
    for f in fileset("${var.topology_dir}/clusters", "*.yaml") : yamldecode(file("${var.topology_dir}/clusters/${f}"))
    if f != "${var.cluster}.yaml"
  ]

  # The vSwitch files that list this cluster; it may be in one at most.
  vswitches = [
    for f in fileset("${var.topology_dir}/vswitches", "*.yaml") : yamldecode(file("${var.topology_dir}/vswitches/${f}"))
    if contains(keys(try(yamldecode(file("${var.topology_dir}/vswitches/${f}")).clusters, {})), var.cluster)
  ]
  vswitch_names = [for v in local.vswitches : try(v.name, "")]
  vswitch       = length(local.vswitches) == 1 ? local.vswitches[0] : null

  # The node network comes from the ID: 10.32.<id>.0/24, on the bridge
  # br-vlan<vlan> for a cluster on a vSwitch, or else br-local-<id>. The way-out
  # network is 10.33.<id>.0/24 on every host, with the host at .1. Every
  # cluster's MTU is 1400.
  node_cidr = local.id == null ? "" : "10.32.${local.id}.0/24"
  out_cidr  = local.id == null ? "" : "10.33.${local.id}.0/24"
  network = {
    bridge      = local.vswitch == null ? "br-local-${coalesce(local.id, 0)}" : "br-vlan${try(local.vswitch.vlan, "")}"
    cidr        = local.node_cidr
    out_name    = "${var.cluster}-out"
    out_bridge  = "br-out-${coalesce(local.id, 0)}"
    out_cidr    = local.out_cidr
    out_gateway = local.id == null ? "" : cidrhost(local.out_cidr, 1)
    mtu         = 1400
    nameservers = [local.dns.primary, local.dns.secondary]
  }

  api_host = try(local.raw.api_hostname, null) == null ? "" : local.raw.api_hostname

  controlplane_names = [for n in local.vm_names : n if local.raw_vms[n].role == "controlplane"]
  controlplane_ips   = [for n in local.controlplane_names : local.raw_vms[n].ip]

  # `hosts`: every host the cluster may use. The root module keeps a libvirt
  # provider for each, so VMs moved off a host can still be destroyed.
  listed_hosts = try(tolist(local.raw.hosts), [])
  used_hosts   = distinct([for n in local.vm_names : local.raw_vms[n].host])
  known_hosts  = [for h in local.used_hosts : h if contains(keys(local.all_hosts), h)]

  # Each host's storage pools, name => "dir" or "logical": images, and one per volume group.
  pool_types = {
    for h, host in local.all_hosts : h => merge(
      { images = "dir" },
      { for v in try(keys(host.storage.volume_groups), []) : v => "logical" }
    )
  }

  shared_cpuset = {
    for h, host in local.all_hosts : h => join(",", [for c in host.cpus.shared : tostring(c)])
  }

  # Exclusive pinning: in VM-name order, each exclusive VM takes the next
  # `vcpu` cores from its host's exclusive list.
  exclusive_offset = {
    for i, n in local.vm_names : n => sum(concat([0], [
      for j, m in local.vm_names : local.raw_vms[m].vcpu
      if j < i && local.raw_vms[m].host == local.raw_vms[n].host && local.raw_vms[m].cpu_pool == "exclusive"
    ]))
  }

  vms = {
    for n in local.vm_names : n => {
      name            = n
      host            = local.raw_vms[n].host
      pool            = local.raw_vms[n].pool
      role            = local.raw_vms[n].role
      ip              = local.raw_vms[n].ip
      mac             = local.raw_vms[n].mac
      out_ip          = local.raw_vms[n].out_ip
      out_mac         = local.raw_vms[n].out_mac
      vcpu            = local.raw_vms[n].vcpu
      memory_mib      = local.raw_vms[n].memory_mib
      cpu_shares      = local.raw_vms[n].cpu_shares
      lock_memory     = try(local.all_hosts[local.raw_vms[n].host].lock_memory, false)
      emulator_cpuset = try(local.shared_cpuset[local.raw_vms[n].host], "")
      vcpu_pins = [
        for k in range(local.raw_vms[n].vcpu) : (
          local.raw_vms[n].cpu_pool == "exclusive"
          ? try(tostring(local.all_hosts[local.raw_vms[n].host].cpus.exclusive[local.exclusive_offset[n] + k]), "")
          : try(local.shared_cpuset[local.raw_vms[n].host], "")
        )
      ]
      storage_pool    = local.raw_vms[n].storage_pool
      iso_pool        = "images"
      disk_format     = try(local.pool_types[local.raw_vms[n].host][local.raw_vms[n].storage_pool], "") == "logical" ? "raw" : "qcow2"
      system_disk_gib = local.raw_vms[n].system_disk_gib
      data_disks = {
        for d, disk in try(local.raw_vms[n].data_disks, {}) : d => {
          gib          = disk.gib
          storage_pool = try(disk.storage_pool, local.raw_vms[n].storage_pool)
          format       = try(local.pool_types[local.raw_vms[n].host][try(disk.storage_pool, local.raw_vms[n].storage_pool)], "") == "logical" ? "raw" : "qcow2"
        }
      }
      labels = merge(
        local.raw_vms[n].labels,
        {
          "topology.kubernetes.io/zone"   = local.raw_vms[n].host,
          "topology.kubernetes.io/region" = try(local.all_hosts[local.raw_vms[n].host].region, "unknown")
        }
      )
      taints   = local.raw_vms[n].taints
      max_pods = local.raw_vms[n].max_pods
    }
  }

  # --- Inputs to the preconditions on output.cluster ---

  same_id_clusters = [for c in local.other_clusters : c.name if local.id != null && try(c.id, null) == local.id]
  # A host forwards the API ports to one cluster's first control plane, the first by name.
  first_controlplane_host = try(local.raw_vms[local.controlplane_names[0]].host, null)
  other_controlplane_hosts = {
    for c in local.other_clusters : c.name => merge([
      for p in values(try(c.node_pools, {})) : { for n, vm in p.nodes : n => vm.host } if p.role == "controlplane"
    ]...)
  }
  same_api_host_clusters = [
    for name, hosts in local.other_controlplane_hosts : name
    if local.first_controlplane_host != null && try(hosts[sort(keys(hosts))[0]], null) == local.first_controlplane_host
  ]
  vswitch_vlan = try(local.vswitch.vlan, null)
  # Every vSwitch file's vlan; two files with one vlan would give their clusters one bridge.
  vswitch_vlans = [
    for f in fileset("${var.topology_dir}/vswitches", "*.yaml") : tostring(yamldecode(file("${var.topology_dir}/vswitches/${f}")).vlan)
    if try(yamldecode(file("${var.topology_dir}/vswitches/${f}")).vlan, null) != null
  ]
  shared_vlans = distinct([for v in local.vswitch_vlans : v if length([for x in local.vswitch_vlans : x if x == v]) > 1])

  # --- Inputs to the preconditions on output.vms ---


  unlisted_host_vms = [for n in local.vm_names : n if !contains(local.listed_hosts, local.raw_vms[n].host)]
  unknown_hosts     = [for h in local.listed_hosts : h if !contains(keys(local.all_hosts), h)]
  repeated_hosts    = [for h in distinct(local.listed_hosts) : h if length([for x in local.listed_hosts : x if x == h]) > 1]

  memory_used = {
    for h in local.known_hosts : h => local.all_hosts[h].reserve_mib + sum(concat([0], [
      for n in local.vm_names : local.raw_vms[n].memory_mib if local.raw_vms[n].host == h
    ]))
  }
  overcommitted_hosts = [for h in local.known_hosts : h if local.memory_used[h] > local.all_hosts[h].hardware.memory_mib]

  exclusive_claimed = {
    for h in local.known_hosts : h => sum(concat([0], [
      for n in local.vm_names : local.raw_vms[n].vcpu
      if local.raw_vms[n].host == h && local.raw_vms[n].cpu_pool == "exclusive"
    ]))
  }
  overclaimed_hosts = [
    for h in local.known_hosts : h if local.exclusive_claimed[h] > length(local.all_hosts[h].cpus.exclusive)
  ]
  overlapping_hosts = [
    for h in local.known_hosts : h
    if length(setintersection(local.all_hosts[h].cpus.exclusive, local.all_hosts[h].cpus.shared)) > 0
  ]

  ips           = [for n in local.vm_names : local.raw_vms[n].ip]
  duplicate_ips = [for ip in distinct(local.ips) : ip if length([for x in local.ips : x if x == ip]) > 1]

  unknown_pool_vms = [
    for n in local.vm_names : n
    if contains(keys(local.all_hosts), local.raw_vms[n].host) && !alltrue([
      for p in concat(
        [local.raw_vms[n].storage_pool],
        [for d in values(try(local.raw_vms[n].data_disks, {})) : try(d.storage_pool, local.raw_vms[n].storage_pool)]
      ) : contains(keys(local.pool_types[local.raw_vms[n].host]), p)
    ])
  ]

  # A disk's name becomes its virtio serial; `system` is the system disk's.
  bad_disk_names = flatten([
    for n in local.vm_names : [
      for d in keys(try(local.raw_vms[n].data_disks, {})) : "${n}/${d}"
      if !can(regex("^[a-z][a-z0-9-]*$", d)) || d == "system"
    ]
  ])
}
