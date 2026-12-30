# A cluster on any machine: open questions

## For the test of wave 0

One mixed cluster on the dev platform, from throwaway code: two hypervisor hosts that share no layer 2, and one bare-metal Talos machine. In this order, as the rest hangs on the first:

1. **Does today's Cilium configuration work over the mesh,** strict mode included, on the hosts' VMs and on a node whose address is on a WireGuard link? If not, does its tunnel mode?
2. **What does the second encryption cost** in throughput and latency, and which MTU is left?
3. **Does an extra IP reach a Service** on each kind of machine, where the provider routes it and where it asks on the wire, when the pod that answers is on another machine? Do two Services in two namespaces share it?
4. **Is a dead worker VM skipped** by the host's routing, also when the host has never spoken to it or has forgotten it? What happens to a worker that is up while its Cilium isn't? If the kernel isn't enough, the host needs a health check, as its API proxy has.
5. **What writes a Service again when the cluster's IPs change?** Flux may do it for the Services it applies, at its next run. The test adds and removes an IP and touches nothing. If that fails, users write a variable that Flux fills in, and the admission policy goes.
6. **Is a bare-metal machine closed from outside?** A probe from the internet's side finds only WireGuard and the published Services, with a NodePort Service in the cluster whose pods accept outside traffic.

## Before wave 1

- **Which namespaces may share the cluster's IPs?** Cilium needs both Services to allow it. All namespaces is simplest, and the label already decides who gets an IP.
- **How are the mesh's keys made, kept and replaced?** On a host and in Talos's config, and as one of the project's [generated secrets](../generated-secrets/) or not. To be proposed with the first mesh iteration; the maintainer decides.
- **How does a bare-metal machine get its first network,** before it has its config ([#151](https://github.com/a-h-i/autark8s/issues/151))? Wave 1 does it by hand.

## Later

- **Does a cluster move from a vSwitch to a mesh while it runs?** Its node addresses would stay the same. Nobody has asked for it yet.
