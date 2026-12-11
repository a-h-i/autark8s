# Real hardware for the tests: design as it stands

## 1. What the lab is for

The static checks, the VM tests in CI and the dev platform cover most of the platform. What none of them covers is the machine and the real network it sits on:

- **A real firmware and a real install:** UEFI or BIOS, Anaconda on the server's own drives, the provider's rescue system, the network card's name.
- **Real drives:** SMART, a mirror, LUKS, a drive that goes missing, a replacement.
- **A network the platform does not own:** a provider's public internet, no shared layer 2, and the path with no vSwitch.
- **Recovery and time:** a failed install, a reset, a reinstall, and an upgrade over a host that has run for a while.

The dev platform can close most of the network gap. Its layout is ours, so it can be given one where the hosts share no layer 2 and reach each other only routed; the overlay can then be built and tested there, fast and free. What it cannot show is the real internet: the MTU a provider's path allows, path discovery, and how the overlay fails when the path does. The lab proves those.

## 2. The first host

One **OVH Kimsufi KS-1**:

- Bare metal, Intel Xeon-D 1520 (4C/8T, x86-64-v3), 32 GiB of memory, two drives (480 GB SSD or 2 TB HDD), 500 Mbps, one public IPv4, and a rescue system.
- About €17–21 a month, depending on region and VAT.
- No provider vSwitch and no private network in the Kimsufi range. That is deliberate: the only path between boxes is the public internet, which is the path the lab exists to prove.
- No `autark8s-robot`. The install starts from the provider's rescue system through the documented "anywhere else" path.
- No IPMI or KVM console as far as the range shows, so recovery is the rescue system. Confirm that at order time, and confirm the CPU, memory, drives, bandwidth and rescue too: the range changes often.
- Reached by SSH keys only, behind the host firewall the platform sets up. A bastion or VPN waits for phase 2.

**One box first.** The topology module refuses a multi-host cluster with no vSwitch: a cluster in no vSwitch file keeps `br-local-<id>`, which does not reach across hosts. A second box is idle until the overlay exists ([§4](#4-what-the-lab-needs-from-the-overlay)); its design is a plan of its own.

**A Hetzner vSwitch box is a second configuration, not the default.** It is worth adding later to keep the vSwitch path in step, but it is not the first purchase.

## 3. The phases

The overlay is built and tested on the dev platform first, in a layout with no shared layer 2. Phase 2 is the proof on a real provider's network, not the development.

| Phase | Boxes | What it proves                                                                                                                                                                                         |
| ----- | ----- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 1     | 1     | The provider-neutral rescue install, the host playbook twice, real disks and LUKS, a single-host cluster on `br-local`, Flux, an update from the previous release, and a reinstall.                    |
| 2     | 2     | The overlay on two real boxes: a multi-host cluster with no provider layer 2, the MTU and path discovery the real path allows, and the API proxy failing over between hosts.                           |
| 3     | 3     | Three control planes and etcd quorum, a host lost on purpose, and a rolling host or Talos upgrade.                                                                                                     |
| later | —     | Public ingress without a provider subnet: a host-address Gateway, a floating address, or BGP. The current public-address path needs a vSwitch subnet ([cni.md](../../networking/cni.md)), so it waits. |

Between phase 1 runs, the box also tries a bare-metal Talos install ([#135](https://github.com/a-h-i/autark8s/issues/135)): it has a rescue system and two drives, and Talos needs no host.

## 4. What the lab needs from the overlay

The overlay's design is a plan of its own: Q2 is answered yes. This plan fixes only what the lab must be able to prove, so the two do not settle each other.

- **No layer 2 between hosts.** A multi-host cluster works with hosts that can only reach each other routed. The provider's vSwitch is one way to give them layer 2; the overlay is another.
- **The cluster's node network stays.** The nodes keep the addresses and the native routing they have today. The host needs no address on that network; its API proxy reaches control planes at their way-out addresses.
- **The MTU is measured on the real path.** The overlay adds overhead, and the provider's path may allow less than 1500. The lab records the largest MTU that passes, and whether path discovery carries the rest.
- **The API proxy fails over between hosts** when one host's control planes are down.
- **The overlay is encrypted, and a host can join or leave it.** The mechanism, the keys and the operator are the overlay plan's to decide.

What the lab does not decide: WireGuard, VXLAN or Geneve, where the overlay terminates, or how the keys are distributed. Those are the overlay plan's.

## 5. The test project

- **Small.** Two hosts, one cluster, two to four Talos nodes, disks within 480 GB, and no vSwitch at first. The reference project's hosts are 64–256 GiB with 894 GiB drives, which is not this lab.
- **The adopter's side, not a fixture.** It has the host files, the secrets, the DNS zone and the state bucket. It lives in a private repository of its own, so its secrets can never be picked up by this repo's checks or confused with a fixture.
- **The same project the dev platform's end-to-end script uses,** so that the two do not drift. The dev platform's decision that fixtures are small points the same way.

## 6. A run

1. Boot the provider's rescue system, with the admins' keys.
2. `autark8s-ansible install <host>` dry run, then `--apply`.
3. `autark8s-ansible host <host> --apply`; reboot; `autark8s-unlock <host>`.
4. One cluster on the one host: `autark8s add cluster:topology`, `cluster:talos`, `cluster:tofu`, `cluster:kubernetes`, then the ordinary commands.
5. Check the cluster and an app, then update from the previous release.
6. Reinstall from rescue.
7. When a run fails, recover: a failed install, a failed unlock or a bad Talos image is recovered through the rescue system, then a reinstall. There is no console to fall back on.

Record the time of each step, and every provider-specific snag. The second run is the one that matters: it should be the same commands, with no manual repair. Between runs, try a bare-metal Talos install too.

## 7. The minimum spec

| Requirement                        | Why                                                                                               |
| ---------------------------------- | ------------------------------------------------------------------------------------------------- |
| x86-64-v3                          | AlmaLinux 10, EPEL and the platform's packages are built for it.                                  |
| At least 32 GiB of memory          | 2 GiB for the host, 1–2 GiB for each VM, and the QEMU processes' own memory.                      |
| Two drives                         | A mirror and LUKS are part of the host, and the VM images need room.                              |
| KVM                                | The Talos nodes are VMs.                                                                          |
| 500 Mbps or more, 1 Gbps preferred | The install and the images pull a lot. The KS-1's 500 Mbps is accepted; 1 Gbps shortens the pull. |
| A rescue system                    | The install starts there, and it is the only recovery without a console.                          |
| One public IPv4                    | The API proxy uses the host's address.                                                            |

Kimsufi has no console as far as the range shows, so a failed install or unlock is recovered through the rescue system. The range changes often: confirm the CPU, memory, drives, bandwidth and rescue at order time.

The €4.99 Scaleway Start (Atom C2350, 4 GiB, one 120 GB SSD) is the counterexample, not a host: it is not x86-64-v3, so AlmaLinux 10 fails before memory does. It is noted on [#141](https://github.com/a-h-i/autark8s/issues/141) as an optional floor probe for bare-metal Talos, which needs only x86-64-v2.

## 8. Not in scope

- More CI capacity, and a replacement for the dev platform.
- Performance and scale: the lab is small on purpose.
- Production data, or an adopter's secrets.
- A provider API convenience: the lab runs the documented path, not `autark8s-robot`.
