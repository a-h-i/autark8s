# A cluster on any machine: design

Status: draft

What is wanted is in [the outline](outline.md). Why each choice was made is in [the decisions](decisions.md), and what was measured is in [the findings](findings.md).

## 1. The idea: we bring our own switch

A vSwitch works well because all nodes of a cluster share one network segment. So every cluster gets a segment of its own, on whatever machines it has:

- **The mesh:** WireGuard from every machine of the cluster to every other. It encrypts all that passes between two machines.
- **The segment:** one VXLAN per cluster inside that mesh. Nodes keep their addresses in `10.32.<id>.0/24`, and see one flat network, as on a vSwitch.

Above the segment nothing knows what machine or provider is below. Cilium, Services and apps are the same everywhere.

| Kind of machine | Who runs the mesh and the segment                                                               |
| --------------- | ----------------------------------------------------------------------------------------------- |
| Hypervisor host | The host, which puts the bridge its VMs are plugged into on the segment. The VMs notice nothing |
| Bare metal      | Talos, from its own config                                                                      |

A cluster on one host needs no mesh: its bridge is the segment.

## 2. The kinds of cluster

### Hypervisor hosts, at any provider

```mermaid
flowchart TB
  v(["Visitor"]) -->|"198.51.100.8"| A
  subgraph A ["Host A, rents 198.51.100.8"]
    ga["Way in and out<br>for its own IPs"] --- ba["The cluster's bridge"]
    ba --- a1["VM"]
    ba --- a2["VM"]
  end
  subgraph B ["Host B, rents 203.0.113.8"]
    gb["Way in and out<br>for its own IPs"] --- bb["The cluster's bridge"]
    bb --- b1["VM"]
  end
  ba <==>|"segment, inside the mesh"| bb
```

### Mixed

```mermaid
flowchart TB
  subgraph A ["Host A"]
    ba["The cluster's bridge"] --- a1["VM, control plane"]
    ba --- a2["VM, worker"]
  end
  subgraph C ["Machine C, runs Talos"]
    bc["Talos's own bridge"] --- c1["The node itself, worker"]
  end
  ba <==>|"segment, inside the mesh"| bc
```

### Bare metal only

```mermaid
flowchart LR
  C["Machine C<br>control plane"] <==> D["Machine D<br>worker"]
  D <==> E["Machine E<br>worker"]
  C <==> E
```

Each line is the segment, inside the mesh. No machine is a hub.

### On a vSwitch, once it has moved

```mermaid
flowchart TB
  r["The vSwitch's gateway"] <-->|"public IPs only"| F
  subgraph F ["Each host"]
    f["Filter"] --- br["The bridge"] --- vm["VMs"]
  end
  br <==>|"node traffic: segment, inside the mesh"| O["The other hosts"]
```

The public IPs stay on the vSwitch, where they move to another node by themselves. Only the traffic between nodes changes roads. The mesh runs between the hosts' main addresses, not over the vSwitch.

## 3. Public IPs

A user writes what they write today: a `LoadBalancer` Service with the label `autark8s.org/public-address: "true"`. The topology says once which IPs were rented, and with which machine.

```mermaid
flowchart LR
  v(["Visitor"]) -->|"1"| A["Machine that<br>rents the IP"]
  A -->|"2, segment"| N["Node that<br>announces it"]
  N -->|"3, segment"| P["Node with<br>the pod"]
  P -->|"4, segment"| A
  A -->|"5"| v
```

That is the path under `Cluster` with direct server return, with every role on a machine of its own. Often one machine has several of them. On bare metal the machine that rents the IP takes the packet itself, and step 2 falls away.

- **The Service holds the public IP itself,** from a Cilium pool. A worker announces it on the segment, with today's L2 announcements.
- **A machine is the way in and out for its own IPs only.** It passes the packet on unchanged: no address translation, no BGP, no gateway for all.
- **The reply finds its machine by the IP it comes from.** Every node has one routing rule per machine that rents IPs, as it has one per vSwitch subnet today. A new machine changes the nodes' config, and no Service.
- **Two IPs for one Service** are listed in Cilium's annotation `lbipam.cilium.io/ips`, on two machines. That is the one case where a user names an IP.

| `externalTrafficPolicy`         | IP rented with a host        | IP rented with a bare-metal machine             | The pod sees                                                            |
| ------------------------------- | ---------------------------- | ----------------------------------------------- | ----------------------------------------------------------------------- |
| `Local`                         | Serves                       | **Serves only when the pod is on that machine** | The client                                                              |
| `Cluster`                       | Serves, spread over all pods | Serves, spread over all pods                    | The client only when the pod is on the node that takes the packet first |
| `Cluster`, direct server return | Serves, spread over all pods | Serves, spread over all pods                    | The client                                                              |

