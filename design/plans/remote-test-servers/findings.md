# Real hardware for the tests: findings

Facts looked up for the plan, each with where it came from. Checked on 2026-12-11 unless a line says otherwise.

## The first host

- **OVH Kimsufi KS-1:** Intel Xeon-D 1520 (4C/8T, Broadwell, x86-64-v3), 32 GiB of memory, 2 × 480 GB SSD or 2 × 2 TB HDD, 500 Mbps, one public IPv4, and a rescue system. About €17–21 a month depending on region and VAT. Source: [OVHcloud's Kimsufi page](https://eco.ovhcloud.com/pt/kimsufi/).
- **The range changes often:** confirm the CPU, memory, drives, bandwidth and rescue at order time. Two drives may not be standard on every KS-1.
- **No console as far as the range shows:** recovery is the rescue system. Confirm at order time; a failed install or unlock has no IPMI or KVM console to fall back on.
- **No vRack or vSwitch on Kimsufi:** the range has no private network option, so the only path between two boxes is the public internet. Source: OVHcloud's Kimsufi and vRack documentation; the vRack is offered on the higher ranges.
- **The install needs no Robot:** the documented path starts from any Linux with root over SSH, `kexec` and the tools it lists, and says to boot the provider's rescue system anywhere else. Source: [install-a-host.md](../../../docs/procedures/install-a-host.md), section 1.

## The €4.99 box

- **Scaleway Start-2-S-SSD:** Intel Atom C2350 (Avoton), 2C/2T at 1.7 GHz, 4 GiB of DDR3, 1 × 120 GB SSD, 250 Mbps, €4.99 a month. Source: [Scaleway's Dedibox pricing](https://www.scaleway.com/en/pricing/dedibox/).
- **The C2350 has no AVX or AVX2.** Avoton is Silvermont; it is x86-64-v2, not v3. Source: [Intel ARK](https://www.intel.com/content/www/us/en/products/sku/77977/intel-atom-processor-c2350-1m-cache-1-70-ghz/specifications.html) and the x86-64-v3 feature list (AVX, AVX2, BMI1, BMI2, F16C, FMA, LZCNT, MOVBE, XSAVE).
- **AlmaLinux 10 ships x86-64-v3 binaries by default,** with a v2 build only for older hardware; EPEL 10 and third-party packages target v3. Source: [AlmaLinux 10 release notes](https://wiki.almalinux.org/release-notes/10.0-beta.html) and [AlmaLinux's announcement](https://almalinux.org/blog/2025-05-27-welcoming-almalinux-10/).
- **Talos needs x86-64-v2,** so the Atom can boot it; whether a single-node cluster fits in 4 GiB is the question. Source: [Talos system requirements](https://docs.siderolabs.com/talos/v1.14/getting-started/system-requirements).

## The platform's constraints

- **A multi-host cluster needs a vSwitch.** The topology module refuses one without it: `length(local.vswitches) > 0 || length(local.known_hosts) <= 1`. A cluster in no vSwitch file keeps `br-local-<id>`, which does not reach across hosts. Sources: [`tofu/modules/topology/outputs.tf`](../../../tofu/modules/topology/outputs.tf), [`tofu/modules/topology/main.tf`](../../../tofu/modules/topology/main.tf), [`docs/project/topology.md`](../../../docs/project/topology.md).
- **The dev platform provides the layer 2** that a provider's network provides: one bridge, a tap per host, and a VLAN interface per vSwitch. It cannot prove an overlay that replaces that network. Sources: [`dev-platform/README.md`](../../../dev-platform/README.md), [`design/plans/dev-platform/design.md`](../dev-platform/design.md).
- **Public addresses need a vSwitch subnet.** Cilium announces a pool's addresses with L2 announcements, and a cluster with no address block takes none. Source: [`design/networking/cni.md`](../../networking/cni.md).
- **The host's memory is divided once.** Start from 2 GiB for the host, add 1–2 GiB per VM, and the VMs are preallocated. A 32 GiB box fits a small cluster with little headroom. Source: [`design/hosts.md`](../../hosts.md), section 4.
- **The host does not need an address on the node network.** Its API proxy reaches control planes at their way-out addresses, `10.33.<id>.<ip_last_octet>`. Source: [`design/networking/api-proxy.md`](../../networking/api-proxy.md).
- **Hetzner Cloud has no nested virtualization on any tier,** so a cloud VM cannot run the dev platform or the VM tests. Source: [Hetzner's cloud FAQ](https://docs.hetzner.com/cloud/servers/faq/#2) and [a report of the same behaviour](https://github.com/Kernel-Guard/bpfcompat/pull/15).
