# A cluster on any machine: open questions

## For the test of wave 0

One mixed cluster on the dev platform, from throwaway code: two hypervisor hosts that share no layer 2, and one bare-metal Talos machine. In this order, as the rest hangs on the first:

1. **Does today's Cilium configuration work over the mesh,** strict mode included, on the hosts' VMs and on a node whose address is on a WireGuard link? If not, does its tunnel mode?
2. **What does the second encryption cost** in throughput and latency, and which MTU is left?
3. **Does an extra IP reach a Service** on each kind of machine, where the provider routes it and where it asks on the wire?
4. **Is a dead worker VM skipped** by the host's routing, and what happens to a worker that is up while its Cilium isn't?
5. **Does a labelled Service get all IPs,** the Gateway's own Service included, and does an existing one get an IP that is added later?

## Before wave 1

- **How are the mesh's keys made, kept and replaced?** On a host and in Talos's config, and as one of the project's [generated secrets](../generated-secrets/) or not. To be proposed with the first mesh iteration; the maintainer decides.
- **How does a bare-metal machine get its first network,** before it has its config ([#151](https://github.com/a-h-i/autark8s/issues/151))? Wave 1 does it by hand.

## Later

- **Does a cluster move from a vSwitch to a mesh while it runs?** Its node addresses would stay the same. Nobody has asked for it yet.
