# Host install

What Anaconda, kickstart, kexec, UEFI boot entries and QEMU's firmware do, as far as installing a host and testing an install in a VM depend on them. Gathered on 2026-12-04 with AlmaLinux 10.3 (the installer and packages of its BaseOS tree, kernel 6.12.0-264) in QEMU 11.1.3 with KVM on Fedora 45, unless a line says otherwise. Every `L` fact here was tried in a QEMU VM.

## Booting the installer

- **The installer is a kernel and an initrd** in the tree, under `images/pxeboot/`. The tree's `.treeinfo` lists a SHA-256 for each (`images/pxeboot/vmlinuz = sha256:...`). L: `curl`, `sha256sum --check`.
- **A kickstart can travel inside the initrd:** append a `newc` cpio archive that holds `ks.cfg` to `initrd.img`, and boot with `inst.ks=file:/ks.cfg`. No server, partition or ISO is needed, and the kickstart only ever exists in memory. L: `echo ks.cfg | cpio -o -H newc`, `cat initrd.img ks.cpio`.
  - An uncompressed archive is read only at an offset divisible by four, so zero bytes go between the two up to the next multiple of four: [initramfs.md](initramfs.md).
- **kexec starts the installer from a running Linux:** `kexec -l vmlinuz --initrd=<initrd> --command-line="inst.ks=file:/ks.cfg inst.repo=<tree> inst.text ip=dhcp"`, then `kexec -e`. It works from a system that runs from the very disk the install then erases. L.
- **The jump works from Debian too.** Debian 13 run from an initramfs, with its `kexec-tools`, `curl`, `cpio` and `ssh-keygen` and `dash` as `/bin/sh`, loaded and started AlmaLinux's installer on UEFI, and the install went through. L: `tests/host-vm/install uefi-mirror`.
- **The jump works from a host in use.** An AlmaLinux 10 host that the host playbook had set up, running from its own encrypted root with `/boot` and the EFI partition mounted and a libvirt VM running, loaded the installer with the `kexec` it already had and jumped, and the install went through. Tried on 2026-12-10. L: `tests/host-vm/install running`.
- **After a kexec from a system that booted with UEFI, the installer still sees UEFI** (`/sys/firmware/efi/efivars` is there) and installs for it. L (OVMF, edk2 20261117).
- **Timing:** the installer's SSH server answers 31 to 43 seconds after the jump. A `@core` install from the public mirror, to the installed system's first SSH answer, takes 250 to 300 seconds. L.
- **`kexec -e` must run in the foreground of the SSH session.** Started in the background (`nohup sh -c 'sleep 2; kexec -e' &`, or the same under `setsid`), it is killed when the session ends, in the installer's own system at least, and the machine never jumps. In the foreground, the session dies with the old kernel, and `ssh` returns 255 once its keepalives fail. L.
- **A static network for the installer:** `ifname=<name>:<mac> ip=<address>::<gateway>:<netmask>:<hostname>:<name>:none nameserver=<address>` on its command line. The card is renamed, the address is set, and the installer's SSH answers on it. L.
  - Anaconda writes that rename into the installed system, as `/etc/systemd/network/10-anaconda-ifname-<name>.link`, before the `%post` scripts run. An initramfs built in `%post` then names the card `<name>` too, and an `ip=` argument written for the card's predictable name configures nothing. Removing the file in `%post`, ahead of `dracut -f`, gives the card its predictable name. L.
  - udev still reports the predictable names of a renamed card: `udevadm info --query=property /sys/class/net/<name>` has `ID_NET_NAME_PATH` and its siblings. L.
- **The installer's environment has few tools:** no `pgrep`, `free`, `sgdisk`, `timeout` or `base64`, and no `test` binary (the shell's builtin is there, so `find -exec test` fails). `cat`, `touch`, `ls`, `chroot`, `sfdisk`, `wipefs`, `kexec`, `curl`, `cpio` and `systemctl` are there. L.
- **It has no `blkdiscard`, `fallocate` or `cmp`,** and it has `cryptsetup`, `mdadm`, `vgchange`, `lsblk`, `readlink`, `udevadm` and `dd`. Opening a drive with `O_EXCL` fails as busy while an array holds it. L (AlmaLinux 10.3, kernel 6.12.0-264).
- **udev starts the arrays it finds.** L.
- **`systemctl poweroff` over SSH powers the machine off from the installer,** a `%pre` script still running, in about 5 seconds. L.
- **The installer's Python can't run Ansible's modules:** it has Python 3.12, but a module fails to unpack ("Module result deserialization failed"), as the `cp437` codec that `zipfile` needs is missing. `raw` commands work. L (ansible-core 2.22).

