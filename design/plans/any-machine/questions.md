# A cluster on any machine: open questions

## Before iteration 1

- **Which names and ranges does it add?** The field names, the mesh's address range and the number each machine has in it stay in adopters' projects. The lead brings options with the scenarios.

## Before iteration 3

1. **What refuses a forged packet at a native host's own card?** By the source, strict ingress refuses one from a pod's address straight to a pod. Everything else is unresolved, whatever the packet claims to be and wherever it goes. Two candidates are in [the design](design.md#5-encryption-and-forged-packets), both untried. A spike on VMs tries them before iteration 3 is built, because the answer "nothing does" takes native hosts out of v0.4.0. A safety check stopped such a trial before, so the owner decides how it is run.
2. **What does strict ingress do?** Cilium's source says it drops a forged packet to a pod. [Our note of 2026-11-17](../../research/cilium.md#wireguard-encryption) saw no effect in a lab. The test runs with it on and off, and the note is then corrected or explained.

## Before iteration 11

3. **Is the interruption of iteration 11 fine,** once per cluster? The maintainer decides. For 6 to 7 seconds pods on different machines don't reach each other. For about 6 seconds new requests to a public IP under `Cluster` fail too. The lead accepts it. The alternative is a hand edit of Cilium's own objects, which nobody documents.
4. **Does direct server return work without Cilium's encryption?** Each was tried, not both together. By the source, pods then get the segment's full MTU, with no room left for Geneve. So the test includes large uploads over TCP and UDP to a pod on another node, with "too big" messages blocked.

## Before iterations 12 and 13

5. **Do a vSwitch and machines outside it work in one cluster?** The reply from a public IP of the vSwitch must leave through its gateway, which a machine outside can't reach by itself.
6. **How do clusters that share a vSwitch get a segment each?** They share one bridge per hypervisor today. The mesh's port on that bridge would join them again, and with the VLAN it could make a loop. A spike with two clusters answers it.

## Not known, answered on the way

- **Why a few open connections broke:** one or two of six were reset in three watches, with no restart under way. Iteration 1's live test holds connections open and watches for it.
- **IPv6:** the mesh over it, and public IPv6 addresses. Not in v0.4.0 unless someone needs it.
- **Real speed:** all figures are ratios from one busy processor.
- **How long a key's replacement cuts a machine's links.** Iteration 7 measures it.
