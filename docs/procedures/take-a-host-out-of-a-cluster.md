# Taking a host out of a cluster

For a host with no VM of the cluster left on it.

- **Before you start:** `autark8s cluster sync <cluster>` says `nothing changed`.
- **The host is dead?** If its last VM was removed before that, do steps 1 and 2 only. Otherwise stop: this page doesn't cover it.
- **A step shows something else?** Stop and [ask for help](https://github.com/a-h-i/autark8s/discussions). Never post a secret there.

1. Take `<host>` out of `hosts` in `topology/clusters/<cluster>.yaml`.

2. Sync. When it says `nothing changed`, commit and push.

   ```sh
   autark8s cluster sync <cluster>
   ```

   `Provider instance not present` means that a VM is still on the host. Put the host back in `hosts`, and remove the VM first.

3. Remove the cluster's network from the host:

   ```sh
   autark8s host configure <host>
   ```

   **This can erase drives:** a yes applies every change the host is due. Answer yes only when the storage plan's `actions` are empty, and `differences` lists just these for a cluster on a vSwitch:

   ```text
   leftover profile autark8s-br-vlan<vlan>
   leftover profile autark8s-vlan<vlan>
   ```

   For a cluster without a vSwitch (verified in code only, not run live), the single line is `leftover profile autark8s-br-local-<id>`.

   `differences` is empty? Another cluster still uses the bridge. Answer no: you are done.

   Expected: after answering `yes`, the run finishes without error, and `ssh root@<host> 'ip -br link; virsh net-list --all'` no longer lists the cluster's bridge or (on a vSwitch) VLAN port.
