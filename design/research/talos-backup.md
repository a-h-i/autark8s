# talos-backup

What [talos-backup](https://github.com/siderolabs/talos-backup) and the access of a pod to the Talos API do, for [the scheduled etcd snapshots](../etcd-snapshots.md). Read on 2026-12-30 in the source of the versions named, unless a line says it was run.

## What it does

[v0.1.0](https://github.com/siderolabs/talos-backup/tree/v0.1.0), released 2026-11-04:

- **It takes several age recipients** (`AGE_RECIPIENT_PUBLIC_KEY`, separated by commas), and compresses with zstd when `ENABLE_COMPRESSION` is `true`. It encrypts unless told not to.
- **The object is** `<S3_PREFIX>/<cluster>-<RFC 3339 time>.snap.zst.age`.
- **It checks only the snapshot's size,** not its pages or its SHA-256.
- **It writes the plaintext, the compressed and the encrypted file to its working folder,** and has no retention.
- **It needs access to the Talos API from a pod.** In Talos 1.15 that is the document [`KubeTalosAPIAccessConfig`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/config/types/k8s/talos_api_access.go), for control planes only, with `allowedRoles` and `allowedKubernetesNamespaces`. The `machine.features.kubernetesTalosAPIAccess` that its README shows is deprecated, and Talos refuses a config with both. The platform sets the document while a cluster has a snapshot schedule.
- **The way there:** Talos makes a Service whose endpoints are the control planes, on port 50000. The nodes' `apid` rule allows the node network and not the pods' (`tofu/modules/talos-config/patches/controlplane.yaml.tftpl`), and Cilium's `enable-remote-node-masquerade` gives pod traffic to another node its own node's address ([cni.md](../networking/cni.md)).

- **Talos 1.14 knows the document too** ([its source](https://github.com/siderolabs/talos/blob/release-1.14/pkg/machinery/config/types/k8s/talos_api_access.go)).

- **It takes either kind of age recipient, and not both:** it is built with age 1.3.2 and gives all of them to one `age.Encrypt` ([`encryption.go`](https://github.com/siderolabs/talos-backup/blob/v0.1.0/pkg/encryption/encryption.go), from the source). [`snapshot-containers`](../../mise-tasks/tests/manage-clusters/snapshot-containers) runs it once with each kind.

## age with both kinds of key

Run on 2026-12-31 with `filippo.io/age` 1.4.0. A project's admins may have classic and post-quantum keys side by side.

- **`age.Encrypt` refuses a mix:** `can't mix post-quantum and classic recipients`.
- **It takes them when each recipient is wrapped in a type that has only `Wrap`,** and either key then opens the file. The file is as strong as the weakest key, as the project's other secrets are ([secrets](../../docs/concepts/secrets.md)).

## The job on the platform

Run on 2026-12-30 on the cluster of `tests/e2e/run cluster --keep` at `c5b4c968`: one control plane, one worker, Talos 1.15.0, Kubernetes 1.37.4.

| From a pod on     | Port 6443 | Port 50000, no policy for it | Port 50000, with the egress policy |
| ----------------- | --------- | ---------------------------- | ---------------------------------- |
| the worker        | connects  | times out                    | connects                           |
| the control plane | connects  | times out                    | times out: the nodes' firewall     |

- **`talos-backup` v0.1.0 on the worker uploaded a snapshot** to the namespace's S3 service, with the role `os:etcd:backup` only, in a namespace that enforces the `restricted` pod security standard, with a read-only root and the project's trusted roots in `SSL_CERT_FILE`. Downloaded, decrypted and decompressed, its SHA-256 matched. 38 MB became 11 MB.
- **The same job on the control plane failed:** `dial tcp 10.108.140.126:50000: i/o timeout`.
- **The document applied without a reboot,** and Talos then made the Service `talos` in `default` and the CRD.
- **The role takes a snapshot and nothing else that was tried:** reading a file, reading the machine config and restarting a service were refused.
- **Talos refused** a ServiceAccount in another namespace (`ErrNamespaceNotAllowed`) and one with `os:admin` (`ErrRolesNotAllowed`), and made no credential for either.

Not run: several control planes, and a restore from this snapshot.
