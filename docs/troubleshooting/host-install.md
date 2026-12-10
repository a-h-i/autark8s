# The install playbook refuses, or the install fails

`autark8s-ansible install <host> -- -e install_host=<host>` is the dry run: it reads the server, prints the plan and every refusal, and changes nothing. Start there.

## Healthy

- The dry run's plan has an empty `refusals` list, `targets` that are the host file's system drives (one, or each drive of the system array, in the host file's order), and a `kickstart` whose `%pre` names those drives in `system_drives` and every other drive of the host in `other_drives`.
- The real run jumps into the installer, waits for the install, lets the installer reboot, and ends with "`<host>` is installed" and the next commands.
- The installed host has, on each system drive, an EFI partition (UEFI) or a BIOS boot partition (BIOS), then `/boot` and the root's partition. On a mirror these are RAID 1 arrays named `<host>:esp` (UEFI only), `<host>:boot` and `<host>:root`. An encrypted root is one LUKS2 volume under the volume group `system`.

## A refusal

The play lists every reason at once, and has changed nothing. A wrong name on the command line is refused alone, before the server is contacted.

| The play says                                                                                                                        | Look at                                                                                                                                                                                                                                                                                                                                                                 |
| ------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `G1 names`: the host isn't named, or is named differently by `install_host`, `erase_confirmed` and `--limit`                         | The command line: one host, the same name in each place                                                                                                                                                                                                                                                                                                                 |
| `G2 running system`: "/ is /dev/..., a block device: the server must run from memory"                                                | The server runs an installed system. Boot its rescue system; at Hetzner, `autark8s-robot host rescue <host> --reset --confirm <host>`                                                                                                                                                                                                                                   |
| `G2 running system`: "`<tool>` isn't on the server"                                                                                  | The running system lacks `curl`, `cpio`, `sha256sum` or `ssh-keygen`, or it lacks `kexec` and has no `apt-get` to install it with. Install it there, or boot another system                                                                                                                                                                                             |
| `G3 hardware`: a drive "isn't on the server", or a disk "isn't in the host file's hardware.drives"                                   | `ls -l /dev/disk/by-id/` on the server against `hardware.drives` in the host file. Every drive of the server is listed, and nothing else. A replaced drive has a new id. A disk that is the medium the running system booted from, such as a USB stick or virtual media, doesn't belong in the host file: boot the server from the network or its rescue system instead |
| `G3 hardware`: no NIC, or several, "have the permanent MAC", or the NIC "doesn't hold the host's address"                            | `ip -br link` and `ip -br addr` on the server against `hardware.uplink.mac` and `address` in the host file                                                                                                                                                                                                                                                              |
| `G3 hardware`: "no default route goes through ..." or "names no resolver the installer could reach"                                  | `ip route` and `/etc/resolv.conf` on the server. The installer gets the address and gateway the running system has, and its resolvers; where those are only its loopback, such as `127.0.0.53`, it gets the host's own from the project. This message means neither is there: set `install_nameservers`                                                                 |
| `G4 target`: "the system drive `<id>` isn't on the server", "isn't in hardware.drives" or "not a whole disk"                         | `storage.system.on` is one of `hardware.drives`, or an array of them                                                                                                                                                                                                                                                                                                    |
| `G4 target`: "the system array `<name>` lists the drive `<id>` twice", or "has `<n>` drive(s); a mirror needs two or more"           | `storage.arrays.<name>.drives` in the host file: each system drive once, and at least two of them                                                                                                                                                                                                                                                                       |
| `G4 target`: "the system drive `<id>` holds ... MiB, and its partitions need ... MiB"                                                | `boot_gib` and `root_gib` in `storage.system` against the smallest system drive                                                                                                                                                                                                                                                                                         |
| `G4 target`: "luks_passphrase ..."                                                                                                   | `luks_passphrase` is one line of at least 20 characters                                                                                                                                                                                                                                                                                                                 |
| `G4 target`: "the root is encrypted and luks_passphrase isn't set", although `ansible/inventory/host_vars/<host>.sops.yaml` holds it | `ls ansible/collections/`: a fresh worktree or checkout has no collections, so the sops vars plugin doesn't load and no `*.sops.yaml` host variable is read. `mise run ansible-deps` installs them                                                                                                                                                                      |
| `G5 running`: a device "is mounted at ...", or `qemu`, `libvirtd` or `virtqemud` "run"                                               | `findmnt` and `pgrep -a "qemu                                                                                                                                                                                                                                                                                                                                           | libvirtd | virtqemud"` on the server: nothing on its drives mounted, none of these running |
| "observation `<name>` isn't in its format", "failed with exit code", "printed nothing" or "is missing"                               | The refusal names the command. Run it by hand over SSH and read its error; a tool the running system lacks, such as `pvs` or `lsblk`, shows here                                                                                                                                                                                                                        |

## The jump fails

Nothing on the server's drives has changed, and the play removed the kickstart from the server's memory. Likely causes, none seen on a real server:

- **"The jump was not prepared":** the message carries the failed step's error. "`kexec` isn't on the server, and apt-get could not install kexec-tools": the running system has no `kexec`, and its package sources did not answer or do not have the package; install `kexec` there by hand. The server could not download the installer's kernel or initrd from `install_tree` (`curl -sI <install_tree>/.treeinfo` on the server), a download didn't match the tree's checksum, or `kexec` refused to load the installer: `cat /proc/sys/kernel/kexec_load_disabled` prints `1` on a system that disables it.
- **"The server did not jump: the connection ended, but its old system still answers", or "kexec did not start the installer (exit code `<n>`)":** the installer was loaded and not started. `dmesg | tail` on the server.
- **"the installer's SSH server did not answer in 600 seconds":** the server jumped and the installer didn't come up on the network. Look at the server's console. The installer takes its address from the kernel arguments the plan shows as `installer_arguments`; a wrong gateway, or a NIC the installer's kernel has no driver for, shows there.

## The install fails

The play prints the installer's last lines, and the server stays in the installer. Every drive of the host may already be erased.

**Logging in to the installer:** it takes the admins' keys. Its host key was made for that run and is in no file of yours, so check nothing against it: `ssh -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no root@<ip>`, and enter no secret there. The logs are `/tmp/anaconda.log`, `/tmp/packaging.log` and `/tmp/ks-script-*.log`.

Causes seen, in a test VM:

- **"The installer will now terminate" at the end of `anaconda.log`:** the installer could not read the kickstart, and no script of it ran after `%pre`. The lines above it name the command.

Likely causes:

- **A `%post` script failed:** "The install failed", and `/mnt/sysroot/tmp/autark8s-post.log` in the installer has the script's output.
- **`dnf` fails in that log:** the new system installs `epel-release` and `autark8s-host` there, and `dracut-sshd` on a host with an encrypted root. It names the package it can't find, the repository it can't reach among `rpm.autark8s.org` and AlmaLinux's and EPEL's mirrors, or the signature it refuses. Once the server reaches them, install again.
- **"The install ended and the installer no longer answers":** the installer went away before the play could read it. The lines shown are the last ones the play streamed from the installer's logs while it ran.
- **"The installer stopped answering before the new system's host key was read":** the same, a step later. The play tries each read of the installer again for a minute (`install_read_wait`) before it gives up, and the server was not told to reboot.
- **"install: the drive `<id>` isn't on the server", or "the drives `<id>` and `<id>` are both ...":** the installer's kernel sees the drives differently from the system the play observed. No drive was changed. `ls -l /dev/disk/by-id/` in the installer shows its names.
- **`mdadm` or `wipefs` fails in `ks-script-*.log`:** an array or a volume of an earlier install still holds a drive. `cat /proc/mdstat` and `lsblk` in the installer show which.
- **A package or the repository can't be read:** the installer can't reach `install_tree`, or the tree changed during the install. Run the install again.
- **"The install had not ended after ... seconds":** the installer is still working or hangs. Its console and `/tmp/anaconda.log` show where.

Running the install again is safe once the cause is fixed: boot the system that runs from memory again first.

## After the install

Likely causes, none seen on a real server:

- **"The installer holds no ed25519 host key for the new system":** the install ended, and the new system has no `/etc/ssh/ssh_host_ed25519_key.pub` the play can read. The play did not let the installer reboot; `ls /mnt/sysroot/etc/ssh/` in the installer.
- **The installed system doesn't answer in time:** the play read the new system's key from the installer and accepts no other. Look at the server's console: a boot that stops before the network is up, or a firmware that started something else. On UEFI the install keeps the boot order it found, with the new system in the old system's place, so a server that boots from the network first still does.
- **The play was stopped on your machine after the jump:** the installer finishes and reboots by itself ten minutes later. No file of yours has the new host's key: install again.
