# A cluster on any machine: findings

Read on 2026-12-29 and 2026-12-30. Nothing here has been run.

## Talos 1.15.0

- **`WireguardConfig` takes a list of peers,** each with an endpoint and its allowed addresses. [wireguard.go](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/config/types/network/wireguard.go)
- **`VXLANConfig` is new in 1.15 and takes a local address or a multicast group, no list of peers.** [vxlan.go](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/config/types/network/vxlan.go) There is no document for a Geneve link in [the same folder](https://github.com/siderolabs/talos/tree/v1.15.0/pkg/machinery/config/types/network).
- **KubeSpan requires cluster discovery.** [kubespan.go](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/machinery/config/types/network/kubespan.go)

## Cilium 1.20.6

- **Native routing adds a route to another node's pods when no gateway is between them,** by the kernel's route to that node. A node behind a gateway is an error, or is skipped by option. So a mesh that looks like one segment may work unchanged; this is an inference. [node.go](https://github.com/cilium/cilium/blob/v1.20.6/pkg/datapath/linux/node.go#L173-L215)
- **Node-to-node encryption is off for traffic to and from control planes,** so that a worker can always publish a new key. [encryption-wireguard.rst](https://github.com/cilium/cilium/blob/v1.20.6/Documentation/security/network/encryption-wireguard.rst)
- **An L2 announcement is held per Service:** one node has the lease for a Service and all its addresses. [l2announcer.go](https://github.com/cilium/cilium/blob/v1.20.6/pkg/l2announcer/l2announcer.go#L910-L914)
- **An announcement policy selects nodes and Services, not addresses; a pool selects Services, not nodes.** [l2announcement_types.go](https://github.com/cilium/cilium/blob/v1.20.6/pkg/k8s/apis/cilium.io/v2alpha1/l2announcement_types.go), [lbipam_types.go](https://github.com/cilium/cilium/blob/v1.20.6/pkg/k8s/apis/cilium.io/v2/lbipam_types.go)
- **A Service stays reachable where it isn't announced.** The docs say so as a warning about the interface selector. [l2-announcements.rst](https://github.com/cilium/cilium/blob/v1.20.6/Documentation/network/l2-announcements.rst)
- **A Service gets one IPv4 address by itself, and several when it lists them** in `lbipam.cilium.io/ips`. Services with the same sharing key share addresses when their ports differ; across namespaces both must allow it. [lb-ipam.rst](https://github.com/cilium/cilium/blob/v1.20.6/Documentation/network/lb-ipam.rst), [lbipam.go](https://github.com/cilium/cilium/blob/v1.20.6/operator/pkg/lbipam/lbipam.go#L1003-L1030)
- **Services share an address only with the same `externalTrafficPolicy`,** and under `Local` only with the same, non-empty selector. [service_store.go](https://github.com/cilium/cilium/blob/v1.20.6/operator/pkg/lbipam/service_store.go#L88-L140) Envoy Gateway makes its Service `Local` unless told otherwise (`kubernetes/controllers/envoy-gateway/crds.yaml`).
- **NodePorts answer on the addresses `nodePort.addresses` names;** left out, on one address of each device, preferably a private one. [values.yaml](https://github.com/cilium/cilium/blob/v1.20.6/install/kubernetes/cilium/values.yaml#L2610-L2620)

## Kubernetes and Linux

- **`MutatingAdmissionPolicy` is on by default from Kubernetes 1.36.** It acts on a write, and never on a Service that already exists. [kube_features.go](https://github.com/kubernetes/kubernetes/blob/v1.37.0/pkg/features/kube_features.go)
- **A route with several next hops can skip one whose neighbour is known to be gone,** with `net.ipv4.fib_multipath_use_neigh`, off by default. A neighbour the kernel has no entry for counts as reachable, so a dead VM can still be chosen. It never sees a broken service in a live VM. [fib_semantics.c](https://github.com/torvalds/linux/blob/v7.0/net/ipv4/fib_semantics.c#L2138-L2163)

## Providers

- **Hetzner routes an extra subnet to the server's main address.** An extra single address has the same configuration on the router as the main one. [Additional IP addresses](https://docs.hetzner.com/robot/dedicated-server/ip/additional-ip-adresses/)
- **Hetzner's failover IP moves between servers through its API in 90 to 110 seconds.** [Failover](https://docs.hetzner.com/robot/dedicated-server/ip/failover/)
- **Not read:** OVH's pages on extra addresses, which don't load without a browser.