- **The gap under `Local` is Kubernetes' own rule:** a node with no pod refuses the traffic, and a bare-metal machine is the entrance and a node at once. The user gets a warning that names the Service, the IP and the way out. It has to reach someone who deploys through Flux, so a message from `kubectl` alone isn't enough.
- **The Gateway starts with `Cluster` and direct server return** on a cluster with such IPs.

## 4. What bare metal needs

Talos makes the mesh, the VXLAN, a bridge and the node's link to it from its own config. Four things need more than that.

**The list of peers.** Talos's VXLAN link has no list of peers; it names one address. A small pod of ours fills in the rest.

- It is a static pod in Talos's config: the kubelet starts it, with no API server and no Cilium.
- A worker joins the cluster through the API's public address, so it doesn't need the segment to start.
- Where every control plane is bare metal, each one names another as its one address. After a power cut of all three, `etcd` was back in 25 seconds.
- It writes to the kernel, so the peers stay when the pod is gone. It needs `NET_ADMIN` and the host's network, nothing else.
- It goes the day Talos takes a list. We ask upstream for one.

**One answer per address.** The machine has two links on the segment, and Linux answers ARP for both on either. `arp_ignore=1` stops that. Without it a third of the paths failed after some starts, and none after others.

**Cards that Cilium doesn't know.** Cilium manages the cards that match `enp+`. A machine's card may be `eno1`. The provider's card must be among Cilium's, or replies leave with the pod's private address. A card that nothing matches is an error at `cluster sync`, not a cluster that half works.

**NodePorts closed to the internet.** Cilium takes a NodePort's traffic before Talos's firewall sees it, so the firewall doesn't close it. Cilium's `nodePort.addresses` limits NodePorts to the node network, and it was not tried. The proof, in the iteration and in the live test:

1. A NodePort Service, and a pod with a `hostPort`, whose pods accept the outside.
2. From the internet's side, a scan of all TCP and UDP ports on each of the machine's public addresses finds the mesh's port and what a public Service publishes. On a control plane it also finds 6443 and 50000.
3. From another node, the NodePort answers on the node address.
4. Without the setting, step 2 fails. Otherwise the test proves nothing.

## 5. One encryption: the mesh

Cilium's own encryption goes once a cluster is on the mesh. What that changes:

- **Between machines everything is encrypted,** control planes included.
- **On one machine nothing is.** A host can read its VMs' memory anyway.
- **Strict mode goes too.** It drops pod traffic that arrives from outside the encrypted path. Something else has to refuse a forged address, and the place differs:

| A forged packet comes from            | What refuses it                                                                                                                             |
| ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| The internet, at a host               | The host forwards only to its own public IPs, and never from an address in the platform's own ranges                                        |
| The vSwitch                           | The host's filter on the VLAN. It lets through traffic of the cluster's public IPs, and refuses all else, both ways, unknown nodes included |
| The provider's network, at bare metal | **Open** ([question 1](questions.md#before-iteration-3)). No host stands in front, and Talos's firewall sees pod traffic too late           |

**A required test for each row,** in the iteration that builds it (2 for the host, 3 and 7 for bare metal, 11 for the vSwitch): a packet with a forged pod address, one with a forged node address, and an ARP answer for a node's address are refused. The filter on the VLAN also refuses a node it doesn't know. **None of this has been tried.** It is reasoning from Cilium's source, and the iteration isn't done without the test.

## 6. The keys

Cilium makes its keys by itself. The mesh's are ours to manage: one per machine and cluster.

| Question       | Answer                                                                                                                                                                            |
| -------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Made**       | By `autark8s`, on the admin's workstation, when a machine joins a cluster                                                                                                         |
| **Kept**       | The private half in the project, under `talos/<cluster>/`, encrypted to the admins, like Talos's own secrets. The public half in plain text beside it                             |
| **Also on**    | The machine: on a host in a file only root reads; on bare metal in Talos's config, so also in the encrypted OpenTofu state. A bare-metal drive isn't encrypted before iteration 9 |
| **Replaced**   | A new key, then a run on every machine of the cluster. That machine's links are down from the first change to the last. For how long was not measured                             |
| **Taken away** | The other machines drop it at their next run. Until then it works, so the command names each machine it couldn't reach                                                            |

What someone can do from a machine they broke into:

| They have           | They can                                                                                                                                             |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| A VM that is a node | Hold no mesh key. Still be on the segment: pose as another node of that cluster, and read or change traffic between nodes that has no TLS of its own |
| A bare-metal node   | The same, and take its key away and use it until the others drop it                                                                                  |
| A hypervisor host   | The same for every cluster with a VM or an IP there, and read its VMs' memory                                                                        |

