# A cluster on any machine: decisions

## The network

### One VXLAN segment per cluster, over a WireGuard mesh

- **Decided (the maintainer, 2026-12-30):** each cluster has a layer 2 of its own between its machines, which stands in for a vSwitch.
- **Why:** an IP then belongs to the cluster and not to a machine, and Services, `Local`, NodePort and the client's address work as they do on a vSwitch. Trials showed it on hosts, on bare metal and on a mix.
- **Rejected:**
  - **A mesh that only routes node addresses.** An announcement doesn't cross it, so every IP needs translation, a list of machines in the Service, or BGP. Each of those breaks a [requirement](outline.md#the-seven-requirements). It was preferred because Talos's VXLAN link takes no list of peers; a small pod of ours fills it in.
  - **Geneve instead of VXLAN.** Talos has no Geneve link.

### The mesh is plain WireGuard, one per cluster

- **Decided (the maintainer, 2026-12-30):** the kernel's WireGuard, from every machine to every other, configured from the topology, with a key per machine and cluster.
- **Why:** AlmaLinux and Talos both have it. It adds no daemon and no control server, and a machine never holds a key to a cluster it isn't part of.
- **Rejected:** KubeSpan, which only Talos machines can join and which needs a discovery service. Tailscale, NetBird and the like, which need a control server before the cluster exists. One mesh for all clusters, which separates them less. IPsec, which is more to configure and debug; it comes back if WireGuard is too slow on real servers.

### Every cluster ends up on it, those on a vSwitch last

- **Decided (the maintainer, 2026-12-31):** one network for all. A vSwitch keeps its public IPs.
- **Why:** two kinds of network would be run and tested for good. A trial moved a running cluster with no failed new request in the first three steps.
- **Rejected:** leaving clusters on a vSwitch as they are.

### On the host for VMs, in Talos for bare metal

- **Decided (the maintainer, 2026-12-31).**
- **Why:** no VM changes its address when its cluster moves, and two hosts need one tunnel.
- **Rejected:** in Talos for VMs too. It is one way everywhere and encrypts up to the node. But two hosts with five VMs needed 21 tunnels, and pods on a moved worker were away for up to 95 seconds or more.
- **Accepted:** two ways to maintain, and a filter on the host that becomes a security boundary.

### Only the mesh encrypts

- **Decided (the maintainer, 2026-12-31):** Cilium's encryption and its strict modes go once a cluster is on the mesh.
- **Why:** encrypting twice took more than half of the speed in the trial, and the mesh covers more.
- **Accepted:** a node that was broken into can read or change its own cluster's traffic that has no TLS ([the keys](design.md#6-the-keys)).
- **What limits it on bare metal:** Cilium's strict ingress is what refuses a forged pod or Geneve packet there, and it exists only with Cilium's encryption on. The plan keeps both on such clusters until something else refuses those packets. Whether that stands is [question D](questions.md#for-the-maintainer).
- **Rejected:** keeping both.

### No rolling restart of Talos nodes

- **Decided (the lead, 2026-12-31):** this plan needs none, so it isn't a part of it.
- **Why:** Talos took each change of the mesh and the MTU while running. A restart one node at a time belongs to the Talos upgrade ([#1401](https://github.com/a-h-i/autark8s/issues/1401)).

### No field asks for the mesh

- **Decided (the plan's author, 2026-12-31):** a cluster with several machines and no vSwitch file is on it.
- **Why:** the topology already says so, and a field would be one more thing to set wrong.
- **Rejected:** a `network: mesh` field.

### The keys live in the project

- **Decided (the plan's author, 2026-12-31):** encrypted to the admins, and not only on the machine that uses them.
- **Why:** a machine can be rebuilt from the repo, as everywhere else.
- **Accepted:** every admin can read them.

## Public IPs

### Each machine is the way in and out for its own IPs

- **Decided (the maintainer, 2026-12-30):** it passes the packet to the segment unchanged. The Service holds the IP from a pool, a node announces it, and the reply follows a rule per machine.
- **Why:** nothing translates, so the client's address stays, and no one machine carries everything.
- **Rejected:**
  - **Translating to a private address at the edge.** With the pod on another machine, either the client's address is lost or the reply leaves by the wrong machine.
  - **The machines' IPs listed on every Service.** Sharing them forces `Cluster`, and the list changes with every machine.
  - **BGP from Cilium to the hosts.** It needs a routing daemon on every host, and doesn't bring the reply back by itself.
  - **MetalLB.** It does what Cilium already does here.
  - **A proxy in the cluster.** Pods lose the client's address unless they speak its protocol, and UDP is harder.
  - **Cilium or our own eBPF on the hosts.** A cluster would control its host's network, or we would feed it every Service.
  - **A central gateway for all IPs,** as the base. It is one more thing to fail, and bare metal has no host to run it on. It can be an add-on later.

### A Service with one IP goes dark with its machine

- **Decided (the maintainer, 2026-12-30).** Who needs more lists a second IP, on another machine.
- **Why:** the provider sends the IP to that machine only.
- **What it takes:** most of the control planes still up. Without the API no node may announce an IP, so a second one on two hosts doesn't survive the host that holds the majority.

### `Local` on an IP rented with bare metal

- **Decided (the maintainer, 2026-12-30):** it serves only when the pod is on that machine, and the user is warned.
- **Why:** that is what `Local` means in Kubernetes, and `Cluster` with direct server return keeps the client's address too.
- **Rejected:** taking the provider's card out of Cilium, because replies then left with the pod's private address. A second router beside Cilium on each machine, because nobody has needed it yet.

### Today's label

- **Decided (the maintainer, 2026-12-30):** a Service asks with `autark8s.org/public-address: "true"`, on every kind of cluster.
- **Why:** existing manifests stay as they are, and a chart's `LoadBalancer` Service takes no public IP by accident.
- **Rejected:** names for sets of IPs, because Cilium's annotation covers who needs a certain one. No label.

## Bare metal

### A host file that says it runs Talos

- **Decided (the maintainer, 2026-12-30):** a bare-metal machine has a file in `topology/hosts/`, and a cluster places a node on it without sizes.
- **Rejected:** a folder of its own. Address, region and hardware are the same facts for both kinds.

### Control planes run no apps

- **Decided (the maintainer, 2026-12-30):** the taint stays on every kind of machine. A bare-metal machine can be a control plane or a worker.
- **Why:** a small setup mixes: its control planes are VMs, and its bare metal takes the apps.

## The work

### Breadth before depth

- **Decided (the maintainer, 2026-12-30):** every kind of cluster works before one is developed further.
- **Why:** a part built to the end on its own can break the direction of another.
