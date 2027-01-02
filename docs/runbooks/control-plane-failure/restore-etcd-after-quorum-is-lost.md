# Restoring etcd after quorum is lost

- **The goal:** the control plane that still runs has a working etcd again, and the lost ones are made new beside it.
- **Triggered by:** a control plane still runs, but its etcd, the cluster's state store, says `no leader` because the others are gone, or has no data or can't start, and you have a snapshot. Not sure? [A control plane has failed](../../troubleshooting/control-plane-failed.md).
- **Don't:** restart or wipe that control plane before its state is saved: it may be the newest there is. Follow the steps in order instead.
- **You lose:** with `no leader`, only writes that this control plane had not received. With an older snapshot, every change made after it.
- **Time:** on a small cluster, about 15 minutes with lost control planes, about 5 for the only control plane.

**If you don't see what a step says, stop there.** Change nothing, and keep every VM, disk and snapshot. Stay logged in: a logout can delete a snapshot in the runtime folder. If you are still in step 1, go back to [a control plane has failed](../../troubleshooting/control-plane-failed.md) and answer its questions again. If they lead you back here, or from step 2 on, there are no steps for your case yet: leave everything as it is.

`<running>` is the control plane that still runs and `<ip>` its address, `10.32.<id>.<ip_last_octet>`, both from `topology/clusters/<cluster>.yaml`. Run every command from the project's root, in one shell.

## 1. Check that a wipe is right

Nothing in the cluster changes in this step. Get the credentials:

```sh
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
```

- Expected: no error.

Then follow your case.

<!-- tabs -->

**etcd says no leader**

You restore the state it still holds, saved first.

1. **Save the state first:**

   ```sh
   autark8s cluster snapshot take <cluster> --node <running>
   ```

   - Expected: a warning that its etcd has no leader, then the file's path.
   - **An error:** you have no snapshot. Stop.

2. **Copy the file to a private place of your own,** off this machine and the cluster's hosts, and keep its name.

**etcd has no data or can't start**

You restore your snapshot.

