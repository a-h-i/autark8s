# Taking a host out of a cluster

Takes a host that runs no VM of the cluster out of the cluster's `hosts`.

- **Needs:** no VM of the cluster on `<host>`: [each worker removed](remove-a-worker.md) or [control plane moved](../runbooks/move-a-control-plane.md), and `autark8s cluster sync <cluster>` says `nothing changed`.
- **Leaves:** the cluster as it was, nothing of it on `<host>`, and no further need of `<host>` by the cluster.

This was run on the dev platform, with a cluster on a vSwitch.

**`<host>` doesn't answer?** If a sync was applied after the cluster's last VM left it, do steps 1 and 2 only. If a VM of the cluster is still there, stop: this page doesn't cover that.

1. Take `<host>` out of `hosts` in `topology/clusters/<cluster>.yaml`.

2. Sync, then commit and push:

   ```sh
   autark8s cluster sync <cluster>
   ```

   - Expected: `<cluster> matches its topology: nothing changed`.
   - **`Provider instance not present`:** a VM of the cluster is still on `<host>`. Put `<host>` back in `hosts`, and remove the VM first.

3. Remove the cluster's bridge from `<host>`:

   ```sh
   autark8s host configure <host>
   ```

   - Expected: under `differences`, only `leftover profile autark8s-br-vlan<vlan>` and `leftover profile autark8s-vlan<vlan>`: the cluster's bridge and its VLAN port. `<vlan>` is in the cluster's file in `topology/vswitches/`. Answer yes.
   - With another cluster of `<host>` on that vSwitch, neither is listed: they stay.
   - **Anything else there:** answer no, and ask for help in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), never with a secret.
