# QEMU

What QEMU does that the dev platform's servers depend on: drive identity, CPU names, how a stalled boot arises, and how nested virtualisation behaves. Gathered 2026-12-10 to 2026-12-17 on Fedora 45 (QEMU 11.1.3), with Debian trixie's 10.0.13 and AlmaLinux 10's 10.1.0 in VMs. Facts marked **L** were tried on a workstation, with the QEMU named.

## Drive identity

- **A guest shows the names a host file carries,** `nvme-<model>_<serial>` and `ata-<model>_<serial>` under `/dev/disk/by-id`, and the repo's probe wrote the right type, model and capacity for each. **L:** QEMU 11.1.3 with KVM, a Debian guest, two NVMe and three SATA drives.
- **A SATA SSD needs `rotation_rate=1`.** Without a rotation rate a SATA drive reads as rotational and the probe writes `hdd`. An HDD takes its rate in rpm. **L:** same run.
- **A SATA drive's WWN can be set;** an NVMe drive's EUI-64, NGUID and UUID cannot, since the kernel discards them for QEMU's controller. The probe skips both kinds of name. **L:** same run.
- **Sparse drive files work:** 8 TiB each, far above the free space, booted and showed the declared size. **L:** same run.
- **The arguments:** `-device nvme,serial=…` with `-device nvme-ns`, and a `model` on the controller; `-device ide-hd,model=…,serial=…,rotation_rate=…` on an AHCI bus. **L:** same run.
- **Without a model,** an NVMe drive is `nvme-QEMU_NVMe_Ctrl_<serial>` and a SATA drive `ata-QEMU_HARDDISK_<serial>`. **L:** dev platform, 2026-12-17.
- **QEMU 10.0 cannot set an NVMe drive's model:** its `nvme` device has no `model` property, and a server asked for one never starts (`Property 'nvme.model' not found`). 11.1 has it; trixie-backports carries 11.1.4. **L:** Debian 13.8, 2026-12-17.
- **AlmaLinux 10's QEMU is `/usr/libexec/qemu-kvm`,** with no `qemu-system-x86_64` and no emulated `nvme` device. No AlmaLinux repository, nor EPEL, has a fuller one; the CentOS Hyperscale SIG's does. **L:** AlmaLinux 10.3, 2026-12-17.

## A CPU sold under another name

**L:** an Intel i7-13700H workstation (20 threads) with QEMU 11.1.3, and trixie's 10.0.13 in a container; Debian 13 guest through UEFI, 2026-12-17. **Not tried on an AMD workstation.**

- **The arguments:** `-cpu host,model-id=<name> -smp <n>,sockets=1,cores=<c>,threads=<t>`.
- **The guest shows the name and the layout,** here an i7-6700 with 4 cores of 2 threads, a core's threads on adjacent CPU numbers (0 and 1, 2 and 3).
- **The vendor and the features stay the workstation's;** KVM works in the guest.
- **32 threads on a workstation of 20** boot and run VMs; QEMU warns that the number exceeds what KVM recommends.
- **With AMD's vendor ID on the same Intel workstation,** an EPYC model shows two threads a core with and without the feature `topoext`; without it QEMU warns.

## A boot that stalls

- **A boot can stall under KVM with OVMF and an NVMe or IDE drive:** a vCPU thread that polls the main loop's context, as OVMF's writes to its variables make it do, queues the main loop's wakeup poll again and does not submit it, so the main loop sleeps and nothing wakes it. virtio-blk, SeaBIOS and TCG are not hit. It is in every release since v10.2.0 and in `master` at v11.2.0-rc4. V: https://gitlab.com/qemu-project/qemu/-/issues/4581 (open when checked, 2026-12-13).
- **Running QEMU on epoll avoids it:** the VM's unit denies `io_uring_setup`. V (code): `dev-platform/internal/engine/machine.go`.
- **QEMU's rules for contributions:** issue comments, commit messages and cover letters are written by a person; a small fix made with an AI tool carries an `AI-used-for:` line.

## Nested virtualisation

- **A server with KVM runs a VM:** `virt-host-validate` passes inside it, warning only about IOMMU and SEV. **L:** Debian 13 guest on Fedora 45, 2026-12-12.
- **On a hosted GitHub runner** (`ubuntu-latest`, 4 vCPUs, 15 GiB, Ubuntu 26.04) a server answers SSH 17 to 21 s after creation, a VM in it boots to login in 52 to 78 s, and about 13 GiB are free, so a 16 GiB server does not fit. A Talos control plane in an 8 GiB server was Ready after 161 to 1805 s, depending on the runner's CPU. **L:** seven runs, 2026-12-18.
- **Hetzner Cloud has no nested virtualisation on any tier,** so a cloud VM cannot run it. V: https://docs.hetzner.com/cloud/servers/faq/#2

## A CD-ROM image that changes under a running VM

- **QEMU reads new content of the same file, and does not see it grow.** After an ISO of 495,616 bytes was written over one of 395,264, Talos still logged `size 395 kB` and read the new config: `xorriso` ends an ISO with about 300 KB of padding. **L:** Fedora 45, 2026-12-24.
