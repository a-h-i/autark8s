# Moving a control plane to another host

- **The goal:** a control plane runs on another host, and its old VM and disk are gone.
- **Triggered by:** its host is being retired, or its drives are too slow for etcd. Already failed? [A control plane has failed](../troubleshooting/control-plane-failed.md).
- **Don't** reboot, update or shut down a host or control plane, except where a step does.
- **You lose** the old VM, not the cluster's state.
- **Time:** 20 minutes with one control plane, 30 with three, in one sitting.

**If you don't see what a step says, stop:** answer no, keep every running control plane running, and [ask for help](#ask-for-help). Until the reset in step 3, stopping loses nothing.

## 1. Check that you can start

Nothing changes in this step.

1. **Collect the values** from `topology/`. A node's address is `10.32.<id>.<ip_last_octet>`.

   | Value                             | Is                                                                                   |
   | --------------------------------- | ------------------------------------------------------------------------------------ |
   | `<old>`, `<old ip>`, `<old-host>` | The control plane that moves, its address and its host                               |
   | `<new>`, `<new ip>`, `<new-host>` | The new one: an unused name, an address with an unused `ip_last_octet`, and its host |
   | `<n>`                             | How many control planes the cluster has now, 1 or 3                                  |
   | `<cp ips>`                        | Every control plane's address, `<new ip>` among them, with commas between them       |
   | `<node ips>`                      | The same, and every worker's                                                         |
   | `<api name>`                      | The cluster's `api_hostname`                                                         |
   | `<new-host address>`              | The `address` in `topology/hosts/<new-host>.yaml`                                    |

2. **Get the credentials,** in the project's root. Use this shell to the end.

   ```sh
   export KUBECONFIG=/dev/null TALOSCONFIG=/dev/null
   config="$(autark8s cluster talosconfig <cluster>)" &&
     export TALOSCONFIG="$config" &&
     talosctl -n <old ip> kubeconfig --force --merge=false "${config%/*}/kubeconfig" &&
     export KUBECONFIG="${config%/*}/kubeconfig"
   ```

   - **You should see** no error.

3. **Check etcd and Flux:**

   ```sh
   talosctl -n <old ip> etcd members
   kubectl -n flux-system get kustomizations
   ```

   - **You should see** `<n>` members, each with `LEARNER` `false`, and every Kustomization `True`.

4. **Check what runs on the old control plane:**

   ```sh
   kubectl get pods -A -o wide --field-selector spec.nodeName=<old>
   ```

   - **You should see** only control plane pods, DaemonSet pods, and pods you know keep no data on this node: its disk is wiped.

## 2. Add the new control plane

1. **Add it to the topology.** In `topology/clusters/<cluster>.yaml`, add `<new-host>` to `hosts` if it isn't there, and `<new>` beside `<old>`, with its own host and `ip_last_octet` and `<old>`'s other fields.

   ```sh
   autark8s cluster sync <cluster> --files-only
   autark8s check --only topology-schema --only host-capacity
   ```

   - **You should see** both checks pass. Commit.

2. **Set up the new host's API proxy.** The command shows its changes, then asks. Answer yes only to HAProxy installed, with `<new>` as its server and the other control planes' hosts as backups. A host new to the cluster also gets the cluster's bridge.

   ```sh
   autark8s host configure <new-host>
   ```

3. **Tell the other proxies.** Run this for each host that runs a control plane now, `<old-host>` first:

   ```sh
   autark8s host configure <host> --apply
   ```

   - **You should see** `<new-host>` added as a backup, and nothing else.

4. **Make the VM.** The command shows the DNS changes and the plan, then asks. Answer yes only to this:

   - The API name gains `<new-host address>`.
   - `<new>`'s domain, volumes, config ISO and Talos machine are added. A host new to the cluster also gets its network and Talos ISO.
   - `talos_cluster`, `terraform_data.vms` and every node's machine config change in place. **`talos_cluster` is never created or replaced.**

   ```sh
   autark8s cluster sync <cluster>
   ```

   - **If it fails with `connection refused` to `<new ip>:50000`,** the VM is still booting. Wait a minute and run it again. Answer yes only to the rest of this list.

5. **Wait until it has joined,** ten minutes at most. Repeat:

   ```sh
   talosctl -n <old ip> etcd members
   kubectl get node <new>
   ```

   - **You should see** `<n>` + 1 members, each with `LEARNER` `false`, and the node.
   - **If it doesn't join,** see [nodes on a vSwitch can't reach each other](../troubleshooting/cross-vswitch-connectivity.md).

## 3. Remove the old control plane

