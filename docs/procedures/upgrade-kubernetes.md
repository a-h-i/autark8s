# Upgrading Kubernetes

Brings a running cluster to a newer Kubernetes version. No node reboots and none is drained.

- **Needs:** the cluster running, every node `Ready`, and no other change of the cluster waiting for a sync. Your age key.
- **Leaves:** every node on the new version, and each VM's config ISO holding it.
- **Run before:** patch upgrades within 1.37. An upgrade to another minor was not run, and several components the platform ships don't list 1.38 yet. The version is your choice.
- **With one control plane,** the API doesn't answer while its API server restarts.

1. **Change `kubernetes_version`** in `topology/clusters/<cluster>.yaml`, and commit it.

   > **Warning:** run step 2 right after this. A `cluster sync` in between that carries another change of the machine config gives every node the new images at once, with no order and no check, and a node added then runs a kubelet newer than the API server.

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

If the dry run then says `kubelet is not healthy` for a node, look at that node's kubelet, `<ip>` being the node's address:

```sh
config="$(autark8s cluster talosconfig <cluster>)" &&
  export TALOSCONFIG="$config"
talosctl -n <ip> service kubelet
talosctl -n <ip> logs kubelet
```

Then ask for help in [the repository's discussions](https://github.com/a-h-i/autark8s/discussions), and attach no secret there.
