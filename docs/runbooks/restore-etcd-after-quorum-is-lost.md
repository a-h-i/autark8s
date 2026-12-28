# Restoring etcd after quorum is lost

- **The goal:** the cluster's only control plane runs again, with the state of its last snapshot.
- **Triggered by:** the cluster's only control plane still runs, its etcd (the cluster's state store) data is lost or broken, and you have a snapshot. Not sure? [A control plane has failed](../troubleshooting/control-plane-failed.md).
- **Don't** wipe while a check in step 1 fails: keep the node and the snapshot as they are.
- **You lose** every change made after the snapshot, such as an app's update or a rotated Secret.
- **Time:** about 5 minutes on a small cluster.

**Only for** a cluster with one control plane, and a snapshot of that control plane. A move's `etcd-before-move.snapshot` isn't one to use: a restore from it isn't tested.

**If you don't see what a step says, stop:** change nothing, ask for help in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), and never attach a snapshot or a secret there.

## 1. Check that a wipe is right

Nothing changes in this step. `<ip>` is the control plane's address, `10.32.<id>.<ip_last_octet>`, from `topology/clusters/<cluster>.yaml`.

1. **Get the credentials,** in the project's root. Use this shell to the end.

   ```sh
   export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
   ```

   - Expected: no error.

2. **Find out why etcd doesn't run:**

   ```sh
   talosctl -n <ip> service etcd
   talosctl -n <ip> get etcdmembershipstatus
   talosctl -n <ip> logs etcd
   ```

   - Expected: a cause in etcd's own data, or [etcd has no data](../troubleshooting/control-plane-failed.md#etcd-has-no-data) and waits for it: `PHASE` `joining`, or on Talos 1.14 `STATE` `Preparing` and an error from the second command.
   - **If the cause is outside its data,** such as a full disk or a network it can't reach, fix that instead.
   - **If it says `Running` with `HEALTH` `OK`,** etcd is fine: see [a cluster's API doesn't answer](../troubleshooting/api-unreachable.md).

3. **Find the snapshot:**

   ```sh
   snapshot=
   if folder="$(autark8s cluster runtime-folder <cluster>)"; then
     snapshot="$folder/etcd.snapshot"
     test -f "$snapshot" && test -r "$snapshot" && test -s "$snapshot" && ls -l "$snapshot" || echo "STOP: no snapshot, don't wipe"
   else
     echo "STOP: no runtime folder, don't wipe"
   fi
   ```

   - Expected: the file listed.
   - **On `STOP: no runtime folder`,** don't wipe and copy nothing: fix the error printed above it, then run the block again.
   - **On `STOP: no snapshot`,** copy one kept elsewhere to `"$snapshot"` with `cp`, and check again. If there is none, don't wipe: the disk may hold the only copy.

## 2. Wipe etcd's data

**This can't be undone.** Go on only if all of this is true:

- etcd isn't healthy, and the cause is in its data.
- You can say which cluster the snapshot is from and when it was taken. The date `ls` shows can be a copy's.
- You know that the snapshot command finished without an error, and that any copy is complete. Nothing here checks that: a file cut short is listed too.

If step 1.2 said that etcd has no data, there is nothing to wipe: go to step 3.

`EPHEMERAL` is Talos's writable state partition, which holds etcd's data.

```sh
talosctl -n <ip> reset --graceful=false --reboot --system-labels-to-wipe=EPHEMERAL
```

- Expected: the command ends after about a minute. The node reboots, and keeps its config.

## 3. Check that etcd waits

1. **Wait for etcd,** a few minutes at most. Repeat:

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

2. **Look at the plan, and answer no when it asks:**

   ```sh
   autark8s cluster sync <cluster>
   ```

   - Expected: no line that creates or replaces `talos_cluster`: that would start an empty etcd. Other changes can wait until after step 5.

## 4. Start etcd from the snapshot

Don't run `autark8s cluster bootstrap`: it is for a new cluster. In this shell, follow all of [starting etcd from a snapshot](../procedures/start-etcd-from-a-snapshot.md), then come back for step 5.

## 5. Check that the cluster is back

1. **Reconcile the apps:**

   ```sh
   flux reconcile kustomization apps
   ```

   - Expected: an applied revision.

2. **Compare the cluster with the project.** If it asks, answer no.

   ```sh
   autark8s cluster sync <cluster>
   ```

   - Expected: `<cluster> matches its topology: nothing changed` (or only the other changes step 3.2 already showed).

**The restore is done.** Make again what changed after the snapshot, and delete the snapshot when you no longer need it.
