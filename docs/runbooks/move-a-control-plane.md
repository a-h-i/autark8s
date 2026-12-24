# Moving a control plane to another host

- **The goal:** a cluster with one control plane or three has one of them on another host, and the old VM is gone.
- **Triggered by:** the control plane's host is being retired, or its drives are too slow for etcd. If a control plane has already failed, this isn't your page: see [a control plane has failed](../troubleshooting/control-plane-failed.md).
- **Don't** reboot, update or stop a control plane or its host during the move: leave that until the move is done.
- **You lose** nothing. The new control plane joins before the old one leaves.
- **Time:** about 20 minutes with one control plane and 30 with three, on a small cluster. Do it in one sitting.

## 1. Check that you can start

Nothing changes in this step.

1. **The new host is ready.** It is installed, set up and on the cluster's vSwitch: steps 1, 2, 4, 5 and 6 of [adding a host to a cluster](add-a-host-to-a-cluster.md).
   - It needn't run a node of the cluster or be in its `hosts`: step 2 adds it. Its bridge for the cluster, from step 6 of that page, is then made in step 2.2 here.
   - A new host whose first node is the new control plane has been done with three control planes, not with one.

2. **The new host has room** for one more control plane beside what it runs. A check in step 2 names what is missing.
   - **If the cluster can't run one more control plane at all,** stop. The way left is to take a snapshot, remove the old control plane and follow [the recovery](../troubleshooting/control-plane-failed.md). That takes the API down and leaves the cluster's state in that one file, and nobody has run it.

3. **Collect the values.** They are in `topology/clusters/<cluster>.yaml`, the nodes in the pool with `role: controlplane`:
   - `<old>` is the control plane that moves, and `<old-host>` its `host`.
   - `<new>` is a name no node of the cluster has, and `<new-host>` the host it goes to.
   - `<old ip>` and `<new ip>` are `10.32.<id>.<ip_last_octet>`, with the cluster's `id`. For `<new>`, choose an `ip_last_octet` from 10 to 254 that no node of the cluster has.
   - `<n>` is the number of control planes the cluster has now, 1 or 3.
   - `<api name>` is the cluster's `api_hostname`.
   - `<new-host address>` is the `address` in `topology/hosts/<new-host>.yaml`.

4. **Set up one shell,** in the project's root, and use it for every command:

   ```sh
   export KUBECONFIG=/dev/null
   eval "$(autark8s cluster kubeconfig <cluster>)"
   export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
   ```

   - **If `cluster kubeconfig` or `cluster talosconfig` prints an error, stop** and see [the API is unreachable](../troubleshooting/api-unreachable.md). The first line makes every `kubectl` fail then, instead of reaching another cluster.
   - **On macOS,** also run `export XDG_RUNTIME_DIR="${TALOSCONFIG%/autark8s/*}"`. Step 2 saves a snapshot there.
   - **Keep this shell until step 4 is done.** After step 3 and while `<old>` is in the topology, `cluster kubeconfig` and `cluster talosconfig` wait for it and fail.
   - **Name a node with `-n`,** and leave the talosconfig's endpoints alone: `talosctl` reaches the nodes through the API name, not by their addresses.

5. **Check the cluster:**

   ```sh
   talosctl -n <old ip> etcd members
   kubectl -n flux-system get kustomizations
   kubectl get pods -A -o wide --field-selector spec.nodeName=<old>
   ```

   - **Expected:** `<n>` etcd members, every one with `LEARNER` `false`, and every Kustomization `True`.
   - **Expected on `<old>`:** only control plane pods, DaemonSet pods and pods that can run elsewhere. A pod whose volume is on `<old>` can't.
   - **If anything differs,** don't start the move. Put it right first, or [ask for help](#ask-for-help).

## 2. Add the new control plane

**From here to the end of step 3, etcd has one member more** ([etcd and quorum](../concepts/etcd-and-quorum.md)):

- **With one control plane,** it has two, and losing either stops etcd. The data stays on the one that lives. Don't reboot or update either host.
- **With three,** it has four and can lose one. Losing a second stops it: don't reboot, update or stop any control plane's host.

1. **Add it to the topology.** In `topology/clusters/<cluster>.yaml`, add `<new-host>` to `hosts` unless it is there. Add `<new>` to the control plane pool, with `host: <new-host>`, its `ip_last_octet` and the other fields `<old>` has. Keep `<old>`.

   ```sh
   autark8s cluster sync <cluster> --files-only
   autark8s check --only topology-schema --only host-capacity
   ```

   - **Expected:** both checks pass. Commit.
   - **If `host-capacity` fails,** it names what `<new-host>` lacks, in memory or in the volume group.

