# Hosts

Ansible installs the hosts that run the clusters' VMs and sets them up, with the playbooks of the platform's host collection, `autark8s.host`. Each playbook runs through an `autark8s host` command, from inside the project, against the hosts it names:

```sh
autark8s host <verb> <host>...            # a dry run, then a yes in a terminal
autark8s host <verb> <host>... --apply    # the real run, without asking
```

| Command              | Playbook        |
| -------------------- | --------------- |
| `host install`       | `install`       |
| `host configure`     | `host`          |
| `host update`        | `update`        |
| `host reboot`        | `reboot`        |
| `host wipe`          | `wipe`          |
| `host replace-drive` | `replace_drive` |

- Without `--apply` it shows the dry run first. In a terminal it then asks whether to make the change; outside one it changes nothing. `host wipe` never asks.
- `host replace-drive` takes one host, and only the switches of its own: [replacing a drive of a mirrored host](../procedures/replace-a-mirrored-drive.md). Without `--old` or `--new` it only reads: it never asks and rejects `--apply`. Only `--old` and `--new` follow the dry-run, `--apply` and prompt behaviour above.
- Every named host needs its host file, and the run is limited to those hosts.
- `host configure` and `host update` also show what changes in each file with `--verbose`, line by line.
- `--trace <file>` records a run of any of them but `host replace-drive` in a new file that only you can read: Ansible's own log, with each step and the commands that reached the host. Ansible leaves out what a step marks as secret. It names hosts and addresses, so read it before you send it to someone.
- To reach a host through a jump host, give its address a `ProxyJump` in your `~/.ssh/config`. These commands and `host unlock` all use it.
- Before the first run on a machine, `mise run ansible-deps` installs the collections the playbooks use, pinned in `ansible/requirements.yml`.

## Inventory and limits

The CLI builds a private, temporary `hosts.yaml` from [the topology](topology.md) for each command. It checks every host, cluster and vSwitch, including files outside the limit. Each file must match its schema and name. Each cluster member needs a host file with an uplink MAC, each node must run on a member, and node names must be unique within the cluster. Each topology file must be a regular file (or a symlink to one) holding one YAML document, each cluster can belong to at most one vSwitch, no two vSwitches may share a `vlan`, and no two clusters an `id`. A repeated host `address` or VM `ip_last_octet` stops a play only where the play uses it (the named hosts, API peers for `configure`, or clusters listing the named hosts); a repeat elsewhere prints a warning line. It also checks `admins`, `trust`, `dns` and `observability` of `autark8s.yaml` and refuses an unknown top-level section; a fault in another section prints a warning line. Fix the file and field named in an error before trying again. An invalid generated inventory stops the command before installation replaces passphrases.

Every `autark8s host` playbook command (`install`, `configure`, `update`, `reboot`, `wipe` and `replace-drive`, unless `ANSIBLE_INVENTORY` is set) and `host add` also refuse a project still carrying `observability.base_remote_url` until `autark8s update` moves it to `observability.ingest`.

No host has a [reserved name](topology.md), and inventory generation checks even hosts outside the limit. VM names are unaffected. Four of the names mean something else to Ansible:

- Ansible creates the groups `all` and `ungrouped`. A host named `all` can cause an error or silently drop another target. For `ungrouped`, Ansible can assign the host's variables to the group. Without `ansible_host`, SSH connects to whatever machine resolves as `ungrouped`, which may differ from the host's configured address.
- The CLI creates the group `hosts`. A host with that name can make a play succeed without selecting any machines.
- Ansible uses `localhost` for the workstation. Tasks meant for the workstation would run on that host as root, even in a play for another host.

The inventory includes all hosts. The CLI passes the requested names to Ansible as `--limit`. Ansible treats strings in this inventory as literal data. Templates in `group_vars` and `host_vars` still render. Project `ansible/inventory/group_vars` and `ansible/inventory/host_vars` stay in place. The temporary directory links to them so Ansible can load ordinary variables and the SOPS plugin can decrypt encrypted variables in memory. The CLI removes the directory when the playbook returns.

