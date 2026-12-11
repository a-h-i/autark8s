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
- **Consequence (lead):** the overlay is a platform feature; it is built on the dev platform first, and the lab proves the real-internet part in phase 2.
- **Open:** where the overlay's design lives and who writes it. See [Q8](questions.md).

## 2026-12-11: the overlay is built on the dev platform first

- **Decided (Ahmed, on review):** the overlay is built and tested on the dev platform, in a layout where the hosts share no layer 2 and reach each other only routed.
- **Why:** that layout is ours and costs nothing, so the loop is fast. Phase 2 of the lab then proves what only a real provider's network shows: the MTU it allows, path discovery, and how the overlay fails when the path does.
- **Rejected:** developing the overlay directly against two rented boxes, which makes every iteration a real deployment.

## 2026-12-11: the overlay gets a design of its own

- **Decided (Ahmed, on review):** Q2 is answered yes. The overlay's design leaves this plan, and §4 states only what the lab needs from it.
- **Why:** the lab plan must not quietly fix the mechanism, where the overlay terminates, or how the keys are distributed.
- **Rejected:** settling WireGuard, VXLAN or Geneve here.

## 2026-12-11: the lab's project is a private repository

- **Decided (Ahmed, on review):** the lab's project lives in a private repository of its own.
- **Why:** its secrets, DNS zone and state bucket can then never be picked up by this repo's checks or confused with a fixture.

## 2026-12-11: the box also tries bare-metal Talos

- **Decided (Ahmed, on review):** between phase 1 runs, the box also tries a bare-metal Talos install ([#135](https://github.com/a-h-i/autark8s/issues/135)).
- **Why:** the current milestone is Talos on bare metal, and the box has a rescue system and two drives, so the trial costs nothing beyond the box.

## 2026-12-11: one box is reached by SSH keys only

- **Decided (Ahmed, on review):** for one box, SSH keys only, behind the host firewall the platform sets up. A bastion or VPN waits for phase 2.
- **Why:** it is the smallest thing that works, and the firewall is already part of the host.

## 2026-12-11: the KS-1's 500 Mbps and no console are accepted

- **Decided (Ahmed, on review):** the spec is 500 Mbps or more, and the KS-1's 500 Mbps is accepted. It has no console as far as the range shows, so a failed install or unlock is recovered through the rescue system.
- **Why:** the KS-1 is the cheapest box that can be a host, 500 Mbps is enough for a small lab, and a console is a convenience, not a requirement.
- **To confirm at order time:** the CPU, memory, drives, bandwidth and rescue, because the range changes often.
