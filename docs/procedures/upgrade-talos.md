# Upgrading Talos

Upgrades a cluster's nodes to a newer Talos release, one node at a time.

- **Needs:** the cluster running, every node Ready, and the new version merged to `main`: `talos_version` in `topology/clusters/<cluster>.yaml`. `talosctl` comes from the pinned platform release; to use another version, pin it in `[tools]` of `mise.toml`, which wins over the release's pin in `.mise/autark8s.toml`, and remove the pin afterwards.
- **Leaves:** every node on the new Talos, Ready and schedulable, and each host's install ISO on the new version.

Each node is drained, upgraded and rebooted. Upgrade one node per apply, with `-target`: `-parallelism=1` can still drain two workers at once, which leaves their pods nowhere to go.

1. **Plan the whole cluster** and read it:

   ```sh
   autark8s cluster tofu <cluster> -- plan
   ```

   It updates each node's `talos_machine` in place (its `image`) and replaces each host's `libvirt_volume.talos_iso`. Stop on anything else, above all a VM or a disk being replaced. After a provider bump, run `autark8s cluster tofu <cluster> -- init` first.

2. **Take a snapshot** of etcd, which holds every Secret: keep it where only you read it, and remove it when it is no longer needed.

   ```sh
   export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
   talosctl -n <control plane ip> etcd snapshot "$XDG_RUNTIME_DIR/autark8s/<cluster>/etcd.snapshot"
   ```

   - Expected: the snapshot saved, with its size and key count.
   - To restore from it: [restore-etcd-after-quorum-is-lost.md](../runbooks/restore-etcd-after-quorum-is-lost.md).

3. **Check what would block a drain:**

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   kubectl get pdb -A
   kubectl get validatingwebhookconfigurations
   ```

   A drain waits on a PodDisruptionBudget whose `ALLOWED DISRUPTIONS` is 0, and on a webhook that refuses evictions, until the apply times out. A pod whose volume is on its node (TopoLVM) can't move: evicted, it waits for its node. Two such blockers:
   - a database with one instance, whose budget allows no disruption;
   - a component whose replicas sit on node volumes and whose budgets allow one replica down at a time: a worker that holds two of its replicas never drains.

   For those, suspend Flux (`flux suspend kustomization --all -n flux-system`, and `flux suspend helmrelease <name> -n <namespace>` for a chart's own objects), then delete the budget or webhook, or turn the PDB off. The pods stop while their node reboots.

4. **Replace the ISOs, then upgrade one node at a time,** the control plane first:

   ```sh
   autark8s cluster tofu <cluster> -- apply -target='module.host["<host>"].libvirt_volume.talos_iso'
   autark8s cluster tofu <cluster> -- apply -target='module.cluster.module.talos_cluster.talos_machine.this["<node>"]'
   ```

   Before the next node, wait until every node is schedulable and every pod is ready again: `kubectl get nodes -o wide`, `kubectl get pods -A`.

5. **Resume Flux,** if step 3 suspended it. It puts back what was deleted.

It worked when every node shows the new version in `OS-IMAGE` and none shows `SchedulingDisabled`.

A drain that fails stops the apply with `error draining node`, and leaves the node cordoned. Read the eviction errors it prints, fix the blocker, `kubectl uncordon <node>`, and apply that node again.

This upgrades Talos only. A change to `kubernetes_version` is a change of its own.
