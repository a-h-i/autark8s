# A cluster on any machine: findings

The facts the design rests on. Three trials ran on 2026-12-30, on throwaway VMs that are gone. Versions: Talos 1.15.0, Cilium 1.20.6, Kubernetes 1.37.4.

- **Trial 1, the edge:** three VMs in a dev platform namespace, one standing in for a bare-metal machine with a public IP.
- **Trial 2, the segment:** two hosts, two bare-metal machines, a provider's router and a visitor, all on one machine. The hosts were network namespaces, the bare metal VMs. A second round had three bare-metal control planes and no host.
- **Trial 3, the move:** the same kind of lab, with five Talos VMs on two hosts and an imitated vSwitch.

**Bare metal** below is what the design calls a [native host](design.md#8-what-the-topology-says), and a "host" is a hypervisor. The trials' own words stay.

**Read them as:** what works and in which order, not how fast. All machines shared one busy processor, and no real network was involved. Cilium ran with the platform's base values, encryption and strict modes on, unless a line says otherwise.

**Where the labs differed from the platform:**

- A policy allowed all traffic, so default deny and the world deny were never in the path.
- The three bare-metal control planes had no taint. They ran the apps and announced IPs.
- The bare-metal nodes reached the API at a public address, not at the control planes' node addresses. Their gateway addresses were kept out of the choice of node and `etcd` address by hand.
- The simulated hosts had `rp_filter` off, and not the platform's firewall.

## Paths (trial 2)

Measured by a visitor outside the cluster, 10 requests per cell, over which machine rents the IP, which node announces it, where the pod runs, and TCP and UDP.

- **Mixed cluster:** 148 of 160 cells answered in full. **Bare metal only:** 60 of 72. The other 12 were each time `Local` on an IP rented with bare metal, with the pod elsewhere.
- **With direct server return, the mixed cluster also lost single UDP packets:** in each of two runs, three cells got 9 answers of 10. The cause is not known.
- **The cause of the gap:** Cilium sees the packet on the provider's card first and refuses it there (`bpf/lib/nodeport.h`, `bpf/lib/lb.h:2524`). With that card out of Cilium the packet came in, and the reply left with the pod's private address.
- **The client's address:** kept under `Local`, and under `Cluster` with direct server return in every mix. Under plain `Cluster`, only with the pod on the node that takes the packet first: the announcing node, or the bare-metal machine that rents the IP.
- **Spread:** 300 connections to a `Cluster` Service went 64 to 86 to each machine. Under `Local`, all 300 went to the announcing node's.
- **NodePort:** `Cluster` answers on every node, `Local` on the pod's.
- **Direct server return and UDP:** a client that uses one source port for two public IPs of the same pod gets its answer from the wrong IP. That is direct server return, not the segment.
- **The way in was routed:** the provider's router sent each IP to its machine. An IP the router asks for on the wire was not tried.

## Bare-metal Talos on the segment (trial 2)

- **`VXLANConfig` is new in 1.15 and has no list of peers.** Its `group` takes one multicast or one ordinary address ([vxlan.go](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/config/types/network/vxlan.go)). With one peer named, a node reached that host and its VMs from cold, and no other host.
- **A static pod filled in the rest:** ten lines of shell around `bridge fdb`, in the Cilium image that the node pulls anyway, with `NET_ADMIN` and the host's network.
- **It starts before Cilium:** the kubelet runs it from Talos's config.
- **Three bare-metal control planes, power cut at once, three runs:** `etcd` answered after 24 to 25 s, a public IP after 63 to 67 s.
- **A third machine joined a running cluster of two:** 1,488 of 1,488 requests passed. The peers' lists changed in 18 s with `terminationGracePeriodSeconds: 1`, in 53 s without. No reboot.
- **`arp_ignore`:** without `net.ipv4.conf.all.arp_ignore=1`, a third of the paths failed after some starts and none after others. The trial also set `arp_announce=2`.
- **Cilium's `devices` is a prefix match.** The segment's link was named `enpseg` to fit `enp+`. A card named `eno1` has to be added.
- **NodePorts answered from the internet** with Talos's firewall on block, because Cilium takes them first. `nodePort.addresses` limits the addresses they answer on ([values.yaml](https://github.com/cilium/cilium/blob/v1.20.6/install/kubernetes/cilium/values.yaml#L2610-L2620)); read, not run. By the source it also covers a `hostPort`, but not one that names a `hostIP` ([bpf_reconciler.go](https://github.com/cilium/cilium/blob/v1.20.6/pkg/loadbalancer/reconciler/bpf_reconciler.go#L1091-L1120)).
- **What Talos's firewall has to let in:** the mesh's port from the peers, the VXLAN from the mesh, and Geneve from the node network for direct server return.

- **Bare-metal control planes with public IPs** sent pods' replies to the segment outside Cilium's encryption, as Cilium leaves control planes out: 360 packets showed a pod's address. Only the mesh encrypts those.

## Size and speed (trial 2)

- **1390 bytes pass between hosts and 1391 don't,** with the mesh over IPv4. WireGuard takes 60 bytes of 1500 and VXLAN 50. Over IPv6, WireGuard takes 80, which leaves 1370; arithmetic only.
- **Nodes at 1500 on that segment:** transfers between machines stalled at 0 to 3 Mbit/s. At 1400 they worked in what was tried.
- **Pod to pod between two hosts, one stream, several runs:**

| Cilium's encryption | Plain link          | Over the mesh       |
| ------------------- | ------------------- | ------------------- |
| On                  | 0.77 to 0.93 Gbit/s | 0.67 to 0.71 Gbit/s |
| Off                 | 13 to 15 Gbit/s     | 1.9 Gbit/s          |

## When something dies (trial 2)

| What                               | What was away                                                                                                                        | Open connections                                                                |
| ---------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------- |
| The announcing node                | The IP, 15 to 16 s: Cilium's lease                                                                                                   | Reset. With direct server return and Maglev, all 8 to pods that lived were kept |
| A host, and with it one of two IPs | Its IP, until it is back. On the other IP a quarter of new connections failed for 46 s, until Kubernetes dropped the dead node's pod | On the other IP kept, unless their pod died                                     |
| A bare-metal node, by a reboot     | Its IP, 20 s in a VM. Real hardware takes longer                                                                                     | To pods elsewhere kept                                                          |

## Moving a running cluster off a vSwitch (trial 3)

About ten new requests a second on each path (two public IPs, pods both ways between hosts, nodes and an admin to the API), and six open connections per path.

| Step                                                           | New requests lost | Open connections | Way back                                                                               |
| -------------------------------------------------------------- | ----------------- | ---------------- | -------------------------------------------------------------------------------------- |
| 1. Node MTU 1400 to 1390, live                                 | 0                 | Kept             | Not tried                                                                              |
| 2. Mesh under the bridge, host A, host B, then the VLAN closed | 0                 | Kept             | VLAN opened first, then host by host: 1 lost per direction. Not opened first: 8 s away |
| 3. Strict modes and node encryption off, one roll              | 0                 | Public: reset    | 0 lost                                                                                 |
| 4. Pods' keys cleared by hand, then encryption off, one roll   | 0                 | Public: reset    | 0 lost                                                                                 |

- **Without the hand edit in step 4,** pods between machines lost 6 to 7 s and the `Cluster` IP about 6 s: a new agent deletes the WireGuard device at once, and its pods go on sending into it. The edit sets `encryption.key` to 0 in every `CiliumEndpoint`, and misses pods made before the roll ends.
- **The wrong order:** encryption off on one worker first, with strict mode on, cut pods between the workers off for 37 s.
- **The resets aren't the move's.** A plain restart of the agents reset all 12 open public connections too.
- **A filter that listed the known nodes** let one it didn't know out on the VLAN in clear. So the filter refuses by default.
- **How the two roads stayed apart:** the VLAN's and the VXLAN's port on the bridge were isolated from each other, with fixed entries for the nodes behind each. One cluster was on the bridge.
- **The mesh ran between the hosts' main addresses,** not over the vSwitch. Over a link of 1400 the segment would have less than 1390.
- **`etcd` kept its term throughout.** Steps 3 and 4 ran once each in this form, and not all four in one go.
- **After the move, the announcing node's power was cut:** the `Local` IP was away 20 s, and about half the requests to the `Cluster` IP failed until 50 s. There is no figure from before the move.
- **The mesh inside the VMs instead:** 7 keys and 21 tunnels for two hosts and five VMs, against 2 and 1. Talos took it live, but pods on a moved worker were away from 0 to more than 95 s, while the node stayed `Ready`.

## Translation at the edge (trial 1), not used

- **It can be done on Talos,** with a pair of virtual links and rules of ours. It rests on how Cilium looks up a reply's route, which Cilium doesn't promise.
- **It fails with direct server return** when the pod is on another node: 0 of 10. That node answers from the private address.
- **It fails for a packet from another machine:** the reply left by the wrong one, with the private address.
- **A Service that holds the public IP itself worked** with no such tricks: 20 of 20 on TCP and UDP, with the pod on either node.

## Read in the source or the docs, not run

- **Strict ingress is what drops a forged pod packet.** Cilium takes the sender's identity from the source address. Strict ingress drops a pod's identity that came in unencrypted, and any Geneve that Cilium didn't decrypt. It exists only with WireGuard on, and lets a node's address through ([bpf_host.c](https://github.com/cilium/cilium/blob/v1.20.6/bpf/bpf_host.c#L580-L652), [bpf_overlay.c](https://github.com/cilium/cilium/blob/v1.20.6/bpf/bpf_overlay.c#L511-L519)). Without it, the sender in a Geneve packet is whoever the packet says.
- **The kernel takes VXLAN from any card.** Its socket isn't bound to the link below, and the segment is chosen by the number in the packet ([vxlan_core.c](https://github.com/gregkh/linux/blob/v7.3.10/drivers/net/vxlan/vxlan_core.c#L100-L139)). Talos's `NetworkRuleConfig` matches a port and a source, not a card.
- **Talos 1.15 can limit what a card accepts by destination,** with `NetworkLinkIngressConfig` ([link_ingress.go](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/config/types/network/link_ingress.go)). A forged source passes it.
- **An announcement policy that names no link announces on every card Cilium manages** ([l2announcer.go](https://github.com/cilium/cilium/blob/v1.20.6/pkg/l2announcer/l2announcer.go#L582-L587)).
- **A node that can't renew its lease stops announcing,** after 5 s by default ([l2-announcements.rst](https://github.com/cilium/cilium/blob/v1.20.6/Documentation/network/l2-announcements.rst)). An IP rented with bare metal under `Cluster` should not need the lease, as the machine takes the packet itself; that is inferred.
- **Without encryption a pod gets the node's full MTU,** and Cilium leaves no room for Geneve ([mtu.go](https://github.com/cilium/cilium/blob/v1.20.6/pkg/mtu/mtu.go#L128-L133)).
- **An announcement is held per Service:** one node has it, for all the Service's addresses ([l2announcer.go](https://github.com/cilium/cilium/blob/v1.20.6/pkg/l2announcer/l2announcer.go#L910-L914)).
- **A Service gets one IPv4 address by itself, and several when it lists them** in `lbipam.cilium.io/ips` ([lb-ipam.rst](https://github.com/cilium/cilium/blob/v1.20.6/Documentation/network/lb-ipam.rst)).
- **Cilium doesn't encrypt node traffic to and from control planes** ([encryption-wireguard.rst](https://github.com/cilium/cilium/blob/v1.20.6/Documentation/security/network/encryption-wireguard.rst)). The docs name no order for switching encryption off on a running cluster.
- **KubeSpan requires cluster discovery** ([kubespan.go](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/config/types/network/kubespan.go)).
- **Hetzner routes an extra subnet to the server's main address.** An extra single address is set up on the router like the main one ([docs](https://docs.hetzner.com/robot/dedicated-server/ip/additional-ip-adresses/)).

## Not tried

- **Forged packets and forged ARP answers.** A safety check stopped that part of trial 3. What the design says about them comes from the source of Cilium, Talos and the kernel.
- Real servers, a provider's network, a real vSwitch and its limit on MACs, IPv6, a peer behind NAT, path MTU messages from the internet, long runs.
- Several clusters on one host, and whether one reaches another's segment.
- A vSwitch and machines outside it in one cluster.
- Direct server return with Cilium's encryption off.
- More than two workers in a move, and more than ten requests a second on a path.
- The hosts' own firewall rules, `rp_filter` on, and a cluster that loses the host of its only control plane.
- Default deny, tainted bare-metal control planes with a separate worker, and a start with the first peer down.
- An IP that the provider asks for on the wire.
- One or two of six open `Cluster` connections were reset in three watches of trial 3, with no restart under way. The cause is not known.
