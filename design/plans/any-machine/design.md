# A cluster on any machine: design

Status: draft

## 1. What changes for an adopter

Today a cluster that spans hosts, or takes a public address, needs a Hetzner vSwitch. After this, its machines only need to reach each other over IP. Clusters with bare metal are always on a mesh here, never on a vSwitch.

| Shape                                  | Today         | After                       |
| -------------------------------------- | ------------- | --------------------------- |
| Hypervisor hosts on a vSwitch          | Works         | The same, nothing to change |
| Hypervisor hosts with no vSwitch       | One host only | Works                       |
| Hypervisor hosts and bare metal, mixed | No            | Works                       |
| Bare metal only                        | No            | Works                       |

## 2. The idea: two promises

A cluster doesn't know what machine or provider it runs on. It asks for two things, and each kind of machine or network only has to deliver them:

1. **Every node has an address in `10.32.<id>.0/24` and reaches every other node by it.**
2. **A public address arrives at some worker of the cluster.**

```mermaid
flowchart TB
  subgraph same ["The same on every cluster"]
    apps["Apps, Services, Gateway"]
    cilium["Cilium: pods, policies, load balancing, WireGuard"]
    promise1["Promise 1<br>node addresses reach each other"]
    promise2["Promise 2<br>a public address arrives at a worker"]
    apps --> cilium
    cilium --> promise1
    cilium --> promise2
  end
  subgraph differs ["What differs"]
    switch["vSwitch<br>shared layer 2"]
    mesh["Mesh<br>WireGuard between machines"]
    announced["Announced<br>any worker answers for it"]
    routed["Routed<br>the provider sends it to one machine"]
  end
  promise1 --> switch
  promise1 --> mesh
  promise2 --> announced
  promise2 --> routed
```

**This is the test for every iteration:** a change above the promises must not ask which machine or network is below. A change below them must keep both.

## 3. Promise 1: the mesh

Where a cluster's machines share no vSwitch, each cluster has a mesh of its own: plain WireGuard from the Linux kernel, from every machine to every other, configured from the topology.

```mermaid
flowchart LR
  subgraph hostA ["Host A, hypervisor"]
    a1["VM 10.32.3.10<br>control plane"]
    a2["VM 10.32.3.11<br>worker"]
    wa(["WireGuard, cluster 3"])
    a1 --- wa
    a2 --- wa
  end
  subgraph hostB ["Host B, hypervisor"]
    b1["VM 10.32.3.12<br>worker"]
    wb(["WireGuard, cluster 3"])
    b1 --- wb
  end
  subgraph metal ["Machine C, bare metal"]
    wc(["Talos's own WireGuard<br>10.32.3.20, worker"])
  end
  wa <--> wb
  wa <--> wc
  wb <--> wc
```

- **A machine carries its own nodes' addresses.** A host does it for its VMs, a bare-metal machine for itself. Each peer's entry lists the node addresses on that machine, so one machine can't use another's.
- **The VMs notice nothing.** Their node network still looks like one segment: the host answers for the nodes that are elsewhere, and has no address in it itself.
- **Cilium runs on top,** with its own WireGuard as today. It can't replace the mesh: its packets are addressed to node addresses, and something has to carry those first. etcd and the kubelet also run before it.
- **The mesh covers what Cilium leaves out.** Cilium doesn't encrypt node traffic to and from control planes. On the mesh everything between two machines is encrypted.

## 4. Promise 2: public addresses

Who gets the packet is up to the provider, and that decides the way in:

```mermaid
flowchart LR
  subgraph vs ["On a vSwitch, as today"]
    direction LR
    r1["Provider's router<br>asks who has it"] --> w1["The worker that answers<br>Cilium's L2 announcement"] --> p1["Any pod<br>of the Service"]
  end
  subgraph nv ["Without a vSwitch"]
    direction LR
    r2["Provider's router<br>sends it to one machine"] --> h2["Hypervisor host<br>routes it to its own<br>workers of that cluster"] --> w2["Worker VM"] --> p2["Any pod<br>of the Service"]
    r2 --> m2["Bare metal<br>is the worker itself"] --> p2
  end
```

Without a vSwitch:

- **An extra IP belongs to one cluster and one machine,** and the topology says so. VMs of several clusters can share a host: each address goes only to its own cluster's workers.
- **Cilium announces nothing.** An announcement ties a whole Service to one node, and nobody asks for it here. Cilium serves a Service's address on every node that receives it.
- **The reply leaves by the machine the request came in by,** because only that machine's provider accepts it.
- **A Service holds all of the cluster's IPs at once,** one or more on each machine. When a machine dies, its IPs go dark and the others keep serving. The advice is an extra IP on at least two machines, and all of them in DNS.

### What a user writes

What they write today: a `LoadBalancer` Service with the label `autark8s.org/public-address: "true"`.

```mermaid
flowchart LR
  topo["Topology<br>the cluster's extra IPs<br>by machine"] -->|"autark8s cluster sync"| input["lb-pools.yaml"]
  input --> rs["ResourceSet"]
  rs --> pool["Cilium address pools"]
  rs --> pol["Admission policy"]
  svc["The user's Service<br>with today's label"] --> pol
  pol -->|"adds the cluster's IPs"| svc2["Service with all IPs"]
  pool --> svc2
```

