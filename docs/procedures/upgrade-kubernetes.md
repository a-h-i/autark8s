# Upgrading Kubernetes

Brings a running cluster to a newer Kubernetes version. No node reboots and none is drained.

- **Needs:** the cluster running, every node `Ready` and etcd healthy on every control plane ([what the command checks](#what-the-command-checks)), and no other change of the cluster waiting for a sync. Your age key.
- **Leaves:** every node on the new version, and each VM's config ISO holding it.
- **Tested with:** patch upgrades within 1.37. An upgrade to another minor was not run, and several components the platform ships don't list 1.38 yet. The version is your choice.
- **With one control plane,** the API doesn't answer while its API server restarts.

> **Warning:** from the change in step 1 until step 2 succeeds, sync no other change of the cluster. Within a minor, a `cluster sync` then that changes a machine config gives every node it changes the new version at once, with no order: it says so before it asks, and the API may not answer for a few seconds. A node added or made again joins on the new version. Across a minor the sync [refuses](../../design/kubernetes-upgrades.md#what-sync-holds) a changed machine config, and a node added or made again while an API server is on the older minor. Run step 2 first, or, where every node runs the same version, set `kubernetes_version` back to it.

1. **Change `kubernetes_version`** in `topology/clusters/<cluster>.yaml`, and commit it.

   - To go back a patch on purpose, lower the version and run step 2 right after.

2. **Upgrade,** in the project's root:

   ```sh
   autark8s cluster upgrade <cluster>
   ```

   It first shows the dry run: a line such as `update kubelet: 1.37.3 -> 1.37.4` for each component on each node. The dry run changes no version, but it is not free of effects: it pulls the new images onto every node and applies each control plane's machine config again. Answer `y` to upgrade. Outside a terminal, `--apply` upgrades without asking.

   - Expected: the upgrade's progress, then `all <n> nodes of <cluster> are Ready on Kubernetes <version>` and ``upgraded <cluster> to Kubernetes <version>: run `autark8s cluster sync <cluster>` next``.
   - A line `<node> runs Kubernetes <version>` means its kubelet did not reach the new version, and the command fails. Run it again. If it fails at that node again, see [When it stops](#when-it-stops).

3. **Sync:**

   ```sh
   autark8s cluster sync <cluster>
   ```

   - Expected: the plan updates each node's `talos_machine` and replaces each config ISO, and nothing else. It restarts nothing.

4. **Check the nodes:**

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   kubectl get nodes
   ```

   - Expected: every node `Ready`, with the new version under `VERSION`.

## When it stops

A step that takes more than 10 minutes is stopped, and the command says which one. A failure or an interrupt stops it too. When it is the upgrade that stops, not its dry run, the command lists the components that this run finished on each node. What an earlier run finished may be missing from the list. A node that was in the middle of a step may still finish it by itself. Run `autark8s cluster upgrade <cluster>` again: it carries on from there.

If an upgrade stopped halfway and can't go on because a node's VM is lost, and etcd still has quorum, make the node again on its host:

1. Run `autark8s cluster sync <cluster>`. If it refuses the new node, set `kubernetes_version` back to the oldest version an API server runs, which the refusal names, and commit it. If it asks instead, answer `n` and leave the version as it is.
2. Make the node again. Its plan then changes no machine config, and the node joins on the version in the file.
   - For a control plane, follow [replacing a control plane](../runbooks/replace-a-control-plane-while-etcd-has-quorum.md).
   - For a worker, run `autark8s cluster sync <cluster>`, and answer `y` only when the plan creates nothing but that worker's VM, disks and config ISO.
   - If the sync refuses a control plane because a kubelet is on a newer minor, set `kubernetes_version` to the version it names, commit it, and sync again: every API server is on that minor already.
3. Set `kubernetes_version` forward again, commit it, and run the upgrade again.

Where a lost control plane can't be made again on its host and the host is gone for good, go to [removing a host that is gone for good](../runbooks/remove-a-host-that-is-gone-for-good.md), with `kubernetes_version` as step 1 above set it; this was not run after a stopped upgrade. Otherwise there are no steps yet: leave the control planes that run as they are, and don't take the lost one out of the file.

When `talosctl` itself fails, the command's last line says only that. What `talosctl` said is above it, with the node's address when it is about one node. If that is about a node's kubelet, look at the kubelet, `<ip>` being the node's address:

```sh
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
talosctl -n <ip> service kubelet
talosctl -n <ip> logs kubelet
```

Fix what they show, then run the upgrade again. If they show nothing you can fix, stop there, and leave every node and `kubernetes_version` as they are: there are no steps for this yet.

### What the command checks

The dry run refuses a node that doesn't answer, and one whose kubelet is not healthy. After it, the command checks that every node is `Ready` and that etcd is healthy on every control plane, and names what is not, above its question:

```text
etcd is not healthy on small-cp-2 (10.32.1.12)
an upgrade can stop halfway while this lasts
```

It refuses nothing. Answer `n`, fix what it names, and run the command again. With `--apply` it upgrades all the same, and an upgrade started on such a fault can stop after some minutes with part of the cluster on the new version. After a dry run or an upgrade that failed, it checks again and names what it finds.

After an upgrade that succeeded it checks once more, with each node's kubelet version. A node that is not `Ready` or an etcd that is not healthy is named, and the command still succeeds: the upgrade happened and need not be run again. Look into it as below, and go on to step 3 once the fault is gone.

A fault is named once etcd or Kubernetes has noticed it, which can take about half a minute. A `could not read` line means the command could not tell. To look yourself, `<ip>` being a control plane's address:

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl get nodes
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
talosctl -n <ip> service etcd
```

- Expected: every node `Ready`, and etcd running and healthy on each control plane.

Once the fault is gone, run the upgrade again: it carried on and finished on Talos nodes in containers, not tried on VMs.