1. **Find out why etcd doesn't run:**

   ```sh
   talosctl -n <ip> service etcd
   talosctl -n <ip> get etcdmembershipstatus
   ```

   - Expected: [etcd has no data](../../troubleshooting/control-plane-failed.md#etcd-has-no-data), or it [can't start](../../troubleshooting/control-plane-failed.md#etcd-cant-start) for a cause in its data.
   - **If it says `Running`,** this isn't your case, whatever `HEALTH` says: it may hold newer state than your snapshot. Go back to [a control plane has failed](../../troubleshooting/control-plane-failed.md).

2. **Find the snapshot,** one you or another admin took, or the newest in [the bucket in `etcd.backups`](../../troubleshooting/control-plane-failed.md#3-do-you-have-a-snapshot), and put it in a private folder of your own. You check it below.

   - **If there is none,** don't wipe here, since the disk may hold the only copy: [recreate the cluster](recreate-a-cluster.md), which saves it first.

3. **If etcd can't start, save its file** with only [step 2 of recreating a cluster](recreate-a-cluster.md#2-save-etcds-file): the wipe deletes it. Then come back.

<!-- /tabs -->

### Check that every other control plane is gone

Skip this if the cluster never had another. **If you come from [removing a host](../remove-a-host-that-is-gone-for-good.md), or are in a new shell,** first get this cluster's credentials:

```sh
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
```

Run both on each of the cluster's `hosts`:

```sh
ssh root@<host> virsh list --all
```

```sh
ssh root@<host> 'pools=$(virsh pool-list --all --name) || exit 1; for p in $pools; do echo "== $p"; virsh vol-list "$p" || exit 1; done'
```

- Expected: every host answers, and no control plane but `<running>` has a VM or a volume. A Talos ISO is not one. If a host's name doesn't resolve, use the `address` in `topology/hosts/<host>.yaml`.
- **A VM is `shut off`:** don't wipe. [That page](../../troubleshooting/control-plane-vm-stopped.md) says whether to start it.
- **Anything else is left, or a host doesn't answer:** stop. That disk may hold newer state. Only a host that is gone for good is [taken out of the project first](../remove-a-host-that-is-gone-for-good.md), and only while `<running>` says `no leader`: with an etcd that has no data or can't start, there are no steps for it yet.

### Check the snapshot

`<file>` is the path of the snapshot you just took or found, encrypted or plain:

```sh
snapshot=<file>
autark8s cluster snapshot verify <cluster> "$snapshot"
```

- Expected: it is whole, a Secret in it opens with the cluster's key, and it was taken when you think.
- **If it says `taken: unknown`,** ask who took it. If nobody can say when that was, don't wipe.
- **If it prints an error, don't wipe.** Keep the file as it is. If you took it just now, stop. Otherwise see [what the error means](../../troubleshooting/control-plane-failed.md#3-do-you-have-a-snapshot).

## 2. Wipe etcd's data

**If etcd has no data,** there is nothing to wipe: go to step 3.

**This can't be undone.** Go on only if all of this is true:

- Every check in step 1 passed.
- You have a copy of the snapshot elsewhere, and if etcd can't start, a complete copy of its file. Nothing here checks that file: one cut short is listed too.
- You accept what is lost: the changes made after the snapshot, and with `no leader` also writes that `<running>` never received. If you can't, or don't know, stop.

`EPHEMERAL` is Talos's writable state partition, which holds etcd's data.

```sh
autark8s cluster snapshot verify <cluster> "$snapshot" &&
  talosctl -n <ip> reset --graceful=false --reboot --system-labels-to-wipe=EPHEMERAL
```

- Expected: the snapshot is whole, and the wipe ends after about a minute. The node reboots, and keeps its config.
- **If `verify` prints an error,** nothing was wiped: go back to [checking the snapshot](#check-the-snapshot).

## 3. Check that etcd waits

Repeat, for a few minutes at most:

```sh
talosctl -n <ip> service etcd
talosctl -n <ip> get etcdmembershipstatus
talosctl -n <ip> get machinestatus
```

- Expected, all three at once:
  - `service "etcd" is not registered on any nodes`;
  - `PHASE` `joining`, with or without an `ERROR` beside it;
  - `STAGE` `running`; `READY` stays `false`.

  On Talos 1.14, the first says `STATE` `Preparing` and the second prints an error.

## 4. Start etcd from the snapshot

Don't run `autark8s cluster bootstrap`, or `talosctl bootstrap` without a snapshot: both start an empty cluster.

1. **Restore** the snapshot of step 1. **On Talos 1.14** the command refuses: in this shell, [recover by hand](../../procedures/start-etcd-from-a-snapshot.md#recover-by-hand-on-talos-114) (stop before "Restart the kubelets and Cilium, on Talos 1.14"), then come back for item 2.

   `<lost>` is a lost control plane that `topology/clusters/<cluster>.yaml` still names. Repeat `--gone` for each, and leave it out if there is none. Name only those that step 1 showed to be gone: a restore beside one that still runs makes a second cluster.

   The command shows what it will do, and asks. **Answer `y` only when it names your cluster, `<running>` and the snapshot of step 1, and warns only of the control planes you named.** Otherwise answer `n` and stop.

   ```sh
   autark8s cluster snapshot restore <cluster> "$snapshot" --gone <lost>
   ```

   - Expected: `etcd of <cluster> runs on <running>`. Sending the snapshot can take up to 30 minutes on a slow line, then etcd has five to start. Don't interrupt it.
   - **`nothing was restored` or `nothing changed`:** etcd has no snapshot yet, and yours is untried. If it names the file, or says that the path is empty, set `snapshot` again ([checking the snapshot](#check-the-snapshot)), and in a new shell `TALOSCONFIG` too (top of step 1): the later steps need it. Then run it again. If it says to wait, that `<running>` `does not answer`, that `nothing shows whether` it has an etcd, or something about its time or clock, wait a few minutes and run it again. If it still says so, or for anything else, stop, and don't wipe again.
   - **`etcd refused the snapshot`:** `<running>` waits again. Don't wipe again. Keep the node and every copy of the snapshot, and run this step once more with the same file, since a fault of the node ends like this too. If it is refused again, run it with another snapshot if you have one. **With none left to try, stop.** The command had checked the file, so the fault is probably the node's: keep the node and every copy, since there are no steps for this yet.
   - **`The outcome is unknown`:** don't restore again, and don't wipe. Repeat only the commands it prints, which change nothing. Go on once `service etcd` says `Running` and `OK`. If it doesn't, stop, and keep the node and every copy of the snapshot.

2. **Get new credentials, then ask the API** for up to five minutes. After you removed a dead host, each `kubectl` command can hang for 10 seconds per dead host until step 5 is done:

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   ```

   - **Stop if `cluster kubeconfig` prints an error:** `kubectl` then reaches no cluster.

   ```sh
   kubectl get --raw /readyz
   ```

   - Expected: `ok`.
   - **Still no answer after five minutes:** stop here. Don't wipe again, recover again or run `cluster sync`. To see whether the way to the API is at fault, use only the checks under [Healthy](../../troubleshooting/api-unreachable.md#healthy): they change nothing. Leave the rest of that page: there are no steps for this yet.

## 5. Make the lost control planes again

Skip this if none was lost and you did not drop one. `--verbose` shows OpenTofu's whole plan, then a short list and the question:

```sh
autark8s cluster sync <cluster> --verbose
```

OpenTofu may first say that something of the lost ones `has been deleted`: that is the loss. **Answer yes only when all of this is true of the plan that follows.** Otherwise answer no and stop here: keep `<running>` as it is and the snapshot. There are no steps for another plan yet.

- Each lost control plane gets a new VM (`libvirt_domain`) and a new system disk (`libvirt_volume.system_controlplane`).
- Every line that starts with `#` and names a `libvirt_domain` or `libvirt_volume` says `will be created`, and names a lost control plane.
- `talos_cluster.this` is neither created nor replaced.
- Nothing is destroyed or replaced but `terraform_data.config_iso` of the lost ones.

Expected too: `terraform_data.vms` updated in place.

**After [removing a host that is gone for good](../remove-a-host-that-is-gone-for-good.md)** this fits too: a VM and disks created for a worker you moved, the network and Talos ISO created on a host new to the cluster, a change of the API's DNS records, and the `talos_machine` of a worker you dropped destroyed. A control plane you dropped gets no VM and no disk, and its `talos_machine` is destroyed.

If you dropped a control plane, or `kubernetes_version` is not what the last sync applied, the plan also updates each `talos_machine` in place and replaces each node's `terraform_data.config_iso`; that is expected: its config ISO is written again, and no VM restarts.

If a Kubernetes upgrade was not finished, sync can refuse this plan, since it asks the control plane that runs: set `kubernetes_version` to the version the refusal says to set for a lost node, commit it, sync again, and once the cluster is back set it forward and sync, which finishes the upgrade.

**If you dropped every lost control plane (leaving one control plane) and `kubernetes_version` is a minor ahead (not tested):** `sync` sees quorum on that one control plane, lists the plan and runs the upgrade's dry run before the question. The dry run fails while Kubernetes still lists a dropped node. `sync` then names the node and prints `kubectl delete node <name>`, the same command as in step 6; running it here has not been tested, so stop unless you decide to follow that advice.

## 6. Check that the cluster is back

**If etcd had no data or couldn't start,** the snapshot is older than what the nodes last saw. First follow steps 3 to 5 of [starting etcd from a snapshot](../../procedures/start-etcd-from-a-snapshot.md) in this shell, then reconcile the apps:

```sh
flux reconcile kustomization apps
```

- Expected: an applied revision.

If you dropped control planes or workers with a dead host, first delete the node of each:

```sh
kubectl delete node <dropped>
```

- Expected: `node "<dropped>" deleted`.

1. **Ask etcd and the nodes,** and again for up to 10 minutes. `<ips>` is the address of every control plane, with commas between them:

   ```sh
   talosctl -n <ip> etcd members
   talosctl -n <ips> etcd status
   kubectl get nodes
   kubectl -n flux-system get kustomizations
   ```

   - Expected: each control plane is a member with `LEARNER` `false`, and answers with the same ID under `LEADER` and nothing under `ERRORS`. Every node is `Ready` and every Kustomization `True`. An app whose volume was on a dead host stays down, or starts empty, until you restore it, and its Kustomization may stay `False`. In the first minutes a Kustomization can still show `True` from before the loss, so look again before you call it done.

2. **Check that a new pod starts on each worker.** If you just followed steps 3 to 5 of [starting etcd from a snapshot](../../procedures/start-etcd-from-a-snapshot.md), go to item 3. Otherwise, in this shell, do only step 4 of that page, then come back to item 3.

3. **Compare the cluster with the project.** If it asks, answer no.

   ```sh
   autark8s cluster sync <cluster>
   ```

   - Expected: `<cluster> matches its topology: nothing changed`, or only changes that have nothing to do with the loss. Where the nodes run an older version than `kubernetes_version`, this sync offers the [Kubernetes upgrade](../../procedures/upgrade-kubernetes.md), asking `upgrade <cluster> to Kubernetes <version>?` or adding `and then make these changes`: answer `no` to either question (it ends with `nothing changed: <cluster> still runs Kubernetes <old>`). If the list has no other step, or only changes that have nothing to do with the loss, the restore is done: take the new snapshot below, then upgrade. Otherwise stop.
   - **A line `BOOTSTRAP the cluster, with a new etcd`:** never answer yes, it would start an empty etcd. There are no steps for this yet.

**The restore is done.** Inspect your apps, and make again what was lost. Then [take a new snapshot](../../procedures/take-an-etcd-snapshot.md), and only after that delete the old one and its copies, a plain one too, and etcd's file if you saved it in step 1.
