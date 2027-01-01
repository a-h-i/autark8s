# Starting with several servers

- **The goal:** a first cluster whose nodes run on two or more servers.
- **Triggered by:** you start with more than one server.

Follow [the quickstart](../quickstart.md), with the changes below. To add a server to a cluster that already runs, follow [adding a host to a cluster](add-a-host-to-a-cluster.md) instead. If a result is not what a step says, stop, and answer no when a command asks. [Troubleshooting](../troubleshooting/README.md) lists its pages by what you see.

The servers need a private network between them, a [vSwitch](../concepts/networks.md), from your provider.

1. **Step 2, for each server:** `autark8s host add host-2 …` and its `storage` block. At Hetzner, give `--hetzner` in place of `--region`, as [describing a host](../procedures/describe-a-host.md) says: connecting the servers needs the number it reads. Each server needs the memory of its own VMs and the 8 GiB `host add` keeps: one with 16 GiB holds the control plane, but not the worker.
2. **Step 3, item 1 (`autark8s cluster add`):** name each server: `--host host-1 --host host-2`. The control plane goes on the first.
3. **Step 3, item 3 (adding the worker):** put the worker on the other server, with `host: host-2`. Each further node is one more entry under a pool's `nodes`, with its own name and `ip_last_octet`.
4. **Step 3, item 4 (the DNS record):** with more than one control plane, add an `A` record for each server that runs one, all with the same name.
5. **Before step 3, item 5 (checking and pushing):** declare the vSwitch and add the cluster to it: steps 1 and 2 of [putting a cluster on a vSwitch](../procedures/put-a-cluster-on-a-vswitch.md).
6. **Before step 4,** connect the servers to the vSwitch in your provider's panel or API. At Hetzner, the CLI does it ([Hetzner vSwitch](../procedures/hetzner-vswitch.md)).
7. **Step 4, for each server:** every `autark8s host` command, with its name.
8. **Step 5:** if the sync stays at `talos_machine` for several minutes for a worker on another server, check that the servers are connected on the vSwitch and that no firewall blocks its VLAN, then run the sync again.

With three servers, run three control planes, one on each, so that the API survives the loss of a server ([how many control planes](../project/topology.md#node_poolspool)).
