# The cluster network: Cilium

The lowest layer: how nodes and pods get addresses and reach each other, how traffic between nodes is encrypted, and how a cluster gets public addresses. What may talk to what is one layer up, in [network-policies.md](network-policies.md).

## 1. The rules

| Rule                                                                                                                                                           | Enforced by                        |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------- |
| A cluster's name and ID in its Cilium values are the ones in its topology file                                                                                 | The `cilium-cluster` check         |
| The Go inventory derives the same networks as the `topology` module                                                                                            | The `network-agreement` check      |
| Each address block of a cluster's vSwitch becomes one address pool, and only a Service labelled `autark8s.org/public-address: "true"` takes an address from it | The `lb-pools` check               |
| Pod traffic leaves a node only encrypted                                                                                                                       | Cilium's WireGuard, in strict mode |

## 2. Choices

- **Cilium does everything at this layer:** the pod network, policy, encryption, the public addresses and the view of flows. One component to run and upgrade, and one place to look when traffic doesn't pass.
  - **No second CNI.** Policy, the world deny, encryption and address announcements act only on interfaces Cilium manages, so a second driver's interfaces would be outside all of them.
  - **Its `devices` are named** (`enp+`, the VMs' virtio NICs), not detected. Detection takes only an interface with the default route or the node's address, and would leave a node's other NIC unmanaged.
- **Cilium replaces kube-proxy.**
  - **One data path.** kube-proxy's iptables or nftables rules for Services are gone, and Cilium's eBPF programs do that work alone. A packet has one path to follow, and a drop shows up in one place, Hubble.
  - **The public addresses need it:** Cilium answers ARP for them only in this mode ([§4](#4-public-addresses)).
  - **Connections inside the cluster are balanced at the socket,** when a pod connects, not per packet with address translation on the way.
  - **It opens options that kube-proxy doesn't have.** Replies that go straight back to the client, which also keeps the client's address, are one a cluster can turn on ([direct-server-return.md](direct-server-return.md)). Two more are off everywhere: Maglev's consistent hashing for traffic from outside, and load balancing in the network driver (XDP), which needs a driver that supports it. A server's own network card is more likely to than a VM's, so these gain weight if a node ever runs on a server directly.
  - **Cilium's host firewall depends on it to work as policy does elsewhere.** Without the replacement, Cilium documents that host policies are enforced on Service addresses, not on the pods behind them. The host firewall is off here for another reason ([firewalls.md](firewalls.md#2-choices)); replacing kube-proxy means this one doesn't stand in its way too.
- **Native routing, no overlay.** Nodes of one cluster share a layer-2 network, so a pod's packets go straight to its node. An overlay would take bytes from every packet on a link whose MTU is already 1400, to solve a problem this network doesn't have.
- **Cilium is installed before Flux,** by the bootstrap, because nothing schedules without a pod network. Flux then manages it ([bootstrap.md](../bootstrap.md)).
- **Every network is derived from the cluster's ID,** a number from 1 to 127 in its topology file. A cluster file holds no addresses.

  | Network | Range                |
  | ------- | -------------------- |
  | Nodes   | `10.32.<id>.0/24`    |
  | Way out | `10.33.<id>.0/24`    |
  | Pods    | `10.(128+id).0.0/16` |
  - **Why from the start:** these can't change later. A new ID restarts every workload, and a pod range is fixed once nodes hold their slices. Unique names, IDs and ranges are also what Cilium Cluster Mesh needs, should two clusters ever be joined.
  - `10.128.0.0/9` holds every cluster's pod range, and is what Cilium routes natively.

- **Every node has two NICs.** The node NIC carries traffic between nodes and pods. The way-out NIC carries the default route, through the host's NAT.
  - **Why two:** with one, a reply from a public address would follow the default route to the host, which drops it. On a NIC of its own, the public subnet gets its own route out ([§4](#4-public-addresses)). It also keeps the host out of the node network: the host has no address there.

  | Traffic                                                  | Leaves by                               |
  | -------------------------------------------------------- | --------------------------------------- |
  | Node to node and pod to pod, on one host or across hosts | The node NIC                            |
  | A node's or a pod's own connections to the internet      | The way-out NIC, through the host's NAT |
  | Replies from a public address                            | The node NIC, to the vSwitch's gateway  |

## 3. Encryption between nodes

Traffic between nodes is treated as if it crossed a public network. The provider's network isn't ours, and nodes of one cluster can sit on different hosts, joined by a network that other machines share. Encrypting from the first day also means a cluster's second host needs no rollout.

- **Encrypted without the pods knowing:** pod and node traffic by Cilium's WireGuard; the control planes' own traffic (etcd, the kubelet, the API server, the Talos API) by mutual TLS. Cilium leaves control-plane nodes out of node encryption.
  - **The API server checks metrics-server's certificate too.** cert-manager issues it, renews it, and writes it into the `APIService` as the one to trust (`controllers/metrics-server/helmrelease.yaml`). Without the check, whoever can take a node's address could answer with forged metrics. Each renewal makes a new self-signed certificate. cert-manager adds it beside the one still valid, so the API server trusts both while the replicas change over, and the old one until it expires.
- **Strict mode closes the gaps.** Traffic to `10.128.0.0/9` leaves a node only encrypted. Without it, packets to a pod whose address hasn't reached the node yet would leave in plain text. The range covers every cluster, so traffic to another cluster's pod is dropped at the sender. Strict ingress is on too.
- **Pod traffic to another node's address leaves with the node's address** (`enable-remote-node-masquerade`), so destinations and the API server's audit log see the node, not the pod.
  - Why: control planes are outside node encryption, so a pod's address would otherwise cross the shared network unwrapped on its way to one. A vSwitch accepts only a limited number of addresses per network card, and pod addresses must stay off it.
  - The cost: Talos's firewall can't tell such a pod from a node. For another node's ports, only Cilium's egress policy does ([firewalls.md](firewalls.md)).

## 4. Public addresses

A cluster that serves the public takes addresses from its vSwitch's public subnet. A cluster with no address block takes none. Cilium assigns and announces them: there is no managed load balancer, and nothing extra to run.

- **Each block is one address pool** (`configs/lb-ipam`), rendered from the cluster's `lb-pools.yaml`, which `autark8s cluster sync` writes from the topology.
- **The worker nodes answer ARP for a pool's addresses** (Cilium's L2 announcements). Control planes don't.
- **Replies leave by the node NIC,** by a routing rule from the public subnet to its gateway, on every node. The default route is on the other NIC, so without the rule a reply would leave through the host's NAT with the wrong source.
  - Each public subnet has a routing table of its own on the node, holding one default route to that subnet's gateway. A packet whose source is in the subnet is looked up there; everything else follows the node's main table.
  - The table's number comes from the subnet's position in the vSwitch file, so keep the order of the subnets in that file ([docs/project/topology.md](../../docs/project/topology.md)).
- **A vSwitch isn't tied to a host,** so a cluster keeps its addresses when it moves to another host or adds one.
- **The APIs are not on a pool address.** A cluster's API name points at every host that runs one of its control planes, and a proxy on each passes the Kubernetes and Talos ports to them ([api-proxy.md](api-proxy.md)). That costs one public address less per cluster, puts no public address on a VM, and keeps the API reachable before Cilium runs, and when it doesn't.

## 5. Hubble

Hubble's relay and UI run on every cluster, and show every flow and every policy verdict. Under default deny, policy is written and debugged from those flows, so every cluster needs them. The UI has no route: a port-forward needs no name, certificate or sign-in of its own. Radar shows the same flows as a map ([sign-in-and-roles.md](../sign-in-and-roles.md#6-radar)).

## 6. Samples

- **The addresses in `topology/`** are documentation addresses. Your vSwitch file holds your own subnet and blocks.
- **A cluster's Cilium overrides** are in `<cluster>/controllers/cilium/values.yaml`: its name and ID, and L2 announcements where it has public addresses.
