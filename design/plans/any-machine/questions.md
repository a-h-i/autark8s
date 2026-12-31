# A cluster on any machine: open questions

## For the maintainer

- **A. Are 6 to 7 seconds without pod traffic between machines fine,** once, when a cluster on a vSwitch moves? The lead accepts them. The alternative is a hand edit of Cilium's own objects, which nobody documents.
- **B. Is v0.4.0 iterations 1 to 7,** with the install command, drive encryption, metrics and the vSwitch move after it?
- **C. May v0.4.0 wait for a run on real servers?** Everything so far ran on VMs on one machine. It needs at least two servers at a provider with no vSwitch, which [the lab](../remote-test-servers/README.md) plans to rent anyway, at about €17 to 21 a month each. Without it, the first adopter finds the MTU and the speed of a real path.

## Before iteration 1

- **Which names and ranges does it add?** The field names, the mesh's address range and the number each machine has in it stay in adopters' projects. The lead brings options with the scenarios.

## Before iteration 3

1. **What refuses a forged private address on bare metal's own card?** No host stands in front, and Talos's firewall sees pod traffic after Cilium. The world deny and default deny still apply. If only Cilium's strict mode refuses it, Cilium's encryption stays on for clusters with bare metal, and iteration 7 covers clusters of hosts only.
2. **What does strict ingress do?** Cilium's source says it drops a forged pod packet. [Our note of 2026-11-17](../../research/cilium.md#wireguard-encryption) saw no effect in a lab. The test for question 1 runs with it on and off, and the note is then corrected or explained.

## Before iteration 7

3. **Does direct server return work without Cilium's encryption?** Each was tried, not both together.

## Before iteration 11

4. **Do a vSwitch and machines outside it work in one cluster?** The reply from a public IP of the vSwitch must leave through its gateway, which a machine outside can't reach by itself.
5. **How do clusters that share a vSwitch get a segment each?** They share one bridge per host today. The mesh's port on that bridge would join them again, and with the VLAN it could make a loop. A spike with two clusters answers it.

## Not known, answered on the way

- **Why a few open connections broke:** one or two of six were reset in three watches, with no restart under way. Iteration 1's live test holds connections open and watches for it.
- **IPv6:** the mesh over it, and public IPv6 addresses. Not in v0.4.0 unless someone needs it.
- **Real speed:** all figures are ratios from one busy processor.
- **How long a key's replacement cuts a machine's links.** Iteration 6 measures it.
