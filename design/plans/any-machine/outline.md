# A cluster on any machine: outline

Status: approved 2026-12-31

**v0.4 stands for:** your cluster runs on any machines you have, wherever they are.

**Why:** today a cluster that spans hosts, or takes a public address, needs a Hetzner vSwitch. Whoever rents elsewhere, or owns their machines, gets one host and no public address. A machine with no room for a hypervisor can't be a node at all.

## The seven requirements

Agreed by the maintainer on 2026-12-30:

1. **Every mix works the same:** hypervisors, [native hosts](design.md#8-what-the-topology-says), which run Talos themselves, or both, over a vSwitch or a mesh.
2. **A public IP isn't tied to the pods on its machine.** Traffic to it is spread over the Service's pods on any machine.
3. **Services behave as in Kubernetes:** `Cluster`, `Local`, and NodePort on the machines' own addresses, behind the firewall.
4. **The client's address can be kept** in at least one mode on every kind of cluster.
5. **Users don't place or move IPs.** Adding or removing a machine changes no Service.
6. **When a machine dies, the rest keeps serving.** A Service with one IP may go dark with its machine; a second IP on another machine is the way out, as long as most of the control planes are still up. That takes three machines with a control plane each.
7. **Clusters on a vSwitch keep what they have.** The network below them may change.

## Outside this plan

- **A central gateway,** which would keep a Service's only IP alive when its machine dies. It is an optional add-on for a later v0.4.x, and nothing here stands in its way.
- **Moving an IP through a provider's API,** such as Hetzner's failover IPs.
- **A vSwitch of another provider** ([#422](https://github.com/a-h-i/autark8s/issues/422)). The mesh covers those adopters.
