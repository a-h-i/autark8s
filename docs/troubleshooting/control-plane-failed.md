# A control plane has failed

A cluster's API doesn't answer and its proxies are healthy ([api-unreachable.md](api-unreachable.md)), or etcd on a control plane doesn't run. This page tells which case you are in and where it leads. Run every command from the project's root, with `export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"` where it needs one. `<ip>` is a control plane's address, `<host>` its host and `<vm>` its VM.

## Healthy

```sh
talosctl -n <ip> etcd members
talosctl -n <ip> service etcd
```

- **etcd:** every control plane is a member with `LEARNER` `false`, and `service etcd` says `Running` with `HEALTH` `OK`.

## Which case

Check in this order. Each command shows one thing; a command that can't answer is an answer too.

```sh
talosctl -n <ip> service etcd
ssh root@<host> virsh domstate <vm>
ls -l "$XDG_RUNTIME_DIR/autark8s/<cluster>/"
yq 'del(.sops) | keys' talos/<cluster>/secrets.sops.yaml
```

- **etcd's state:** `Preparing` or `Failed` while the node answers means the node is there and etcd is not. No answer means the VM or the node is gone, or the API name's proxies are down.
- **The VM's state:** `running` or `shut off`; no such domain means the VM is gone.
- **A snapshot:** the file of the last snapshot, if it was kept where [restore-etcd-from-a-snapshot.md](../runbooks/restore-etcd-from-a-snapshot.md) says. A snapshot kept elsewhere is yours to find.
- **The secrets file:** the command lists the file's keys without decrypting it. Whether an admin's age key still decrypts the values is for a person to check, with `sops edit`, [never an agent](../../design/secrets.md#6-what-cant-be-recovered).

## The cases

One row per case. What a case needs is what is known; a case marked "Not run" has no recorded steps.

| Case                                                                                                      | What is possible                                                                                                                                                                                                                                                                                                                                                        | Where it leads                                                                 | Run                                         |
| --------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------ | ------------------------------------------- |
| One control plane, etcd's data lost, the VM and its config intact, a snapshot exists                      | The snapshot is restored into the same control plane.                                                                                                                                                                                                                                                                                                                   | [restore-etcd-from-a-snapshot.md](../runbooks/restore-etcd-from-a-snapshot.md) | Yes, on a cluster with one control plane    |
| Three control planes, one member lost                                                                     | The member leaves etcd and a control plane takes its place; nothing is restored, and the restore page would wipe a member that holds good data.                                                                                                                                                                                                                         | [replace-a-lost-control-plane.md](../runbooks/replace-a-lost-control-plane.md) | Yes, on a cluster with three control planes |
| Three control planes, quorum lost                                                                         | Nothing is recorded: no run has shown what is possible.                                                                                                                                                                                                                                                                                                                 | No page                                                                        | Not run                                     |
| The control plane's VMs are lost, a snapshot exists                                                       | The VMs are made again from the project, then `talosctl bootstrap --recover-from` as in step 4 of the restore page.                                                                                                                                                                                                                                                     | [restore-etcd-from-a-snapshot.md](../runbooks/restore-etcd-from-a-snapshot.md) | Not run                                     |
| The control plane's VMs are lost, no snapshot                                                             | The control plane is made again and Flux applies the project's manifests again. What existed only in etcd is lost: each volume's binding (the PersistentVolume and its claim), so the data stays on the workers' disks with nothing pointing at it and each stateful app is restored from its own backup; and Secrets made in the cluster, such as issued certificates. | [recreate-a-cluster.md](../runbooks/recreate-a-cluster.md), which has no steps | Not run                                     |
| The Talos secrets bundle, `talos/<cluster>/secrets.sops.yaml`, or every age key that decrypts it, is lost | None: that cluster cannot be restored, with or without a snapshot. A new cluster can still be made from the project.                                                                                                                                                                                                                                                    | [create-a-cluster.md](../runbooks/create-a-cluster.md)                         | n/a                                         |

- **The whole loss of a control plane** has the same three cases, the snapshot, no snapshot and no secrets, whatever the number of control planes. With three, a lost member never costs quorum.
- **The machine config** is never what to keep: it is rendered from the project each time.
- **How many control planes to run:** [topology.md](../project/topology.md#node_poolspool).
