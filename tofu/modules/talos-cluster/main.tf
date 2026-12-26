# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Applies each node's config when it changes (the node is not read), handles
# Talos upgrades, and bootstraps etcd and Kubernetes. It does not upgrade Kubernetes. The Talos client
# certificate and the drain kubeconfig are write-only, so neither reaches state.

# Orders the nodes after their VMs.
resource "terraform_data" "vms" {
  input = var.vm_ids
}

# An admin kubeconfig for draining nodes during upgrades, signed locally from
# the cluster's secrets. Ephemeral: it never reaches state.
ephemeral "talos_cluster_kubeconfig" "drain" {
  cluster_name    = var.cluster.name
  endpoint        = var.cluster.api_endpoint
  machine_secrets = var.machine_secrets
  crt_ttl         = "1h"
}

resource "talos_machine" "this" {
  for_each = var.vms

  node                            = each.value.ip
  endpoint                        = var.cluster.api_host
  machine_configuration           = var.machine_configs[each.key]
  image                           = var.installer_image
  client_configuration_wo         = var.client_configuration
  ignore_kubernetes_upgrade_drift = true
  drain_on_upgrade                = true
  kubeconfig_wo                   = ephemeral.talos_cluster_kubeconfig.drain.kubeconfig_raw

  depends_on = [terraform_data.vms]
}

resource "talos_cluster" "this" {
  node                    = var.cluster.first_controlplane_ip
  endpoint                = var.cluster.api_host
  control_plane_nodes     = var.cluster.controlplane_ips
  kubernetes_version      = var.cluster.kubernetes_version
  client_configuration_wo = var.client_configuration

  depends_on = [talos_machine.this]

  # `autark8s cluster upgrade` upgrades Kubernetes; a change here must not.
  lifecycle {
    ignore_changes = [kubernetes_version]
  }
}
