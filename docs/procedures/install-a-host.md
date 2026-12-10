# Installing a host

Installs a server from its host file and sets it up to run VMs. It is a step of the runbooks that give a cluster its hosts, not a goal by itself.

- **Needs:** the host's host file with a `storage` block, and its passphrase ([describe-a-host.md](describe-a-host.md), step 3). For the bridges its clusters' VMs attach to: the clusters list the host, and a cluster on a vSwitch has the host on it ([put-a-cluster-on-a-vswitch.md](put-a-cluster-on-a-vswitch.md)).
- **Leaves:** a running host. AlmaLinux 10 with the root in the volume group `system`; every volume group the `storage` block declares; libvirt with its pools; a bridge for each cluster network, with no host address, and the daemon for the libvirt networks OpenTofu creates on it; the firewall. With an encrypted root, everything but `/boot` is LUKS under one passphrase, and the root is unlocked over SSH at every boot.

Run every command from the repo root. `<host>` is the host's name and `<ip>` its main IPv4 address. Steps marked **(encrypted)** are only for a host with an encrypted root.

`autark8s-ansible <playbook> <host>` is a dry run. `--apply` makes it real, and arguments after `--` go to `ansible-playbook`.

When a step fails or refuses, the pages in [docs/troubleshooting/](../troubleshooting/README.md) say what to look at.

## 1. A system that runs from memory

The install starts from a Linux that runs wholly from memory, as a provider's rescue system or a network boot does, so every drive is free to erase. The server's only disks are the ones its host file lists: a system booted from a USB stick or from virtual media shows that medium as a disk, and the install refuses it. It needs root over SSH with your key, `kexec` (which the install adds itself where the system has `apt-get` and lacks it, as Hetzner's rescue system does), and the tools a rescue system has (`curl`, `cpio`, `sha256sum`, `ssh-keygen`, `lsblk`, `findmnt`, `ip`, `wipefs`, `pvs`); the dry run says when one is missing.

- **At Hetzner:**

  ```
  autark8s-robot host rescue <host> --reset --confirm <host>
  ```

  It boots the rescue system with the admins' keys. `--confirm` is needed because the host has a host file: the reset stops whatever runs on it.

- **Anywhere else:** boot the provider's rescue system, or a Linux from the network, with your SSH key for root.

## 2. The install

`ansible/ansible_collections/autark8s/host/playbooks/install.yml` jumps from that system into AlmaLinux's installer with `kexec`, and the installer installs the host from a kickstart the play writes from the host file. **It erases every drive of the host:** the system drives for the new system, the others so no earlier install on them boots. A system on an array has every drive of the array as its target, as a RAID 1 mirror. It installs only a server that runs from memory, matches its host file and has nothing in use, and you name the host twice.

1. The dry run reads the server and changes nothing:

   ```
   autark8s-ansible install <host> -- -e install_host=<host>
   ```

   "Show the plan" prints the `targets` (every system drive: one, or each drive of the system array, in the order of the host file), everything `destroyed` on them, the other drives it erases under `information`, the `installer` it would download, and the `kickstart`, with the passphrase left out. `refusals` must be empty.

2. The install:

   ```
   autark8s-ansible install <host> --apply -- -e install_host=<host> -e erase_confirmed=<host>
   ```

   - The server downloads the installer from `install_tree`, AlmaLinux's public mirror unless you set another, checks it against the tree's checksums, and jumps into it. Nothing on a drive has changed until then.
   - The new system then installs its packages itself, with `autark8s-host` from `rpm.autark8s.org` and what that requires from AlmaLinux's and EPEL's mirrors: the server must reach them during the install.
   - It takes about five minutes. The play follows the installer over SSH and prints nothing meanwhile; when the install fails it prints the installer's last lines, and the server stays in the installer.
   - Don't stop it with Ctrl-C after the jump: the installer carries on without the play and reboots into the new system by itself, and nothing has recorded the new host's SSH key. Install again in that case.
   - It ends by letting the installer reboot, checking that what answers has the key the installer made for the new system, and replacing the host's line in your `~/.ssh/known_hosts`. Its last task says what to run next.
   - To run it a second time, boot the system that runs from memory again first (step 1): the play refuses a server that runs from its drives.

## 3. The unlock (encrypted)

The install ends when the new system's initramfs asks for the passphrase over SSH:

```
autark8s-unlock <host>
```

- It prints `<ip>: passphrase accepted`. For about a minute afterwards port 22 refuses connections, until the system's own SSH starts.
- After every reboot after the install, run it once. Nothing unlocks a host unattended.
- `autark8s-ansible reboot <host> --apply` reboots a host and runs the unlock for you.

At Hetzner, compare the installed host with its host file:

```
autark8s-robot host verify <host>
```

It prints `<host>: the hardware block matches the server.`

## 4. The setup

1. The dry run of the drives prints the plan and changes nothing:

   ```
   autark8s-ansible storage <host>
   ```

   Read `actions`: it lists what is erased, resized and created so the host matches the host file's `storage` block. `refusals` must be empty.

2. The setup:

   ```
   autark8s-ansible host <host> --apply
   ```

   It installs any package the host lacks, restricts SSH to the admins' keys, makes the drives match the `storage` block, sets up libvirt and its pools, a bridge for each cluster network that lists the host, the firewall, the API proxy when the host runs a control plane, the libvirt exporter, and Alloy, which sends the host's metrics and logs to the observability cluster. Alloy needs `alloy_ingest_password` in `ansible/inventory/group_vars/hosts.sops.yaml`, and sends to `observability.base_remote_url` of `autark8s.yaml` or its default ([the observability page](../capabilities/observability.md#6-what-sends-to-the-ingest)); it doesn't need the observability cluster to run, and retries until it does. A second run reports `changed=0`.

   On a new host a dry run of `host` shows each role up to the first download or unit the run only pretends to install, says so, and goes on to the next role. `storage` has a full dry run there.

The same two commands apply a change to the host file or to the clusters that list the host.

## 5. The reboot

The setup opened the volumes itself; only a boot uses the boot wiring it wrote. Reboot once, before any VM depends on the host:

```
autark8s-ansible reboot <host> --apply      # reboots, unlocks, and waits until the host answers
ssh root@<ip> systemctl is-system-running
```

It prints `running`. Anything else: [host-storage.md](../troubleshooting/host-storage.md) and [host-network.md](../troubleshooting/host-network.md).
