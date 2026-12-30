# Findings

Read on 2026-12-30 in the source of the versions named, unless a line says it was run.

## `talosctl etcd snapshot`

`talosctl` 1.15.0, [`etcd.go`](https://github.com/siderolabs/talos/blob/v1.15.0/cmd/talosctl/cmd/talos/etcd.go):

- **It can't write to stdout.** It writes `<path>.part` and renames it. Run with `/dev/stdout`, it fails with `open /dev/stdout.part: permission denied`. With `-` it makes a file named `-`, and only its status lines reach stdout (from the source, not run).
- **It checks** that the size leaves room for a SHA-256, and that the database's pages are consistent. The second check runs after the rename, so a bad file can be left at the final path with a non-zero exit.
- **It does not compare the SHA-256** that etcd appends. A restore does ([etcdutl 3.7.5, `v3_snapshot.go`](https://github.com/etcd-io/etcd/blob/v3.7.5/etcdutl/snapshot/v3_snapshot.go)).

## `talosctl bootstrap --recover-from`

`talosctl` 1.15.0, [`bootstrap.go`](https://github.com/siderolabs/talos/blob/v1.15.0/cmd/talosctl/cmd/talos/bootstrap.go), and what the recovery pages showed (#1955):

- **With an empty path it starts an empty etcd,** with no error: it uploads a snapshot only if the path isn't empty, and otherwise sends a plain bootstrap. In a script, a variable that was never set is enough.
- **Nothing ties a snapshot to its cluster.** It prints the file's hash, revision and key count, not whose it is. A draft of the restore page kept the path in a shell variable, and someone recovering two clusters in one shell could have restored one's snapshot on the other. A review found it. The page now builds the path from the cluster's name.
- **It prints the hash before the upload,** and the upload or the bootstrap can still be refused. The pages have to say that a printed hash is not yet a restore.

A command of ours can refuse an empty path. To refuse another cluster's snapshot it needs proof of origin from the file itself: it knows the cluster it restores to, and a file's name is only a hint. To try, not tested: compare the `kube-root-ca.crt` in the snapshot with the cluster's own Kubernetes CA, which has to allow for a rotated one.

The pages already avoid both, by building the path from the cluster's name.

## `talos-backup`

[v0.1.0](https://github.com/siderolabs/talos-backup/tree/v0.1.0), released 2026-11-04:

- **It takes several age recipients** (`AGE_RECIPIENT_PUBLIC_KEY`, separated by commas), and compresses with zstd when `ENABLE_COMPRESSION` is `true`. It encrypts unless told not to.
- **The object is** `<S3_PREFIX>/<cluster>-<RFC 3339 time>.snap.zst.age`.
- **It checks only the snapshot's size,** not its pages or its SHA-256.
- **It writes the plaintext, the compressed and the encrypted file to its working folder,** and has no retention.
- **It needs access to the Talos API from a pod.** In Talos 1.15 that is the document [`KubeTalosAPIAccessConfig`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/config/types/k8s/talos_api_access.go), for control planes only, with `allowedRoles` and `allowedKubernetesNamespaces`. The `machine.features.kubernetesTalosAPIAccess` that its README shows is deprecated, and Talos refuses a config with both. The platform sets neither today.
- **The way there:** Talos makes a Service whose endpoints are the control planes, on port 50000. The nodes' `apid` rule allows the node network and not the pods' (`tofu/modules/talos-config/patches/controlplane.yaml.tftpl`), and Cilium's `enable-remote-node-masquerade` gives pod traffic to another node its own node's address ([cni.md](../../networking/cni.md)).

- **Talos 1.14 knows the document too** ([its source](https://github.com/siderolabs/talos/blob/release-1.14/pkg/machinery/config/types/k8s/talos_api_access.go)).

Not checked: whether the age version it is built with takes post-quantum recipients.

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

## What a snapshot holds

- **Secrets are ciphertext.** Talos 1.15.0 encrypts the resource `secrets` in etcd ([`apiserver.go`](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/k8s/internal/k8stemplates/apiserver.go)) with the key in `talos/<cluster>/secrets.sops.yaml`, which `tofu/modules/talos-config/secrets.tf` passes on. In a snapshot of the cluster above, a Secret's value was not found, as text or base64.
- **Every other object is readable,** ConfigMaps and custom resources included. A ConfigMap's value was found in the same snapshot.
- **`docs/procedures/take-an-etcd-snapshot.md` and `docs/runbooks/control-plane-failure/recreate-a-cluster.md`** say only that a snapshot holds every Secret. They should add that the Secrets are encrypted, and that a restore needs the key.
