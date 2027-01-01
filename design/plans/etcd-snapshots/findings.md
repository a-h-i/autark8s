# Findings

Read on 2026-12-30 in the source of the versions named, unless a line says it was run.

## What a snapshot holds

- **Secrets are ciphertext.** Talos 1.15.0 encrypts the resource `secrets` in etcd ([`apiserver.go`](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/k8s/internal/k8stemplates/apiserver.go)) with the key in `talos/<cluster>/secrets.sops.yaml`, which `tofu/modules/talos-config/secrets.tf` passes on. In a snapshot of a dev platform cluster, a Secret's value was not found, as text or base64.
- **Every other object is readable,** ConfigMaps and custom resources included. A ConfigMap's value was found in the same snapshot.