## When an install fails

- **In text mode, Anaconda asks and waits.** A package the tree lacks stops a kickstart install at "Would you like to ignore this and continue with installation?", for as long as nobody answers. The process stays, no marker file appears, and the reason is in `/tmp/packaging.log`. L.
- **`inst.noninteractive` on the command line turns the question into a failure:** "Non interactive installation failed: ...", on the console and in the log. The installer stays up afterwards, and its SSH server still answers. L.
- **A kickstart Anaconda can't read ends the installer, and no script runs.** A line it doesn't know in a file that `%include` brings in, written by `%pre`, gives "Unknown command" and "The installer will now terminate". `%onerror` does not run. The installer's system and its SSH server stay up, `/run/anaconda.pid` names a process that is gone, and `/tmp/anaconda.log` ends with the reason. L.
- **The kickstart's `%onerror` and `%traceback` scripts run then,** within a second of the failure. L. Documented at https://pykickstart.readthedocs.io/en/latest/kickstart-docs.html (`%onerror`, `%traceback`).

## SSH into the installer

- **`inst.sshd` on the kernel command line starts an SSH server in the installer,** and the kickstart line `sshpw --username=root --sshkey "<public key>"` authorises a key for it. The account exists only while the installer runs. L. Documented at https://pykickstart.readthedocs.io/en/latest/kickstart-docs.html (`sshpw`).
- **With a key given that way, root's empty password is refused:** a login with no password was tried every few seconds from the jump until after the key login worked, and never accepted. L: `ssh -o PubkeyAuthentication=no -o PreferredAuthentications=none,password,keyboard-interactive`.
- **The installer makes a new SSH host key at every boot.** A `%pre` script can replace `/etc/ssh/ssh_host_ed25519_key` and its `.pub`, and restart `anaconda-sshd.service`; a client that knows the public half then connects with `StrictHostKeyChecking=yes`. L.
- **The SSH server can also be started by the kickstart alone,** without `inst.sshd` and `sshpw`: a `%pre` script writes the host key, `/root/.ssh/authorized_keys` and a config (`PasswordAuthentication no` and the like, ahead of the lines of `/etc/ssh/sshd_config.anaconda`), and runs `systemd-run --unit=<name> /usr/sbin/sshd -D -f <config>`. L.

## Storage in a kickstart

- **A `%pre` script can partition, and Anaconda uses the result.** `sfdisk --wipe always --wipe-partitions always <disk>` writes the table, over an earlier install with LUKS and LVM on it. The script writes the matching `part ... --onpart=<partition>` lines into a file, and the kickstart takes them in with `%include /tmp/<file>`, which is read after `%pre` has run. L.
- **The partition types:** `part biosboot --fstype=biosboot --onpart=` for a BIOS boot partition (type `21686148-6449-6E6F-744E-656564454649`), `part /boot/efi --fstype=efi --onpart=` for an EFI system partition (type `C12A7328-F81F-11D2-BA4B-00A0C93EC93B`). L.
- **An encrypted root:** `part pv.<name> --onpart= --encrypted --luks-version=luks2 --passphrase=<passphrase>`, then `volgroup` and `logvol` on it, gives LUKS2 under LVM. L.
- **`raid` can take an array that exists:** `--useexisting` reformats it, `--noformat` leaves its contents. The command has no option for the array's metadata version. V: https://pykickstart.readthedocs.io/en/latest/kickstart-docs.html (`raid`)
- **A mirror can be made in `%pre` and handed over whole.** `mdadm --create /dev/md/<name> --run --level=1 --raid-devices=2 --metadata=<version>` on the partitions, then `raid <mount point> --device=<name> --useexisting --fstype=<type>` in the kickstart, with both drives in `ignoredisk --only-use=`. An EFI system partition on a RAID 1 array with metadata 1.0 installs and boots; `/boot` and an LVM volume group on arrays with metadata 1.2 do too. L (UEFI with two NVMe drives, and BIOS with two virtio drives).
  - `--encrypted --luks-version=luks2 --passphrase=<passphrase>` on that `raid` line puts the LUKS volume on the array and the volume group's physical volume on LUKS. L.
  - `mdadm --create --homehost=<name>` names the arrays `<name>:boot` and so on, whatever the installer's own hostname is. L.
  - Anaconda knows `efi` only when it was started with UEFI, and `biosboot` only with BIOS. Started with BIOS, it takes the EFI partition as `--fstype=vfat --fsoptions=umask=0077,shortname=winnt`. L.
  - On BIOS, `part biosboot --fstype=biosboot --onpart=<partition>`, once for each drive's BIOS boot partition, and Anaconda installs GRUB's boot code on every drive of the mirror. L: the first sector of each drive; `autark8s-prove-mirror`.
  - Anaconda then writes `/etc/mdadm.conf` with the arrays, puts `rd.md.uuid=` for them on the kernel's command line, and writes one UEFI boot entry for each member of the EFI array. L.
  - Anaconda stops and starts those arrays again, and can lose a member there: [a-member-lost-at-install.md](../mirrored-drives/a-member-lost-at-install.md).
