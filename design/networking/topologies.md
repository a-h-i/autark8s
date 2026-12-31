# How the networks are wired

The bridges, addresses and paths of a host and its clusters, one picture for each question. Why it is built this way is in [cni.md](cni.md), and what may pass is in [firewalls.md](firewalls.md).

The examples use clusters with the IDs 1, 2 and 3, the VLANs 4000 and 4001, and a card called `eno1`. Every range comes from the cluster's ID ([cni.md](cni.md#2-choices)).

## 1. The parts on a host

| Part            | On                                                                        | Made by                             | The host's address on it |
| --------------- | ------------------------------------------------------------------------- | ----------------------------------- | ------------------------ |
| The uplink      | The physical card                                                         | The install                         | Its own, untagged        |
| `vlan<vlan>`    | The uplink; a port of `br-vlan<vlan>`                                     | The Ansible role `network`          | None                     |
| `br-vlan<vlan>` | Each host of a cluster on that vSwitch                                    | The Ansible role `network`          | None                     |
| `br-local-<id>` | The host of a cluster on no vSwitch                                       | The Ansible role `network`          | None                     |
| `br-out-<id>`   | Each host with VMs of the cluster, as the libvirt network `<cluster>-out` | OpenTofu, the module `cluster-host` | `10.33.<id>.1`           |

- **The uplink is in no bridge.** Only the VLAN port on top of it is, so a change to a cluster's bridge leaves the host's own address alone.
- **Every bridge, the VLAN port and both NICs of a VM have the MTU 1400.** The uplink's own isn't set by the role.

## 2. A cluster on one host, without a vSwitch

```mermaid
flowchart TB
  subgraph host ["Host"]
    direction TB
    local["br-local-1<br>no address on the host"]
    cp["Control plane VM<br>10.32.1.11 and 10.33.1.11"]
    w["Worker VM<br>10.32.1.21 and 10.33.1.21"]
    out["br-out-1<br>host: 10.33.1.1"]
    nic["eno1<br>the host's address"]
  end
  internet["Internet"]
  local ---|"node NIC"| cp
  local ---|"node NIC"| w
  cp ---|"way-out NIC"| out
  w ---|"way-out NIC"| out
  out -->|"routed, NAT"| nic
  nic --- internet
```

- **`br-local-1` has no port on a card,** so the node network ends at the host. All the cluster's VMs are therefore on one host.
- **The way out is routed, not bridged:** the host forwards it from `br-out-1` to the uplink, and replaces the VM's address with its own.

## 3. A cluster on two hosts, on a vSwitch

```mermaid
flowchart TB
  subgraph a ["Host A"]
    direction TB
    vma["VM<br>10.32.1.11"]
    bra["br-vlan4000"]
    va["vlan4000<br>on eno1"]
    vma ---|"node NIC"| bra
    bra --- va
  end
  subgraph b ["Host B"]
    direction TB
    vmb["VM<br>10.32.1.12"]
    brb["br-vlan4000"]
    vb["vlan4000<br>on eno1"]
    vmb ---|"node NIC"| brb
    brb --- vb
  end
  vs["The provider's vSwitch<br>VLAN 4000"]
  va ---|"tagged 4000"| vs
  vb ---|"tagged 4000"| vs
```

- **The node network spans both hosts:** the two bridges and the vSwitch are one layer-2 network. The host tags what leaves, and the VMs see no VLAN.
- **The way out doesn't span them.** Each host has its own `br-out-1` with the same address, `10.33.1.1`, and a VM leaves through the host it runs on.

## 4. Several clusters on one host

```mermaid
flowchart TB
  subgraph host ["Host"]
    direction TB
    c1["Cluster 1's VMs<br>10.32.1.0/24"]
    c2["Cluster 2's VMs<br>10.32.2.0/24"]
    c3["Cluster 3's VMs<br>10.32.3.0/24"]
    b0["br-vlan4000"]
    b1["br-vlan4001"]
    nic["eno1"]
    c1 --- b0
    c2 --- b0
    c3 --- b1
    b0 ---|"vlan4000"| nic
    b1 ---|"vlan4001"| nic
  end
```

- **Clusters on one vSwitch share its bridge.** They have different ranges, but nothing on the host stands between them ([firewalls.md](firewalls.md#5-clusters-that-share-a-vswitch)).
- **A cluster on another vSwitch, or on none, has a bridge of its own.**
- **Each cluster has its own `br-out-<id>`,** left out of the picture. The host forwards nothing from one to another.

## 5. The ways in and out

```mermaid
flowchart LR
  subgraph s3 ["A client calls the cluster's API"]
    direction LR
    i3["kubectl or<br>talosctl"] <--> h3["Host's address<br>API proxy"] <--> o3["br-out-1"] <--> n3["Control plane<br>way-out NIC"]
  end
  subgraph s2 ["A client calls an app's public address"]
    direction LR
    i2["Client"] <--> v2["vSwitch's<br>public subnet"] <--> b2["br-vlan4000"] <--> n2["Worker<br>node NIC"] <--> p2["Pod"]
  end
  subgraph s1 ["A pod calls the internet"]
    direction LR
    p1["Pod"] --> n1["Node<br>way-out NIC"] --> o1["br-out-1"] --> h1["Host<br>NAT"] --> i1["Internet"]
  end
```

- **A pod's own connection is translated twice:** to its node's way-out address, then to the host's address.
- **A public address passes through the host only as bridged frames.** The host doesn't route it and its firewall doesn't see it. The reply goes back by the node NIC, by a routing rule on the node ([cni.md](cni.md#4-public-addresses)).
- **With direct server return,** a reply can leave from another node than the one that took the request ([direct-server-return.md](direct-server-return.md)).
- **The cluster's own nodes don't use the proxy.** They resolve the API name to the control planes' node addresses ([api-proxy.md](api-proxy.md#3-inside-a-cluster)).
- **The API needs no vSwitch and no public address of the cluster's own.** The proxy's failover to another host is in [api-proxy.md](api-proxy.md#2-how-a-connection-goes).
