# Networks

Every node, a VM on one of your hosts, has two connections: one to the other nodes of its cluster, and one to the internet. What you decide is whether a cluster needs a vSwitch.

```mermaid
flowchart TB
  subgraph host ["Host"]
    direction TB
    n1["Node"]
    n2["Node"]
    bridge["Node bridge"]
    out["Way-out bridge"]
  end
  others["The cluster's nodes<br>on other hosts"]
  internet["Internet"]
  n1 <--> bridge
  n2 <--> bridge
  n1 --> out
  n2 --> out
  bridge <-.->|"only with a vSwitch"| others
  out -->|"from the host's address"| internet
```

## The words

- **Node network:** the private network a cluster's nodes talk to each other on. Each cluster has its own range.
- **Node bridge:** a virtual switch on the host that the nodes of a cluster plug into.
- **Way-out network:** how a node starts connections to the internet. They leave with the host's address, and nothing outside can start one to a node this way.
- **vSwitch:** a provider's private network between servers. It joins the node bridges of several hosts into one network. Hetzner's name for it is the one used here for any provider's.
- **Public address:** an address from a subnet the provider routes to the vSwitch. An app is reachable from the internet on it.
- **API name:** the DNS name of a cluster's Kubernetes and Talos APIs. From outside, it leads to the hosts that run the cluster's control planes, never to a node directly.

## Which do you need?

| You want                                                                | You need                                                         |
| ----------------------------------------------------------------------- | ---------------------------------------------------------------- |
| A cluster on one host, with no public addresses for apps                | Nothing: a vSwitch is optional                                   |
| A cluster on several hosts                                              | A vSwitch                                                        |
| Public addresses for a cluster's apps                                   | A vSwitch with a public subnet, also on one host                 |
| To keep a cluster with untrusted workloads off the others' node network | A vSwitch no other cluster is on, or none if it fits on one host |

When more than one row fits, you need what each of them says.

A cluster can move to a vSwitch later. Its VMs then restart, and it is down for a minute or more.

You write no network ranges: they come from the cluster's `id`, and each VM's address from its `ip_last_octet` ([the node network](../project/topology.md#the-node-network)).

## Where to go next

- [Putting a cluster on a vSwitch](../procedures/put-a-cluster-on-a-vswitch.md).
- [What autark8s reaches outside](../project/outbound-access.md): for a firewall or a proxy in front of your servers.
- [How the networks are wired](../../design/networking/topologies.md): every bridge, address and path, drawn.
