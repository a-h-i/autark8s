# Removing a host that is gone for good

- **The goal:** the project no longer names the host, and every cluster that had a VM on it is whole on the hosts that are left.
- **Triggered by:** a server is off and never starts again with its disks: it broke, was cancelled, or is switched off for good. Not sure? [The host doesn't answer](../troubleshooting/control-plane-failed.md#the-host-doesnt-answer).
- **Don't:** go on while the server could still start. Its old control plane would run beside the new one with the same name and address, and `autark8s cluster sync` would say `nothing changed`.
- **You lose:** every disk on the host. If etcd has lost quorum, also the writes that the control plane you keep never received. If no control plane of a cluster is left, also what changed since the last snapshot, or without one all that lived only in the cluster. An app whose volume was on the host needs its data from its own backup.
- **Time:** about 25 minutes for one small cluster, most of it `host configure`.

**If a result is not what a step says, stop there.** Change nothing more, keep the server off, and keep every VM, disk and snapshot that is left. Stay logged in: a logout can delete a snapshot in the runtime folder. In step 1, if another host doesn't answer, don't start or unlock it: go to [the host doesn't answer](../troubleshooting/control-plane-failed.md#the-host-doesnt-answer). If that one is gone for good too, this page takes out both. For anything else, and from step 2 on, there are no steps yet.

`<host>` is the dead host, each in turn if there are several, and `<cluster>` a cluster that had a VM on it. Run every command from the project's root, in one shell.

## 1. Before

- **At your provider, the server is off, and nobody will start it.** Never start it again, and never unlock its disks.
- **Every other host is up and unlocked.** For each of them:

  ```sh
  ssh root@<other-host> true
  ```

  Expected: no output and no error. If the name doesn't resolve, use the `address` in `topology/hosts/<other-host>.yaml`.

- **If a cluster has lost most or all of its control planes,** do all of [this](#if-a-cluster-has-lost-most-or-all-of-its-control-planes) before step 2.

### If a cluster has lost most or all of its control planes

Don't restart or wipe a control plane that still runs: it may hold the newest state.

1. **Look for a lost one that can still start,** on each other host:

   ```sh
   ssh root@<other-host> virsh list --all
   ```

   - **One is `shut off`:** [start it](../troubleshooting/control-plane-vm-stopped.md) before anything else. That page asks every control plane at its end, and one on a dead host doesn't answer: come back once all the others name the same leader. etcd then has quorum and nothing is wiped, so go to step 2. If they name none, go on only with a control plane that ran all the time.

2. **One still runs:** save its state now, with the credentials and the two points for an etcd that says no leader in [step 1 of restoring etcd](control-plane-failure/restore-etcd-after-quorum-is-lost.md#1-check-that-a-wipe-is-right), then come back. If it has restarted since the others were lost, or its etcd has no data or can't start, or you can't save its state, stop: there are no steps for this yet. Leave the project as it is, and keep every VM, disk and dead server.
3. **None is left:** look for a snapshot now, where you or another admin keep them and in [the bucket in `etcd.backups`](../troubleshooting/control-plane-failed.md#3-do-you-have-a-snapshot), and check it:

   ```sh
   autark8s cluster snapshot verify <cluster> <file>
   ```

   - Expected: it is whole, and a Secret in it opens with the cluster's key.
   - **On an error,** keep the file as it is. [What it says decides](../troubleshooting/control-plane-failed.md#3-do-you-have-a-snapshot) whether it is no use, or whether another admin or another try can still open it. You have no snapshot only when every file you found is no use.

4. **Accept what is lost.** The last writes may be only on the dead servers' disks. If you can't accept that, or don't know, stop: leave the project as it is, and keep the servers off, with their drives.

### If the other hosts have no room

`--move <cluster>/<vm>=<new-host>` needs `<new-host>` in the project. Describe and install a replacement server before step 2, under a name of its own. If a cluster has lost most or all of its control planes, do the section above first.

- **A cluster in no vSwitch file keeps all its VMs on one host:** move all of them to the same one. To put a running cluster on a vSwitch, which means downtime, follow [putting a cluster on a vSwitch](../procedures/put-a-cluster-on-a-vswitch.md).
- **A cluster on a vSwitch:** connect the new host at the start of [step 3](#3-prepare-the-hosts-that-are-left), once step 2 has put it in the cluster, as [step 3 of that procedure](../procedures/put-a-cluster-on-a-vswitch.md#3-the-hosts) says.

1. [Describe it](../procedures/describe-a-host.md), every step. Its `storage` block needs a volume group for each `storage_pool` of the VMs that move there.

   ```sh
   autark8s host add <new-host> --address <ip> --region <region> --read-hardware
   ```

   Expected: writes `topology/hosts/<new-host>.yaml` and `ansible/inventory/host_vars/<new-host>.sops.yaml`, and ends with `autark8s host install <new-host>: shows what the install would erase, then installs`.

   Add its `storage` block to `topology/hosts/<new-host>.yaml`, then:

   ```sh
   autark8s check --only topology-schema --only host-capacity
   ```

   Expected: both checks report `PASS` and exit 0.

2. [Install it](../procedures/install-a-host.md), every step:

   **It erases every drive the host file lists.** Answer `y` only when `refusals` is empty and `targets` and `destroyed` name only drives you can lose; otherwise answer `n` and stop.

   ```sh
   autark8s host install <new-host>
   ```

   Expected: ends with `<new-host> is installed, and its initramfs waits for the passphrase` (encrypted) or `its system answers` (unencrypted), a `Next:` line (follow this page's order, not the command it prints), and `commit ansible/inventory/host_vars/<new-host>.sops.yaml: git's history is the only copy of the passphrase it replaced`.

   Only when the host has an encrypted root:

   ```sh
   autark8s host unlock <new-host>
   ```

   Expected: prints `<ip>: passphrase accepted`, then `<ip>: the system answers over SSH`.

   ```sh
   autark8s host pull <new-host>
   ```

   Expected: prints `the hardware block of topology/hosts/<new-host>.yaml matches the server`, or the `-`/`+` lines it changed in `hardware` (and exits 0 when `cpus` matches).

   **It can erase drives.** Answer `y` only when `refusals` is empty, `erases` names nothing you need, and `actions` makes what the `storage` block states; otherwise answer `n` and stop.

   ```sh
   autark8s host configure <new-host>
   ```

   Expected: finishes without errors (a second run reports `changed=0`).

   Answer `y` when `host` is `<new-host>` and `stop` is empty; otherwise answer `n` and stop.

   ```sh
   autark8s host reboot <new-host>
   ```

   Expected: finishes once the host answers over SSH again.

   ```sh
   ssh root@<ip> systemctl is-system-running
   ```

   Expected: `running`.

3. Commit `topology/hosts/<new-host>.yaml` and `ansible/inventory/host_vars/<new-host>.sops.yaml`.

## 2. Take it out of the project

The command asks where each VM of the host goes. Type the name of a host with room for it, or `--destroy` to drop it. The host must be in the project: [add a server](#if-the-other-hosts-have-no-room) first if none has room. `autark8s host capacity` shows the room on each host.

- **Move a control plane, don't drop it.** With two left of three, losing either one stops the cluster: that is worse than having one. You would also have to remove the dropped one's etcd member by hand. Where you can, choose a host without another control plane of that cluster.
- **No room, etcd has lost quorum, one control plane still runs, and every lost one was on a dead host?** Then you can drop all of them, never only some. The cluster runs on the one that is left, with no spare: losing that one stops it.
- **A VM with exclusive CPUs** has no room on a host where another cluster has exclusive VMs. Choose another host, or set `cpu_pool: shared` for the VM in `topology/clusters/<cluster>.yaml`.
- **A cluster in no vSwitch file:** move all its VMs to one host. The command refuses to split it over two.
- **A worker you have no room for** can be dropped.
- **A worker you move:** where you can, choose a host without another worker of that cluster. A Postgres database that keeps its instances on separate hosts leaves one waiting otherwise.
- **Is every VM of a cluster on this host?** Then at least one must move: the command refuses to leave a cluster without a VM.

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

Run this on each host that is new to the cluster, and on each that runs or will run one of its control planes. The others need nothing.

```sh
autark8s host configure <other-host>
```

It shows the storage plan, then what else would change, and asks. **It can erase drives: answer yes only when the storage plan erases, resizes and creates nothing.** Otherwise answer no and stop. [Reading the plan](../troubleshooting/host-storage.md#reading-the-plan) says what its lines mean. Use only that section, and don't run the command again to apply the plan: there are no steps for this yet.

## 4. Bring each cluster back

With a [Kubernetes upgrade](../procedures/upgrade-kubernetes.md) still to be run or stopped halfway, a VM the cluster's next sync creates joins on the file's version, and across a minor the sync can [refuse](../../design/kubernetes-upgrades.md#what-sync-does-with-a-version) the plan. If a control plane still runs, set `kubernetes_version` back to what the last sync applied and commit it before its next sync; if the sync refuses, set the version it says to set. Once the cluster is whole, set it forward again and sync, which upgrades. With no control plane left, leave `kubernetes_version` at the version the upgrade was going to: a kubelet must not be newer than an API server. This was not run.

What is left of the cluster's control planes, not counting one you moved?

| Left                                                           | Go to                                                                                                                                                                                                                                          |
| -------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Most still run, or it lost none: etcd has quorum               | [Sync it](#sync-it), below                                                                                                                                                                                                                     |
| None, one was on a dead host, and you have a snapshot          | [Recover every control plane with a snapshot](control-plane-failure/recover-every-control-plane-with-a-snapshot.md), then the next cluster                                                                                                     |
| None, one was on a dead host, and there is no snapshot         | [Recover every control plane without a snapshot](control-plane-failure/recover-every-control-plane-without-a-snapshot.md), then the next cluster                                                                                               |
| Some still run, but not most, and one was on a dead host       | [Restore etcd after quorum is lost](control-plane-failure/restore-etcd-after-quorum-is-lost.md#check-that-every-other-control-plane-is-gone), from its check that every other control plane is gone: its state is saved. Then the next cluster |
| None or not most, and none of the lost ones was on a dead host | There are no steps for it yet: keep every VM, disk and snapshot, and don't sync it                                                                                                                                                             |

When every cluster is back, go to step 6.

### Sync it

`--verbose` shows OpenTofu's whole plan, then a short list and the question. **Answer yes only when** the plan creates VMs just for what you moved, and the network and Talos ISO on a host new to the cluster; it neither creates nor replaces `talos_cluster`, and destroys nothing but the `talos_machine` of a worker you dropped. Otherwise answer no and stop.

**Answer no as well when the list has a `START` line:** an old VM would run again.

Expected too: Talos and `terraform_data.vms` updated in place, and a change of the API's DNS records.

If `kubernetes_version` is not what the last sync applied, the plan also updates each `talos_machine` in place and replaces each node's `terraform_data.config_iso`; that is expected.

```sh
autark8s cluster sync <cluster> --verbose
```

## 5. Check each cluster you synced

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
```

If you dropped a worker and `kubectl get nodes` still lists it, delete its node:

```sh
kubectl delete node <worker>
```

- This also deletes the claims of the TopoLVM volumes that were on it, and their apps start again with empty volumes where there is room.
- It can say `deleted` and then wait for more than five minutes. Let it finish.

```sh
talosctl -n <ip> etcd members
kubectl get nodes
kubectl -n flux-system get kustomizations
```

- Expected within 10 minutes: one etcd member for each control plane, all with `LEARNER` `false`, every node `Ready` and every Kustomization `True`. An app whose volume was on the host stays down until step 6, and its Kustomization may stay `False`. In the first minutes a Kustomization can still show `True` from before the loss, so look again before you call it done. `<ip>` is a control plane's address, `10.32.<id>.<ip_last_octet>` from `topology/clusters/<cluster>.yaml`.

```sh
autark8s cluster sync <cluster>
```

- Expected: `<cluster> matches its topology: nothing changed`. If it asks, answer no and stop.

## 6. Bring back the apps that had a volume on the host

Only if a worker was on it. Every node and Kustomization can look healthy while such an app is down.

1. For each worker you moved, list the pods that don't run:

   ```sh
   kubectl get pods -A -o wide --field-selector spec.nodeName=<worker> | grep -v Running
   ```

   One that stays in `ContainerCreating` or `PodInitializing` may wait for a volume that died with the host. Look at its last events:

   ```sh
   kubectl -n <namespace> describe pod <pod>
   ```

   - **`failed to find LV`:** its volume is gone. Go on with 2.
   - **Not there yet?** It can take ten minutes after the sync to show. Look again.
   - **Only something else after that** is another fault: don't delete its claims.

2. The message names the volume, `pvc-...`. Find its claim, the line with that name under `VOLUME`:

   ```sh
   kubectl -n <namespace> get pvc
   ```

   Delete each such claim, then the pod. The data was on the dead host, so nothing more is lost.

   ```sh
   kubectl -n <namespace> delete pvc <claim> --wait=false
   kubectl -n <namespace> delete pod <pod>
   ```

   - Expected: a StatefulSet makes the claim and the pod again, and the pod is `Running` within a minute or so, with an empty volume. This was run with a StatefulSet. A claim you declared in the project comes back when Flux applies it again.
   - **A [Postgres](../capabilities/postgres.md) database with another instance still running:** the operator makes the lost one again as a copy of that one, so the database needs no restore. If it stays `Pending` on `anti-affinity rules`, its database allows one instance on each host and none is free: the database goes on without it until another host has a worker.

3. Restore the data of each other app from its own backup, such as [a Postgres database](../procedures/restore-postgres.md). This also goes for the apps of a worker you dropped. [An app's data](../concepts/app-data.md) says how to be ready for the next time.

## 7. Make sure the server never comes back

**Still never start it or unlock its disks.** They hold the cluster's keys and an old control plane.

**Go on only when every cluster is back and you miss nothing in it.** Until then keep the server off, with its drives: they may hold the only copy of the last writes.

- **If you can boot a rescue system,** erase every drive from there. Don't boot the server's own system.
- **If you can't,** have your provider erase or destroy the drives.

Then cancel the server.