- **What holds:** a key opens one cluster's segment, never another's. The API, `etcd`, the kubelet and the Talos API ask for a certificate or a login of their own.
- **What doesn't:** the mesh says which machine a packet came from, not which node. Inside a segment, nodes trust each other's addresses.

## 7. Sizes and limits

- **MTU 1390 on the segment,** where the machines reach each other over IPv4 at 1500. Over IPv6 it is 1370, by arithmetic. One value holds for the whole cluster, nodes included. A path below 1500 needs less, and only a real network shows it.
- **Two machines both behind NAT can't connect,** unless one forwards a port.
- **At most nine machines of a cluster rent public IPs.** Each needs an address on the segment, and `10.32.<id>.1` to `.9` are the free ones.
- **A handful of machines,** not a hundred: each has every other as a peer.
- **All traffic of an IP goes through one node,** as on a vSwitch today. When that node dies, the IP is away for about 15 seconds.

## 8. What the topology says

A bare-metal machine is a host file that says it runs Talos, and a node on it has no sizes. The field names are examples, and are settled with the iteration that adds them:

```yaml
# topology/hosts/shelf-1.yaml
name: shelf-1
runs: talos # a hypervisor when left out
address: 203.0.113.7
```

```yaml
# topology/clusters/shop.yaml
hosts: [host-a, shelf-1]
public_addresses: # which IPs were rented, and with which machine
  host-a: [198.51.100.8]
  shelf-1: [203.0.113.8]
node_pools:
  workers:
    role: worker
    nodes:
      shop-worker-1: { host: host-a, vcpu: 4, ip_last_octet: 11 } # a VM, with its sizes
      shop-worker-2: { host: shelf-1, ip_last_octet: 20 } # the whole machine
```

**No field asks for the mesh.** A cluster with several machines and no vSwitch file is on it. Today the `topology` module refuses such a cluster. Its members are the cluster's `hosts`, so a host with a public IP and no node is one too.

## 9. The iterations

Breadth first: every kind of cluster works before one is made comfortable. Each is one pull request, proven live, and its scenarios are written when it is next.

### v0.4.0

