# Clusters and locations

What a cluster should span, how clusters reach each other, and what every cluster keeps ready in case two are ever joined. The network inside one cluster is in [cni.md](cni.md).

## 1. Keep a cluster in one location

**This is a recommendation.** No check enforces it, and the topology accepts a cluster whose hosts are in different regions. A location here means one site of a provider: hosts close enough that a round trip between them takes about a millisecond.

Why we recommend it:

- **etcd is sensitive to latency.** Every write waits for most of the control planes to store it, so the round trip between them is added to each one. etcd's own documentation says that crossing datacentre boundaries costs higher request latency, and that with longer latencies its default settings may cause frequent leader elections ([etcd's FAQ](https://etcd.io/docs/v3.5/faq/)). The API stalls during each election. etcd can be tuned for the distance, at a price: a longer election timeout takes longer to notice a leader that has failed ([etcd's tuning guide](https://etcd.io/docs/v3.5/tuning/)).
- **Everything talks to the API server.** Kubelets, controllers and operators hold connections to it and react to what it reports. Distance makes each of them slower to notice and to act. When the link breaks, the control plane stops hearing from the distant nodes, marks them unreachable, and after five minutes by default starts evicting their pods.
- **A broken link splits the cluster.** The side without most of the control planes can't change anything. Its pods keep running, but nothing there is rescheduled, scaled or rolled out until the link is back.
- **Traffic between nodes crosses the distance too.** A request can go from a pod at one site to a pod at the other and back several times. Apps that were fast become slow for no reason anyone can see in the app.
- **Storage assumes short round trips.** A replicated store pays the distance on every write ([ceph.md](../storage/ceph.md)).
- **The layer-2 network may not reach.** A cluster's nodes share one network across its hosts ([cni.md](cni.md)). Whether a provider's private network spans its sites, and at what MTU, is the provider's to say.
- **Traffic may be charged.** Some providers bill for traffic that leaves a datacentre, a zone or a region, even over their private network. Between the nodes of one cluster that includes every replicated write and every scrape. Check your provider's terms before spanning.

What to do when you need more than one location: run **one cluster per location,** and connect them in one of the two ways of [§2](#2-how-clusters-reach-each-other). Each cluster then keeps working when the link between the sites doesn't.

## 2. How clusters reach each other

- **The rule the repo follows: a cluster reaches another through its front door.** Out through its own egress, in through the other cluster's Gateway, encrypted end to end and authenticated, like any client on the internet. No host forwards traffic between clusters ([firewalls.md](firewalls.md#1-the-rules)).
- **At the app level, which is what we suggest first.** The app that must be reached exposes an endpoint, and the other clusters call it.
  - The example is observability: every cluster's Alloy writes its metrics, logs and traces to the `observability` cluster's Gateway, each with its own credential and tenant ([observability.md](../observability/observability.md#5-authentication-of-writers)).
  - The same shape fits a database with a replica at another site, or an object store both sites write to: the app's own replication, over a connection it encrypts.
  - Why first: it needs nothing from the network but a route and a name, each cluster stays independent, and what crosses between them is explicit and small.
  - The cost: every such path is built and secured per app.
- **With Cilium Cluster Mesh,** when pods in different clusters must reach each other directly: services shared across clusters, with network policy that can name the other cluster's workloads ([Cilium's documentation](https://docs.cilium.io/en/stable/network/clustermesh/intro/)).
  - The cost: the nodes of every cluster must reach each other by address, the clusters must trust each other's certificates and so form one trust domain, and a fault in the mesh is now a fault between clusters. It is more to run and to understand than an endpoint.
  - The repo doesn't set it up. What it needs from each cluster is kept ready ([§3](#3-ready-to-be-joined)).

## 3. Ready to be joined

Cluster Mesh needs some facts to differ between the clusters it joins, and those facts can't change once a cluster runs. So every cluster has them from its first day, whether or not it is ever joined.

| What                                            | How a cluster gets it             |
| ----------------------------------------------- | --------------------------------- |
| A unique name                                   | Its topology file's name          |
| A unique ID, 1 to 127                           | `id` in its topology file         |
| A pod range that overlaps no other cluster's    | From the ID: `10.(128+id).0.0/16` |
| A node network that overlaps no other cluster's | From the ID: `10.32.<id>.0/24`    |

- **One range covers every cluster's pods:** `10.128.0.0/9`, which each cluster's Cilium routes without translating addresses.
- **The service range is the same in every cluster:** `10.96.0.0/12`, which Talos sets when the repo names none. A service address means something only inside its own cluster, and Cilium's requirements for joining clusters name pod ranges and node addresses, not service ranges.
- **Why from the start:** a new ID restarts every workload, and a pod range is fixed once nodes hold their slices of it ([cni.md](cni.md#2-choices)).
