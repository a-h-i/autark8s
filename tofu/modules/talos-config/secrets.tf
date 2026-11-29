# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Maps the `talosctl gen secrets` bundle onto the provider's machine_secrets
# shape. The two name things differently:
#   crt → cert, k8saggregator → k8s_aggregator, k8sserviceaccount → k8s_serviceaccount,
#   bootstraptoken → bootstrap_token, secretboxencryptionsecret → secretbox_encryption_secret,
#   aescbcencryptionsecret → aescbc_encryption_secret (null when absent).

locals {
  bundle = yamldecode(var.secrets_bundle)

  machine_secrets = {
    cluster = {
      id     = local.bundle.cluster.id
      secret = local.bundle.cluster.secret
    }
    secrets = {
      bootstrap_token             = local.bundle.secrets.bootstraptoken
      secretbox_encryption_secret = local.bundle.secrets.secretboxencryptionsecret
      aescbc_encryption_secret    = try(local.bundle.secrets.aescbcencryptionsecret, null)
    }
    trustdinfo = {
      token = local.bundle.trustdinfo.token
    }
    certs = {
      etcd               = { cert = local.bundle.certs.etcd.crt, key = local.bundle.certs.etcd.key }
      k8s                = { cert = local.bundle.certs.k8s.crt, key = local.bundle.certs.k8s.key }
      k8s_aggregator     = { cert = local.bundle.certs.k8saggregator.crt, key = local.bundle.certs.k8saggregator.key }
      k8s_serviceaccount = { key = local.bundle.certs.k8sserviceaccount.key }
      os                 = { cert = local.bundle.certs.os.crt, key = local.bundle.certs.os.key }
    }
  }
}
