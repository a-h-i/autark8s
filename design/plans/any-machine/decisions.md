# A cluster on any machine: decisions

## The network

### A routed mesh, not an imitated switch

- **Decided (the maintainer, 2026-12-29):** the mesh carries node addresses by IP.
- **Why:** bare-metal Talos has to join it. Talos has WireGuard with a list of peers.
- **Rejected:** a layer 2 (VXLAN or Geneve) over WireGuard that stands in for the vSwitch's VLAN, as [#134](https://github.com/a-h-i/autark8s/issues/134) said. Talos has no Geneve link, and its VXLAN link takes no list of peers. Announcing on such a layer 2 also reaches no provider's router.

### Plain WireGuard, one mesh per cluster

- **Decided (the maintainer, 2026-12-29):** kernel WireGuard from every machine to every other, configured from the topology, with a key and a port for each cluster.
- **Why:** it adds no daemon and no control server. A machine never holds a key to another cluster's network.
- **Rejected:** KubeSpan, because only Talos machines can join and it needs a discovery service. Tailscale, NetBird and similar, because they need a control server before the cluster exists. One mesh for all clusters, because it separates them less.

### Bare metal uses the mesh too

- **Decided (the maintainer, 2026-12-29):** a cluster of only bare metal is on a mesh as well.
- **Why:** every node then has the same kind of address, so the Talos firewall's rules stay, and a hypervisor host can join later.
- **Rejected:** Cilium's WireGuard alone between public addresses. It works only while every node is bare metal.

## Public addresses

### The machine passes its extra IPs to its own workers

- **Decided (the maintainer, 2026-12-29):** an extra IP belongs to one cluster and one machine. A host routes it to that cluster's workers there, and Cilium announces nothing.
- **Why:** an announcement ties a Service, with all its IPs, to one node at a time. A Service must hold IPs of several machines at once.
- **Rejected:** the IPs as extra node addresses, because each would hang on one VM. One balancer in the cluster that all IPs are routed to, because it is a detour both ways, one place that fails for all, and needs a tunnel of its own inside the mesh.

### An IP goes dark with its machine

- **Decided (the maintainer, 2026-12-29):** nothing moves an IP to another machine. The advice is to spread IPs over machines.
- **Why:** the provider sends it to that machine only.
- **Rejected for now:** a provider's failover API or BGP. Each provider differs.

### Today's label, and no names

- **Decided (the maintainer, 2026-12-30):** a Service asks with `autark8s.org/public-address: "true"`, as today, and gets all of its cluster's IPs. One that lists IPs in `lbipam.cilium.io/ips` keeps those.
- **To be confirmed (the maintainer):** these Services use `externalTrafficPolicy: Cluster`, so that they can share IPs, and pods don't see the client's address.
- **Why:** existing clusters and manifests stay as they are, and a chart's `LoadBalancer` Service takes no public port by accident.
- **Rejected:** Services that autark8s generates for each machine, because users write their own. Named sets of IPs, because Cilium's annotation already covers two Services on one port. No label at all, because it changes what runs today.

## Bare metal

### A host file that says it runs Talos

- **Decided (the maintainer, 2026-12-29):** a bare-metal machine has a file in `topology/hosts/`.
- **Rejected:** a folder of its own. Address, region and hardware are the same facts for both kinds.

### Control planes run no apps

- **Decided (the maintainer, 2026-12-30):** the control-plane taint stays on every kind of machine. Bare metal can be a control plane or a worker.
- **Why:** a small setup mixes: its control planes are VMs, and its bare metal takes the apps.

## The work

### Breadth before depth

- **Decided (the maintainer, 2026-12-30):** all parts move together, in [waves](design.md#7-the-order-breadth-before-depth).
- **Why:** a part built to the end on its own can break the direction of another.