- **The boot loader is installed before the `%post` scripts run** ("Installing boot loader", then "Running post-installation scripts"). L.

## What the installer leaves on the installed system

- **Two copies of the kickstart, passphrase included:** `/root/anaconda-ks.cfg` and `/root/original-ks.cfg`. When the last `%post` script runs, the first exists and the second does not yet, so a `%post` script can't delete both. L.
- **`inst.nosave=all_ks` on the installer's command line stops both from being written.** With it, `grep -rl <passphrase> /` on the installed system (less `/proc`, `/sys`, `/dev` and `/run`) finds no file, the installer's logs under `/var/log/anaconda` included. L.
- **`ssh-keygen -A` in a `%post` script creates the system's SSH host keys,** and the installed system answers with them from its first boot. The public key can be read before the reboot, at `/mnt/sysroot/etc/ssh/` in the installer. L.
- **A `%post --nochroot` script can hold the installer before it reboots:** it runs in the installer, with the new root at `/mnt/sysroot`, and can wait in a loop for a file that something outside creates over SSH. L.
- **A locked root account breaks an SSH server in the initramfs.** With `rootpw --lock` and dracut-sshd (from EPEL), the initramfs answered with the system's host key but refused root's key: "Permission denied (publickey)". With `usermod -p '*' root` before the initramfs was built, it took the key. L. The cause is likely that the initramfs's SSH server runs without PAM, where OpenSSH refuses a locked account. I
- **dracut-sshd copies the host keys and `/root/.ssh/authorized_keys` when the initramfs is built,** so both must exist before `dracut -f`. Unlocking over it works: `ssh -tt root@<host> systemd-tty-ask-password-agent --query`, with the passphrase on standard input. L.

## UEFI boot entries

`Boot####` entries and their order are variables in the firmware, not data on a drive.

- **Erasing a drive leaves its boot entry behind,** pointing at a partition that no longer exists. The firmware fails on it at once and goes on to the next entry. L (OVMF: "BdsDxe: failed to load").
- **Anaconda replaces the entry that carries its own label and puts the new one first.** With the order `network, AlmaLinux` before a reinstall, the order afterwards was `AlmaLinux, network`. L: `efibootmgr` before and after.
- **`bootloader --leavebootorder` makes Anaconda write no entry at all.** The order stays, and the old entry stays with the erased partition's ID. On the next boot the firmware fails on it and falls back to its own entry for the drive, which loads `\EFI\BOOT\BOOTX64.EFI`. After that boot a new `AlmaLinux` entry exists and is first in the order. L. Shim's fallback loader creates it. I
- **A `%post` script can set the order and remove entries:** `efibootmgr -o <order>` and `efibootmgr -b <number> -B` work in the chroot. L.
  - With Anaconda's default entry and the order from before the install set again, the order held over the install and two reboots, and the firmware tried the network first, then booted the new system. L.
  - An entry's partition shows in `efibootmgr`'s output as `HD(<number>,GPT,<partition id>,...)`, and a partition that exists has a link under `/dev/disk/by-partuuid/`. An entry without one is stale. L.
  - With an old system under another label, Anaconda's new entry got a number the earlier order did not hold. Removing the stale entry and setting the order with the new entry after the network entries gave the same result: network first, then the new system, over two reboots. L.

