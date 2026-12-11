# Real hardware for the tests: design as it stands

## 1. What the lab is for

The static checks, the VM tests in CI and the dev platform cover most of the platform. What none of them covers is the machine and the network it sits on:

- **A real firmware and a real install:** UEFI or BIOS, Anaconda on the server's own drives, the provider's rescue system, the network card's name.
- **Real drives:** SMART, a mirror, LUKS, a drive that goes missing, a replacement.
- **A network the platform does not own:** a provider's public internet, no shared layer 2, and the path with no vSwitch.
- **Recovery and time:** a failed install, a reset, a reinstall, and an upgrade over a host that has run for a while.

The dev platform cannot close the network gap. It provides the layer 2 that a provider's network provides, so it cannot prove an overlay that replaces that layer. Only a real server on a provider with no vSwitch can.

## 2. The first host

One **OVH Kimsufi KS-1**:

- Bare metal, Intel Xeon-D 1520 (4C/8T, x86-64-v3), 32 GiB of memory, two drives (480 GB SSD or 2 TB HDD), 500 Mbps, one public IPv4, and a rescue system.
- About €17–21 a month, depending on region and VAT.
- No provider vSwitch and no private network in the Kimsufi range. That is deliberate: the only path between boxes is the public internet, which is the path the lab exists to prove.
- No `autark8s-robot`. The install starts from the provider's rescue system through the documented "anywhere else" path.

**One box first.** The topology module refuses a multi-host cluster with no vSwitch: a cluster in no vSwitch file keeps `br-local-<id>`, which does not reach across hosts. A second box is idle until the overlay of [§4](#4-the-overlay-that-replaces-a-vswitch) exists.

**A Hetzner vSwitch box is a second configuration, not the default.** It is worth adding later to keep the vSwitch path in step, but it is not the first purchase.

## 3. The phases

| Phase | Boxes | What it proves                                                                                                                                                                                         |
| ----- | ----- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 1     | 1     | The provider-neutral rescue install, the host playbook twice, real disks and LUKS, a single-host cluster on `br-local`, Flux, an update from the previous release, and a reinstall.                    |
| 2     | 2     | The overlay that replaces a vSwitch: a multi-host cluster with no provider layer 2, its MTU and path discovery, and the API proxy failing over between hosts.                                          |
| 3     | 3     | Three control planes and etcd quorum, a host lost on purpose, and a rolling host or Talos upgrade.                                                                                                     |
| later | —     | Public ingress without a provider subnet: a host-address Gateway, a floating address, or BGP. The current public-address path needs a vSwitch subnet ([cni.md](../../networking/cni.md)), so it waits. |

## 4. The overlay that replaces a vSwitch

Today a multi-host cluster is on `br-vlan<vlan>`, a bridge on the provider's VLAN. A provider with no vSwitch has no layer 2 between hosts, so the platform needs a replacement. The direction is an overlay; the exact mechanism is [Q2](questions.md).

- **A host-level encrypted mesh.** WireGuard between the hosts, carrying a VXLAN or Geneve segment that extends each cluster's bridge. The node NICs are taps on that bridge, so the cluster's node network and Talos's native routing stay as they are.
- **The host needs no address on the node network.** Its API proxy reaches control planes at their way-out addresses, so extending the bridge is enough.
- **The MTU is measured, not assumed.** WireGuard and VXLAN add tens of bytes to every packet, and the vSwitch is already 1400. The overlay's bridge may need to be a little lower, and the cluster's MTU follows. Geneve adds 8 bytes more. The first overlay run records the largest MTU that passes.
- **KubeSpan and Cilium's overlay are not enough alone.** KubeSpan connects nodes, and Cilium's overlay carries pods; neither extends the bridge the host and the public addresses use.

Open in [Q2](questions.md): who configures the mesh, how the keys are distributed, how a new host joins, and whether the overlay is a host role, a Talos extension, or both.

## 5. The test project

- **Small.** Two hosts, one cluster, two to four Talos nodes, disks within 480 GB, and no vSwitch at first. The reference project's hosts are 64–256 GiB with 894 GiB drives, which is not this lab.
- **The adopter's side, not a fixture.** It has the host files, the secrets, the DNS zone and the state bucket. The platform's checks do not run on it, so it must not look like a fixture they would pick up. Where it lives is [Q1](questions.md).
- **The same project the dev platform's end-to-end script uses,** so that the two do not drift. The dev platform's decision that fixtures are small points the same way.

## 6. A run

1. Boot the provider's rescue system, with the admins' keys.
2. `autark8s-ansible install <host>` dry run, then `--apply`.
3. `autark8s-ansible host <host> --apply`; reboot; `autark8s-unlock <host>`.
4. One cluster on the one host: `autark8s add cluster:topology`, `cluster:talos`, `cluster:tofu`, `cluster:kubernetes`, then the ordinary commands.
5. Check the cluster and an app, then update from the previous release.
6. Reinstall from rescue.

Record the time of each step, and every provider-specific snag. The second run is the one that matters: it should be the same commands, with no manual repair.

## 7. The minimum spec

| Requirement                        | Why                                                                          |
| ---------------------------------- | ---------------------------------------------------------------------------- |
| x86-64-v3                          | AlmaLinux 10, EPEL and the platform's packages are built for it.             |
| At least 32 GiB of memory          | 2 GiB for the host, 1–2 GiB for each VM, and the QEMU processes' own memory. |
| Two drives                         | A mirror and LUKS are part of the host, and the VM images need room.         |
| KVM                                | The Talos nodes are VMs.                                                     |
| 1 Gbps                             | The install and the images pull a lot; 250 Mbps works but is slow.           |
| Rescue or console, one public IPv4 | The install starts there, and the API proxy uses the host's address.         |

The €4.99 Scaleway Start (Atom C2350, 4 GiB, one 120 GB SSD) is the counterexample, not a host: it is not x86-64-v3, so AlmaLinux 10 fails before memory does. It is noted on [#141](https://github.com/a-h-i/autark8s/issues/141) as an optional floor probe for bare-metal Talos, which needs only x86-64-v2.

## 8. Not in scope

- More CI capacity, and a replacement for the dev platform.
- Performance and scale: the lab is small on purpose.
- Production data, or an adopter's secrets.
- A provider API convenience: the lab runs the documented path, not `autark8s-robot`.