| #   | An adopter can                                                                          | Issue                                                  |
| --- | --------------------------------------------------------------------------------------- | ------------------------------------------------------ |
| 1   | Run a cluster across two hosts at any provider                                          | [#134](https://github.com/a-h-i/autark8s/issues/134)   |
| 2   | Serve the public from an IP rented with a host, and with a second one outlive that host | [#1932](https://github.com/a-h-i/autark8s/issues/1932) |
| 3   | Add a machine that runs Talos as a worker                                               | [#135](https://github.com/a-h-i/autark8s/issues/135)   |
| 4   | Serve the public from an IP rented with that machine                                    | [#1932](https://github.com/a-h-i/autark8s/issues/1932) |
| 5   | Run a cluster of bare metal only                                                        | [#135](https://github.com/a-h-i/autark8s/issues/135)   |
| 6   | Add and retire machines and replace keys while it serves, and see a broken link         | [#134](https://github.com/a-h-i/autark8s/issues/134)   |
| 7   | Get more speed between hosts, about twice in the trial: only the mesh encrypts          | [#134](https://github.com/a-h-i/autark8s/issues/134)   |

1. **Across two hosts.** _Holds:_ the mesh, the segment, the keys, the host's firewall, MTU 1390. Cilium's values stay as they are. _Shown by:_ a cluster made by today's commands on two hosts with no shared network; pods reach each other; both hosts reboot and it comes back. _Watch:_ a host carries several clusters, and nothing passes from one segment to another. The live test starts here ([§10](#10-the-live-test)).
2. **An IP with a host.** _Holds:_ the host as the way in and out, the pools, the reply rules. _Shown by:_ the unchanged Gateway answers on it, a host with no node of the cluster can hold it, and a Service with two IPs answers on one when the other's host is off. _Watch:_ some providers route the IP to the machine, others ask on the wire who has it. Only the first was tried, and both have to work. At home, visitors come from private addresses, so only the platform's own ranges are refused.
3. **A bare-metal worker.** _Holds:_ all of [§4](#4-what-bare-metal-needs), with Talos installed by hand. _Shown by:_ a pod there answers on a host's IP, the scan finds nothing else open, and forged packets at the provider's card are refused. _Watch:_ a mistake in the mesh also cuts off the Talos API, so a change to it needs a way back that doesn't use the segment. The drive isn't encrypted yet, so a cluster that holds `customer` data refuses such a machine.
4. **An IP with bare metal.** _Holds:_ the way in on Talos, the Gateway's start with `Cluster` and direct server return, the warning about `Local`. _Shown by:_ the table of [§3](#3-public-ips), cell by cell. _Watch:_ the IP that the provider asks for on the wire, here too.
5. **Bare metal only.** _Holds:_ control planes on bare metal, whose API answers with no host proxy ([#153](https://github.com/a-h-i/autark8s/issues/153)). They run no apps, as everywhere. _Shown by:_ three control planes and a worker lose power at once and come back; one is lost and replaced. _Watch:_ which machine each one names as its first peer.
6. **Machines and keys change.** _Holds:_ joining and leaving a running cluster, the first step from one host to two included; a key replaced; a peer that is down shows in the dashboards and alerts. _Shown by:_ requests go on through each of these, and a retired machine's key opens nothing. _Watch:_ a machine that couldn't be reached still has the old list.
7. **One encryption.** _Holds:_ Cilium's encryption off on clusters that are on the mesh, and a check that refuses it off anywhere else. _Shown by:_ the live test in full with it off, forged packets included. _Watch:_ the base Cilium values are shared by every cluster. Changing them there would switch clusters on a vSwitch off in the wrong order, so the base changes last. Direct server return without Cilium's encryption was never tried.

**Before v0.4.0 is tagged,** 1 to 7 run once on real servers of a provider with no vSwitch ([question](questions.md#for-the-maintainer)).

### Later in v0.4.x

| #   | An adopter can                                                              | Issue                                                |
| --- | --------------------------------------------------------------------------- | ---------------------------------------------------- |
| 8   | Install Talos on a machine with one command, from whatever Linux it runs    | [#151](https://github.com/a-h-i/autark8s/issues/151) |
| 9   | Encrypt a bare-metal machine's drives without a TPM, and hold customer data | [#154](https://github.com/a-h-i/autark8s/issues/154) |
| 10  | See a bare-metal machine's metrics                                          | [#155](https://github.com/a-h-i/autark8s/issues/155) |
| 11  | Move a running cluster on a vSwitch, or on one host, to the one design      | [#134](https://github.com/a-h-i/autark8s/issues/134) |

**What the cut costs:** until 11 there are two kinds of network to run and test, and a cluster on a vSwitch can't take a machine that isn't on it. That is the one mix of requirement 1 that v0.4.0 leaves out. **What it buys:** nobody's running cluster changes before the mesh has served on real servers.

**If v0.4.0 has to be smaller,** 7 goes first. The clusters made until then would later take the last two steps below.

### Iteration 11: how a running cluster moves

The order is what keeps it serving. A trial did it on a cluster like ours: no node restarts, and no node changes its address.

| Step                                                                             | What breaks                                                                            |
| -------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| 1. The nodes' MTU, 1400 to 1390                                                  | Nothing                                                                                |
| 2. The mesh under the VMs' bridge, host by host, then the filter closes the VLAN | Nothing. **A cluster can stay here for as long as it likes**                           |
| 3. Cilium's strict modes and node encryption off, in one roll                    | Open connections to public IPs, as at any restart of Cilium                            |
| 4. The rest of Cilium's encryption off, in a second roll                         | The same, and **pods on different machines don't reach each other for 6 to 7 seconds** |

- **To approve:** the seconds at step 4 ([question](questions.md#for-the-maintainer)). Avoiding them takes a hand edit of Cilium's own objects.
- **The way back from step 2** opens the VLAN first, then goes host by host. Done in that order it lost one request in each direction.
- **Not settled:** clusters on one vSwitch share one bridge on each host today, and the trial had a single cluster. Each needs a segment of its own, so a spike comes first ([question 5](questions.md#before-iteration-11)).
- **A cluster on one host** takes steps 1, 3 and 4.

## 10. The live test

The design rests on young features: Talos's VXLAN link is new in 1.15, and Cilium's part isn't promised upstream. A fault here is silent, and shows between some pairs of machines only.

- **What it does:** on the dev platform it brings up each kind of cluster and tries every path: which machine rents the IP, which node announces it, where the pod runs, TCP and UDP. It scans the ports, restarts the machines, and tries every path again.
- **When it runs:** on every change of the Talos or Cilium version, before that change merges, and before each release.
- **It grows with the iterations:** hosts in 1, forged packets from 2 on, bare metal in 3 ([#156](https://github.com/a-h-i/autark8s/issues/156)).

## 11. Calls made without the maintainer

1. **No `network: mesh` field.** It would be one more thing to set wrong; the topology already says whether a cluster needs one.
2. **Cilium's encryption stays on until iteration 7,** although the mesh is there from 1. Most of the trial ran that way, and turning off a protection deserves a review of its own.
3. **The keys live in the project,** not only on the machine that uses them. A machine can then be rebuilt from the repo, as everywhere else. The price: every admin can read them.
4. **The vSwitch move is outside v0.4.0.**

## 12. Left to the builder

The names and numbers of links, ports and routing tables; how a machine's address on the mesh is numbered, as long as it doesn't change when another leaves; how each part is split between `host configure` and `cluster sync`.
