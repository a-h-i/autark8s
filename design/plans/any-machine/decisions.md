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

### On the hypervisor for VMs, in Talos on a native host

- **Decided (the maintainer, 2026-12-31).**
- **Why:** no VM changes its address when its cluster moves, and two hypervisors need one tunnel.
- **Rejected:** in Talos for VMs too. It is one way everywhere and encrypts up to the node. But two hypervisors with five VMs needed 21 tunnels, and pods on a moved worker were away for up to 95 seconds or more.
- **Accepted:** two ways to maintain, and a filter on the hypervisor that becomes a security boundary.

### Only the mesh encrypts

- **Decided (the maintainer, 2026-12-31):** Cilium's encryption and its strict modes go once a cluster is on the mesh.
- **Why:** encrypting twice took more than half of the speed in the trial, and the mesh covers more.
- **Accepted:** a node that was broken into can read or change its own cluster's traffic that has no TLS ([the keys](design.md#6-the-keys)).
- **Rejected:** keeping both for good.

### Clusters with native hosts keep Cilium's encryption for now

- **Decided (the maintainer, 2026-12-31):** until something else is shown to refuse forged packets there. The goal that only the mesh encrypts stays.
- **Why:** Cilium's strict ingress is what refuses a forged pod or Geneve packet at a native host, and it exists only with Cilium's encryption on.
- **Accepted:** less speed on such clusters.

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
  - **BGP from Cilium to the hypervisors.** It needs a routing daemon on every one, and doesn't bring the reply back by itself.
  - **MetalLB.** It does what Cilium already does here.
  - **A proxy in the cluster.** Pods lose the client's address unless they speak its protocol, and UDP is harder.
  - **Cilium or our own eBPF on the hypervisors.** A cluster would control its hypervisor's network, or we would feed it every Service.
  - **A central gateway for all IPs,** as the base. It is one more thing to fail, and a cluster of native hosts has no hypervisor to run it on. It can be an add-on later.

### A Service with one IP goes dark with its machine

- **Decided (the maintainer, 2026-12-30).** Who needs more lists a second IP, on another machine.
- **Why:** the provider sends the IP to that machine only.
- **What it takes:** most of the control planes still up. Without the API no node may announce an IP, so a second one on two machines doesn't survive the one that holds the majority.

### `Local` on an IP rented with a native host

- **Decided (the maintainer, 2026-12-30):** it serves only when the pod is on that host, and the user is warned.
- **Why:** that is what `Local` means in Kubernetes, and `Cluster` with direct server return keeps the client's address too.
- **Rejected:** taking the provider's card out of Cilium, because replies then left with the pod's private address. A second router beside Cilium on each machine, because nobody has needed it yet.

### Today's label

- **Decided (the maintainer, 2026-12-30):** a Service asks with `autark8s.org/public-address: "true"`, on every kind of cluster.
- **Why:** existing manifests stay as they are, and a chart's `LoadBalancer` Service takes no public IP by accident.
- **Rejected:** names for sets of IPs, because Cilium's annotation covers who needs a certain one. No label.

## Native hosts

### `type: hypervisor | native` in the host's file

- **Decided (the maintainer, 2026-12-31):** the field says what the host is, as [the design](design.md#8-what-the-topology-says) defines it. Left out, it means `hypervisor`, and `host add` writes it for new hosts.
- **Why:** it names both kinds, it has room for a third, and existing files stay as they are.
- **Rejected:**
  - **`runs: talos`.** It says less, and has no room for a third kind.
  - **`baremetal` as the value.** Hypervisors are bare metal too, and it is wrong for a rented VM that runs Talos.

### A native host has a host file

- **Decided (the maintainer, 2026-12-30):** it has a file in `topology/hosts/`, and a cluster places a node on it without sizes.
- **Rejected:** a folder of its own. Address, region and hardware are the same facts for both kinds.

### Control planes run no apps

- **Decided (the maintainer, 2026-12-30):** the taint stays on every kind of machine. A native host can be a control plane or a worker.
- **Why:** a small setup mixes: its control planes are VMs, and its native hosts take the apps.

## The work

### Breadth before depth

- **Decided (the maintainer, 2026-12-30):** every kind of cluster works before one is developed further.
- **Why:** a part built to the end on its own can break the direction of another.

### v0.4.0 is iterations 1 to 7

- **Decided (the maintainer, 2026-12-31):** the install command, drive encryption, metrics, the single encryption and the vSwitch come later in v0.4.x.
- **Why:** with 1 to 7 every kind of cluster works, but for the one mix of 13, and it can change while it serves.

### Two servers are rented once iteration 1 works

- **Decided (the maintainer, 2026-12-31):** at about €17 to 21 a month each, plus an extra public IP each. The exact price goes to the maintainer before anything is ordered. Whether the model can have an extra IP is checked then too.
- **Why:** a real path shows the MTU, the speed and what a provider filters, while there is still time to change the design. [The lab](../remote-test-servers/README.md) plans to rent two anyway.
