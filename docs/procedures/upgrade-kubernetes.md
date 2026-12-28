# Upgrading Kubernetes

Brings a running cluster to a newer Kubernetes version. No node reboots and none is drained.

- **Needs:** the cluster running, every node `Ready` and etcd healthy on every control plane ([how to look](#what-the-dry-run-does-not-see)). Your age key.
- **Leaves:** every node on the new version, and each VM's config ISO holding it.
- **Tested with:** patch upgrades within 1.37. An upgrade to another minor was not run, and several components the platform ships don't list 1.38 yet. The version is your choice.
- **With one control plane,** the API doesn't answer while its API server restarts.

1. **Change `kubernetes_version`** in `topology/clusters/<cluster>.yaml`, and commit it.

   - Until step 2 is done, and while a node answers, `cluster sync` refuses a plan that changes a node's machine config in any other way or adds a node. Run step 2 first, or, where every node runs the same version, set `kubernetes_version` back to it.
   - To go back a patch on purpose, lower the version and run step 2 right after.

2. **Upgrade,** in the project's root:

   ```sh
   autark8s cluster upgrade <cluster>
   ```

   It first shows the dry run: a line such as `update kubelet: 1.37.3 -> 1.37.4` for each component on each node. The dry run changes no version, but it is not free of effects: it pulls the new images onto every node and applies each control plane's machine config again. Answer `y` to upgrade. Outside a terminal, `--apply` upgrades without asking.

   - Expected: the upgrade's progress, then ``upgraded <cluster> to Kubernetes <version>: run `autark8s cluster sync <cluster>` next``.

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

If an upgrade stopped halfway and can't go on because a control plane's VM is lost, and etcd still has quorum, replace it on its host:

1. Set `kubernetes_version` back to what the last sync applied, and commit it.
2. Follow [replacing a control plane](../runbooks/replace-a-control-plane-while-etcd-has-quorum.md). Its plan then changes no machine config, so sync does not refuse it.
3. Set `kubernetes_version` forward again, commit it, and run the upgrade again.

Where that control plane can't be made again on its host, `cluster sync` refuses to take it out of the file, since that changes every other node's machine config. `autark8s cluster tofu <cluster> -- apply` is what is left. It has no guard: every node whose machine config it changes gets the file's version at once, with no order and no check, and the API may stop answering for a short time. Neither way was run after a stopped upgrade.

The command's last line says only that `talosctl` failed: what `talosctl` said, with the node's address, is above it. If that is about a node's kubelet, look at the kubelet, `<ip>` being the node's address:

```sh
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
talosctl -n <ip> service kubelet
talosctl -n <ip> logs kubelet
```

Then ask for help in [the repository's discussions](https://github.com/a-h-i/autark8s/discussions), and attach no secret there.

### What the dry run does not see

The dry run refuses a node that doesn't answer, and one whose kubelet is not healthy. It passes with an etcd member that is not healthy, and with a node that is not `Ready` while its kubelet is healthy. The upgrade then stops at that node after some minutes, with part of the cluster on the new version. What `talosctl` says then names the node, and may not name the fault. In both cases, once the fault was gone, the next run carried on and finished. Whether the API kept answering meanwhile was not checked.

To look, before an upgrade or after one stopped, `<ip>` being a control plane's address:

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl get nodes
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
talosctl -n <ip> service etcd
```

- Expected: every node `Ready`, and etcd running and healthy on each control plane.

Seen on Talos nodes in containers, with a frozen etcd process and a worker without its CNI config. Not seen on VMs.
