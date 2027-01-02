# Taking an etcd snapshot

Saves etcd's whole state, which is the cluster's, in one encrypted file. The CLI also saves one here before each [Kubernetes upgrade](upgrade-kubernetes.md). For regular backups, [set a schedule](schedule-etcd-snapshots.md).

- **Needs:** a cluster whose etcd has a leader. If yours has none or doesn't answer, see [a control plane has failed](../troubleshooting/control-plane-failed.md).
- **Leaves:** `<cluster>-<time>.snap.zst.age`, which every admin's age key in `autark8s.yaml` opens (even if the cluster sets `etcd.backups.recipients`, which `take` ignores), in a private place of your own.

Take one before anything that can lose etcd's data, such as a reboot or an upgrade of a control plane, and after a change you can't make again. Run every command from the project's root.

1. **Take the snapshot:**

   ```sh
   autark8s cluster snapshot take <cluster>
   ```

   - Expected: which control plane it is from, then the file's path.
   - **If it prints an error, you have no snapshot:** don't start the work you wanted it for. If etcd has no leader, stop here. Otherwise fix the error and run the same command again.

2. **Check that this project can restore it.** `<file>` is that path:

   ```sh
   autark8s cluster snapshot verify <cluster> '<file>'
   ```

   - Expected: the snapshot is whole, and a Secret in it opens with the cluster's key.
   - **If it prints an error,** don't count on this snapshot, and don't start the work you wanted it for. See [what the error means](../troubleshooting/control-plane-failed.md#3-do-you-have-a-snapshot).

3. **Move the file to a private place of your own,** off this machine and the cluster's hosts, and keep its name: only that says when it was taken. Git ignores it in the project. Delete it when it has served.

A restore also needs `talos/<cluster>/secrets.sops.yaml` from the project, and an age key that opens both files.

If a runbook sent you here, go back to it for its next step.
