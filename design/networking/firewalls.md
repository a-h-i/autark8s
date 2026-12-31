# The firewalls

What guards the hosts and the nodes themselves, below Cilium's policies: the host's firewall, Talos's firewall, and what does and doesn't separate clusters on a shared vSwitch. Pods and Services are guarded one layer up, in [network-policies.md](network-policies.md).

## 1. The rules

| Rule                                                                              | Enforced by                                                                                  |
| --------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| A host answers only SSH and ICMP, and the API ports where it runs a control plane | The host's nftables rules, from the Ansible role `nftables`                                  |
| Traffic between clusters never passes through a host                              | The same rules: forwarding is dropped unless it is a node's way out                          |
| A node's own ports answer only the node network                                   | Talos's firewall, with ingress blocked by default, from `tofu/modules/talos-config/patches/` |

The rendered rules have script tests; nothing offline proves them on a running host.

## 2. Choices

- **Each host's own firewall, not the provider's.** Hetzner's Robot firewall is stateless, allows ten rules per direction, and has no mature way to manage it from a repo. The host's nftables rules are a template in this repo, tested, and the same on any provider.
- **The uplink is found by an interface group, set by its permanent MAC.** Turned down:
  - **The MAC in the rules** (`ether daddr`): a VLAN someone adds to the card by hand has it too, and would reach the API ports. A packet that leaves can't be matched by the card's MAC.
  - **The gateway as next hop** (`rt ip nexthop`): it cuts the nodes off from servers in the host's own subnet, and does nothing for the API ports.
  - **The card's name, looked up when the rules load:** a card that comes later stays shut out until a reload.
  - **A fixed name for the card:** it renames the card on every host in use, and the rules would need both names until the reboot.
  - **A script that empties the group when two cards have the MAC:** that practically doesn't occur, and a script that fails closes the API ports at the next boot.
- **The host filters no ports for workloads.** A Service is reachable from outside only when it asks for a public address, and that address answers only on the Service's ports. Opening and closing host ports per app would add a second list to keep in step, and no boundary.
- **The APIs are open to the internet, with no address allow-list.** Admins come and go, and work from changing addresses, so certificates and sign-in are the control, not where a request comes from.
- **Talos's firewall stays beside Cilium,** for the nodes' own ports. It works from the moment a node boots, before the bootstrap installs Cilium, and on a node whose Cilium agent never starts.
  - The cost: two firewalls to manage. Talos's rules are few, though, and rarely need to change for a cluster.
