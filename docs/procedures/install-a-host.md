# Installing a host

Installs a Hetzner dedicated server from its host file and sets it up to run VMs. It is a step of the runbooks that give a cluster its hosts, not a goal by itself.

- **Needs:** the host's host file with a `storage` block, and its passphrase ([describe-a-host.md](describe-a-host.md), step 3). For the bridges its clusters' VMs attach to: the clusters list the host, and a cluster on a vSwitch has the host on it ([put-a-cluster-on-a-vswitch.md](put-a-cluster-on-a-vswitch.md)).
- **Leaves:** a running host. AlmaLinux 10 with the root in the volume group `system`; every volume group the `storage` block declares; libvirt with its pools; a bridge for each cluster network, with no host address, and the daemon for the libvirt networks OpenTofu creates on it; the firewall. With an encrypted root, everything but `/boot` is LUKS under one passphrase, and the root is unlocked over SSH at every boot.

Run every command from the repo root. `<host>` is the host's name and `<ip>` its main IPv4 address. Steps marked **(encrypted)** are only for a host with an encrypted root.

`scripts/ansible <playbook> <host>` is a dry run. `--apply` makes it real, and arguments after `--` go to `ansible-playbook`.

When a step fails or refuses, the pages in [docs/troubleshooting/](../troubleshooting/README.md) say what to look at.

## 1. The rescue system

```
scripts/robot host rescue <host> --reset --confirm <host>
```

It boots the rescue system with the admins' keys. `--confirm` is needed because the host has a host file: the reset stops whatever runs on it.

## 2. The install

`ansible/playbooks/install.yml` runs installimage on a host in the rescue system. **It erases every drive of the host:** the system drives by installimage, the others just before it, so no earlier install on them boots. A system on an array has every drive of the array as its target, and installimage mirrors them (`SWRAID 1`). It installs only a host that proves it is in the rescue system and matches its host file, and only when you name it twice.

1. The dry run reads the host and changes nothing:

   ```
   scripts/ansible install <host> -- -e install_host=<host>
   ```

   "Show the plan" prints the installimage config, the `targets` (every system drive: one, or each drive of the system array, in the order of the host file), everything on them that is destroyed, and the other drives, which are erased. For a mirrored system the config has a `DRIVE<n>` line for each target, in that order, and `SWRAID 1`. `refusals` must be empty.
2. The install:

   ```
   scripts/ansible install <host> --apply -- -e install_host=<host> -e erase_confirmed=<host>
   ```

   - It takes about five minutes and shows installimage's output only when installimage ends. Meanwhile `ssh root@<ip> tail -f /root/<host>.log` shows it.
   - Don't stop it with Ctrl-C: installimage carries on without the play.
   - It ends by rebooting the host, checking the new system's host key, and replacing the host's ed25519 line in your `~/.ssh/known_hosts`.
   - To run it a second time, boot the rescue system again first (step 1): a completed install renames the rescue system, and the play refuses it.

## 3. The unlock (encrypted)

About two minutes after the reboot, the initramfs asks for the passphrase over SSH:

```
scripts/unlock <host>
```

- It prints `<ip>: passphrase accepted`. For about a minute afterwards port 22 refuses connections, until the system's own SSH starts.
- **Run it twice after an install.** The first boot relabels the files for SELinux and reboots by itself after about half a minute.
- After every reboot after the install, run it once. Nothing unlocks a host unattended.
- `scripts/ansible reboot <host> --apply` reboots a host and runs the unlock for you.

Then compare the installed host with its host file:

```
scripts/robot host verify <host>
```

It prints `<host>: the hardware block matches the server.` When the installed system names the NIC differently from the rescue system, `scripts/robot host probe <host> --write --force` records it.

## 4. The setup

1. The dry run of the drives prints the plan and changes nothing:

   ```
   scripts/ansible storage <host>
   ```

   Read `actions`: it lists what is erased, resized and created so the host matches the host file's `storage` block. `refusals` must be empty.
2. The setup:

   ```
   scripts/ansible host <host> --apply
   ```

   It installs the base packages, restricts SSH to the admins' keys, makes the drives match the `storage` block, sets up libvirt and its pools, a bridge for each cluster network that lists the host, the firewall, the libvirt exporter, and Alloy, which sends the host's metrics and logs to the observability cluster, and removes installimage's leftover config. Alloy needs `alloy_ingest_url_unencrypted` and `alloy_ingest_password` in `ansible/inventory/group_vars/hosts.sops.yaml` ([getting started](../getting-started.md#7-say-where-the-hosts-and-clusters-send-their-telemetry)); it doesn't need the observability cluster to run, and retries until it does. A second run reports `changed=0`.

   Only `storage` has a useful dry run on a new host: a dry run of `host` stops at the first task that needs a package the run only pretends to install.

The same two commands apply a change to the host file or to the clusters that list the host.

## 5. The reboot

The setup opened the volumes itself; only a boot uses the boot wiring it wrote. Reboot once, before any VM depends on the host:

```
scripts/ansible reboot <host> --apply      # reboots, unlocks, and waits until the host answers
ssh root@<ip> systemctl is-system-running
```

It prints `running`. Anything else: [host-storage.md](../troubleshooting/host-storage.md) and [host-network.md](../troubleshooting/host-network.md).