1. **Check the new control plane.** Each command has its result under it.

   ```sh
   talosctl -n <old ip> etcd members
   ```

   - `<n>` + 1 members, each with `LEARNER` `false`, and `<old ip>` on the line of `<old>`.

   ```sh
   talosctl -n <cp ips> etcd status
   ```

   - A line for each control plane, no `ERRORS`, and `RAFT INDEX` a few apart at most.

   ```sh
   kubectl wait node/<new> --for=condition=Ready --timeout=5m
   kubectl -n kube-system wait pod/kube-apiserver-<new> pod/kube-controller-manager-<new> pod/kube-scheduler-<new> --for=condition=Ready --timeout=5m
   ```

   - `condition met` for the node and three pods. `NotFound` means not made yet: run it again, for five minutes at most.

   ```sh
   talosctl -n <node ips> get statichosts
   ```

   - Every node lists every control plane's address for `<api name>`.

   ```sh
   curl -sk --resolve <api name>:6443:<new-host address> https://<api name>:6443/version -w '%{http_code}\n'
   ```

   - It ends with `401`.

2. **Take a snapshot.** It holds the cluster's Secrets: leave it where it is. On macOS, first run `export XDG_RUNTIME_DIR="${TALOSCONFIG%/autark8s/*}"`.

   ```sh
   talosctl -n <old ip> etcd snapshot "$XDG_RUNTIME_DIR/autark8s/<cluster>/etcd-before-move.snapshot"
   ```

   - **You should see** that the snapshot was saved.

3. **Reset the old control plane. This can't be undone:** it leaves etcd, its disk is wiped and its VM shuts down. Go on only if you saw every result of 3.1 and 3.2.

   ```sh
   talosctl -n <old ip> reset --wait=false
   ```

4. **Wait until it is gone,** about 80 seconds, ten minutes at most. Repeat:

   ```sh
   talosctl -n <new ip> etcd members
   ssh root@<old-host> virsh domstate <old>
   ```

   - **You should see** `<n>` members without `<old>`, and `shut off`.

5. **Remove its node,** then go straight on: until step 4.1 is done, a `cluster sync` would start the old VM again.

   ```sh
   kubectl delete node <old>
   ```

## 4. Remove the old VM

1. **Take it out of the topology.** Remove `<old>` from `topology/clusters/<cluster>.yaml`. Leave `hosts` as it is.

   ```sh
   autark8s cluster sync <cluster> --files-only
   autark8s check --only topology-schema --only host-capacity
   ```

   - **You should see** both checks pass. Commit.

2. **Delete the VM.** The command shows the volumes it deletes, the DNS changes and the plan, then asks. Answer yes only to this:

   - `<old>`, and no other control plane, is named as one whose etcd member is lost.
   - `<old-host>`'s address leaves the API name, unless another control plane of the cluster runs there.
   - `<old>`'s domain, volumes, config ISO and Talos machine are destroyed. A host with no other VM of the cluster also loses its network and Talos ISO.
   - `talos_cluster` changes in place. **It is never replaced.**

   ```sh
   autark8s cluster sync <cluster>
   ```

3. **Check that it is gone:**

   ```sh
   ssh root@<old-host> virsh list --all
   ssh root@<old-host> lvs
   ```

   - **You should see** nothing of `<old>`.

4. **Wait five minutes,** the TTL of the API name. Then take the proxy off the old host:

   ```sh
   autark8s host configure <old-host> --apply
   ```

   - **You should see** HAProxy stopped and its config removed, unless another cluster has a control plane there.

5. **Tell the other proxies.** Run this for each host that runs a control plane now:

   ```sh
   autark8s host configure <host> --apply
   ```

   - **You should see** `<old-host>` leave the backups.

## 5. Check that the move is done

1. **The cluster matches the topology.** If it asks, answer no.

   ```sh
   autark8s cluster sync <cluster>
   ```

   - **You should see** `<cluster> matches its topology: nothing changed`.

2. **The cluster is healthy:**

   ```sh
   kubectl get nodes
   kubectl -n flux-system get kustomizations
   autark8s cluster tofu <cluster> -- output dns_records
   talosctl -n <new ip> etcd members
   ```

   - **You should see** every node `Ready`, every Kustomization `True`, `<new-host>` and not `<old-host>` in `dns_records`, and `<n>` members.

**The move is done.** Keep the old host running: it is still in the cluster's `hosts`, and a sync fails when a host there doesn't answer. Taking it out has [no steps yet](https://github.com/a-h-i/autark8s/issues/184).

## Some hours later

1. **Check that the new drives are fast enough.** Run this twice, some minutes apart:

   ```sh
   talosctl -n <new ip> logs etcd | grep -c 'slow fdatasync'
   talosctl -n <new ip> logs etcd | grep -c 'took too long'
   ```

   - **You should see** the same counts. If they keep growing, the drives are too slow for etcd: move the control plane again.

2. **Delete the snapshot** of step 3.

## Ask for help

Ask in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), with the step, the command and its exact error. They are public: never attach a snapshot, a kubeconfig, a talosconfig or a Secret.
