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

- **It exits 0 for a file that etcd refuses.** Run on 2026-12-30 with one changed byte: it printed the hash, and only `talosctl get etcdmembershipstatus` said `expected sha256 …, got …`. etcd went back to waiting, and a good file was recovered right after.

- **After a refusal, the old error stays in `etcdmembershipstatus`** until etcd is started again ([`membership.go`](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/etcd/membership.go), from the source). A second try that looks at once reads the first one's error.
- **It guards only the node it is sent to.** It refuses one that is not a control plane, is not in time or has data, and asks nothing about the others.
- **Talos 1.14 has no `etcdmembershipstatus`,** and leaves the data of a refused file in place ([`etcd.go`](https://github.com/siderolabs/talos/blob/v1.14.9/internal/app/machined/pkg/system/services/etcd.go), from the source).

The pages avoid the first two today, by building the path from the cluster's name.

## Raising the revision

A restore puts etcd's revision back. A client that kept running watches from the old, higher one, and the API server drops every event up to it without an error. Talos 1.15.0 and its main branch restore without etcd's remedy, `--bump-revision` with `--mark-compacted`, and have no option for it ([`snapshot.go`](https://github.com/siderolabs/talos/blob/v1.15.0/internal/pkg/etcd/snapshot.go)).

**On a cluster,** 2026-12-30, one control plane, one worker, Talos 1.15.0, Kubernetes 1.37.4, nothing restarted after the restore ([all of it](https://github.com/a-h-i/autark8s/issues/1027#issuecomment-8230775151)):

| Restore                           | Cilium's backend for the API | New pod on the worker                          | Flux and cert-manager |
| --------------------------------- | ---------------------------- | ---------------------------------------------- | --------------------- |
| plain                             | none                         | `Pending` once about 8,500 revisions were lost | down                  |
| raised by 1,000,000,000           | there                        | starts                                         | recover by themselves |
| the same raised file, once more   | there                        | `Pending`                                      | down                  |
| the snapshot raised by twice that | there                        | starts                                         | recover by themselves |

- **Talos takes the raised file without `--recover-skip-hash-check`** once a new SHA-256 is put at its end.

**Raised to the time in milliseconds,** 2026-12-31, with a local etcd 3.7.5 alone: a snapshot at revision 21, then a newer one, then the first again. Each restore ended above every revision before it, with the snapshot's data, and a watch from an earlier revision got `required revision has been compacted`. The value is about 1.8 × 10¹², below 2⁵³, which JSON numbers hold exactly.

**The same with a Kubernetes API server,** 2026-12-31, 1.37.4 on that etcd, as plain processes: after the raise it served, changed and watched objects at that revision, and a watch from a revision before the raise got `410`, `too old resource version`, which makes a client read everything again.

Not run: that value on a whole cluster, and several control planes.

**What the library costs,** measured 2026-12-31 on the CLI at `794259fc`: with `etcdutl/v3` 3.7.5 and zstd, 22.7 MB becomes 27.0 MB, and 27 modules become 64. zstd alone makes it 23.0 MB. Talos 1.15.0 uses the same version of the library.

## Whose a snapshot is

Read from the snapshots of the cluster above with [auger](https://github.com/etcd-io/auger) 1.0.3, in 24 ms:

- **The ConfigMap `kube-system/cilium-config`** holds `cluster-name`, `cluster-id` and `ipv4-native-routing-cidr`. The name and the ID are those in `topology/clusters/<cluster>.yaml`.
- **The ConfigMap `kube-root-ca.crt`** holds the Kubernetes CA, the same as the cluster's own. After a rotation the two differ, and on Talos 1.15 it can hold several CAs.
- **Secrets are encrypted with secretbox,** which fails with the wrong key ([Kubernetes 1.37.4](https://github.com/kubernetes/kubernetes/blob/v1.37.4/staging/src/k8s.io/apiserver/pkg/storage/value/encrypt/secretbox/secretbox.go)). The key is `secretboxencryptionsecret` in the cluster's Talos secrets, or `aescbcencryptionsecret` in an old bundle. Run on 2026-12-31 on a snapshot of the API server above, set up with secretbox as Talos does it: the right key opened its Secret, and another key did not. Not run: a snapshot of a Talos cluster.

## What a snapshot holds

- **Secrets are ciphertext.** Talos 1.15.0 encrypts the resource `secrets` in etcd ([`apiserver.go`](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/k8s/internal/k8stemplates/apiserver.go)) with the key in `talos/<cluster>/secrets.sops.yaml`, which `tofu/modules/talos-config/secrets.tf` passes on. In a snapshot of the cluster above, a Secret's value was not found, as text or base64.
- **Every other object is readable,** ConfigMaps and custom resources included. A ConfigMap's value was found in the same snapshot.

## Snapshots on Talos in containers

Run on 2026-12-31 on the workstation, with the helpers of `upgrade-containers`: one control plane and one worker of Talos 1.15.0 in rootless podman, the CLI of iteration 1 at `531427e9`, and `talos-backup` v0.1.0 beside the cluster with a talosconfig of the role `os:etcd:backup`.

- **It took 119 seconds,** with the images there: 80 until the API was ready, 2 for both snapshots and their checks, and 33 from the recovery to the API.
- **`verify` and `decrypt` took the object of `talos-backup`** as it was uploaded, encrypted to a post-quantum key. It is also the first time `verify` opened the Secrets of a Talos cluster's snapshot.
- **A control plane is lost by removing its container with its volumes** and starting it again from the same machine config. Its etcd then waits, and `talosctl bootstrap --recover-from` brought back the snapshot's state.

Not run: `restore`, which is not built, a classic key, and a new pod after the recovery.
