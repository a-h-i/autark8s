# Hosts

What a host is for, what runs on it and what doesn't, and how to divide its memory and cores between itself and its VMs. [docs/project/topology.md](../docs/project/topology.md) lists every field of a host file; this page says how to choose their values.

## 1. The idea: a host stays light

- **A host does one job: it runs VMs.** Everything a workload needs is in a cluster. Nothing an app depends on runs on the host itself.
- **It stays out of the way.** A node's disk is a raw volume on the host's drives, its network a bridge, its vCPUs the host's cores: thin layers, with as little of the host in the path as it can manage ([topolvm.md](storage/topolvm.md#1-why-local-volumes-and-what-they-cost)).
- **Why light:**
  - **Less to break and to patch.** What isn't installed doesn't fail, and doesn't need an update or a reboot that stops every VM on the host.
  - **What the host uses, its VMs can't.** Memory and cores are divided once, in the host file ([§4](#4-memory)).
  - **A host is replaceable.** With nothing of its own to keep, reinstalling one is a procedure, not a migration ([install-a-host.md](../docs/procedures/install-a-host.md)).
- **The cost:** anything that would be convenient to run on the host has to go in a cluster, even a small agent or a one-off tool.

## 2. The rules

| Rule                                                                                                                                     | Enforced by                                                                                                                                                           |
| ---------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| On each host, the VMs' memory plus the reserve fits in the host's memory, across every cluster                                           | The topology module, which fails the plan, and the `host-capacity` check                                                                                              |
| The VMs' disks fit in each of the host's pools                                                                                           | The same two                                                                                                                                                          |
| A core is exclusive or shared, never both, and an exclusive vCPU has a core of its own                                                   | The topology module for one cluster, and the `topology-schema` check across them ([docs/project/topology.md](../docs/project/topology.md#rules-on-where-the-vms-are)) |
| The host itself answers SSH and ping, and the API ports where it runs a control plane; it forwards only what the clusters' networks need | The host's nftables rules ([firewalls.md](networking/firewalls.md))                                                                                                   |
| A VM's memory is never taken back while it runs                                                                                          | No balloon device, in `tofu/modules/talos-vm/main.tf`                                                                                                                 |

### How a device is found

Code finds a device only by something that stays with it, never by its place in a list or by a name the kernel gave it. Those change between two boots, and with each drive or card that is added or dies.

| Device                                  | Found by                                                                                                |
| --------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| A drive                                 | Its name in `/dev/disk/by-id`                                                                           |
| A partition                             | Its GUID, or its number on a drive found by its ID                                                      |
| An array, a LUKS volume, a volume group | Its UUID, or the name the platform gave it on a drive found by its ID                                   |
| A network card                          | Its permanent MAC, on a physical card only: a VLAN or a bridge on top of the card can have the same MAC |

- **The kernel's name** (`nvme0n1`, `enp0s2`) is looked up just before it is used, and never saved.
- **Where a tool needs a saved name,** the device gets a fixed one, tied to its ID. Nothing needs one today: the firewall takes the uplink's interface group ([firewalls.md](networking/firewalls.md#3-the-host)), and the remote unlock its MAC ([§7](#7-the-network-before-the-unlock)).
- **When nothing matches, or more than one device does,** the code stops.
- **A link in `/dev/disk/by-partuuid` or `by-uuid` isn't enough to write by.** With a cloned drive attached, two partitions have one GUID, and the link leads to whichever udev saw last. The storage role finds a partition by its number on its drive, checks its GUID and start, and finds an array, a LUKS volume or a physical volume by its UUID on the partition just found. Every step that writes does this with the same task file, `resolve.yml`, right before it writes.
- **Two devices with one ID stop a storage run only when it would change one of them.** The plan is then refused before it changes any device, and names both. One write may come before the refusal: the start of a run opens the volumes it keeps, and when a volume's keyfile is missing, it makes a new one and adds it to that volume, found by its ID as every run finds it. Otherwise the run goes on with a note: a clone that is attached for a while doesn't keep a host from being configured. A full copy of the system drive is refused even with no change planned, as `/etc/fstab` then names two file systems.
- **A drive that can't be read stops a removal or a resize.** When it shows partitions but no readable table, the kernel has a partition its table lacks, or its signatures can't be listed, it may hold a copy of what would change. A blank drive or an empty card reader stops nothing.

## 3. What runs on a host

The host playbook installs all of it, in this order (`ansible/ansible_collections/autark8s/host/playbooks/host.yml`).

| Role                                    | What it leaves                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| --------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `trust_roots`                           | The project's `trust.roots` as one file, `autark8s-trust-roots.pem`, among the trust store's anchors, or none when it names no root, and the store rebuilt when that file is not the project's, when the bundle is missing, or when `/var/lib/autark8s-trust-roots` does not hold the file's checksum (`none` without a root). That record is removed before the file changes and written after the rebuild, so a run after a failed one rebuilds, and no file time or clock plays a part. A certificate someone else adds to the anchors starts no rebuild. It runs first, so a package mirror behind a private root works, and needs only what the installed system has. The `alloy` role restarts an Alloy that started at or before the bundle's last change, as Alloy reads the store only when it starts |
| `autark8s_repo`                         | The autark8s package repository, `rpm.autark8s.org`, with the key its packages and metadata are signed with; EPEL; and `autark8s-host`, which brings every package the roles below use                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `base`                                  | Time kept by chrony, pressure stall information on, firewalld removed                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `resolvers`                             | The DNS servers the host asks: its file's `dns`, else `autark8s.yaml`'s `dns.default.host`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `ssh`                                   | The admins' keys, and no password login                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `storage`                               | The mirrors, encrypted volumes and volume groups of the host file's `storage` block                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `boot_loaders`                          | On a host with the boot loaders of both BIOS and UEFI, keeps the two at the installed packages ([mirrored-drives](mirrored-drives/README.md#the-mirror))                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `libvirt`                               | libvirt with KVM, the storage pools, and VMs shut down cleanly when the host shuts down                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `network`                               | The bridges the clusters' networks need                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `nftables`                              | The host's firewall                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `api_proxy`                             | HAProxy running, on a host that runs a control plane, and stopped on any other ([api-proxy.md](networking/api-proxy.md))                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `diagnostics`                           | A per-process history, kept by `atop`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `libvirt_exporter`, `smartctl_exporter` | What reports on the host ([observability.md](observability/observability.md#7-what-runs-on-a-host))                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `host_updates`                          | A daily look whether security updates wait or a reboot is due ([below](#the-daily-look-for-updates))                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `selinux`                               | Each collector in its SELinux domain, and SELinux enforcing ([security/host-selinux.md](security/host-selinux.md))                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `alloy`                                 | Ships host metrics and logs to the project's ingest, or is installed and off when it states none ([observability.md](observability/observability.md#7-what-runs-on-a-host))                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |

- **One package, `autark8s-host`, requires every distribution package a host needs** (`packaging/host/autark8s-host.spec`): time, the firewall, the storage tools, libvirt and QEMU, HAProxy, the libvirt and smartctl exporters and their SELinux policy, and the diagnosis tools.
  - The install's kickstart installs it at the end of the install, and the `autark8s_repo` role installs the newest one first in the `host` playbook. So a role never waits on a package another role installs, and a host that fails half way through its setup has its diagnosis tools.
  - Its requirements carry no versions. Installing a newer `autark8s-host` installs the packages new to its list, and they may upgrade packages a host already has: autark8s does not control what a host's system holds. [Updating a host](../docs/procedures/update-a-host.md) is what upgrades every package.
  - **The list only grows:** a requirement is never removed or renamed. The package is published from `main`, and a host on any earlier release installs the newest one, so that release's roles must still find what they use. Releasing a change is in [packaging/README.md](../packaging/README.md#release-a-package).
  - **The exporters are packaged by autark8s** ([packaging/README.md](../packaging/README.md#what-is-here)), as neither AlmaLinux nor EPEL has them. Each holds upstream's binary and its licence only: the units, the self-test timers and the listen settings are the roles', as they are platform behaviour that ships with a release.
  - It is installed without weak dependencies, and with dnf's check of each package's and each repository's signature, in the install too: the installer's own package step checks none, so only `@core` and `python3` come from it.
  - **Installed by their roles, not by it:** Alloy, at the exact version the `alloy` role names, from Grafana's repository, because the role also writes its configuration and a release is tested with one version; the `host` playbook runs the role, and the `update` playbook its install step; and `dracut-sshd`, which the install adds only to a host with an encrypted root, because it puts an SSH server in the initramfs.
  - **A dry run ends for a host that lacks a package `autark8s-host` requires** ([what it shows](../docs/project/hosts.md#host-configure)), but never in the `host` playbook's first play, the storage dry run: the storage role reads a host without its tools.
- **The autark8s package repository can be added by hand,** outside autark8s ([try-on-your-own-machine.md](../docs/runbooks/try-on-your-own-machine.md#1-install-the-dev-platform) shows the dnf 4 and dnf 5 commands for AlmaLinux 10 and Fedora). Its key, `https://rpm.autark8s.org/RPM-GPG-KEY-autark8s`, comes from the same server as the packages: check its fingerprint is `A734 F363 EC0E 729E 58E8  C265 0E4A 66D4 9F2C E235` before trusting it. A host set up by autark8s takes the key from the host collection instead.
- **What doesn't run there:** no container runtime, no Kubernetes component, no agent that changes the host by itself, and no app.
- **Nothing reconciles a host.** Ansible sets it up when someone runs it. A change is a commit and then a run, and a host that drifts stays drifted until the next run.
- **Updates are a procedure, at a time you choose** ([update-a-host.md](../docs/procedures/update-a-host.md)): the reboot stops every VM on the host until it is back and unlocked.
- **The diagnosis tools are there before they are needed,** from the install on. `atop` records every process each minute and keeps two weeks, so what led up to a fault can be replayed afterwards. sysstat adds `iostat -x` for each device's latency and queue, `mpstat` and `pidstat` for each core and process, and `sar`, whose history the distribution's preset records every 10 minutes. Installing a tool during an incident is too late for its history.

### The daily look for updates

`autark8s-host-updates.timer` runs one program a day, and after a start. It installs and restarts nothing. It writes three figures to `/var/lib/autark8s-host-updates/`, which Alloy's textfile collector reads, and the [hosts' alerts](observability/alerting.md) fire on them.

- **Security updates:** the packages that `dnf updateinfo list --security --available` names and `rpm` doesn't have yet, from repository metadata fetched anew. Every enabled repository has to answer, whatever its own `skip_if_unavailable` says. `dnf` also names a kernel that is installed and not yet running, which is the reboot's to report.
- **Two repositories are left out,** `autark8s` and `grafana`: each wants its key accepted on an empty cache, which a timer can't, and neither publishes security notices. This has to change if autark8s's repository ever publishes them.
- **A reboot:** a process that runs code from a file under `/usr` that is replaced or gone, read from `/proc/<pid>/maps`; or `dnf needs-restarting -r`, for the kernel, firmware and microcode.
  - `dnf needs-restarting` alone isn't enough: without `-r` it skips a library whose file name carries the version, such as OpenSSL's, because no installed package owns the old path.
- **A look that fails writes no zero** and keeps the time of the last good one, which is how a check that stopped working differs from a host with nothing due. The program ends well all the same, so that a mirror that was down once is not a failed unit.
- **It costs** a few seconds a day, with a peak of about 130 MB of memory, and about 300 MB when `dnf`'s cache is empty.
- **Not covered:** a host that boots an older kernel than the newest installed one is not reported.

## 4. Memory

A host's memory is divided once, in its host file, between its VMs and a reserve. Nothing is promised twice.

### What the settings do

- **A VM's memory is allocated in full when it starts** (`preallocate_memory`, on unless the host file turns it off). A set of VMs that doesn't fit fails at start, not days later.
  - Turn it off on a workstation, where a test VM should take only the memory it touches.
- **There is no overcommit and no balloon.** A VM has all of its memory from the moment it starts, and the host can't take any back.
  - Why: a node that loses memory it was promised fails in ways that look like application bugs. A plan that doesn't fit is refused when it is made, which is the cheap moment.
  - The cost: memory a VM doesn't use is idle. Unused memory in one VM can't help another.
- **A VM's memory is not locked.** The hosts have no swap, so nothing can move a guest's memory out, and a lock would protect nothing.
  - What a lock costs: it also keeps every stack the QEMU process maps resident in full, 1 MiB for each disk request that was ever in flight at once and 8 MiB for each thread. On one host a 40-vCPU VM's process grew 5.9 GiB beyond its guest that way, and the host ran out of memory ([research](research/opentofu-providers.md)).
  - A host given swap by hand can swap a VM's memory out. The platform sets none up.
- **`reserve_mib` is everything that isn't a guest's memory.** The VMs get the rest.

### What the reserve has to cover

It is more than the host's own processes. Three things draw on it:

1. **The host itself:** the kernel, libvirt, SSH, Alloy and the exporters, and the page cache that makes the host's own disk usable.
2. **Each VM's QEMU process, beyond its guest's memory.** This is the one that is easy to miss. A VM's process holds the guest's memory and its own on top: device emulation, the I/O thread's buffers, the tables that map the guest's memory, and the display and firmware it keeps even when unused.
3. **Headroom,** because the first two are not constant.

### What happens when it is too small

The reserve is the only slack the host has, since the guests' memory can't be reclaimed. When the QEMU processes' extra memory outgrows it, the host runs out, and the kernel's OOM killer ends the largest process it can: a VM's.

- **It looks like a node that vanished,** not like a full host. The node's cluster sees it go `NotReady`; the cause is in the host's kernel log.
- **It happens under load, not at start.** A VM's process grows in steps, with the bursts of its guest's disk requests, so a host can run for days before it does.
- **A reserve sized for the host alone invites it.** A figure that looks generous for the host's own processes can be less than what three or four QEMU processes hold between them.

### How to size it

- **Start from 2 GiB for the host itself,** then add 1 to 2 GiB per VM, taking the larger figure for VMs of tens of GiB.
- **Round up.** A GiB of reserve too many costs one GiB of a node; a GiB too few costs a node.
- **The examples:** the host with four VMs reserves 16 GiB; the three hosts with three VMs reserve 8 GiB, 6 GiB and 6 GiB.
- **Then measure.** Once the VMs have run under load, compare each `qemu-kvm` process's resident memory with its guest's size:
  - the host capacity dashboard shows each VM's cgroup against its allocation, and the host's real memory use and pressure ([observability.md](observability/observability.md#7-what-runs-on-a-host));
  - `HostOutOfMemory` fires when the kernel's OOM killer has ended a process on a host ([alerting.md](observability/alerting.md#2-where-alerts-are-defined)), and the dashboard's pressure figures show the approach;
  - `atop -r` replays what each process held at a past moment.
- **`autark8s host capacity` shows what is allocated, not what is used:** each host's memory, the VMs' share, the reserve and what is free to give out.

## 5. Cores

- **A host's cores are split into two pools,** in its host file: `cpus.exclusive` and `cpus.shared`.
  - **An exclusive vCPU has a core to itself.** Use it for a VM whose latency must not depend on its neighbours.
  - **Exclusive cores are given out in order of VM name** (`tofu/modules/topology/main.tf`). Removing a VM can so move the cores of others on its host, and `cluster sync` then changes those VMs too. Read in the module, not run.
  - **Shared VMs float over the shared cores,** which can be given out more than once. CPU that one VM doesn't use is there for the others.
- **Exclusive cores are given out per cluster,** so two clusters with exclusive VMs on one host would get the same ones: the checks and the commands refuse it. Giving them out across clusters in the module was rejected, as a change in one cluster could then move the cores of another's running VMs.
- **Every VM's emulator and I/O thread run on the shared pool,** whichever pool its vCPUs use. A host with every core exclusive would leave them nowhere to run.
- **Keep the shared pool large enough for the host too.** The host's own processes run there, and a starved host is slow to answer SSH and to scrape.
- **Unlike memory, CPU may be overcommitted.** A busy shared pool makes VMs slow, not dead, and `autark8s host capacity` shows the ratio without refusing it.
- **Two threads of one core go to the same pool.** The example host files list them together, since two VMs sharing a core's threads slow each other.

## 6. Disk and network

Both follow the same idea, and have pages of their own.

- **Disk:** a VM's disk is a raw volume in one of the host's volume groups, encrypted and mirrored or not as the host file says ([topolvm.md](storage/topolvm.md#3-from-a-drive-to-a-claim)). The root holds only the operating system and the `images` pool.
- **Network:** the host bridges and forwards, and filters only its own ports and what crosses between clusters ([firewalls.md](networking/firewalls.md)).
- **An encrypted host needs unlocking after every boot,** over SSH, before its VMs start ([host-boot-and-unlock.md](../docs/troubleshooting/host-boot-and-unlock.md)). That is the price of drives that can leave the datacentre unreadable.

## 7. The network before the unlock

An encrypted host is unlocked over SSH, so its initramfs needs the network before the root is open. A mistake here leaves a locked server that nobody can reach. The kernel's command line gives the address, and names the card by its permanent MAC:

```text
rd.neednet=1 ip=<address>::<gateway>:<netmask>:::none BOOTIF=01-<the MAC, with dashes>
```

- **NetworkManager in the initramfs makes one profile of it,** bound to the card with that permanent MAC. A drive or card that comes, goes or dies changes the card's name, and the line still fits.
- **Nothing for it goes into the initramfs,** so dracut's `hostonly` setting doesn't matter.
- **The install's kickstart writes the line, and the `network` role keeps it,** on a host whose boot entries have `luks.uuid=` or `luks.name=` (with or without `rd.`), and an `ip=` argument. A host whose initramfs unlocks nothing isn't touched. An `ip=` of another form (DHCP, IPv6) is left as it is, with a message.

### How a run changes it

1. **The checks.** One physical card has the host file's MAC, uses it, and has the default route and the host's address. The line on the host has the same address. The host's own `nm-initrd-generator` reads each new command line, and must turn it into one profile with that MAC and that address. If one of these fails, the run stops with nothing changed.
2. **One `grubby --update-kernel=ALL`,** when a place differs: a boot entry, `/etc/default/grub`, or `/etc/kernel/cmdline`, from which the next kernel takes its line. The same call takes out a lowercase `bootif=` and an `rd.bootif=`, which both override the MAC.

- **A run that stops leaves a host that unlocks at the next boot,** as far as it was tried, in VMs: runs stopped after each step, and `grubby` killed 60 times. Each boot entry then held the whole old line or the whole new one, and the old one works as long as the card keeps its name.
- **`grubby` writes `/etc/kernel/cmdline` in place,** so a stop at that moment can leave it empty, and the next kernel would get no line at all. When the file holds nothing but the network's arguments, the role removes it, and `grubby` then writes it from a boot entry. A file with options of its own and no `root=` stays, with a message that says what to add.
- **The initramfs isn't rebuilt for the line.** One that was built before the change reads it too: the host VM test boots the one of an earlier commit's install with the new line.
- **Open:**
  - **A power loss** while `grubby` writes was not tried.
  - **The check runs the installed `nm-initrd-generator`,** and the boot runs the copy in the initramfs. They differ when NetworkManager was updated and no kernel came with it. If the two ever read the line differently, the check says nothing about that boot.
  - **Not run:** real hardware, a mirrored system drive, and a host installed by Hetzner's `installimage`.
- **There is no way back that works by itself.** Every entry gets the same line, GRUB changes entry only when a kernel doesn't load, and the rescue entry has no SSH server. That is why the host's own generator is asked first. The ways back by hand are in [host-boot-and-unlock.md](../docs/troubleshooting/host-boot-and-unlock.md#the-way-back).

### When the card is replaced

A new card has a new MAC, so the initramfs gives no card the address. A person adds `rd.bootif=0` at a console or from a rescue system, which has the initramfs ignore the MAC. The rest needs no console ([the steps](../docs/troubleshooting/host-boot-and-unlock.md#after-a-replaced-card)):

1. **The host answers after the unlock.** Its own profile names the old card, so it fits none. The initramfs's profile is still in `/run`, and `90-autark8s.conf` keeps NetworkManager from using it, by its origin. On a boot with `rd.bootif=0` alone, `autark8s-replaced-card.service` takes the origin `nm-initrd-generator` out of it before NetworkManager starts. SSH and the host's way out then work; the API ports, the nodes' way out and the vSwitch wait for the repair, as the firewall and the VLAN port go by the card's MAC and the saved profile.
2. **`host pull` puts the new MAC in the host file.**
3. **`host configure` repairs the profile, then the rest.** The `network` role finds the one saved profile with the host's address, puts the MAC in it and brings it up, inside a NetworkManager checkpoint: unless a new SSH session finds the uplink on it, with the address and the default route, NetworkManager is asked to go back to the initramfs's profile, and the run fails. Only then do the kernels' command lines lose `rd.bootif=0`, and the firewall gets the new card.

- **The role does this only when the running kernel was started with `rd.bootif=0` and the uplink runs on a profile in `/run`,** or when its saved profile names another MAC. It stops before it changes the network when no saved profile has the address, when more than one has, or when the profile doesn't come up by itself at a boot.
- **A run stopped at any point leaves a host that unlocks at the next boot and answers SSH,** and the next run finishes the repair. Stopped in VMs after the MAC, the switch, the end of the checkpoint, the command lines and the firewall's rule for the card. With a switch that wasn't confirmed, NetworkManager goes back to the initramfs's profile by itself when the checkpoint ends, after 80 seconds; in those runs it did.
- **That holds while `rd.bootif=0` is in the boot entries.** Added at a console it counts for one boot, so a reboot before the command lines are changed needs the console again.
- **The storage role writes the unit, and the install doesn't:** a host is configured before it holds anything, and a host without the unit needs one command more, in the initramfs.

### What it costs

- **A replaced card ends the remote unlock until someone adds `rd.bootif=0`,** at a console or from a rescue system. That is accepted: the alternative is an initramfs that gives the host's address to whichever card is there.
- **`BOOTIF` for a static address rests on NetworkManager's behaviour** ([research](research/networkmanager.md#in-the-initramfs)). dracut's manual describes it for a network boot. A later release could change it: the host VM test starts a host whose card has another name than at its install.

### Turned down

| Option                                                                           | Why not                                                                                                                                                                                                             |
| -------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ifname=uplink0:<mac>` with `ip=…:uplink0:none`                                  | It renames the card on every host in use. systemd matches the current MAC, so at each boot udev also tries to rename the VLAN on the card, and fails                                                                |
| A `.link` file with `PermanentMACAddress=`                                       | The command line and every initramfs must agree, so a stop between the two leaves a host that can't be unlocked. It renames the card too. It is the one to use if a tool ever comes that can only take a saved name |
| `ip=…:<mac>:none`                                                                | The host unlocks, but `systemd-network-generator` refuses the line and fails at every boot, which leaves the host `degraded`                                                                                        |
| `ip=…:::none` alone                                                              | One card gets the address, and with two connected cards it can be the wrong one                                                                                                                                     |
| No `allowed-connections` in `90-autark8s.conf`, so a replaced card needs no unit | Every normal boot then uses the initramfs's profile, without the saved one's IPv6 and DNS servers (tried in a VM)                                                                                                   |

## 8. When a host goes back to its provider

[The runbook](../docs/runbooks/retire-a-host.md) has the steps. Its wipe is a command of ours, `autark8s host wipe`, which jumps into AlmaLinux's installer in memory as the install does, writes zeros over every drive and powers the server off.

- **Not the provider's steps:** a host can be at any provider, and not every one has a rescue system. An installed system can't erase the drive it runs from.
- **Every drive goes,** also one the host file doesn't name. The server is given back, so nothing on it is to keep, and a host with a dead drive can still be wiped.
- **Overwriting is the only method,** for the fewest ways to fail. A discard is faster, but only an SSD has it and some keep the data, so it needs a check and a fallback. The cost is hours on a large hard disk.
- **It asks nothing beyond `--apply`,** and refuses only what the jump can't work with: a host key other than the one `~/.ssh/known_hosts` holds for the host (trusting on first use when absent), a server the guard can't read, a kernel or tools that can't load the installer, an uplink that doesn't match the host file or has no default route (on the card, or on a bridge the card is in), no DNS resolver other than a loopback one, no usable admin SSH key, or an installer tree without checksums.
- **It ends powered off:** nobody can log in afterwards to look.

The host-key lookup checks only `~/.ssh/known_hosts` under `<ip>` (or `[<ip>]:<port>` when the port is not 22), ignoring `/etc/ssh/ssh_known_hosts`, `UserKnownHostsFile` and aliases in `~/.ssh/config`, and `@cert-authority` lines.

## 9. When a volume group is removed

A volume group that leaves the host file is removed with the disks still in it, also those of VMs that are shut off. What they held must not show in a later VM's disk.

- **Overwrite, then remove.** Turned down: refusing while the group still holds a VM's disk. The group exists until its data can't be read, so a run that is cut off finds it again and starts over.
- **What is written is every extent LVM has given to a volume, on the physical volume itself,** read once the group is inactive. Zeros written through a volume would first copy the old blocks to its snapshots. An active thin pool shows as open, so the run refuses its group.
- **Not the whole device:** the time then follows the disks that go, not the drive. 300 GiB takes about 35 minutes on a hard disk, and a drive of 6 TB about 11 hours. The cost is that free extents keep what a volume deleted earlier left there.
- **Encrypted groups lose their LUKS keyslots instead,** also before the group is removed. A group in a LUKS volume that stays is overwritten, since its keys stay.
- **A failed member of a mirror keeps its data.** Both ways of erasing go through the array, which no longer writes to that drive, so its volumes stay readable, or its LUKS volume opens with the old keyfile or passphrase. Only its first and last 16 MiB are blanked, and on a larger drive the LUKS header starts after that.
  - **The run goes ahead and warns:** the plan and the end of the run name the drive, or the partition of it, and say to wipe the drive whole or destroy it before it leaves the host, once nothing uses it. It can be the system drive, or get a new volume group in the same run, and until it is out of use a new volume on that space can read what was there. The array is read again just before it is stopped, since a member can fail during an overwrite that takes hours.
  - **Turned down:** refusing until the member is back or gone, and overwriting the failed drive whole, which takes hours on a drive that may not take writes.
  - **A spare is warned of too:** a drive that is added back to a mirror that is whole again holds its old data, and the array doesn't write to it. `/proc/mdstat` doesn't tell it from a spare that never held a copy, so the warning speaks of any copy there.
  - **A member being rebuilt** is written to like the other one, and keeps nothing.
- **A shrink overwrites what it moved a volume off.** `pvmove` copies, so a volume made there later could read what the other one held. Only the extents moved are written, and only in an unencrypted group: an encrypted one leaves ciphertext. A shrink that moves nothing takes no longer.
  - **The record is a tag on the volume group** for each range, `autark8s.overwrite=<first extent>-<last>`, set before its move and removed once zeros are on it. A run that is cut off anywhere between finds the tag and overwrites, whatever size the host file has by then, also while the group's VMs run. Removing the group overwrites the tagged extents too.
  - **The zeros go through a temporary volume, `autark8s-overwrite`,** on exactly the tagged extents that no volume has. LVM then keeps every other volume off them, the group stays active, and the kernel can't write beside them. `lvcreate` gives it the tag `autark8s.temporary` in the same write that makes it, and the run removes only the volume that has both that name and that tag. When another volume has the name, `lvcreate` fails before anything is overwritten, and the run ends there until that volume is renamed. Writing to the physical volume itself needs the whole group inactive.
  - **The drive is told to keep the copy before its source goes.** `pvmove` returns while the copy can still be in the drive's write cache, and a power cut there would lose the volume that stays. The run flushes the physical volume after the move and again before the overwrite. Between the end of `pvmove` and that flush, a cut can still lose it.
  - **Turned down: the temporary volume as the only record.** A cut between the move and its creation would leave none.
  - **Its old content never shows:** `lvcreate` hides it from udev until the signatures at its start are wiped, and it isn't activated at boot.
  - **The limit:** a volume made on those extents between a cut and the next run can read them. The run leaves them as they are and names the volume.
- **Not shared with the overwrite of a VM's disk** ([talos-vm](../tofu/modules/talos-vm/README.md#a-volume-is-overwritten-before-it-is-deleted)). That one goes through libvirt, for one volume of a group that stays and whose pool runs. Here the pool is gone and the group is inactive.
