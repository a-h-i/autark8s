# Real hardware for the tests: decisions

Append-only. Each entry: what was decided, why, what was rejected, who decided.

## 2026-12-11: real hardware, not more VM capacity

- **Decided (Ahmed):** the next testing capacity is real servers. CI and the dev platform cover most of the gaps; what they lack is real hardware.
- **Why:** a VM shows the machinery, not the machine. Firmware, drives, rescue, a provider's network and a failed install are outside the VM tests and outside the dev platform.
- **Rejected:** more CI runners or a bigger remote VM host, which would repeat what the dev platform already does.

## 2026-12-11: one OVH Kimsufi KS-1 is the first host

- **Decided (Ahmed):** the first box is one OVH Kimsufi KS-1. It is bare metal, x86-64-v3, 32 GiB, has two drives and a rescue system, and costs about €17–21 a month.
- **Why one:** the topology module refuses a multi-host cluster with no vSwitch, so a second box is idle until the overlay exists. One box still proves the provider-neutral install, the host playbook, a single-host cluster and an update.
- **Why not Hetzner first:** the point is a provider with no vSwitch and no Robot. Hetzner's vSwitch is a second configuration, added later to keep that path in step, not the default.
- **Rejected:** a pair of cheaper boxes that cannot be hosts, and a Hetzner auction pair that would hide the no-vSwitch path.

## 2026-12-11: the Atom is a floor probe, not a lab host

- **Decided (Ahmed, on the lead's finding):** the Scaleway Start-2-S-SSD (Atom C2350, 4 GiB, one 120 GB SSD, €4.99 a month) is not a lab host. It is noted on [#141](https://github.com/a-h-i/autark8s/issues/141) as an optional floor probe for bare-metal Talos.
- **Why not a host:** Avoton has no AVX or AVX2, so it is x86-64-v2, not the x86-64-v3 that AlmaLinux 10, EPEL and the platform's packages need. Its 4 GiB and one drive cannot hold the host reserve and a VM either.
- **Why it can still be useful:** Talos needs only x86-64-v2, so the box can show whether Talos boots and whether a single-node cluster fits in 4 GiB.

## 2026-12-11: the vSwitch is one layer 2 provider, the overlay another

- **Decided (Ahmed):** the lab must not assume a provider's vSwitch. The platform supports providers without one by replacing it with a VXLAN/Geneve overlay or similar, so an adopter is not locked into Hetzner. Sovereignty is the platform's promise, and a provider's private network is not part of it.
- **Consequence (lead):** the overlay is a platform feature, and the lab is where it is proven. It is the second phase, after the one-box path.
- **Open:** the exact overlay and who configures it. See [Q2](questions.md).