2. **Set up the API proxy on the new host,** before the API name points at it. The proxy passes connections to a healthy control plane.

   The command shows what it would change, then asks `configure <new-host>?`. Answer yes when it is this, otherwise answer no, stop and [ask for help](#ask-for-help):

   - HAProxy is installed and running.
   - `<new>` is its server, and every other host that runs a control plane of the cluster is a backup. Until `<new>` exists, connections go to a backup.

   ```sh
   autark8s host configure <new-host>
   ```

3. **Tell the other proxies.** Run this for `<old-host>`, then for each other host that runs a control plane of the cluster. It doesn't ask:

   ```sh
   autark8s host configure <host> --apply
   ```

   - **Expected:** `<new-host>` is added as a backup, and nothing else.

4. **Make the new control plane.** The command shows the DNS changes and the plan, then asks whether to make them.

   **Don't apply** if `talos_cluster` is replaced, or is tainted so that the plan must replace it: that could start a second etcd. Answer no and [ask for help](#ask-for-help).

   Answer yes when the rest is this, otherwise answer no, stop and [ask for help](#ask-for-help):

   - In the DNS, the API name gains `<new-host>`'s address.
   - `<new>`'s domain (its VM), volumes, config ISO and Talos machine are added. When `<new-host>` runs no other node of the cluster, so are its network and Talos ISO.
   - Every node's machine config is changed in place. The plan hides what changes, because it is a sensitive value.
   - `talos_cluster` is changed in place: its `control_plane_nodes` gains `<new>`. So is `terraform_data.vms`.

   ```sh
   autark8s cluster sync <cluster>
   ```

   - **If it fails with `connection refused` to `<new ip>:50000`,** `<new>` was still booting. Its VM and disks are made, and its Talos machine is left. Wait a minute and run the command again. Answer yes when it shows only what remains of the list above, otherwise answer no, stop and [ask for help](#ask-for-help). **Don't apply** if `talos_cluster` is created or replaced.
   - **If it fails with anything else,** stop here and [ask for help](#ask-for-help).

5. **Wait until it has joined.** For a minute or two `<new>` is a learner, a member that copies the data and has no vote yet. Repeat this until every member has `LEARNER` `false` and `<new>` is listed as a node:

   ```sh
   talosctl -n <old ip> etcd members
   kubectl get node <new>
   ```

   - **Expected:** `<n>` + 1 members.

6. **Check it.** For "every", write the addresses in one list with commas between them:

   ```sh
   talosctl -n <every control plane's ip> etcd status
   kubectl wait node/<new> --for=condition=Ready --timeout=5m
   talosctl -n <every node ip> get statichosts
   curl -sk --resolve <api name>:6443:<new-host address> https://<api name>:6443/version -w '%{http_code}\n'
   ```

   - **Expected from `etcd status`:** a line for each control plane. `RAFT INDEX` differs by no more than a few, because the cluster writes between the reads.
   - **Expected from `kubectl wait`:** `<new>` is `Ready`. Its API server, controller manager and scheduler pods are `Ready` a few minutes later.
   - **Expected from `statichosts`:** each node lists every control plane's address for the API name.
   - **Expected from `curl`:** status 401. The proxy works, and the API refuses a request with no credentials.
   - **If one stays different,** don't go on to step 3. Keep both hosts running, and [ask for help](#ask-for-help).

7. **Take a snapshot,** a copy of etcd's data in one file:

   ```sh
   talosctl -n <any control plane's ip> etcd snapshot "$XDG_RUNTIME_DIR/autark8s/<cluster>/etcd-before-move.snapshot"
   ```

   - **It holds the cluster's Secrets,** so leave it under `$XDG_RUNTIME_DIR`.
   - **A restore from it has not been run,** and [restoring etcd](restore-etcd-from-a-snapshot.md) doesn't use it: that page is for a cluster with one control plane and its own snapshot.

## 3. Take the old control plane out

**This can't be undone.** Go on only when all of this is true:

- etcd has `<n>` + 1 members, all with `LEARNER` `false`.
- Every check of step 2.6 is as expected.
- The snapshot is saved.
- `<old ip>` is the address that `etcd members` showed for `<old>`.

1. **Reset it.** This drains the node, takes it out of etcd, wipes its disk and shuts its VM off:

   ```sh
   talosctl -n <old ip> reset --wait=false
   ```

   It takes about 80 seconds. Then check:

   ```sh
   talosctl -n <new ip> etcd members
   ssh root@<old-host> virsh domstate <old>
   ```

   - **Expected:** `<n>` members, and the VM is `shut off`.
   - **Meanwhile** `<old-host>`'s proxy passes connections to another host's. With three control planes, the API answered at every check.
   - **If it stays different,** don't go on, and [ask for help](#ask-for-help).

2. **Remove its node from Kubernetes:**

   ```sh
   kubectl delete node <old>
   ```

3. **Don't start the VM again:** go straight on to step 4. If a `cluster sync` asks to make changes before you have changed the topology there, answer no. Its plan starts the VM (`running = false -> true`), and its config ISO is still attached.

## 4. Remove the old VM

1. **Take it out of the topology.** In `topology/clusters/<cluster>.yaml`, remove `<old>`. Leave `hosts` as it is.

   ```sh
   autark8s cluster sync <cluster> --files-only
   autark8s check --only topology-schema --only host-capacity
   ```

   - **Expected:** both checks pass. Commit.

2. **Delete the VM and its disk.** The command lists the volumes it deletes, shows the DNS changes and the plan, then asks whether to make them.

   **Don't apply** if it names any control plane but `<old>` as one whose etcd member is lost, or if `talos_cluster` is replaced. Answer no and [ask for help](#ask-for-help).

   Answer yes when the rest is this, otherwise answer no, stop and [ask for help](#ask-for-help):

   - `<old>`'s system disk is among the volumes it deletes, and `<old>` is named as a control plane whose etcd member the disk holds. Step 3 already took that member out of etcd.
   - In the DNS, `<old-host>`'s address leaves the API name, unless the host runs another control plane of the cluster.
   - `<old>`'s domain, volumes, config ISO and Talos machine are destroyed. When `<old-host>` runs no other VM of the cluster, so are its network and Talos ISO.
   - `talos_cluster` is changed in place: its `control_plane_nodes` loses `<old>`. When `<old>` was the first, its `node` becomes the first remaining control plane's address.

   ```sh
   autark8s cluster sync <cluster>
   ```

   - **Expected after your yes:** `virsh list --all` and `lvs` on `<old-host>` show nothing of `<old>`.

3. **Wait for the API name's TTL,** five minutes. Until then, some clients still connect to `<old-host>`.

4. **Take the proxy off the old host.** It doesn't ask:

   ```sh
   autark8s host configure <old-host> --apply
   ```

   - **Expected:** HAProxy is stopped, and its config and SELinux port labels are removed, when no other cluster has a control plane on the host. The package stays installed.

5. **Tell the other proxies.** Run this for `<new-host>`, then for each other host that runs a control plane of the cluster. It doesn't ask:

   ```sh
   autark8s host configure <host> --apply
   ```

   - **Expected:** `<old-host>` leaves its backups.

## 5. Check that the move is done

1. **The cluster matches the topology.** If this asks to make changes, answer no and [ask for help](#ask-for-help):

   ```sh
   autark8s cluster sync <cluster>
   ```

   - **Expected:** it ends with `<cluster> matches its topology: nothing changed`.

2. **The cluster is healthy:**

   ```sh
   kubectl get nodes
   kubectl -n flux-system get kustomizations
   autark8s cluster tofu <cluster> -- output dns_records
   talosctl -n <new ip> etcd members
   ```

   - **Expected:** every node is `Ready`, and every Kustomization is `True`.
   - **Expected in `dns_records`:** the hosts that run a control plane of the cluster, `<new-host>` among them and `<old-host>` not.
   - **Expected from `etcd members`:** `<n>` members, every one with `LEARNER` `false`.
   - **If the API doesn't answer,** see [the API is unreachable](../troubleshooting/api-unreachable.md).

**The move is done when all of this is as expected.** What is left:

- **Remove the snapshot** of step 2.
- **Before you switch the old host off,** take it out of the cluster's `hosts`, once its last VM of the cluster has moved. A sync connects to every host listed there, and fails when one doesn't answer.
- **Some hours later, count etcd's warnings:**

  ```sh
  talosctl -n <new ip> logs etcd | grep -c 'slow fdatasync'
  talosctl -n <new ip> logs etcd | grep -c 'took too long'
  ```

  - **Expected:** some from the join, and no steady stream after it.
  - **If they keep coming,** the drives are too slow for etcd. Move the control plane again the same way, to a host with faster ones.

## Ask for help

Ask in the repository's [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), with the step you are at, the command and its exact error. Discussions are public: never attach a snapshot, a kubeconfig, a talosconfig or a Secret.

Until you have an answer, change nothing and keep every control plane that runs running.

## Background

- [The API proxy](../../design/networking/api-proxy.md): how the API name follows the control planes to their hosts.
- [How many control planes to run](../project/topology.md#node_poolspool).
