# VMs can't reach each other across the vSwitch, or can't reach the internet

Clusters on a vSwitch have nodes on several hosts. Their traffic crosses the private network on a VLAN, at MTU 1400, between the hosts' `br-vlan<vlan>` bridges. The examples use VLAN 4000 and the node network `10.32.1.0/24` of `observability`. The hosts have no address in it, so they don't answer a ping there; each host is `10.33.1.1` on its own way-out network. Check each host by itself first: [host-network.md](host-network.md).

## Healthy

- Check membership with your provider. At Hetzner, `autark8s hetzner vswitch status <vswitch>` should show every host `ready`.
- **Node to node,** across the hosts: `kubectl -n kube-system exec ds/cilium -c cilium-agent -- cilium-health status` lists every node reachable. A throwaway namespace on the bridge (below) tests the network before any VM exists.
- **VMs:** `ip link show master br-vlan4000` lists the VMs' `vnet*` taps at `mtu 1400`, beside `vlan4000`.

## A stand-in for a VM

When there is no VM to test from, or to tell a node's fault from the network's, a network namespace on the bridge behaves as a VM would. **This changes the host until the namespace is deleted.** Use addresses no node holds. On the first host (on the second, `.251`):

```sh
ip netns add t; ip link add vt0 mtu 1400 type veth peer name vt1 mtu 1400
ip link set vt1 master br-vlan4000 up; ip link set vt0 netns t
ip -n t link set lo up; ip -n t addr add 10.32.1.250/24 dev vt0; ip -n t link set vt0 up
```

**An untagged frame from a VM's MAC is what Hetzner's abuse handling acts on: delete the namespace at once.** Before sending packets, watch on the host that `<vt0 MAC>` leaves only tagged, on the VLAN (`tcpdump` should capture nothing):

```sh
tcpdump -nn -e -i <uplink> 'not vlan and ether src <vt0 MAC>'
```

From the first host's namespace (`ip netns exec t …`):

- `ping -c3 -M do -s 1372 10.32.1.251` answers: VM to VM across hosts.
- A separate namespace on `br-out-1` (or moving `vt1` there, with `10.33.1.250/24` and `ip -n t route add default via 10.33.1.1`) is a stand-in for a node's way-out NIC: `ping -c3 9.9.9.9` and `getent ahostsv4 example.com` answer, the host translating `10.33.0.0/16`; `ping -c1 10.32.1.10` (an example private node address) gets no answer, since the host drops traffic to private destinations.

Clean up on each host:

```sh
ip netns pids t | xargs -r kill; ip netns del t
ip -br link show master br-vlan4000
```

It lists only `vlan4000` and the VMs' taps. Don't end a test's processes with `pkill -f` over SSH: it matches the SSH session's own command line and ends it before the namespace is deleted.

## Causes seen

- **A host isn't `ready` on the vSwitch:** check provider status. The [Hetzner vSwitch guide](../procedures/hetzner-vswitch.md) covers pending work and exact membership. Applying sync can also disconnect servers.
- **Large packets fail and small ones pass:** an interface on the path isn't at MTU 1400. Check the bridge, the VLAN port and the VM's node NIC.
- **Nothing passes although both hosts look right:** at Hetzner, Robot's firewall for a server also applies to its vSwitch packets. It must be off.
- **A VM reaches the other host's VMs and not the internet:** the host's firewall. `nft list table inet autark8s` shows the forward rule for `br-out-*` and the masquerade for `10.33.0.0/16`; `bridge link show master br-out-<id>` lists the VM's way-out tap.
