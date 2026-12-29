# Removing a host that is gone for good

- **The goal:** the project no longer names the host, and every cluster that had a VM on it is whole on the hosts that are left.
- **Triggered by:** a server is off and never starts again with its disks: it broke, was cancelled, or is switched off for good. Not sure? [The host doesn't answer](../troubleshooting/control-plane-failed.md#the-host-doesnt-answer).
- **Don't:** go on while the server could still start. Its old control plane would run beside the new one with the same name and address, and `autark8s cluster sync` would say `nothing changed`.
- **You lose:** every disk on the host. If no control plane of a cluster is left, also what changed since the last snapshot, or without one all that lived only in the cluster. An app whose volume was on the host needs its data from its own backup.
- **Time:** about 25 minutes for one small cluster, most of it `host configure`.

**If a result is not what a step says, stop there.** Change nothing more, keep the server off, and keep every VM, disk and snapshot that is left. Stay logged in: a logout can delete a snapshot in the runtime folder. In step 1, if another host doesn't answer, don't start or unlock it: go to [the host doesn't answer](../troubleshooting/control-plane-failed.md#the-host-doesnt-answer). If that one is gone for good too, stop: there are no steps yet for two dead hosts, so keep both off and leave the project as it is. For anything else, and from step 2 on, there are no steps yet.

`<host>` is the dead host and `<cluster>` a cluster that had a VM on it. Run every command from the project's root, in one shell.

## 1. Before

- **At your provider, the server is off, and nobody will start it.** Never start it again, and never unlock its disks.
- **Every other host is up and unlocked.** For each of them:

  ```sh
  ssh root@<other-host> true
  ```

  Expected: no output and no error. If the name doesn't resolve, use the `address` in `topology/hosts/<other-host>.yaml`.

- **If no control plane of a cluster is left, look for a snapshot now:** `etcd.snapshot` in the folder this prints, or a copy someone kept. Stay logged in: a logout can delete that folder. If the cluster had several, read [its stop](#it-had-several-control-planes-and-has-none-left) before step 2.

  ```sh
  autark8s cluster runtime-folder <cluster>
  ```

- **If some of a cluster's control planes still run, but not most, etcd has lost quorum.** Don't restart or wipe one that still runs: it may hold the newest state. Save it now with the credentials and the first two points for lost control planes in [step 1 of this page](restore-etcd-after-quorum-is-lost.md#1-check-that-a-wipe-is-right), and go no further there. There are no steps yet for bringing this cluster back: keep the snapshot and every VM and disk, and don't sync it.

## 2. Take it out of the project

The command asks where each VM of the host goes. Type the name of a host with room for it, or `--destroy` to drop it. `autark8s host capacity` shows the room on each host.

- **Move a control plane, don't drop it.** With two left of three, losing either one stops the cluster: that is worse than having one. You would also have to remove the dropped one's etcd member by hand. Where you can, choose a host without another control plane of that cluster.
- **A worker you have no room for** can be dropped.

Then it shows what moves, what is dropped and which disks are lost. **Answer yes only when that is right and the server is off for good.**

```sh
autark8s host remove <host>
```

- Expected: `<host> is out of the project`.
- **It says that the host answers, but the server is off?** Another machine has its address now. Change `address` in `topology/hosts/<host>.yaml` to one that nothing uses, and run it again.
- **It was cut short?** Run the same command again.

For each cluster it changed, write the files that follow from the topology:

```sh
autark8s cluster sync <cluster> --files-only
```

Then check the project. When every check passes, commit and push: Flux brings a cluster back from what is pushed.

```sh
autark8s check
```

## 3. Prepare the hosts that are left

Only for a cluster that had a control plane on the dead host, or that now has a VM on a host new to it.

**A host new to a cluster on a vSwitch?** Connect it with your provider first, as step 3 of [putting a cluster on a vSwitch](../procedures/put-a-cluster-on-a-vswitch.md) says.

Run this on each host that is new to the cluster, and on each that now runs one of its control planes. The others need nothing.

```sh
autark8s host configure <other-host>
```

It shows the storage plan, then what else would change, and asks. **It can erase drives: answer yes only when the storage plan erases, resizes and creates nothing.** Otherwise answer no and stop. [Reading the plan](../troubleshooting/host-storage.md#reading-the-plan) says what its lines mean. Use only that section, and don't run the command again to apply the plan: there are no steps for this yet.

## 4. Bring each cluster back

What is left of the cluster's control planes, not counting one you moved?

| Left                                                         | Go to                                                                                                                       |
| ------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------- |
| Most still run, or it lost none: etcd has quorum             | [Sync it](#sync-it), below                                                                                                  |
| None, its only one was on `<host>`, and you have a snapshot  | [Recover every control plane with a snapshot](recover-every-control-plane-with-a-snapshot.md), then the next cluster        |
| None, its only one was on `<host>`, and there is no snapshot | [Recover every control plane without a snapshot](recover-every-control-plane-without-a-snapshot.md), then the next cluster  |
| None, its only one was on another host                       | There are no steps for it yet: keep every VM, disk and snapshot, and don't sync it                                          |
| None, and it had several                                     | [There are no steps for it yet](#it-had-several-control-planes-and-has-none-left): stop for this cluster, then the next one |
| Some still run, but not most: etcd has lost quorum           | There are no steps for it yet: keep every VM, disk and snapshot, and don't sync it                                          |

When every cluster is back, go to step 6.

### Sync it

With a [Kubernetes upgrade](../procedures/upgrade-kubernetes.md) still to be run or stopped halfway, a VM this sync creates joins on the file's version, and across a minor the sync can [refuse](../../design/kubernetes-upgrades.md#what-sync-holds) the plan. Before this sync, set `kubernetes_version` back to what the last sync applied and commit it; if the sync refuses, set the version it says to set. Once the cluster is whole, set it forward again and run the upgrade. This was not run.

**Answer yes only when** the plan creates VMs just for what you moved, and the network and Talos ISO on a host new to the cluster; it neither creates nor replaces `talos_cluster`, and destroys nothing but the `talos_machine` of a worker you dropped. Otherwise answer no and stop.

Expected too: Talos and `terraform_data.vms` updated in place, and a change of the API's DNS records.

If `kubernetes_version` is not what the last sync applied, the plan also updates each `talos_machine` in place and replaces each node's `terraform_data.config_iso`; that is expected.

```sh
autark8s cluster sync <cluster>
```

### It had several control planes and has none left

There are no steps for this cluster yet: with one of its hosts gone, nobody has run its recovery.

- **Keep** its workers running, every disk, and every snapshot with its copies. A worker's disk holds its volumes' data.
- **Leave the project as it is.** If you haven't taken the host out yet, do so only if another cluster needs it.
- **Don't** answer yes to `autark8s cluster sync` for it, run `talosctl bootstrap`, or follow either page for recovering every control plane.
- **Keep the dead server off, and leave out step 6:** don't erase its drives or cancel it. Without a good snapshot, they may hold the only copy of the cluster's state.

## 5. Check each cluster you synced

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
```

If you dropped a worker and `kubectl get nodes` still lists it, delete its node:

```sh
kubectl delete node <worker>
```

```sh
talosctl -n <ip> etcd members
kubectl get nodes
kubectl -n flux-system get kustomizations
```

- Expected within 10 minutes: one etcd member for each control plane, all with `LEARNER` `false`, every node `Ready` and every Kustomization `True`. An app whose volume was on the host stays down, or starts empty, until you restore it, and its Kustomization may stay `False`. In the first minutes a Kustomization can still show `True` from before the loss, so look again before you call it done. `<ip>` is a control plane's address, `10.32.<id>.<ip_last_octet>` from `topology/clusters/<cluster>.yaml`.

```sh
autark8s cluster sync <cluster>
```

- Expected: `<cluster> matches its topology: nothing changed`. If it asks, answer no and stop.

## 6. Make sure the server never comes back

**Still never start it or unlock its disks.** They hold the cluster's keys and an old control plane.

- **If you can boot a rescue system,** erase every drive from there. Don't boot the server's own system.
- **If you can't,** have your provider erase or destroy the drives.

Then cancel the server.
