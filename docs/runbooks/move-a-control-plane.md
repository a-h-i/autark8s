# Moving a control plane to another host

- **The goal:** a control plane runs on another host, and its old VM and disk are gone.
- **Triggered by:** its host is being retired, or its drives are too slow for etcd. Already failed? [A control plane has failed](../troubleshooting/control-plane-failed.md).
- **Don't** reboot, update or shut down a host or control plane, except where a step does.
- **You lose** the old VM, not the cluster's state. The API should stay up: retry a request that fails around the reset.
- **Time:** 20 minutes with one control plane, 30 with three, in one sitting, plus the time to overwrite the old disk: about 35 minutes for 300 GiB on a hard disk.

**Only for** a control plane that is the cluster's only one on its host, and a new host that runs none of its control planes. The project's DNS must be managed: `dns.infra.provider` is set in `autark8s.yaml`. No [Kubernetes upgrade](../procedures/upgrade-kubernetes.md) may be open: every node runs the file's `kubernetes_version`. Sync counts a control plane that moves as lost: it [starts no upgrade beside it](../../design/kubernetes-upgrades.md#what-sync-does-with-a-version), and across a minor it refuses the plan.

**The two hosts must be connected,** as the cluster has VMs on both during the move:

- **A cluster named in a file under `topology/vswitches/`:** add `<new-host>` to its `hosts`, and connect it: [step 3 of putting a cluster on a vSwitch](../procedures/put-a-cluster-on-a-vswitch.md#3-the-hosts).
- **A cluster in no vSwitch file** runs on one host. [Put the running cluster on a vSwitch](../procedures/put-a-cluster-on-a-vswitch.md) first, every step. This means downtime.

The old host's other VMs aren't covered. A new host that already runs exclusive-CPU VMs of this cluster was not run, and there are no steps for it yet: leave the control plane where it is.

```mermaid
flowchart TB
  subgraph three ["A cluster with three control planes"]
    direction LR
    b1["Before<br>old, A, B<br>can lose one"] --> b2["During<br>old, A, B, new<br>can lose one"] --> b3["After<br>A, B, new<br>can lose one"]
  end
  subgraph one ["A cluster with one control plane"]
    direction LR
    a1["Before<br>old<br>can lose none"] --> a2["During<br>old, new<br>can lose neither"] --> a3["After<br>new<br>can lose none"]
  end
```

**If you don't see what a step says, stop there.** Answer no, keep every running control plane running, and run no `cluster sync`. In step 1, if a control plane has failed, go to [a control plane has failed](../troubleshooting/control-plane-failed.md). From step 2 on there are no steps yet: leave every control plane as it is, keep the snapshot once you have taken it, and stay logged in, since a logout can delete it.

Until the reset in step 3.3, a stop loses no data. But a cluster that had one control plane needs both while both are voters.

## 1. Check that you can start

Nothing changes in this step.

1. **Collect the values.** A node's address is `10.32.<id>.<ip_last_octet>`, from the cluster's file.

   | Value                                      | Is                                                                                   |
   | ------------------------------------------ | ------------------------------------------------------------------------------------ |
   | `<cluster>`                                | The cluster's name. Its file is `topology/clusters/<cluster>.yaml`                   |
   | `<old>`, `<old ip>`, `<old-host>`          | The control plane that moves, its address and its host                               |
   | `<new>`, `<new ip>`, `<new-host>`          | The new one: an unused name, an address with an unused `ip_last_octet`, and its host |
   | `<n>`                                      | How many control planes the cluster has now, 1 or 3                                  |
   | `<cp ips>`                                 | The addresses of all `<n>` control planes and `<new ip>`, with commas between them   |
   | `<node ips>`                               | `<cp ips>` and every worker's address                                                |
   | `<api name>`                               | The cluster's `api_hostname`                                                         |
   | `<old-host address>`, `<new-host address>` | The `address` in each host's file, `topology/hosts/<host>.yaml`                      |

2. **Get the credentials,** in the project's root. Use this shell to the end.

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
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

   - **You should see** only pods whose data on this node you can lose: its disk is wiped. If you can't rule out losing data you need, stop.

## 2. Add the new control plane

1. **Add it to the topology.** In `topology/clusters/<cluster>.yaml`, add `<new-host>` to `hosts` if it isn't there, and `<new>` beside `<old>`, with its own host and `ip_last_octet` and `<old>`'s other fields.

   ```sh
   autark8s cluster sync <cluster> --files-only
   autark8s check --only topology-schema --only host-capacity
   ```

   - **You should see** both checks pass. Commit.
   - **If it says that `<new-host>`'s memory or a pool `is over`,** `<new>` doesn't fit. Don't make it smaller than `<old>`: a smaller control plane may not keep the cluster running. Undo your edit and run `autark8s cluster sync <cluster> --files-only` again. Then start this step again with a `<new-host>` that has room (`autark8s host capacity` shows it), connected as above, or leave `<old>` where it is.

2. **Set up the new host's API proxy.** The command shows the storage plan and its changes, then asks. Answer yes only when the plan's `actions` are empty, and these are the changes:
   - **Always:** HAProxy's config written, with `<new>` as its server and the other control planes' hosts as backups, and HAProxy started or reloaded.
   - **If `<new-host>` ran no control plane of any cluster until now:** also HAProxy's SELinux port labels added, ports 6443 and 50000 let through in the firewall's table and, in a project with an ingest, HAProxy's scrape added to Alloy's config, with Alloy reloaded.
   - **If `<new-host>` has no `br-vlan<vlan>` yet:** also that bridge and its port `vlan<vlan>`. `<vlan>` is the `vlan` of the cluster's file under `topology/vswitches/`.

   ```sh
   autark8s host configure <new-host> -- --diff
   ```

3. **Tell the other proxies.** Run this for each host that runs a control plane now, `<old-host>` first:

   ```sh
   autark8s host configure <host> -- --diff
   ```

   - **Answer yes only when** the storage plan's `actions` are empty, and the change is to HAProxy's config, with HAProxy reloaded:
     - **Always:** a `backup` line for `<new-host>` in the cluster's `kubernetes_...` and `talos_...` backends.
     - **With one control plane:** also new `use_backend ..._here` lines with `<new-host address>`, and a new `..._here` backend for each API, which lists `<host>`'s own control plane.
     - **With three:** also `<new-host address>` added to each `use_backend ..._here` line.

4. **Make the VM.** The command shows the DNS changes and the plan, then asks. Answer yes only when the lines are these:

   ```text
   dns: would change <api name> A ...                     <new-host address> is added
   ...talos_cluster.talos_cluster.this                    updated in-place, never created or replaced
   ...talos_cluster.terraform_data.vms                    updated in-place
   ...talos_machine.this["<new>"]                         created
   ...talos_machine.this["<each other node>"]             updated in-place
   module.host["<its host>"].module.vm["<each other node>"].terraform_data.config_iso   replaced: its config ISO is written again, without a restart
   module.host["<new-host>"].module.vm["<new>"]...        created, every line
   module.host["<new-host>"].libvirt_network.out          created, if no VM of the cluster ran there
   module.host["<new-host>"].libvirt_volume.talos_iso     created, if no VM of the cluster ran there
   Plan: ... <one for each other node> to destroy.
   ```

   ```sh
   autark8s cluster sync <cluster>
   ```

   - **If it fails with `connection refused` to `<new ip>:50000`,** the VM is still booting. Wait a minute and run it again. Answer yes only when every change it shows is on the list above.

5. **Wait until it has joined,** ten minutes at most. Repeat:

   ```sh
   talosctl -n <old ip> etcd members
   kubectl get node <new>
   ```

   - **You should see** `<n>` + 1 members, each with `LEARNER` `false` ([etcd and quorum](../concepts/etcd-and-quorum.md)), and the node.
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

   - A line for each control plane, no `ERRORS`, and `RAFT INDEX` ten apart at most, such as 52310 and 52314.

   ```sh
   kubectl wait node/<new> --for=condition=Ready --timeout=5m
   kubectl -n kube-system wait pod/kube-apiserver-<new> pod/kube-controller-manager-<new> pod/kube-scheduler-<new> --for=condition=Ready --timeout=5m
   ```

   - `condition met` for the node and three pods. `NotFound` means not made yet: run it again, for five minutes at most.

   ```sh
   talosctl -n <node ips> get statichosts
   ```

   - For each node, the line of `<api name>` holds every address in `<cp ips>`.

   ```sh
   curl -sk --resolve <api name>:6443:<new-host address> https://<api name>:6443/version -w '%{http_code}\n'
   ```

   - It ends with `401`.

2. **Take a snapshot,** a last copy of etcd before its member is wiped. Leave it where it is: its Secrets are encrypted, but everything else in it can be read. `<kept ip>` is a control plane that stays, or `<old ip>` when the cluster had only one.

   ```sh
   folder="$(autark8s cluster runtime-folder <cluster>)" &&
     snapshot="$folder/etcd-before-move.snapshot" &&
     talosctl -n <kept ip> etcd snapshot "$snapshot"
   ```

   - **You should see** that the snapshot was saved, and no error.

3. **Reset the old control plane. This can't be undone:** it leaves etcd, its disk is wiped and its VM shuts down. Go on only if you saw every result of 3.1 and 3.2. The command returns at once, and 3.4 shows its result.

   ```sh
   talosctl -n <old ip> reset --wait=false
   ```

4. **Wait until it is gone,** about 80 seconds, ten minutes at most. Repeat:

   ```sh
   talosctl -n <new ip> etcd members
   ssh root@<old-host address> virsh domstate <old>
   ```

   - **You should see** `<n>` members without `<old>`, and `shut off`.
   - **If not,** `<old>` can't be brought back, and there are no steps for this yet. Keep `<new>` running, and keep the snapshot of 3.2. Stay logged in: a logout can delete a snapshot in the runtime folder. Don't start `<old>`, reset anything again or run `cluster sync`.

5. **Remove its node,** then go straight on: until step 4.1 is done, a `cluster sync` would start the old VM again.

   ```sh
   kubectl delete node <old>
   ```

   - **If it fails,** stop as in 4: keep `<new>` running and the snapshot, stay logged in, and don't start `<old>` or run `cluster sync`.

## 4. Remove the old VM

1. **Take it out of the topology.** Remove `<old>` from `topology/clusters/<cluster>.yaml`. Leave `hosts` as it is.

   ```sh
   autark8s cluster sync <cluster> --files-only
   autark8s check --only topology-schema --only host-capacity
   ```

   - **You should see** both checks pass. Commit.

2. **Delete the VM.** The command shows what it deletes, the DNS changes and the plan, then asks. Answer yes only when no other control plane is named there, and the lines are these. The warning about etcd is expected: step 3 took the member out.

   ```text
   this deletes volumes of <cluster>:                     <old>'s disk and config ISO, and <old-host>'s Talos ISO if no VM of the cluster is left there
   <old> is a control plane: its etcd member is lost and is not removed for you; this can break quorum
   dns: would change <api name> A ...                     <old-host address> is gone
   ...talos_cluster.talos_cluster.this                    updated in-place, never created or replaced
   ...talos_cluster.terraform_data.vms                    updated in-place
   ...talos_machine.this["<old>"]                         destroyed
   ...talos_machine.this["<each other node>"]             updated in-place
   module.host["<its host>"].module.vm["<each other node>"].terraform_data.config_iso   replaced: its config ISO is written again, without a restart
   module.host["<old-host>"].module.vm["<old>"]...        destroyed, every line
   module.host["<old-host>"].libvirt_network.out          destroyed, if no VM of the cluster is left there
   module.host["<old-host>"].libvirt_volume.talos_iso     destroyed, if no VM of the cluster is left there
   Plan: <one for each other node> to add, ...
   ```

   ```sh
   autark8s cluster sync <cluster>
   ```

   - The disk is overwritten with zeros before it is deleted, at the drive's write speed.
   - **If it fails with `was not deleted`,** the disk is still there: do what the message says.

3. **Check that it is gone:**

   ```sh
   ssh root@<old-host address> virsh list --all
   ssh root@<old-host address> lvs
   ```

   - **You should see** nothing of `<old>`.

4. **Wait five minutes,** the TTL of the API name. Then take the proxy off the old host:

   ```sh
   autark8s host configure <old-host> -- --diff
   ```

   - **Answer yes only when** the storage plan's `actions` are empty, and the changes fit your case:
     - **Another cluster has a control plane on `<old-host>`:** this cluster's parts leave HAProxy's config, and HAProxy is reloaded.
     - **No other cluster has one:** HAProxy stopped and its config removed, ports 6443 and 50000 gone from the firewall's table and, in a project with an ingest, HAProxy's scrape gone from Alloy's config, with Alloy reloaded. The run also removes HAProxy's SELinux port labels; the preview doesn't show that.

5. **Tell the other proxies.** Run this for each host that runs a control plane now:

   ```sh
   autark8s host configure <host> -- --diff
   ```

   - **Answer yes only when** the storage plan's `actions` are empty, and the change is to HAProxy's config, with HAProxy reloaded:
     - **Always:** `<old-host>`'s `backup` lines gone.
     - **With one control plane:** also the `use_backend ..._here` lines and the `..._here` backends gone.
     - **With three:** also `<old-host address>` gone from each `use_backend ..._here` line.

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

   - **You should see** every node `Ready`, every Kustomization `True`, `<n>` members, and in `dns_records` `<new-host address>` but not `<old-host address>`.

3. **Delete the snapshot:**

   ```sh
   rm -- "${snapshot:?missing snapshot path}"
   ```

**The move is done.** Keep `<old-host>` running until you [take it out of the cluster](../procedures/take-a-host-out-of-a-cluster.md).

**Until its drives are wiped, `<old-host>` may still hold the cluster's CA keys:** the VM's config held them, and deleting it doesn't overwrite it. Before the server leaves your hands, [retire it](retire-a-host.md), which wipes every drive.