- **The real run is refused when what the dry run read has changed by the time you confirm.** That is `autark8s.yaml`, a file it used under `topology/`, a file of `trust.roots`, or anything in `ansible/inventory/group_vars` or `host_vars`, a note or an editor's swap file included. An entry that was added or removed counts too. Nothing is changed then: run the command again to see a new dry run. With `--apply` there is no dry run to compare with, except in `host replace-drive`, which always shows one first. An edit made while a play runs is not caught: Ansible reads the variables again for the real run, so leave these files alone until it ends. That includes the hours in which `host replace-drive` fills a drive.
- Set `ANSIBLE_INVENTORY` to a nonempty source to bypass generation, its checks and the comparison with the dry run. Requested host names still need project files. Check that the source points those names at the intended machines and supplies the required variables.
- The CLI sets `ANSIBLE_INVENTORY_ENABLED` to `yaml` for generated inventory and `script` for a custom source. These environment defaults take precedence over `ansible.cfg`. An explicit environment value wins. For generated inventory it must include `yaml`, `ansible.builtin.yaml` or `ansible.legacy.yaml`, for example `script,yaml`.
- The playbooks use the host's own `/usr/bin/python3`. To use another, set `ANSIBLE_PYTHON_INTERPRETER`, `interpreter_python` in an `ansible.cfg`, or `ansible_python_interpreter` in `host_vars` or `group_vars`.
- A variable of a playbook that no file of the project states goes in `ansible/inventory/host_vars/<host>.yaml`, which overrides the generated inventory, or in `ansible/inventory/group_vars/hosts.yaml` for every host, which does not override what the inventory gives a host by itself, such as `resolvers_servers`.

## `host configure`

Sets a host up to run VMs, or brings it back in line after a change: its packages, its DNS resolvers, SSH, its drives, libvirt and its pools, the bridges its clusters' VMs attach to, the firewall, diagnosis tools, the exporters for libvirt's and the drives' metrics, the daily look whether it is due for updates or a reboot, and Alloy, which sends the host's metrics and logs to the project's ingest when it states one.

```sh
autark8s host configure <host>...
autark8s host configure <host> --verbose     # a dry run that shows what each file would become
```

