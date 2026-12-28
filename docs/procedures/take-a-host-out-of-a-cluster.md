# Taking a host out of a cluster

For a host with no VM of the cluster left on it.

- **Before you start:** `autark8s cluster sync <cluster>` says `nothing changed`.
- **The host is gone for good?** [Remove it](../runbooks/remove-a-host-that-is-gone-for-good.md) instead.
- **A step shows something else?** Stop: answer no, and change nothing more on the host. [Troubleshooting](../troubleshooting/README.md#hosts) lists the pages for a host: use them to look, not to change it.

1. Take `<host>` out of `hosts` in `topology/clusters/<cluster>.yaml`.

2. Sync. When it says `nothing changed`, commit and push.

   ```sh
   autark8s cluster sync <cluster>
   ```

   `Provider instance not present` means that a VM is still on the host. Put the host back in `hosts`, and remove the VM first.

3. For a cluster on a vSwitch, remove its network from the host:

   ```sh
   autark8s host configure <host>
   ```

   **This can erase drives:** a yes applies every change the host is due. Answer yes only when the storage plan's `actions` are empty, and `differences` lists just these:

   ```text
   leftover profile autark8s-br-vlan<vlan>
   leftover profile autark8s-vlan<vlan>
   ```

   Expected: the run finishes without error.

   `differences` is empty? Another cluster still uses the bridge. Answer no: you are done.