## QEMU's firmware

- **Ubuntu 26.04's SeaBIOS does not boot from an NVMe drive.** With QEMU 10.2.1 and SeaBIOS 1.17.0-1ubuntu1 on a `q35` machine, the firmware's log says "Can not map memory bar over 4Gig", it never sets up the NVMe controller, and it ends in "No bootable device". The same happens with 2816 MiB of memory.
  - Fedora's SeaBIOS (`seabios-bin` 1.17.0-17.fc45, `bios-256k.bin`), given to that same QEMU with `-bios`, boots the same image.
  - The same image on a `virtio-blk-pci` drive boots with Ubuntu's SeaBIOS.
  - An NVMe drive behind a `pcie-root-port` boots with it too: `-device pcie-root-port,id=<port>,chassis=<n>` and `-device nvme,bus=<port>,...`. Other physical address bits of the CPU, and `pci-hole64-size=0`, change nothing.
  - L: `podman run --device /dev/kvm ubuntu:26.04`, with `-device isa-debugcon,iobase=0x402` for the firmware's log. Also V: observed on a GitHub-hosted `ubuntu-26.04` runner.
- **A GitHub-hosted `ubuntu-26.04` runner has a usable `/dev/kvm`** once a udev rule opens it to the runner's user. On an AMD EPYC 9V74 it ran a kickstart install in 275 seconds. V: observed on a workflow run.
- **SeaBIOS starts a system installed on `virtio-blk-pci` drives with no `bootindex`,** and a direct kernel boot (`-kernel`, `-initrd`) works under it as under OVMF. L (Fedora's SeaBIOS; one drive and a mirror of two).
- **OVMF boots from NVMe.** L (`edk2-ovmf` 20261117, `OVMF_CODE.fd` and a copy of `OVMF_VARS.fd` as two `pflash` drives).
- **OVMF keeps a boot order set with `efibootmgr -o`** across reboots when no device has a `bootindex`. L. With a `bootindex`, OVMF is expected to reorder the entries at every boot. I
- **A direct kernel boot under OVMF** (`-kernel`, `-initrd`) with the `pflash` variables attached lets Anaconda write its boot entry into them. L.
- **QEMU's user-mode network can stand in for a network boot that has nothing to offer:** `-netdev user,tftp=<empty folder>,bootfile=<name>` makes OVMF's PXE entry fail at once, and the firmware goes on to the next entry. L.
- **OVMF reports each boot attempt on the serial console** ("BdsDxe: loading Boot0002 ...", "BdsDxe: failed to load ..."). L.

## Ansible on the controller

- **A task delegated to `localhost` is not pipelined by `[ssh_connection] pipelining`.** The `local` connection reads `pipelining` from `[connection]`, `ANSIBLE_PIPELINING` or the variable `ansible_pipelining`. Without it, Ansible writes the module, arguments included, to a file under `~/.ansible/tmp` and deletes it after the task; `-vvvv` shows the `PUT ... AnsiballZ_command.py`. With `ansible_pipelining: true` in the task's `vars`, the module goes down a pipe. L (ansible-core 2.22).
- **`ANSIBLE_HOST_KEY_CHECKING=False` outranks options in `ansible_ssh_common_args`:** the ssh plugin puts `-o StrictHostKeyChecking=no` ahead of them, and ssh takes the first value. The variables `ansible_host_key_checking` and `ansible_ssh_host_key_checking` outrank the environment. L: a stub `ssh` that records its arguments.

## Installing a host on a dev platform server (2026-12-12 and 2026-12-13)

`v0.1.0-rc.2` and `rc.4` on one dev platform server (8 CPUs, 16 GiB, two 60 GiB NVMe drives, the Debian 13 cloud image). **L.**

- **The install runs from the installed Debian by kexec,** with no rescue system. The interface name and the address stay the same from Debian through the installer to AlmaLinux. The cloud-init seed does nothing after the install: AlmaLinux has no cloud-init. The Debian 13 cloud image names its uplink `enp0s2`.
- **OpenSSH ignores `HOME`:** a trial that sets `HOME` aside still offers the user's keys and writes the user's `known_hosts`. A trial's `ssh` needs `-F /dev/null`, its own key and its own `UserKnownHostsFile`.
- **The host came back** after a reboot from inside, a reset and a stop and start, each time with the same pools, volume groups and firewall.
