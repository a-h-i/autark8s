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
- **The VM's state:** `running` or `shut off`; no such domain means the VM is gone. For `shut off`, or no answer from the host, read [two states with no steps](#two-states-with-no-steps) first.
- **A snapshot:** the file of the last snapshot, if it was kept where [restore-etcd-after-quorum-is-lost.md](../runbooks/restore-etcd-after-quorum-is-lost.md) says. A snapshot kept elsewhere is yours to find. On macOS, run `export XDG_RUNTIME_DIR="${TALOSCONFIG%/autark8s/*}"` before the `ls`, in a shell that has exported `TALOSCONFIG`.
- **The secrets file:** the command lists the file's keys without decrypting it. Check with `sops edit` that an admin's age key still decrypts the values: without them the cluster can't be restored, even from a snapshot.

## Two states with no steps

Read these before you pick a row below: no row covers them.

**The VM is `shut off`.**

- **Known:** the host still has the VM defined. The project declares it running, so a `cluster sync` plan would start it (`running = false -> true`). In [a move](../runbooks/move-a-control-plane.md), the old control plane is `shut off` because it was reset: its disk is wiped.
- **Not run:** starting the VM as a recovery.
- **Don't** wipe etcd, restore a snapshot, remove the member or make the VM again while you don't know why it stopped. Don't apply a `cluster sync`. Don't start a VM that a move reset.

**The host does not answer.**

- **Known:** a `cluster sync` or `cluster tofu` plan connects to every host in the cluster's `hosts`, so one that can't be reached fails the plan, even a plan that changes nothing there ([#378](https://github.com/a-h-i/autark8s/issues/378)). The cause may be the host, your network or a changed SSH host key: don't accept a changed key without knowing why it changed. With three control planes on three hosts, etcd keeps its quorum on the other two.
- **Not run:** any recovery with a host that is dead or gone for good.
- **Don't** start a runbook that needs a `cluster sync` to make or move a VM, don't take the host out of `hosts`, and don't wipe or reset a control plane that still runs. Keep your snapshot somewhere safe.

## The cases

One row per case. What a case needs is what is known; a case marked "Not run" has no recorded steps.

| Case                                                                                                      | What is possible                                                                                                                                                                                                                                                                                                                                                        | Where it leads                                                                                                     | Run                                                                                                                                                                                           |
| --------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| One control plane, etcd's data lost, the VM and its config intact, a snapshot exists                      | The snapshot is restored into the same control plane.                                                                                                                                                                                                                                                                                                                   | [restore-etcd-after-quorum-is-lost.md](../runbooks/restore-etcd-after-quorum-is-lost.md)                           | Yes, on a cluster with one control plane                                                                                                                                                      |
| Three control planes, one member lost                                                                     | The member leaves etcd and a control plane takes its place; nothing is restored, and the restore page would wipe a member that holds good data.                                                                                                                                                                                                                         | [replace-a-control-plane-while-etcd-has-quorum.md](../runbooks/replace-a-control-plane-while-etcd-has-quorum.md)   | Yes, on a cluster with three control planes                                                                                                                                                   |
| Three control planes, quorum lost                                                                         | Nothing is recorded: no run has shown what is possible.                                                                                                                                                                                                                                                                                                                 | No page                                                                                                            | Not run                                                                                                                                                                                       |
| The only control plane's VM and volumes are lost, its host answers, a snapshot exists                     | The VM is made again from the project, on its host or on another, and `talosctl bootstrap --recover-from` recovers etcd. A volume claim made before the snapshot comes back bound, and the data on a worker's disk stays.                                                                                                                                               | [recover-every-control-plane-with-a-snapshot.md](../runbooks/recover-every-control-plane-with-a-snapshot.md)       | Yes, with one control plane, its VM and volumes destroyed on a host that kept running, made again on the same host. On another host: run once by hand. A host that no longer answers: Not run |
| The only control plane's VM and volumes are lost, its host answers, no snapshot                           | The control plane is made again and Flux applies the project's manifests again. What existed only in etcd is lost: each volume's binding (the PersistentVolume and its claim), so the data stays on the workers' disks with nothing pointing at it and each stateful app is restored from its own backup; and Secrets made in the cluster, such as issued certificates. | [recover-every-control-plane-without-a-snapshot.md](../runbooks/recover-every-control-plane-without-a-snapshot.md) | Yes, with one control plane, its VM and volumes destroyed on a host that kept running, made again on the same host                                                                            |
| The Talos secrets bundle, `talos/<cluster>/secrets.sops.yaml`, or every age key that decrypts it, is lost | None: that cluster cannot be restored, with or without a snapshot. A new cluster can still be made from the project.                                                                                                                                                                                                                                                    | [create-a-cluster.md](../runbooks/create-a-cluster.md)                                                             | n/a                                                                                                                                                                                           |

- **The whole loss of a control plane** has the same three cases, the snapshot, no snapshot and no secrets, whatever the number of control planes. With three, a lost member never costs quorum.
- **The machine config** is never what to keep: it is rendered from the project each time.
- **How many control planes to run:** [topology.md](../project/topology.md#node_poolspool).