- **Cilium's own host firewall stays off.**
  - It exists only while Cilium runs, and Talos's already guards those ports.
  - Cilium documents that its host policies don't work on a host's WireGuard interfaces, and every cluster here encrypts node traffic with WireGuard ([cni.md](cni.md#3-encryption-between-nodes)).

## 3. The host

- **Where the rules are set:** the template `ansible/ansible_collections/autark8s/host/roles/nftables/templates/autark8s.nft.j2`, which the role renders into one nftables table and loads atomically.
- **Earlier names:** a host set up under another project name holds that name's table, `/etc/nftables.d/<name>.nft` and `<name>-firewall.service`. List the name in `nftables_earlier_names`: the role's ruleset deletes that table in the same `nft -f` that loads its own, and the role removes the file and the unit last, once its own unit is enabled and its rules are loaded. A host that boots with both units loads the role's own rules second.
- **In:** SSH and ICMP. On a host that runs a control plane, also the Kubernetes and Talos API ports, 6443 and 50000, on the host's address, by the uplink only, for the API proxy ([api-proxy.md](api-proxy.md)). The host has no address in any node network.
- **Forwarded out:** the nodes' way-out networks, to public destinations only, by the uplink only, behind NAT. Private ranges are refused, so a node can't reach another cluster through the host.
  - **Masquerade is what stops a running flow from moving:** when a route change gives an answered flow another way out, the kernel drops it, where `snat` or no NAT would let it go on by the vSwitch.
  - **By the uplink only, since a public address can be on a vSwitch.** A host that has an address of a vSwitch's public subnet on its bridge, as Hetzner's guide sets one up ([hetzner.md](../research/hetzner.md)), would otherwise pass a node's packets for that subnet straight onto the vSwitch. The way out and the vSwitch are separate on purpose ([cni.md](cni.md#2-choices)).
- **The uplink is an interface group,** not a name: the kernel names a card by its slot, so an added or a dead drive can rename it. A udev rule, `/etc/udev/rules.d/90-autark8s-uplink.rules`, puts the physical card with the uplink's permanent MAC in the group, at boot and whenever a card appears. The group's number is in the role's `vars/main.yml`.
  - **Every other interface is refused,** one nobody thought of included. An interface starts in group 0, also a VLAN made on the uplink's card, which has the card's MAC.
  - **The kernel looks the group up as packets come,** so the rules need no reload when the card is renamed or comes after them.
  - **The group decides about new connections.** In a running one, a node's packets can't take another interface, by masquerade. Replies, related ICMP errors, a connection to the API that is open, and a node's running flow when only the group changes, go on by connection state.
  - **With no card in the group,** 6443, 50000 and the nodes' way out are closed to new connections, and SSH stays open. `autark8s host configure` checks the group before it changes any rule, and stops unless the uplink is in it, alone. It refuses an uplink that isn't a physical card or doesn't use its permanent MAC before it writes udev's rule.
  - **When the host file names another card,** that card joins the group first and the old one leaves it right after, in the same run. If the new one can't join, the old one stays. A run cut off between the two leaves both in, until the next run or a reboot takes the old one out.
  - **A run ends with the file's rules loaded.** It compares what the file loads, in a network namespace of its own, with what is loaded, and loads the file when they differ: after a run that stopped half-way, or a change by hand.
  - **Two cards with the uplink's permanent MAC** are refused by `host configure`. One plugged in later joins the group until it is taken out.
- **`br_netfilter` never loads on a host.** Frames bridged between nodes, on one host or across a vSwitch, therefore skip the host's firewall. That is what lets the host drop everything it forwards by default without cutting a cluster's nodes off from each other.

## 4. Talos

Talos's firewall guards only the nodes' own ports. Cilium handles pod and Service traffic before it.

- **Every node gets the same agent ports,** since the agents run on every node, control planes included: the kubelet, Cilium's health check, Hubble and WireGuard, from the node network.
- **Control planes** add the Talos API and the API server from their host's way-out address, where the API proxy connects from, and from the node network; and etcd, etcd's metrics and trustd from the node network. **Workers** add the Talos API from the node network.
- **Three ports also admit the pod range,** because pods call them on a node's address: Hubble's 4244, for Hubble Relay; OTLP's 4317 and 4318, for the node's Alloy; and on a control plane the API server's 6443, for pods that run there, such as CoreDNS on a cluster with no workers for it.
- **Where the rules are set:** as Talos config documents (`NetworkDefaultActionConfig`, and one `NetworkRuleConfig` per rule) in the patches of `tofu/modules/talos-config/patches/`: `common` for every node, `controlplane` and `worker` for each role. They reach a node with its machine config, through `autark8s cluster sync <cluster>`.
  - A rule every cluster needs is added there.
  - A rule one cluster needs is a patch in `talos/<cluster>/patches/`, which is merged after the module's ([docs/project/talos.md](../../docs/project/talos.md#clusterpatches-the-clusters-own-patches)).
- **Cilium's own host firewall is off.** A node's host therefore reaches every pod on that node, whatever the policies say ([network-policies.md](network-policies.md#5-host-network-pods)).

## 5. Clusters that share a vSwitch

Clusters listed in one vSwitch file share a layer-2 network. There:

- **The host doesn't stand between them.** Another cluster's machines reach node and pod addresses directly.
- **What keeps them apart:** the world deny, since another cluster's machines are `world` under their own addresses; strict ingress, which drops unencrypted traffic from one of this cluster's pod addresses to a pod; default deny; and, for a node's own ports, Talos's firewall, which goes by source address.
- **What still gets through:**
  - A machine that claims one of the cluster's node addresses is treated as that node, and any machine on the network can answer ARP for another's addresses.
  - Strict ingress guards pod addresses, not public ones. A Service with a public address sees a machine that claims a pod's address as that pod, so don't guard one with pod rules alone.
  - Not every service asks who is calling: Loki, Mimir and Tempo admit the cluster's nodes without a credential.
- **Only separate vSwitches keep another cluster's machines away from all of this.** Treat machines on one vSwitch as if they trusted each other, like machines on one LAN switch. Don't put a cluster that runs untrusted workloads on a vSwitch with one you need to protect.
