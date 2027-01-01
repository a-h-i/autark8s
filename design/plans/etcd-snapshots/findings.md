# Findings

Read on 2026-12-30 in the source of the versions named, unless a line says it was run.

## What a snapshot holds

- **Secrets are ciphertext.** Talos 1.15.0 encrypts the resource `secrets` in etcd ([`apiserver.go`](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/k8s/internal/k8stemplates/apiserver.go)) with the key in `talos/<cluster>/secrets.sops.yaml`, which `tofu/modules/talos-config/secrets.tf` passes on. In a snapshot of a dev platform cluster, a Secret's value was not found, as text or base64.
- **Every other object is readable,** ConfigMaps and custom resources included. A ConfigMap's value was found in the same snapshot.

## Snapshots on Talos in containers

Run on 2026-12-31 on the workstation, with the helpers of `upgrade-containers`: one control plane and one worker of Talos 1.15.0 in rootless podman, the CLI of iteration 1 at `531427e9`, and `talos-backup` v0.1.0 beside the cluster with a talosconfig of the role `os:etcd:backup`.

- **It took 119 seconds,** with the images there: 80 until the API was ready, 2 for both snapshots and their checks, and 33 from the recovery to the API.
- **`verify` and `decrypt` took the object of `talos-backup`** as it was uploaded, encrypted to the fixture project's key, which is a classic one. It is also the first time `verify` opened the Secrets of a Talos cluster's snapshot.
- **A control plane is lost by removing its container with its volumes** and starting it again from the same machine config. Its etcd then waits, and `talosctl bootstrap --recover-from` brought back the snapshot's state.

- **Either kind of age key works:** [`snapshot-containers`](../../../mise-tasks/tests/manage-clusters/snapshot-containers) runs `talos-backup` once with a post-quantum key and once with a classic one.

Not run there: `restore`, and a new pod after the recovery.
