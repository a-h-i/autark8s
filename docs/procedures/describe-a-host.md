# Describing a host

Reads a server's hardware over SSH and writes what the repo needs to install it as a [host](../concepts/hosts-clusters-and-nodes.md).

- **Needs:** the server running a Linux, any distribution, that you reach over SSH as `root` with your key, and its main IPv4 address on the network card that carries its default route, or on a bridge that the card is in. A provider's image, an installed system or a [rescue system](../concepts/rescue-system.md) all do. The project has an admin with an age key, which the host's passphrase is encrypted to ([the quickstart](../quickstart.md#1-start-a-project), step 1).
- **Leaves:** `topology/hosts/<host>.yaml` with a `storage` block, the host's passphrase, and the server's key trusted by your SSH client.

Run every command from the repo root. `<host>` is the host's name, `<ip>` its main IPv4 address and `<region>` where it is, such as `fsn1.hetzner`.

## 1. The host file

<!-- tabs -->

**Over SSH** (default)

The first connection:

```sh
ssh root@<ip> true
```

- `ssh` shows the server's key and asks whether to trust it. Compare the fingerprint with the one your provider shows, on its console or in its panel, where it shows one. If they match, answer `yes` to save the key in your SSH client's configured known hosts.
- It returns without output. `Permission denied` means the server lacks your key for `root`: add it with whatever the provider offers, such as cloud-init's `ssh_authorized_keys` or its panel. The install needs `root` too; a login with `sudo` isn't enough.

Then read the hardware:

```sh
autark8s host add <host> --address <ip> --region <region> --read-hardware
```

It reads the server over SSH and changes nothing there. It writes `topology/hosts/<host>.yaml`: the address, every CPU, the memory, the uplink's MAC (plus its prefix and gateway when present) and every drive by its stable name. A CD-ROM, such as a cloud-init seed, is not a drive. When the default route goes through a bridge, as Proxmox sets it up, the MAC is that of the one direct physical network card in it; a bridge with none (such as a bond or VLAN) or several gets no `uplink`, and the command says why. [docs/project/topology.md](../project/topology.md) has every field.

**At Hetzner, through Robot**

Create a Robot webservice user in Robot under "Settings", "Web service and app settings". Put its login in the project, with the `sops edit` command this prints:

```sh
autark8s secret new accounts/hetzner-robot.sops.yaml username password
```

To start in rescue mode, run the following. The hardware reset stops all workloads. If activation or reset is uncertain, check Robot before acting again. Confirm rescue boot through the console.

```sh
autark8s hetzner keys                              # preview missing and Robot-only keys
autark8s hetzner keys --apply                      # add only missing admin keys
autark8s hetzner host rescue <ip> --reset          # verify the number and address
autark8s hetzner host rescue <ip> --reset --apply  # stops all workloads
```

If an addition fails or Robot does not confirm it, check Robot and preview again before retrying. Existing keys keep their labels. A label shared by two keys does not make them the same key.

Use `autark8s hetzner host rescue <ip> --last` for historical boot time and fingerprints. Verify the current host key through a trusted channel such as the server console. Trust that key in your SSH client's configured known hosts before continuing. A rescue system can have its own key. If the key changed, verify the new fingerprint before replacing the old entry.

With `--read-hardware`, `host add --hetzner` opens a fresh SSH connection (never reusing a shared connection or learning keys) and must authenticate as root without a prompt:

```sh
autark8s host add <host> --address <ip> --hetzner --read-hardware
```

This creates the host file and encrypted passphrase immediately. Robot supplies the datacenter region and server number (`provider_id`). To skip SSH, replace `--read-hardware` with `--cpus <count> --memory-mib <MiB>`. For an existing host, `autark8s host pull <host>` updates hardware only. Check the address, region and server number against Robot and edit them by hand if needed.

Preview display names for **all** hosts in `.hetzner` regions. Cancelled servers still qualify for creation and naming. A recorded server number must agree with the address. Only hosts without `provider_id` use the address alone. Missing servers are skipped. Resolve conflicts before applying.

```sh
autark8s hetzner host name
autark8s hetzner host name --apply
```

Coordinate with other operators so nobody edits Robot during the run. Each run reads the current inventory. A failure stops further renames and leaves completed changes in place. Preview again to check what remains before retrying.

<!-- /tabs -->

Before installing, check that the independently verified key for the running system is also in `~/.ssh/known_hosts` under `<ip>` for port 22 or `[<ip>]:<port>` for another port. The [install](install-a-host.md#1-a-system-to-start-from) looks there even when your SSH client uses a different file or alias. With the current rescue key there, no override is needed.

Either way:

- Review `reserve_mib` and `cpus.exclusive`: the starter gives 8192 and no exclusive cores.
- Every drive needs a name under `/dev/disk/by-id/`: with one that has none, the command stops with `disk <name> has no link in /dev/disk/by-id to name it by` and writes no host file. On a VM, give each drive a serial: its stable name carries it.

## 2. The storage block

Add the `storage` block: the system drive (or, for a mirrored system, the array) and the volume groups ([docs/project/topology.md](../project/topology.md#storage-the-disk-layout)).

```yaml
storage:
  system: { on: <one of hardware.drives, by its id>, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: <the same drive>, encrypted: true }
```

- Without `size_gib`, a volume group takes the rest of the drive.
- With `encrypted: true`, the host waits at every boot until a person gives its passphrase with `autark8s host unlock` ([an encrypted root](../concepts/encrypted-root.md)).

For a system on a mirror of two or more drives, name the array in `system.on` and list its drives. The volume groups for VMs can sit on the same array:

```yaml
storage:
  arrays:
    system: { raid: 1, drives: [<first drive's id>, <second drive's id>] }
  system: { on: system, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: system, encrypted: true }
```

Other drives get a volume group each, or a `storage.arrays` entry with a volume group on it, as [`xeon-w2145.yaml`](../../examples/reference/topology/hosts/xeon-w2145.yaml)'s `data`. **The install and the setup wipe every drive `storage` doesn't use, and everything on a used drive that `storage` doesn't declare,** the drive the server's present system runs from included.

Check it: `autark8s check --only topology-schema --only host-capacity`.

## 3. The passphrase

Every host has one, even with nothing encrypted. `autark8s host add` gives the host a random `luks_passphrase`, in `ansible/inventory/host_vars/<host>.sops.yaml`, encrypted to the admins' age keys. A host file written another way gets one from `autark8s host install`, when it is applied. `host add` never replaces a passphrase; every real `host install` does ([install-a-host.md](install-a-host.md)). `autark8s host passphrase <host>` prints it. By hand, `sops edit ansible/inventory/host_vars/<host>.sops.yaml` with the one key `luks_passphrase`: one line of at least 20 characters. The install, `autark8s host configure` and `autark8s host unlock` all read it from there.
