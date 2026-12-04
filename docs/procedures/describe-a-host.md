# Describing a host

Reads a Hetzner dedicated server's hardware and writes what the repo needs to install it.

- **Needs:** the server in Robot. `scripts/robot host list` shows a new one as `new`, with its main IP.
- **Leaves:** `topology/hosts/<host>.yaml` with a `storage` block, the host's passphrase, and its name in Robot.

Run every command from the repo root. `<host>` is the host's name and `<ip>` its main IPv4 address.

## 1. The rescue system

```
scripts/robot keys --apply                 # adds the keys in ansible/files/admins.pub that Robot lacks
scripts/robot host rescue <ip> --reset     # boots the rescue system, with those keys
```

The keys log you in; Robot's root password for the rescue system isn't shown.

## 2. The host file

```
scripts/robot host probe <ip> --name <host> --write
```

It writes `topology/hosts/<host>.yaml`: the memory, the CPUs, the region, the Robot number, the uplink's MAC and every drive by its stable name. [topology/README.md](../../topology/README.md) has every field. Review `reserve_mib` and `cpus.exclusive`: the draft gives 8192 and no exclusive cores.

Add the `storage` block: the system drive (or, for a mirrored system, the array) and the volume groups ([topology/README.md](../../topology/README.md#storage-the-disk-layout)).

```yaml
storage:
  system: { on: <one of hardware.drives, by its id>, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: <the same drive>, size_gib: <what's left>, encrypted: true }
```

For a system on a mirror of two or more drives, name the array in `system.on` and list its drives in the order installimage is to take them. The volume groups for VMs can sit on the same array:

```yaml
storage:
  arrays:
    system: { raid: 1, drives: [<first drive's id>, <second drive's id>] }
  system: { on: system, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: system, encrypted: true }
```

Other drives get a volume group each, or a `storage.arrays` entry with a volume group on it, as `host-1.yaml`'s `data`. **The setup wipes every drive `storage` doesn't use, and everything on a used drive that `storage` doesn't declare.**

Check it: `scripts/check --only topology-schema` and `scripts/check --only host-capacity`.

## 3. The passphrase (person)

Every host has one, even with nothing encrypted:

```
scripts/host-luks-init
```

It gives every host in `topology/hosts/` that has none a random `luks_passphrase`, in `ansible/inventory/host_vars/<host>.sops.yaml`, and never replaces one. By hand, `sops edit ansible/inventory/host_vars/<host>.sops.yaml` with the one key `luks_passphrase`: one line, at least 20 characters, and without `PASSWD` anywhere in it. The install, the `storage` role and `scripts/unlock` all read it from there.

## 4. Robot's name

Robot shows the server by number until it has a name. Once the host file is committed:

```
scripts/robot host name           # shows the change
scripts/robot host name --apply   # makes it
```
