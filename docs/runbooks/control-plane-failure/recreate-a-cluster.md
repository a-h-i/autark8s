# Recreating a cluster

- **The goal:** a cluster whose state is lost runs again from the project, and its workers keep their disks.
- **Triggered by:** a control plane still runs, its etcd, the cluster's state store, has no data or can't start, any others are gone, and no snapshot works. Not sure? [A control plane has failed](../../troubleshooting/control-plane-failed.md).
- **Don't** wipe that control plane while its state may still be somewhere: in a snapshot, or on another control plane's disk. Step 1 looks for it.
- **You lose** for good what only etcd held: the Secrets made in the cluster, the certificates issued in it, and each volume's link to its data. The data stays on the workers' disks.
- **Time:** about 15 minutes on a small cluster.

**If you don't see what a step says, stop there.** Change nothing, and keep every VM, disk and snapshot. Stay logged in: a logout can delete a snapshot in the runtime folder. If you are still in step 1, go back to [a control plane has failed](../../troubleshooting/control-plane-failed.md) and answer its questions again. If they lead you back here, or from step 2 on, there are no steps for your case yet: leave everything as it is.

`<running>` is the control plane that still runs and `<ip>` its address, `10.32.<id>.<ip_last_octet>`, both from `topology/clusters/<cluster>.yaml`. Run every command from the project's root, in one shell.

## 1. Check that nothing else is left

Nothing in the cluster changes in this step.

1. **The cluster's Talos secrets open:**

   ```sh
   export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
   ```

   - Expected: no error.

2. **etcd can't run:**

   ```sh
   talosctl -n <ip> service etcd
   talosctl -n <ip> get etcdmembershipstatus
   ```

   - Expected: [etcd has no data](../../troubleshooting/control-plane-failed.md#etcd-has-no-data), or it [can't start](../../troubleshooting/control-plane-failed.md#etcd-cant-start) for a cause in its data. After a snapshot that etcd refused, `failed to recover etcd from the snapshot` can stand under `ERROR`.

3. **Every other control plane is gone.** Run both on each of the cluster's `hosts`:

   ```sh
   ssh root@<host> virsh list --all
   ```

   ```sh
   ssh root@<host> 'pools=$(virsh pool-list --all --name) || exit 1; for p in $pools; do echo "== $p"; virsh vol-list "$p" || exit 1; done'
   ```

   - Expected: every host answers, and no control plane but `<running>` has a VM or a volume. A Talos ISO is not one. If a host's name doesn't resolve, use the `address` in `topology/hosts/<host>.yaml`.

4. **No snapshot is left to try.** You looked in the folder that `autark8s cluster runtime-folder <cluster>` prints and wherever you or another admin keep copies, and each one you found was refused, in one of two ways:
   - `autark8s cluster snapshot verify` said that it is `not whole`, or that the cluster's key `opens none of its Secrets`. [Any other error](../../troubleshooting/control-plane-failed.md#3-do-you-have-a-snapshot) is no refusal.
   - `autark8s cluster snapshot restore` said `etcd refused the snapshot`, twice for that file: a full disk or another fault of the node ends like this too. On Talos 1.14: `talosctl bootstrap` printed no error, but etcd then didn't run.

   Otherwise:
   - **If one passes `verify` and nobody has tried it,** [restore etcd](restore-etcd-after-quorum-is-lost.md) from it instead: you lose less.
   - **If the recovery command ended any other way,** such as `nothing was restored`, `The outcome is unknown` or an error of `talosctl`, etcd has not refused that snapshot: keep it, and stop.

## 2. Save etcd's file

Only if etcd can't start: its file may be the only copy of the state. Otherwise, or if you saved it before you tried a snapshot, go to step 3.

```sh
folder="$(autark8s cluster runtime-folder <cluster>)" &&
  talosctl -n <ip> cp /var/lib/etcd/member/snap/db "$folder" &&
  ls -l "$folder/db"
```

- Expected: `db`, and its size is not 0.

Copy it to a private place of your own, never the repository: its Secrets are encrypted, but everything else in it can be read.

## 3. Wipe etcd's data

**This can't be undone, and you take this way once.** Go on only if all of this is true:

- Every check in step 1 passed, and if etcd can't start, or couldn't before you tried a snapshot, you have the copy of step 2.
- You accept losing for good what only etcd held, as "You lose" says. If you can't, or don't know, stop.

`EPHEMERAL` is Talos's writable state partition, which holds etcd's data.

```sh
talosctl -n <ip> reset --graceful=false --reboot --system-labels-to-wipe=EPHEMERAL
```

- Expected: the command ends after about a minute. The node reboots, and keeps its config.

Repeat, for a few minutes at most:

```sh
talosctl -n <ip> get machinestatus
```

- Expected: `STAGE` `running`; `READY` stays `false`.

## 4. Start again from the project

In this shell, go on at [Make the VMs again](recover-every-control-plane-without-a-snapshot.md#2-make-the-vms-again) and follow that page to its end. Its `<cp>` is `<running>`. If no VM was lost, skip the sync there and go on at the checks below it.

If a Kubernetes upgrade was not finished, sync can refuse: set `kubernetes_version` to the version the refusal says to set, commit it and sync again. Once the cluster is back, set it forward, commit it and follow [upgrading Kubernetes](../../procedures/upgrade-kubernetes.md).