- **The storage plan comes first** in the dry run, per host: `erases` lists every action that loses data (a drive wiped, LUKS erased, a volume group or a partition removed, or something replaced), `actions` everything it would erase, resize and create, and `refusals` why it won't. Read it before applying: making the drives match the `storage` block can erase them. An unencrypted volume group that still holds VMs' disks is overwritten first, which can take hours; its line says so ([Reading the plan](../troubleshooting/host-storage.md#reading-the-plan)).
- An encrypted volume needs the host's `luks_passphrase`, in the project's `ansible/inventory/host_vars/<host>.sops.yaml`; every real `autark8s host install` makes a new one, and `autark8s host passphrase <host>` prints it. A server that `host install` did not install has none until you make it: `autark8s secret new ansible/inventory/host_vars/<host>.sops.yaml --generate luks_passphrase`.

- A second run reports `changed=0`.
- **Packages:** the playbook first installs the newest `autark8s-host` from `rpm.autark8s.org`, the package that requires every distribution package a host needs. It installs the packages new to that list, and they may upgrade packages the host already has. [Updating a host](../procedures/update-a-host.md) upgrades every package. The install puts the package on a new host.
- On a host that was just installed, the dry run shows each role up to the first download or unit it only pretends to install, says so, and goes on to the next role. The storage plan is complete there.
- On a host that lacks a package `autark8s-host` requires, the dry run names the packages and shows nothing after the storage plan: the other roles can't show what they would do without them. A host that has every one of them, and lacks only `autark8s-host` itself, gets one line and the whole dry run.
- **Resolvers:** the host asks the resolvers the inventory gives it as `resolvers_servers`, for every name. They come from its host file's `dns`, else `dns.default.host` in `autark8s.yaml`, else Quad9's `9.9.9.9` and `149.112.112.112` ([Project settings](settings.md#dns-default-resolvers-and-dns-automation)).
- **Trusted roots:** the host trusts the certificates of `trust.roots` in [`autark8s.yaml`](settings.md#trustroots) besides its own roots, through its trust store, from the first role on. A run after the roots change (one added, dropped or renewed) rebuilds the store and restarts Alloy, and so does the next run after one that failed before it could; a project that names no root leaves no file of autark8s's in the store. A listed file that is missing or holds more than certificates stops every `autark8s host` playbook command (`install`, `configure`, `update`, `reboot`, `wipe` and `replace-drive`, unless `ANSIBLE_INVENTORY` is set), naming the file, until it is fixed. If Alloy logs `x509: certificate signed by unknown authority` (`journalctl -u alloy | grep x509` on the host), check that the host holds the root: `ssh root@<host> grep -cxF "$(openssl x509 -in trust/company-root.pem | sed -n 2p)" /etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem` counts 1 or more when it does. When it counts 0 after a good `host configure`, run `update-ca-trust` on the host, then `host configure` again, which restarts Alloy.
- **Telemetry:** Alloy follows from `observability.ingest` of [`autark8s.yaml`](settings.md#observabilityingest), the project's [ingest](../concepts/the-observability-ingest.md).
  - **With an ingest,** Alloy runs and sends there, with `alloy_ingest_password` of the project's `ansible/inventory/group_vars/hosts.sops.yaml`. Without that password `host install` and `host configure` make it, after the dry run and your yes, where the ingest is a cluster of the project. For an ingest outside it they stop before the dry run and say how to put it in ([Observability](../capabilities/observability.md#the-hosts)). The other host commands run without it.
  - **With none,** Alloy is installed and its service is off, and no password is needed. An Alloy that ran is stopped and disabled, which the dry run shows. Its configuration, the password on the host and its access to the audit log stay from before; nothing uses them while Alloy is off.
  - **With the old `observability.base_remote_url`,** the command is refused until the project has moved to the ingest ([Inventory and limits](#inventory-and-limits)).
  - **An inventory of your own** (`ANSIBLE_INVENTORY`) gives the address as `alloy_ingest_url`, and the password. Without the address, Alloy is off.
- **The host OS is AlmaLinux 10:** the roles use `dnf`, NetworkManager and `grubby`.

> **Updating to v0.3.0:** `alloy_ingest_url_unencrypted` in `ansible/inventory/group_vars/hosts.sops.yaml` has no effect. `autark8s update` takes it out with the age key of one of the file's recipients. It stops without that key (saying how to do it by hand), on any other `sops` failure (showing `sops`' own message), or when any other git-tracked non-Markdown file names `alloy_ingest_url_unencrypted` outside a `#` or `;` comment line. `--continue` goes on once you fix what it names ([When `update` stops](../runbooks/update-a-project.md#when-update-stops)).

## `host install`

Installs a server from whatever Linux it runs, its installed system or a provider's rescue system: it jumps into AlmaLinux's installer with `kexec`, and the installer follows a kickstart written from the host file. **It erases every drive the host file lists:** the system drives for the new system, the others so no earlier install on them boots.

```sh
autark8s host install <host>...
autark8s host install <host>... --apply
```

- The dry run prints, per host, the kickstart, the drives it would erase, what they hold, and the other drives, which are erased too. It lists what it found as refusals and as information, such as the VMs that run on the server and the disks its host file doesn't list, which the install leaves as they are. It names each host whose LUKS passphrase it would replace or create, in `ansible/inventory/host_vars/<host>.sops.yaml`.
- Every real run replaces each named host's passphrase (or creates one if missing) before it starts; commit the updated `ansible/inventory/host_vars/<host>.sops.yaml` afterwards, because git's history is the only copy of the passphrase it replaced. It refuses unless the server matches its host file, and nothing overrides a refusal. A server with running VMs is installed over them. It ends by rebooting into the new system and recording its SSH key.
- Several hosts are installed in one run, each by itself: one that is refused or fails leaves the others to finish. The playbook run without a host named installs nothing.
- `autark8s host install` is the way to run it: it names hosts by their host files and shows a dry run unless told otherwise. `ansible-playbook autark8s.host.install --limit <limit>` run directly, without `--check`, is a real run: it installs every host the limit matches, `all`, a group or a pattern included, with no dry run first.
- It works on UEFI and on BIOS, with the system on one drive or on a RAID 1 mirror. The server needs a kernel that allows `kexec`, `lsblk` and `ip`, and a way to reach `install_tree`, AlmaLinux's public mirror by default, as does the workstation, which reads the checksums there. It needs `kexec`, `curl` and `sha256sum` too; where one is missing and the system has `apt-get` or `dnf`, the install adds its package first, as `kexec-tools` in Hetzner's rescue system.

## `host update`

Updates every package on a host.

```sh
autark8s host update <host>...              # lists what would be updated, then asks
autark8s host update <host>... --apply
```

- It doesn't reboot the host. A new kernel takes effect at the next reboot.
- When it ends, it looks again whether the host is due for updates or a reboot, on a host that `host configure` has given that look ([host-updates.md](../troubleshooting/host-updates.md)).
- It also moves Alloy to the version the release names. A running one is restarted when its version changed; one that is off stays off.

## `host reboot`

Reboots a host, unlocks it when its `storage` says the system is encrypted, and waits until it answers again. The dry run lists, per host, the VMs that would stop and whether it would unlock the host.

```sh
autark8s host reboot <host>...
autark8s host reboot <host>... --apply
```

- The unlock is `autark8s host unlock <host>`: it answers the passphrase prompt of the initramfs's SSH server with the host's `luks_passphrase`, from `ansible/inventory/host_vars/<host>.sops.yaml`.
- One host at a time: each is back and unlocked before the next goes down.
- It knows the host has started anew by its boot ID (`/proc/sys/kernel/random/boot_id`), which it reads over SSH before the reboot and then until it is another one. Only then does it unlock the host.
- A reboot that can't be confirmed within 20 minutes fails the run, which says whether the host answers now. No further host is rebooted. Look at the host before you reboot it again: it may still be going down, or wait for its unlock. For a host whose VMs take longer to stop, `reboot_timeout: <seconds>` in `ansible/inventory/host_vars/<host>.yaml` sets the limit.
- It reaches the host as the other plays do, with the inventory's `ansible_port` and `ansible_ssh_common_args`. The unlock runs `ssh` itself, which reads your `~/.ssh/config` and not those variables.

## `host wipe`

Erases every drive of a server and powers it off, at any provider. Nothing is installed, and **nothing on the drives can be recovered**.

```sh
autark8s host wipe <host>...              # shows what it would erase; changes nothing
autark8s host wipe <host>... --apply      # erases it at once
```

- **It never asks,** in a terminal either. `--apply` is the only yes, and it ends the VMs that run on the host.
- **It erases every drive the server has,** those its host file doesn't name too.
- The preview lists every drive, with what each holds, the running VMs, and the data that isn't encrypted.
- It checks only `~/.ssh/known_hosts` under `<ip>` (or `[<ip>]:<port>` when SSH listens on another port than 22), ignoring `/etc/ssh/ssh_known_hosts`, `UserKnownHostsFile` and host aliases from `~/.ssh/config`, and `@cert-authority` lines. It refuses a server whose SSH key disagrees with that entry; with no matching entry, it trusts the first key presented (check the fingerprint at the provider first).
- It refuses when what the jump needs is missing (the preview prints each refusal):
  - a kernel that allows `kexec`; `lsblk` and `ip`; and `kexec`, `curl` and `sha256sum` where neither `apt-get` nor `dnf` can add them;
  - one physical NIC holding the host file's uplink MAC, address, and default route;
  - an SSH key for at least one of `admins` in `autark8s.yaml`, and none with a double quote;
  - a readable `install_tree/.treeinfo` with `sha256` checksums for the installer.
- The installer uses `install_nameservers`, else the server's non-loopback resolvers in `/etc/resolv.conf`, else the host's own `resolvers_servers`.
- It starts from the installed system or from a rescue system, and jumps into AlmaLinux's installer as [`host install`](#host-install) does. It needs the same tools on the server, and no passphrase (`pvs` is optional and adds volume group names to the preview when installed).
- Each drive is overwritten with zeros from start to end in parallel, which takes hours on a large hard disk.
- The run prints each drive's progress on state change and every ten minutes, and gives up only when no drive moved for 30 minutes (`install_wipe_wait: <seconds>` in `ansible/inventory/host_vars/<host>.yaml` sets another limit).
- Several hosts are wiped in one run, each by itself: one that is refused or fails leaves the others to finish.
- A drive that can't be erased doesn't stop the others. The command then names it and fails, and the server stays on, in the installer.
- It fails the same way when the installer doesn't show a drive that the server showed just before. Another run starts from the installer and can't see that drive either: start a rescue system that shows it and wipe from there, or have your provider erase or destroy it.
- A drive that only the host file names, such as a dead one, is a warning, in the preview and at the end. If it is still in the server, it may hold data.
- The command knows only that the server no longer answers. Check at the provider that it is off.
- If the command is interrupted after the jump, the wipe goes on, and the server stays on when it ends.

**What it can't promise:** an SSD can keep old copies of data in cells no command reaches. Data that was encrypted stays unreadable there without its passphrase. The preview names what was never encrypted.
