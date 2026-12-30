# Findings

Read on 2026-12-30 in the source of the versions named, unless a line says it was run.

## `talosctl etcd snapshot`

`talosctl` 1.15.0, [`etcd.go`](https://github.com/siderolabs/talos/blob/v1.15.0/cmd/talosctl/cmd/talos/etcd.go):

- **It can't write to stdout.** It writes `<path>.part` and renames it. Run with `/dev/stdout`, it fails with `open /dev/stdout.part: permission denied`. With `-` it makes a file named `-`, and only its status lines reach stdout (from the source, not run).
- **It checks** that the size leaves room for a SHA-256, and that the database's pages are consistent. The second check runs after the rename, so a bad file can be left at the final path with a non-zero exit.
- **It does not compare the SHA-256** that etcd appends. A restore does ([etcdutl 3.7.5, `v3_snapshot.go`](https://github.com/etcd-io/etcd/blob/v3.7.5/etcdutl/snapshot/v3_snapshot.go)).

## `talos-backup`

[v0.1.0](https://github.com/siderolabs/talos-backup/tree/v0.1.0), released 2026-11-04:

- **It takes several age recipients** (`AGE_RECIPIENT_PUBLIC_KEY`, separated by commas), and compresses with zstd when `ENABLE_COMPRESSION` is `true`. It encrypts unless told not to.
- **The object is** `<S3_PREFIX>/<cluster>-<RFC 3339 time>.snap.zst.age`.
- **It checks only the snapshot's size,** not its pages or its SHA-256.
- **It writes the plaintext, the compressed and the encrypted file to its working folder,** and has no retention.
- **It needs `kubernetesTalosAPIAccess`** in the control planes' machine config, with the role `os:etcd:backup` and the namespaces allowed to use it. The platform's modules set it nowhere today.

Not checked: whether its pod reaches the Talos API through the platform's network policies and the nodes' firewall, and whether the age version it is built with takes post-quantum recipients.

## What a snapshot holds

- **Secrets are ciphertext.** Talos 1.15.0 encrypts the resource `secrets` in etcd ([`apiserver.go`](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/k8s/internal/k8stemplates/apiserver.go)) with the key in `talos/<cluster>/secrets.sops.yaml`, which `tofu/modules/talos-config/secrets.tf` passes on. No Secret was read out of a real snapshot to show it.
- **Every other object is readable,** ConfigMaps and custom resources included.
- **`docs/procedures/take-an-etcd-snapshot.md` and `docs/runbooks/control-plane-failure/recreate-a-cluster.md`** say only that a snapshot holds every Secret. They should add that the Secrets are encrypted, and that a restore needs the key.
