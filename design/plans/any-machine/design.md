# A cluster on any machine: design

Status: approved 2026-12-31

What is wanted is in [the outline](outline.md). Why each choice was made is in [the decisions](decisions.md), and what was measured is in [the findings](findings.md).

## 1. The idea: we bring our own switch

A vSwitch works well because all nodes of a cluster share one network segment. So every cluster gets a segment of its own, on whatever machines it has:

- **The mesh:** WireGuard from every machine of the cluster to every other. It encrypts all that passes between two machines.
- **The segment:** one VXLAN per cluster inside that mesh. Nodes keep their addresses in `10.32.<id>.0/24`, and see one flat network, as on a vSwitch.

Apps and Services don't notice what machine or provider is below. The nodes do: each has a route per machine that rents public IPs.

| Kind of machine | Who runs the mesh and the segment                                                                     |
| --------------- | ----------------------------------------------------------------------------------------------------- |
| Hypervisor      | The hypervisor, which puts the bridge its VMs are plugged into on the segment. The VMs notice nothing |
| Native host     | Talos, from its own config                                                                            |

What the two kinds are is defined in [§8](#8-what-the-topology-says). A cluster on one hypervisor needs no mesh: its bridge is the segment.

## 2. The kinds of cluster

### Hypervisors, at any provider

```mermaid
flowchart TB
  v(["Visitor"]) -->|"198.51.100.8"| A
  subgraph A ["Hypervisor A, rents 198.51.100.8"]
    ga["Way in and out<br>for its own IPs"] --- ba["The cluster's bridge"]
    ba --- a1["VM"]
    ba --- a2["VM"]
  end
  subgraph B ["Hypervisor B, rents 203.0.113.8"]
    gb["Way in and out<br>for its own IPs"] --- bb["The cluster's bridge"]
    bb --- b1["VM"]
  end
  ba <==>|"segment, inside the mesh"| bb
```

### Mixed

```mermaid
flowchart TB
  subgraph A ["Hypervisor A"]
    ba["The cluster's bridge"] --- a1["VM, control plane"]
    ba --- a2["VM, worker"]
  end
  subgraph C ["Native host C"]
    bc["Talos's own bridge"] --- c1["The node itself, worker"]
  end
  ba <==>|"segment, inside the mesh"| bc
```

### Native hosts only

```mermaid
flowchart LR
  C["Native host C<br>control plane"] <==> D["Native host D<br>worker"]
  D <==> E["Native host E<br>worker"]
  C <==> E
```

Each line is the segment, inside the mesh. No machine is a hub.

### On a vSwitch, once it has moved

```mermaid
flowchart TB
  r["The vSwitch's gateway"] <-->|"public IPs only"| F
  subgraph F ["Each hypervisor"]
    f["Filter"] --- br["The bridge"] --- vm["VMs"]
  end
  br <==>|"node traffic: segment, inside the mesh"| O["The other hypervisors"]
```

The public IPs stay on the vSwitch, where they move to another node by themselves. Only the traffic between nodes changes roads. The mesh runs between the hypervisors' main addresses, not over the vSwitch.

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

That is the path under `Cluster` with direct server return, with every role on a machine of its own. Often one machine has several of them. A native host that rents the IP takes the packet itself, and step 2 falls away.

- **The Service holds the public IP itself,** from a Cilium pool. A worker announces it on the segment, with today's L2 announcements.
- **A machine is the way in and out for its own IPs only.** It passes the packet on unchanged: no address translation, no BGP, no gateway for all. Where the provider asks on the wire who has the IP, that machine answers, whichever node announces it on the segment.
- **The reply finds its machine by the IP it comes from.** Every node has one routing rule per machine that rents IPs, as it has one per vSwitch subnet today. A new machine changes the nodes' config, and no Service.
- **Two IPs for one Service** are listed in Cilium's annotation `lbipam.cilium.io/ips`, on two machines. That is the one case where a user names an IP.
- **The second IP survives a machine only while most of the control planes are up.** A node may announce an IP only while it reaches the API. So the way out takes three machines with a control plane each: with two, one of them always takes the majority with it.

| `externalTrafficPolicy`         | IP rented with a hypervisor  | IP rented with a native host                 | The pod sees                                                            |
| ------------------------------- | ---------------------------- | -------------------------------------------- | ----------------------------------------------------------------------- |
| `Local`                         | Serves                       | **Serves only when the pod is on that host** | The client                                                              |
| `Cluster`                       | Serves, spread over all pods | Serves, spread over all pods                 | The client only when the pod is on the node that takes the packet first |
| `Cluster`, direct server return | Serves, spread over all pods | Serves, spread over all pods                 | The client                                                              |

- **The gap under `Local` is Kubernetes' own rule:** a node with no pod refuses the traffic, and a native host is the entrance and a node at once. The user gets a warning that names the Service, the IP and the way out. It has to reach someone who deploys through Flux, so a message from `kubectl` alone isn't enough.
- **The Gateway starts with `Cluster` and direct server return** on a cluster with such IPs.

## 4. What a native host needs

Talos makes the mesh, the VXLAN, a bridge and the node's link to it from its own config. The rest is ours.

### To join

- **The list of peers.** Talos's VXLAN link takes one address, not a list. A small static pod of ours fills in the rest. The kubelet starts it with no API server and no Cilium, it needs `NET_ADMIN` and the host's network, and the peers stay when it is gone. It goes the day Talos takes a list.
- **A start with the first peer down.** Our nodes know the API by the control planes' node addresses, so they need the segment to find it. The pod has the whole list in its config and shouldn't need the API. The trial's nodes used a public address, so iteration 3 tests it.
- **One answer per address.** The machine has two links on the segment, and Linux answers ARP for both on either. `arp_ignore=1` stops that.
- **The right node address.** A machine that rents IPs has a second address on the segment, as a gateway. It is never picked as the node's or `etcd`'s.
- **Cards that Cilium doesn't know.** Cilium manages the cards that match `enp+`; a machine's may be `eno1`. The provider's card must be among them, or replies leave with the pod's private address. A card that nothing matches is an error at `cluster sync`.
- **Announcements on the segment only.** The policy names the segment's link. Otherwise the machine would claim every machine's public IPs on its provider's network.
- **A first start that isn't open.** Talos without a config takes one from anyone who reaches it. So the config, which holds the cluster's secrets, is on the machine before its first start on the internet, and is never sent to a machine that waits for one.
- **A way to the machine that doesn't use the segment.** A mistake in the mesh cuts off the Talos API too. The way is there from the first machine on, and is not open to everyone.

### To be closed on the provider's side

- **NodePorts.** Cilium takes their traffic before Talos's firewall sees it. Its `nodePort.addresses` limits them to the node network, and a `hostPort` with them; it was not tried. By the source it misses a `hostPort` that names the public address as its `hostIP`, so that one is refused another way.
- **Forged packets,** in the table of [§5](#5-encryption-and-forged-packets).
- **The proof:**
  1. The cluster has a NodePort Service, a public Service, and pods with a `hostPort`, with and without a `hostIP`. All accept the outside.
  2. From the internet, a scan of the machine's public addresses finds the mesh, what the public Service publishes, and on a control plane 6443 and 50000. Nothing else.
  3. From a neighbour on the provider's network, the node addresses answer nothing.
  4. From another node, the NodePort answers.

## 5. Encryption, and forged packets

**The goal is one encryption, the mesh.** It covers everything between machines, control planes included. But strict ingress goes with Cilium's own, and that is what refuses packets that pretend to come from a pod.

- **Clusters of hypervisors only** can do without, because the hypervisor refuses forged addresses first. They drop Cilium's encryption in iteration 11.
- **Clusters with native hosts keep it for now,** until something else is shown to refuse the same packets ([the decision](decisions.md#clusters-with-native-hosts-keep-ciliums-encryption-for-now)).
- **v0.4.0 runs both everywhere.** Between hypervisors that gave 0.67 to 0.71 Gbit/s in the trial, against 0.77 to 0.93 as it is today, on one busy processor.

| A forged packet                                                            | What refuses it                                                                                                                                                                                                                                                                                                                    |
| -------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| From the internet, at a hypervisor                                         | The hypervisor. In go only packets for that cluster's own IPs, and never from the platform's ranges: nodes, way out, pods, Services, mesh. Out go only packets from those same IPs                                                                                                                                                 |
| On the vSwitch                                                             | The hypervisor's filter on the VLAN. It lets through the cluster's public IPs, ARP for them and the gateway, and the ICMP errors that belong to them. It refuses the platform's ranges and all else, unknown nodes too                                                                                                             |
| At a native host, from a pod's address straight to a pod                   | Cilium's strict ingress, only while its encryption is on                                                                                                                                                                                                                                                                           |
| At a native host, any other, whatever it claims to be and wherever it goes | **Unresolved** until iteration 4 shows it, and again in 5 with public IPs ([question 1](questions.md#before-iteration-3)). Candidates, both untried: `rp_filter=1` on the provider's card, and Talos's `NetworkLinkIngressConfig`, which drops what isn't addressed to the machine. Cilium may take a packet before either sees it |

**None of this has been tried.** It is reasoning from the source, so each row is a required test of the iteration that builds it: 2, 12, 4, and 4 with 5. The first runs again in 11, with Cilium's encryption off. Each forged packet is sent to a pod, to the node and to a public IP. For every test of a refusal, the port scan included:

- **It first gets through with the protection off.** Otherwise the test proves nothing.
- **For UDP, something answers.** A closed port and a silent one look the same.
- **A forged ARP answer is tried where the sender shares the wire:** on a native host's provider network and on the vSwitch.

## 6. The keys

Cilium makes its keys by itself. The mesh's are ours to manage: one per machine and cluster.

| Question       | Answer                                                                                                                                                                                        |
| -------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Made**       | By `autark8s`, on the admin's workstation, when a machine joins a cluster                                                                                                                     |
| **Kept**       | The private half in the project, under `talos/<cluster>/`, encrypted to the admins, like Talos's own secrets. The public half in plain text beside it                                         |
| **Also on**    | The machine: on a hypervisor in a file only root reads; on a native host in Talos's config, so also in the encrypted OpenTofu state. A native host's drive isn't encrypted before iteration 9 |
| **Replaced**   | The machine gets its new key, then every other machine gets the public half. In between it is off the segment. For how long was not measured                                                  |
| **Taken away** | The other machines drop it at their next run. One that was away still trusts the old key when it comes back, so the command keeps naming it until it has had its run                          |

**Replacing a key cuts the link it travels on.** If a step fails half-way, the machine can't be reached over the segment. A hypervisor is reached by SSH at its own address; a native host by the way of [§4](#to-join). Talos can also undo a change after a set time (`talosctl apply-config --mode try`).

What someone can do from a machine they broke into:

| They have           | They can                                                                                                                                             |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| A VM that is a node | Hold no mesh key. Still be on the segment: pose as another node of that cluster, and read or change traffic between nodes that has no TLS of its own |
| A native node       | The same, and take its key away and use it until the others drop it                                                                                  |
| A hypervisor        | The same for every cluster with a VM or an IP there, and read its VMs' memory                                                                        |

- **What holds:** a key opens one cluster's segment, never another's. The kernel doesn't see to that where a hypervisor carries two clusters, so the hypervisor takes a cluster's VXLAN from that cluster's mesh link only. The API, `etcd`, the kubelet and the Talos API ask for a certificate or a login of their own.
- **What doesn't:** the mesh says which machine a packet came from, not which node. Inside a segment, nodes trust each other's addresses.

## 7. Sizes and limits

- **MTU 1390 on the segment,** where the machines reach each other over IPv4 at 1500. Over IPv6 it is 1370, by arithmetic. One value holds for the whole cluster, nodes included. A path below 1500 needs less, and only a real network shows it.
- **Two machines both behind NAT can't connect,** unless one forwards a port.
- **At most nine machines of a cluster rent public IPs.** Each needs an address on the segment, and `10.32.<id>.1` to `.9` are the free ones.
- **A handful of machines,** not a hundred: each has every other as a peer.
- **All traffic of an IP goes through one node,** as on a vSwitch today. When that node dies, the IP is away for about 15 seconds.

## 8. What the topology says

A host's file says which `type` the host is:

- **`hypervisor`** runs nodes as VMs.
- **`native`** runs Talos itself, and is one node of a cluster. That is a native node, and it has no sizes.

Left out, it means `hypervisor`, so existing files stay as they are. `host add` writes it for new hosts. "Bare metal" is something else, a physical server: most hypervisors are bare metal too, and a rented cloud VM that runs Talos is a native host.

`type` and its two values are settled. The other new field names are examples, and are settled with the iteration that adds them:

```yaml
# topology/hosts/shelf-1.yaml
name: shelf-1
type: native # hypervisor | native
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
      shop-worker-2: { host: shelf-1, ip_last_octet: 20 } # the whole host
```

**No field asks for the mesh.** A cluster with several machines and no vSwitch file is on it. Today the `topology` module refuses VMs on two hosts with no vSwitch. Its members are the cluster's `hosts`, so a host with a public IP and no node is one too.

## 9. The iterations

Breadth first: every kind of cluster works before one is made comfortable. Each is one pull request, proven live, and its scenarios are written when it is next.

### v0.4.0

| #   | An adopter can                                                                                                | Issue                                                  |
| --- | ------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------ |
| 1   | Run a cluster across two hypervisors at any provider                                                          | [#134](https://github.com/a-h-i/autark8s/issues/134)   |
| 2   | Serve the public from an IP rented with a hypervisor, and keep serving from a second when one hypervisor dies | [#1932](https://github.com/a-h-i/autark8s/issues/1932) |
| 3   | Add a native host as a worker. Not released without 4                                                         | [#135](https://github.com/a-h-i/autark8s/issues/135)   |
| 4   | Leave that host on the internet: its provider's side is closed                                                | [#135](https://github.com/a-h-i/autark8s/issues/135)   |
| 5   | Serve the public from an IP rented with that host                                                             | [#1932](https://github.com/a-h-i/autark8s/issues/1932) |
| 6   | Run a cluster of native hosts only                                                                            | [#135](https://github.com/a-h-i/autark8s/issues/135)   |
| 7   | Grow and shrink a running cluster, and replace keys, while it serves                                          | [#134](https://github.com/a-h-i/autark8s/issues/134)   |

Up to 6 they make new clusters. Changing a running one is 7.

1. **Across two hypervisors.** _Holds:_ the mesh, the segment, the keys, the hypervisor's firewall, MTU 1390. Cilium's values stay as they are. _Shown by:_ a cluster made by today's commands on two hypervisors with no shared network; pods reach each other; both reboot and it comes back. With two clusters on them, a packet with one's key and the other's segment number is refused. The live test starts here ([§10](#10-the-live-test)).
2. **An IP with a hypervisor.** _Holds:_ the hypervisor as the way in and out, its rules of [§5](#5-encryption-and-forged-packets), the pools and the checks that know them, the reply rules. _Shown by:_
   - The unchanged Gateway answers on it, also when the hypervisor has no node of the cluster.
   - With three hypervisors and a control plane on each, a Service with two IPs keeps answering on one of them, whichever is switched off.
   - A cluster reaches the public IP of another on the same hypervisor.
   - The hypervisor's new address on the segment opens nothing, SSH included.

   _Watch:_ some providers route the IP to the machine, others ask on the wire who has it. Only the first was tried, and both have to work. At home, visitors come from private addresses, so only the platform's own ranges are refused. Public traffic must not fill the hypervisor's connection table, which all its clusters share. The routing tables' numbers stay clear of the vSwitch's, which start at 210.

3. **A native worker joins.** _Holds:_ [what it needs to join](#to-join), with Talos installed by hand. _Shown by:_ a pod there reaches the others and answers on a hypervisor's IP; it joins and starts with its first peer off. _Watch:_ the drive isn't encrypted yet, so a cluster that holds `customer` data refuses such a host.
4. **Its provider's side is closed.** _Holds:_ [NodePorts and forged packets](#to-be-closed-on-the-providers-side). _Shown by:_ the proof there, and the last two rows of [§5](#5-encryption-and-forged-packets). _Watch:_ if neither candidate refuses the last row, the line stops: v0.4.0 then has no native hosts until something does.
5. **An IP with a native host.** _Holds:_ the way in on Talos, the Gateway's start with `Cluster` and direct server return, the warning about `Local`. _Shown by:_ the table of [§3](#3-public-ips), cell by cell, and the scan and the forged packets again, now with public IPs. _Watch:_ an IP that the provider asks for on the wire, while another node announces it on the segment.
6. **Native hosts only.** _Holds:_ control planes on native hosts, whose API answers with no host proxy ([#153](https://github.com/a-h-i/autark8s/issues/153)); a lost machine replaced under a new key, and the old key dropped. They run no apps, as everywhere. _Shown by:_ three control planes and a worker lose power at once and come back; one is lost and replaced. _Watch:_ which machine each one names as its first peer.
7. **Machines and keys change.** _Holds:_ joining and leaving a running cluster; the step from one hypervisor to two, with the nodes' MTU from 1400 to 1390; a key replaced; a hypervisor's peer that is down shows in the dashboards and alerts. A native host's peers follow with its metrics, in 10. _Shown by:_ requests go on through each of these; a retired machine's key opens nothing once the command names no machine as missing. _Watch:_ a Service that lists an IP by name keeps asking for it when its machine leaves, so the command names such Services first.

**Real servers come after 1, not at the end:** two of them, at a provider with no vSwitch, each with an extra public IP. 1 to 5 run there. For 3 to 5 one of the two is reinstalled as a native host, and only after the proof of 4 has passed on VMs: no such host is on a provider's network before that, so 3 and 4 run there together. On VMs stay the loss of one hypervisor of three in 2, all of 6, which needs four machines, and 7. What may be rented is in [the decisions](decisions.md#two-servers-are-rented-once-iteration-1-works).

### Later in v0.4.x

| #   | An adopter can                                                                         | Issue                                                |
| --- | -------------------------------------------------------------------------------------- | ---------------------------------------------------- |
| 8   | Install Talos on a machine with one command, from whatever Linux it runs               | [#151](https://github.com/a-h-i/autark8s/issues/151) |
| 9   | Encrypt a native host's drives without a TPM, and hold customer data                   | [#154](https://github.com/a-h-i/autark8s/issues/154) |
| 10  | See a native host's metrics, and its broken links                                      | [#155](https://github.com/a-h-i/autark8s/issues/155) |
| 11  | Get more speed between hypervisors: only the mesh encrypts, on clusters of hypervisors | [#134](https://github.com/a-h-i/autark8s/issues/134) |
| 12  | Move a running cluster from a vSwitch to the one design                                | [#134](https://github.com/a-h-i/autark8s/issues/134) |
| 13  | Add a machine outside the vSwitch to such a cluster                                    | [#134](https://github.com/a-h-i/autark8s/issues/134) |

- **11** first needs [question 4](questions.md#before-iteration-11), on direct server return and large transfers. A check refuses Cilium's encryption off on any other kind of cluster. The base Cilium values are shared by every cluster, so they change last.
- **13** is the one mix of requirement 1 that v0.4.0 leaves out, and [question 5](questions.md#before-iterations-12-and-13) may show that it doesn't work.
- **Until 12** there are two kinds of network to run and test. In return, no cluster on a vSwitch changes before the mesh has served on real servers.

### Iterations 11 and 12: how a running cluster changes

The order is what keeps it serving. A trial did it on two workers with ten requests a second: no node restarts, and no node changes its address.

| Step                                                                                         | In  | What breaks                                                                                                                                                  |
| -------------------------------------------------------------------------------------------- | --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 1. The nodes' MTU, 1400 to 1390                                                              | 12  | Nothing                                                                                                                                                      |
| 2. The mesh under the VMs' bridge, hypervisor by hypervisor, then the filter closes the VLAN | 12  | Nothing. **A cluster can stay here for as long as it likes**                                                                                                 |
| 3. Cilium's strict modes and node encryption off, in one roll                                | 11  | Open connections to public IPs, as at any restart of Cilium                                                                                                  |
| 4. The rest of Cilium's encryption off, in a second roll                                     | 11  | The same. **For 6 to 7 seconds pods on different machines don't reach each other, and for about 6 seconds new requests to a public IP under `Cluster` fail** |

- **To approve before 11:** the seconds at step 4 ([question 3](questions.md#before-iteration-11)). Avoiding them takes a hand edit of Cilium's own objects.
- **The way back from step 2** opens the VLAN first, then goes hypervisor by hypervisor. Done in that order it lost one request in each direction. From steps 3 and 4, Cilium's encryption comes back before the VLAN opens.
- **Not settled:** clusters on one vSwitch share one bridge on each hypervisor today, and the trial had a single cluster. Each needs a segment of its own, so a spike comes first ([question 6](questions.md#before-iterations-12-and-13)).
- **A cluster on one hypervisor** takes steps 3 and 4 only.

## 10. The live test

The design rests on young features: Talos's VXLAN link is new in 1.15, and Cilium's part isn't promised upstream. A fault here is silent, and shows between some pairs of machines only.

- **What it does:** on the dev platform it brings up each kind of cluster, with the platform's own policies and taints, and tries every path: which machine rents the IP, which node announces it, where the pod runs, TCP and UDP. It scans the ports, sends the forged packets, restarts the machines, and tries every path again.
- **When it runs:** before each release, and before a change merges that touches the mesh, the firewall, the Cilium values, or the version of Talos or Cilium.
- **It grows with the iterations:** hypervisors in 1, forged packets from 2 on, native hosts in 3 ([#156](https://github.com/a-h-i/autark8s/issues/156)).

## 11. Left to the builder

The names and numbers of links, ports and routing tables; how a machine's address on the mesh is numbered, as long as it doesn't change when another leaves; how each part is split between `host configure` and `cluster sync`.
