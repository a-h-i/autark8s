# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Test helper: creates throwaway Talos secrets and outputs them in the shape of
# `talosctl gen secrets` (the bundle stored in talos/<cluster>/secrets.sops.yaml).
# It is the inverse of the mapping in ../../secrets.tf.

terraform {
  required_providers {
    talos = {
      source  = "siderolabs/talos"
      version = "0.12.0"
    }
  }
}

resource "talos_machine_secrets" "this" {
  talos_version = "v1.14"
}

locals {
  s = talos_machine_secrets.this.machine_secrets
}

output "bundle" {
  sensitive = true
  value = yamlencode({
    cluster    = { id = local.s.cluster.id, secret = local.s.cluster.secret }
    secrets    = { bootstraptoken = local.s.secrets.bootstrap_token, secretboxencryptionsecret = local.s.secrets.secretbox_encryption_secret }
    trustdinfo = { token = local.s.trustdinfo.token }
    certs = {
      etcd              = { crt = local.s.certs.etcd.cert, key = local.s.certs.etcd.key }
      k8s               = { crt = local.s.certs.k8s.cert, key = local.s.certs.k8s.key }
      k8saggregator     = { crt = local.s.certs.k8s_aggregator.cert, key = local.s.certs.k8s_aggregator.key }
      k8sserviceaccount = { key = local.s.certs.k8s_serviceaccount.key }
      os                = { crt = local.s.certs.os.cert, key = local.s.certs.os.key }
    }
  })
}

output "os_cert" {
  value = local.s.certs.os.cert
}
