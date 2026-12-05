# Direct server return

An option for a cluster whose Gateway proxies run on more than one node. Every proxy carries traffic, each still sees the client's address, and a reply goes from the proxy's node straight to the client. The `example-forgejo` cluster runs it; the others run Cilium's default.

## 1. What it solves

A public address is announced by one node at a time ([cni.md](cni.md#4-public-addresses)). What happens to a connection that arrives there depends on the Service's `externalTrafficPolicy` and on Cilium's load-balancer mode:

|                                      | Which proxies serve               | The client's address                     | The request's path                     | The reply's path                                        |
| ------------------------------------ | --------------------------------- | ---------------------------------------- | -------------------------------------- | ------------------------------------------------------- |
| `Local`                              | Only those on the announcing node | Kept                                     | Announcing node                        | Announcing node                                         |
| `Cluster`, Cilium's default mode     | All of them                       | Lost: the proxy sees the announcing node | Announcing node, then the proxy's node | The proxy's node, then back through the announcing node |
| `Cluster`, with direct server return | All of them                       | Kept                                     | Announcing node, then the proxy's node | The proxy's node, straight to the client                |

- **Under `Local`,** nothing is forwarded, but proxies on other nodes are idle spares, and the address moves to a node that has a proxy.
- **Under `Cluster` by default,** the announcing node forwards the connection to a proxy on any node and rewrites its source to its own address, so that the reply comes back to it. Every reply takes two hops, and logs, rate limits and allow-lists by address see one node's address for every client.
- **With direct server return,** the announcing node forwards the packet unchanged, wrapped with the Service's address. The proxy's node unwraps it and replies to the client itself, from the Service's address. Compared with the default mode, the reply takes one hop fewer and the client's address survives; the request's path is the same.

## 2. The rules

| Rule                                                   | Enforced by                                                                                                                                                   |
| ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Geneve from the node network reaches every node's host | The Talos firewall rule in `talos/<cluster>/patches/all/geneve-nodes.yaml`. Without it a connection is answered only when its proxy is on the announcing node |

Nothing checks that a cluster with the Cilium values has the firewall rule: they are two files, added together.

## 3. What a cluster needs

Three things, all in the cluster's own folders. `example-forgejo` has each one.

- **Cilium's values,** in `kubernetes/infrastructure/controllers/<cluster>/cilium/values.yaml`:

  ```yaml
  loadBalancer:
    mode: dsr
    dsrDispatch: geneve
  tunnelProtocol: geneve
  pmtuDiscovery:
    enabled: true
  ```

- **The Talos firewall rule,** in `talos/<cluster>/patches/all/geneve-nodes.yaml`: UDP 6081 from the cluster's node network, `10.32.<id>.0/24`.
- **The Gateway's Service under `Cluster`,** with proxies on more than one node, in `kubernetes/infrastructure/configs/<cluster>/gateway/envoyproxy-patch.yaml`.

## 4. The choices

- **Geneve as the dispatch.** Cilium can carry the Service's address to the proxy's node in three ways. Its default, an IP option, and IP-in-IP don't work with WireGuard encryption. Geneve does, with native routing, and travels between node addresses, so it is encrypted like any other node-to-node traffic.
- **Path MTU discovery on.** A forwarded packet grows by the Geneve header. Without discovery, packets after a connection's first can exceed the link's MTU and be dropped.
- **Why the firewall rule is needed.** The Geneve packet is addressed to the proxy node's own address. Once WireGuard has decrypted it, it goes up the host's network stack, where Talos's firewall drops what it doesn't know. Neither Hubble nor Cilium's drop monitor shows that drop, because it isn't Cilium's.
- **Per cluster, not in the base.** A cluster with proxies on one node gains nothing from it, and `Local` is simpler there: nothing is forwarded, and the address follows the proxy.

## 5. What it costs

- **The reply leaves a different node than the request entered.** Anything that expects both directions on one path, such as a stateful firewall in front of the cluster, must allow that. `autark8s-prove-public-reply` captures both nodes to show it.
- **The request is still forwarded** whenever its proxy isn't on the announcing node, as in the default mode. Only `Local` forwards nothing.
- **Known limits in Cilium 1.20,** each an open issue upstream:
  - Geneve dispatch in native routing doesn't skip connection tracking, so it saves no work on the proxy's node.
  - The reply's address rewrite can use a closed connection's entry when a direct connection reuses the same addresses and ports. What that breaks in practice isn't established.
- **It depends on the two NICs per node.** The reply leaves by the node NIC with the Service's address as its source, which the vSwitch routes ([cni.md](cni.md)).

## 6. Samples

- **Which cluster runs it:** `example-forgejo`, to show the option. Take the three files out and its Gateway works under Cilium's default mode.
- **Two proxies, one per worker:** set in the same `envoyproxy-patch.yaml`.
