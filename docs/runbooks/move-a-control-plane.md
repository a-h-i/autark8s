# Moving a control plane to another host

- **The goal:** a cluster with one control plane or three has one of them on another host, and the old VM is gone.
- **Triggered by:** the control plane's host is being retired, or its drives are too slow for etcd.

The API follows the control planes by itself ([api-proxy.md](../../design/networking/api-proxy.md)): the API name has one address per host that runs a control plane of the cluster, and the proxy on each of those hosts passes a connection to a healthy control plane. So adding `<new>` adds its host, and removing `<old>` removes the old one.

`<cluster>` is the cluster, `<old>` and `<new>` the two control planes, `<old-host>` and `<new-host>` their hosts, and `<n>` the number of control planes the cluster has, 1 or 3. Run every command from the project's root, in one shell. The commands are the same for one and for three: the numbers and the hosts that change are named where they differ.

**The move rolls:** a new control plane joins, then the old one leaves. A cluster with one control plane runs two for the length of the move. Losing either then stops etcd, but the data stays on a live member; removing the old one first takes the API down for certain and leaves the state in one snapshot file. A cluster with three control planes keeps its quorum throughout ([how many to run](../project/topology.md#node_poolspool)).

A cluster that cannot run a second control plane at all takes a snapshot, removes the old control plane and follows [the recovery](../troubleshooting/control-plane-failed.md). That has not been run.

**Do it in one sitting.** From step 2 to step 3 etcd has `<n>` + 1 members.

- **With one control plane,** it has two, and losing either stops it. Don't reboot or update either host meanwhile.
- **With three,** it has four and keeps its quorum when it loses one. Losing a second stops it: don't reboot, update or stop any control plane's host meanwhile. The run kept three voting members answering from before step 2 to the end.

## 1. Before

- The new host is installed, set up and on the cluster's vSwitch ([add-a-host-to-a-cluster.md](add-a-host-to-a-cluster.md), steps 1, 2, 4, 5 and 6; its step 6 builds the cluster's bridge from the topology, so step 2.2 below does that part). It needn't run a node of the cluster or be in its `hosts`: step 2 adds it, with the new control plane as its first node. That was run with three control planes; with one, the run used a host that already ran the cluster's worker.
- The new host has room for the new control plane beside what it runs. The `host-capacity` check in step 2 names what is over, in memory or in the volume group.
- Check the cluster. **On macOS,** after the block, also run `export XDG_RUNTIME_DIR="${TALOSCONFIG%/autark8s/*}"`: step 2 saves a snapshot under the CLI's runtime folder, which `XDG_RUNTIME_DIR` may not point at.

  ```sh
  export KUBECONFIG=/dev/null
  eval "$(autark8s cluster kubeconfig <cluster>)"
  export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
  talosctl -n <old ip> etcd members
  kubectl -n flux-system get kustomizations
  kubectl get pods -A -o wide --field-selector spec.nodeName=<old>
  ```

  - **If `cluster kubeconfig` or `cluster talosconfig` prints an error, stop.** `KUBECONFIG=/dev/null` makes every `kubectl` fail after a failed `cluster kubeconfig`, instead of reaching another cluster.
  - Expected: `<n>` etcd members, every one with `LEARNER` `false`, every Kustomization `True`, and on `<old>` only control plane pods, DaemonSet pods and pods that can run elsewhere.

- **Keep this shell until step 4 is done.** While `<old>` is in the topology, and after step 3, `autark8s cluster kubeconfig` and `autark8s cluster talosconfig` wait for it and fail.
- `talosctl` reaches the nodes through the API name, not by their addresses: leave the talosconfig's endpoints alone and name the node with `-n`.

## 2. The new control plane joins

1. `topology/clusters/<cluster>.yaml`: `hosts` gains `<new-host>` unless it lists it already, and the control plane pool gains `<new>`, with `host: <new-host>` and an unused `ip_last_octet`. Then:

   ```sh
   autark8s cluster sync <cluster> --files-only
   autark8s check --only topology-schema --only host-capacity
   ```

   - Expected: both checks pass. Commit.

2. **The API proxy,** before the API name points at `<new-host>`:
   - `autark8s host configure <new-host>` shows what it would change, then asks `configure <new-host>?`. Read it. When it is what this step expects, answer yes; otherwise answer no and stop.
     - Expected: HAProxy installed and running, with `<new>` as its server and every other host that runs a control plane of the cluster as a backup. Until `<new>` exists, its connections go to a backup.
   - `autark8s host configure <host> --apply` for `<old-host>` and for each other host that runs a control plane of the cluster.
     - Expected: `<new-host>` added as a backup, and nothing else.
3. `autark8s cluster sync <cluster>` shows the DNS changes and the plan, then asks whether to make them. Read them. When they are what this step expects, answer yes; otherwise answer no and stop.
   - Expected in the DNS: the API name gains `<new-host>`'s address.
   - Expected in the plan: `<new>`'s domain, volumes, config ISO and Talos machine added, and when `<new-host>` runs no other node of the cluster its network and Talos ISO too; every node's machine config changed in place (the plan hides it: it is a sensitive value); `talos_cluster` changed in place (its `control_plane_nodes` gains `<new>`), and `terraform_data.vms`.
   - **Don't apply** if `talos_cluster` is replaced, or is tainted so that the plan must replace it: a create aimed at an empty control plane would bootstrap a second etcd.
   - The apply configures `<new>` while its VM is still booting. When it fails with `connection refused` to `<new ip>:50000`, the VM and its disks are made, and the Talos machine is left. Wait a minute and run `autark8s cluster sync <cluster>` again. It shows what is left and asks: answer yes when that is only what remains of the list above; otherwise answer no and stop. **Don't apply** if `talos_cluster` is created or replaced.
4. Check that it joined. `<new>` is a learner for a minute or two: repeat the first command until `LEARNER` is `false` for every member and `kubectl get node <new>` answers.

   ```sh
   talosctl -n <old ip> etcd members
   talosctl -n <every control plane's ip> etcd status
   kubectl wait node/<new> --for=condition=Ready --timeout=5m
   talosctl -n <every node ip> get statichosts
   curl -sk --resolve <api name>:6443:<new-host address> https://<api name>:6443/version -w '%{http_code}\n'
   ```

   - Expected: `<n>` + 1 members, `LEARNER` `false` for all, and raft indexes that differ by no more than a few (the cluster writes between the reads).
   - Expected: `<new>` is `Ready`; its API server, controller manager and scheduler pods are `Ready` a few minutes later.
   - Expected: each node lists every control plane's address for the API name, and `curl` gets an answer, with status 401.

5. **Take a snapshot:**

   ```sh
   talosctl -n <any control plane's ip> etcd snapshot "$XDG_RUNTIME_DIR/autark8s/<cluster>/etcd-before-move.snapshot"
   ```

   - It holds the cluster's Secrets, so it stays under `$XDG_RUNTIME_DIR`.
   - A restore from it has not been run, so [restoring etcd](restore-etcd-after-quorum-is-lost.md) doesn't use it: that page was run on a cluster with one control plane and its own snapshot.

## 3. The old control plane leaves

The point of no return.

1. `talosctl -n <old ip> reset --wait=false`
   - It drains the node, leaves etcd, wipes the disk and shuts the VM off.
   - Expected: `talosctl -n <new ip> etcd members` shows `<n>` members, and `ssh root@<old-host> virsh domstate <old>` says `shut off`. This takes about 80 seconds.
   - Meanwhile `<old-host>`'s proxy has no healthy server of its own, and passes connections to another host's. With three control planes the API answered at every check after the reset.
2. `kubectl delete node <old>`
3. **Don't start the VM again,** and answer no if a `cluster sync` before step 4 asks to make changes: its plan sets the VM running again (`running = false -> true`), and its config ISO is still attached.

## 4. The old VM leaves the topology

1. `topology/clusters/<cluster>.yaml`: `<old>` goes. `hosts` stays as it is. Then:

   ```sh
   autark8s cluster sync <cluster> --files-only
   autark8s check --only topology-schema --only host-capacity
   ```

   - Expected: both checks pass. Commit.

2. `autark8s cluster sync <cluster>` shows the DNS changes and the plan, then asks whether to make them. Read them. When they are what this step expects, answer yes; otherwise answer no and stop.
   - Expected in the DNS: `<old-host>`'s address leaves the API name, unless the host runs another control plane of the cluster.
   - Expected in the plan: `<old>`'s domain, volumes, config ISO and Talos machine destroyed, and the host's network and Talos ISO too when it runs no other VM of the cluster; `talos_cluster` changed in place (its `control_plane_nodes` loses `<old>`, and its `node` changes to the first remaining control plane's address when `<old>` was the first).
   - Expected before it asks: it lists `<old>`'s system disk among the volumes the plan deletes, and names `<old>` as a control plane whose etcd member the disk holds. Step 3 already took that member out of etcd.
   - **Don't apply** if it names any other control plane, or if `talos_cluster` is replaced.
   - The disk leaves with this sync alone: afterwards `virsh list --all` and `lvs` on `<old-host>` show nothing of `<old>`.
3. Wait for the API name's TTL. Then the proxies:
   - `autark8s host configure <old-host> --apply`.
     - Expected: HAProxy stopped, its config and the SELinux port labels removed, when no other cluster has a control plane on the host. The package stays installed.
   - `autark8s host configure <host> --apply` for `<new-host>` and for each other host that runs a control plane of the cluster.
     - Expected: `<old-host>` leaves its backups.
4. Check:

   ```sh
   autark8s cluster sync <cluster>
   kubectl get nodes
   kubectl -n flux-system get kustomizations
   autark8s cluster tofu <cluster> -- output dns_records
   ```

   - Expected: sync ends with `<cluster> matches its topology: nothing changed` (if it asks to make changes instead, answer no); every node is `Ready`; every Kustomization is `True`; `dns_records` lists the hosts that run a control plane of the cluster, `<new-host>` among them and `<old-host>` not.

## 5. After

- Some hours later, count etcd's warnings:

  ```sh
  talosctl -n <new ip> logs etcd | grep -c 'slow fdatasync'
  talosctl -n <new ip> logs etcd | grep -c 'took too long'
  ```

  - Warnings during the join are expected. A steady stream after it means the drives are too slow for etcd, and the control plane moves again the same way.

- Remove the snapshot of step 2.
- With three control planes, etcd has three voting members again: `talosctl -n <ip> etcd members`.
- When the API doesn't answer: [the API is unreachable](../troubleshooting/api-unreachable.md).
