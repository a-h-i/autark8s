# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# One machine config per VM. Patches apply in order: common, role, then the
# cluster's own from extra_patches_dir (all/, <role>/, pools/<pool>/, nodes/<vm>.yaml).

locals {
  # Talos config documents; see patches/*.yaml.tftpl.
  cert_sans = [var.cluster.api_host]

  # Every worker allows user namespaces when one pool uses them, as BuildKit can run on any of them.
  user_namespaces = anytrue([for vm in var.vms : vm.user_namespaces])

  extra_all = [
    for f in sort(fileset(var.extra_patches_dir, "all/*.yaml")) : file("${var.extra_patches_dir}/${f}")
  ]
  extra_role = {
    for role in ["controlplane", "worker"] : role => [
      for f in sort(fileset(var.extra_patches_dir, "${role}/*.yaml")) : file("${var.extra_patches_dir}/${f}")
    ]
  }
  extra_pool = {
    for name, vm in var.vms : name => [
      for f in sort(fileset(var.extra_patches_dir, "pools/${vm.pool}/*.yaml")) : file("${var.extra_patches_dir}/${f}")
    ]
  }
  extra_node = {
    for name in keys(var.vms) : name => [
      for f in fileset(var.extra_patches_dir, "nodes/${name}.yaml") : file("${var.extra_patches_dir}/${f}")
    ]
  }
}

data "talos_machine_configuration" "this" {
  for_each = var.vms

  cluster_name       = var.cluster.name
  cluster_endpoint   = var.cluster.api_endpoint
  machine_type       = each.value.role
  machine_secrets    = local.machine_secrets
  talos_version      = var.cluster.talos_contract
  kubernetes_version = var.cluster.kubernetes_version
  docs               = false
  examples           = false

  config_patches = concat(
    [templatefile("${path.module}/patches/common.yaml.tftpl", {
      vm               = each.value
      network          = var.cluster.network
      installer_image  = var.installer_image
      address          = "${each.value.ip}/${var.cluster.network.prefix_len}"
      out_address      = "${each.value.out_ip}/24"
      api_host         = var.cluster.api_host
      controlplane_ips = var.cluster.controlplane_ips
      pod_cidr         = var.cluster.pod_cidr
      trust_roots      = var.trust_roots
    })],
    [templatefile("${path.module}/patches/${each.value.role}.yaml.tftpl", {
      network         = var.cluster.network
      cert_sans       = local.cert_sans
      oidc            = var.oidc
      pod_cidr        = var.cluster.pod_cidr
      user_namespaces = local.user_namespaces
      handler         = each.value.user_namespaces
      etcd_backups    = var.cluster.etcd_backups
    })],
    local.extra_all,
    local.extra_role[each.value.role],
    local.extra_pool[each.key],
    local.extra_node[each.key],
  )
}