- **Services share the IPs by port:** the Gateway on 443, git over SSH on 22. Cilium allows it only between Services with the same `externalTrafficPolicy`, and under `Local` only when they select the same pods. So these Services use `Cluster`.
- **The price of `Cluster`: a pod sees a node's address, not the client's.** Direct server return keeps the client's address on a vSwitch, and can't here, because the reply would leave by another machine. A Gateway that must see its clients uses `Local`, with a proxy on every worker that receives an IP, and shares its IPs with no other Service.
- **A Service that lists its own IPs keeps them,** in Cilium's annotation `lbipam.cilium.io/ips`. Two Services that want the same port both do this.
- **The policy marks the lists it writes,** so that it can write them again when the cluster's IPs change, and leaves a user's own list alone. It acts only when a Service is written, so something has to write existing Services again after a change ([question 5](questions.md)). The Gateway's own Service needs no policy: autark8s sets its list where it configures the Gateway.
- **On a vSwitch** a labelled Service gets one free address, as today.

## 5. What the topology says

Three additions. The field names are examples, and each lands with the iteration that uses it:

```yaml
# topology/hosts/shelf-1.yaml
name: shelf-1
runs: talos # what runs on the machine; hypervisor when left out
address: 203.0.113.7
```

```yaml
# topology/clusters/shop.yaml
network: mesh # instead of being listed in a vSwitch file
public_addresses:
  host-a: [198.51.100.8]
  shelf-1: [203.0.113.8]
node_pools:
  workers:
    role: worker
    nodes:
      shop-worker-1: { host: host-a, vcpu: 4, ip_last_octet: 11 } # a VM, with its sizes
      shop-worker-2: { host: shelf-1, ip_last_octet: 20 } # the whole machine
```

- **A bare-metal machine is a host file** that says it runs Talos. A cluster places a node on it as on any host, without sizes.
- **Control planes and workers go on either kind.** The control-plane taint stays: where machines are few, the control planes are VMs and the bare metal takes the apps.

## 6. The parts

| Part                                             | Delivers                                              | Issue                                                  |
| ------------------------------------------------ | ----------------------------------------------------- | ------------------------------------------------------ |
| 1. [Mesh](parts/mesh.md)                         | Promise 1 without a vSwitch                           | [#134](https://github.com/a-h-i/autark8s/issues/134)   |
| 2. [Public addresses](parts/public-addresses.md) | Promise 2 without a vSwitch                           | [#1932](https://github.com/a-h-i/autark8s/issues/1932) |
| 3. [Bare metal](parts/bare-metal.md)             | A machine that keeps both promises with no host below | [#135](https://github.com/a-h-i/autark8s/issues/135)   |

## 7. The order: breadth before depth

All parts move together, one wave at a time. A wave takes every part one step further, and no part starts the next wave before all have finished this one. So a choice in one part meets the other two while it is still cheap to change.

| Wave                 | Mesh                                         | Public addresses                                     | Bare metal                                                |
| -------------------- | -------------------------------------------- | ---------------------------------------------------- | --------------------------------------------------------- |
| 0. The test          | Cilium works over it; its cost is measured   | An IP reaches a Service on both kinds of machine     | A Talos machine is in the same cluster                    |
| 1. It works          | A cluster on two hosts, made by the commands | One IP on one machine of each kind reaches a Service | One worker joins, installed by hand                       |
| 2. It survives       | A machine joins and leaves, a node moves     | IPs on several machines; a worker or a machine dies  | A control plane; a machine is upgraded, lost and replaced |
| 3. Others can run it | Keys are replaced, faults are visible, docs  | Every way a provider delivers an IP, docs            | Installed by a command, encrypted, monitored, docs        |

**Wave 1 ends in one proof that all parts share:** the mesh first, then a bare-metal worker in it, then one Gateway that answers on an IP of each kind of machine.

**A wave is finished when every shape still works,** in one run on the dev platform:

| Shape                         | Wave 1    | Wave 2                        | Wave 3     |
| ----------------------------- | --------- | ----------------------------- | ---------- |
| Hypervisor hosts on a vSwitch | Unchanged | Unchanged                     | Unchanged  |
| Hypervisor hosts on a mesh    | Serves    | Serves through a lost host    | Documented |
| Mixed, on a mesh              | Serves    | Serves through a lost machine | Documented |
| Bare metal only, on a mesh    | Not yet   | Serves through a lost machine | Documented |

What the test of wave 0 has to answer is in [questions.md](questions.md). If its first answer is no, the design changes before anything is built.

## 8. Outside this plan

- **A switch of another provider, or your own:** the vSwitch file accepts only Hetzner's values ([#422](https://github.com/a-h-i/autark8s/issues/422)). The mesh covers those adopters.
- **Bare metal on a vSwitch.** Talos can join a VLAN by itself, and nothing here stands in the way.
- **An IP that moves to another machine by itself,** through a provider's API or BGP. Both would fit under promise 2.
- **Clusters across locations.** A mesh makes one possible, and the advice stays [one location per cluster](../../networking/clusters-and-locations.md).
