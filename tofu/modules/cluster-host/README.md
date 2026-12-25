# cluster-host

One cluster's resources on one host: the factory ISO, the libvirt way-out network and the VMs placed there, each with a NIC on the cluster's host bridge and one on the way-out network. Call it once per host in the topology module's `hosts` output, each with that host's libvirt provider.

- **Inputs:** `cluster`, `host` and `vms` (the topology module's outputs for one cluster; it builds only the VMs whose `host` is this one), `machine_configs` (sensitive, from the talos-config module), `factory_iso_url`, and `build_dir`, a folder on tmpfs for the config ISOs.
- **`host`** is one element of the topology module's `hosts`: its `name`, `iso_pool`, and `libvirt_uri`, over which each VM's config ISO is written ([talos-vm](../talos-vm/README.md#how-the-host-is-reached)).
- **Output:** `vm_ids`, the domain UUIDs of its VMs, keyed by VM name.
- **Provider:** `dmacvicar/libvirt` 0.9.9, passed in as the default `libvirt`.

## Removing a host

- The caller's libvirt providers iterate every host in the cluster's `hosts` list; its calls of this module iterate the topology module's `hosts` output, the listed hosts that have VMs. Both are keyed by host name, and the second is always part of the first.
- So a host's provider outlives what this module built there. To retire a host, move its VMs off it in the topology and apply: that destroys its VMs and ISO while its provider still exists. Then remove it from `hosts`.
- Iterating every listed host here instead would remove the provider and the resources in the same apply, which OpenTofu refuses ("Provider instance not present").

## What it builds

- **Factory ISO:** `talos-<cluster>.iso` in the host's ISO pool. The name is stable, so a Talos version bump replaces the volume without touching the domains.
- **The way-out network:** the libvirt network `<cluster>-out` on bridge `br-out-<id>`, forward mode `open`, DNS off, no DHCP, `10.33.<id>.1/24` on the host, MTU 1400, autostart. It is created before the domains and destroyed after them. **Any change but `autostart` replaces it, and a replaced network leaves that host's VMs detached until they restart:** a plan that shows it replaced is a stop. After a replacement, restart that host's VMs and check `bridge link show master br-out-<id>`.
- **VMs:** one `talos-vm` per VM on this host. The node NIC is a bridge interface on the cluster's bridge (`network.bridge`: `br-vlan<vlan>` or `br-local-<id>`), the way-out NIC is on the network above, both at MTU 1400.
- **What the host provides** (Ansible, not this module): the node bridge, with no address, up before libvirt autostarts the VMs at boot; `virtnetworkd.socket`, which autostarts the way-out network; forwarding and masquerade for `10.33.0.0/16`. A VM whose node bridge is missing fails to start.

## Tests

- **`tests/host.tftest.hcl`,** with a mocked libvirt provider, plans the example `ci` and `observability` clusters from `topology/`, one host at a time: the ISO's name, only that host's VMs, the way-out network's mode, DNS, address, bridge name, MTU and autostart, each VM's two NICs, and `vm_ids`.
- The helper `tests/topology/` reads the topology for the runs.
- It runs in `autark8s check`, as the `tofu-test` check.

## Known gaps

- **The bridge is assumed, not checked:** a plan passes whether or not the host has created it. Only the VM's start, at apply, finds a missing bridge.
