# Ansible

Sets up the servers that run the clusters' VMs. Every playbook runs through one script, from the repo root, against one server:

```
scripts/ansible <playbook> <server>                              # a dry run: nothing changes
scripts/ansible <playbook> <server> --apply                      # the real run
scripts/ansible <playbook> <server> [--apply] -- <arguments>     # arguments for ansible-playbook
```

- Without `--apply` it is always a dry run.
- Everything after `--` goes to `ansible-playbook` as it is, such as `--diff` or `-e name=value`.
- Before the first run on a machine, `mise run ansible-deps` installs the collections the playbooks use, pinned in `requirements.yml`.
- A server is named by its file in `topology/hosts/`. The inventory, `inventory/topology.sh`, is built from [the topology](../topology/README.md).

## `host`

Sets a server up to run VMs, or brings it back in line after a change: base packages, its DNS resolvers, SSH, its drives, libvirt and its pools, the bridges its clusters' VMs attach to, the firewall, diagnosis tools, the exporters for libvirt's and the drives' metrics, and Alloy, which sends the server's metrics and logs to the observability cluster.

```
scripts/ansible host <server> --apply
scripts/ansible host <server> -- --diff      # a dry run that shows what each file would become
```

- A second run reports `changed=0`.
- On a server that was just installed, the dry run stops at the first task that needs a package the run only pretends to install. Use `storage` for the dry run there.
- **Resolvers:** the server asks Quad9's public resolvers, `9.9.9.9` and `149.112.112.112`, for every name. Set `resolvers_servers` to use others.
- **Telemetry:** Alloy needs `alloy_ingest_url_unencrypted`, the address of the observability cluster's ingest, and `alloy_ingest_password`, both in `inventory/group_vars/hosts.sops.yaml`. SOPS leaves a key ending in `_unencrypted` readable. [Getting started](../docs/getting-started.md) says how to create the file.
- **The host OS is AlmaLinux 10:** the roles use `dnf`, NetworkManager and `grubby`.

## `storage`

Only the part of `host` that makes a server's drives match what is declared for it.

```
scripts/ansible storage <server>             # prints the plan and changes nothing
scripts/ansible storage <server> --apply
```

- The dry run prints `actions`, what it would erase, resize and create, and `refusals`, why it won't. Read it before a `host` run that touches drives.
- An encrypted volume needs the server's `luks_passphrase`, in `inventory/host_vars/<server>.sops.yaml`.

## `install`

Installs a server from Hetzner's rescue system. **It erases every drive of the server:** the system drive by installimage, the others just before it, so no earlier install on them boots. The server is named twice, so a slip of the hand installs nothing.

```
scripts/ansible install <server> -- -e install_host=<server>
scripts/ansible install <server> --apply -- -e install_host=<server> -e erase_confirmed=<server>
```

- The dry run prints the install config, the drive it would erase, what that drive holds, and the other drives, which are erased too.
- The real run refuses unless the server is in the rescue system. It ends by rebooting the server.
- One server at a time.
- It runs Hetzner's `installimage` with the AlmaLinux 10 image, and reads Robot, Hetzner's server API, through `scripts/robot`. Robot's credentials are in `accounts/hetzner-robot.sops.yaml`.

## `update`

Updates every package on a server. It is apart from `host`, so a configuration change never upgrades the kernel, qemu or libvirt under running VMs.

```
scripts/ansible update <server>              # lists what would be updated
scripts/ansible update <server> --apply
```

- It doesn't reboot the server. A new kernel takes effect at the next reboot.

## `reboot`

Reboots a server, unlocks its encrypted root, and waits until it answers again. A dry run does nothing.

```
scripts/ansible reboot <server> --apply
```

- The unlock is `scripts/unlock <server>`: it answers the passphrase prompt of the initramfs's SSH server with the server's `luks_passphrase`, from `inventory/host_vars/<server>.sops.yaml`.
- One server at a time.
