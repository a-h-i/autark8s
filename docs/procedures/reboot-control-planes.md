# Rebooting a cluster's control planes

Reboots each control plane of a cluster in turn, so that a setting Talos reads only when a service starts takes effect. etcd's settings are such a setting: Talos doesn't restart etcd when its config changes, and an apply never reboots a node.

- **Needs:**
  - the cluster running, with every control plane Ready;
  - etcd healthy on every control plane;
  - the new machine config applied with `autark8s cluster sync <cluster>`.
- **Leaves:** every control plane rebooted on its applied config, Ready, and etcd healthy with every member.

While a control plane reboots, etcd has one member fewer.

- With one control plane, the cluster has no Kubernetes API until it is back. Running pods keep running.
- With two, etcd loses its quorum, and the API stops too.
- With three or more, the API stays up.

Reboot one control plane at a time, and start the next only once etcd is healthy again.

1. **Find the control planes and check etcd:**

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
   kubectl get nodes -l node-role.kubernetes.io/control-plane -o wide
   talosctl -n <ip>,<ip> etcd status
   ```

   - Each control plane's address is in the `INTERNAL-IP` column.
   - Expected: one line per control plane, the same `RAFT INDEX` give or take a few, and no `ERRORS`.
   - Stop if a member is missing or reports an error. Rebooting another member then can stop etcd. A control plane whose VM is lost: [replace it](../runbooks/replace-a-control-plane-while-etcd-has-quorum.md) first.

2. **Take a snapshot** of etcd before the first reboot. It holds every Secret: keep it where only you read it, and remove it when it is no longer needed.

   ```sh
   talosctl -n <ip> etcd snapshot "$XDG_RUNTIME_DIR/autark8s/<cluster>/etcd.snapshot"
   ```

   - Expected: the snapshot saved, with its size and key count.
   - To restore from it: [restore-etcd-after-quorum-is-lost.md](../runbooks/restore-etcd-after-quorum-is-lost.md).

3. **Reboot one control plane:**

   ```sh
   talosctl -n <ip> reboot
   ```

   - `talosctl` waits until the node has booted again and prints its progress.
   - Add `--drain` when the control plane runs pods that can move to another node.
   - Without `--drain`, its pods stop during the reboot and start again on the same node.

4. **Wait for it, and for etcd:**

   ```sh
   kubectl wait node/<node> --for=condition=Ready --timeout=10m
   talosctl -n <ip> service etcd
   talosctl -n <ip>,<ip> etcd status
   ```

   - Expected: the node `Ready`; etcd's `STATE` `Running` with `HEALTH` `OK`; every member listed again, with no `ERRORS`.
   - When etcd doesn't come back: `talosctl -n <ip> logs etcd`.

5. **Repeat steps 3 and 4** for each other control plane.

It worked when every control plane's uptime, in seconds, from `talosctl -n <ip>,<ip> read /proc/uptime`, is shorter than the time since you started, and step 1's checks pass again.
