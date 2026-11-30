# A volume group, LUKS volume, mirror or libvirt pool is missing, or the storage plan refuses

The host file's `storage` block says what a server's drives hold. `scripts/ansible storage <server>` is the dry run: it reads the server, prints the plan that would make it match, and changes nothing. An empty `actions` list means the server matches.

## Healthy

```
ssh root@<ip> 'systemctl is-system-running; cat /proc/mdstat; vgs; virsh pool-list --all; ls /dev/mapper; journalctl -b -u "systemd-cryptsetup@*" --no-pager | tail; lsinitrd -m | grep -x mdraid'
```

- `running`.
- Each array with every drive up, `[UU]`, or still syncing. A mirror's first sync takes hours (about 3 for 2 TB), carries on after a reboot, and the pool is usable meanwhile.
- Each volume group of the `storage` block, and its libvirt pool `active` with autostart `yes`, beside the pool `images`.
- One `luks-<id>` mapping per encrypted volume, and no failed `systemd-cryptsetup@` unit.
- On a server with arrays, no `mdraid` in the initramfs: the arrays assemble after the root, and their volumes open by their keyfiles.

Under each volume group:

- **The device:** a GPT partition named after the volume group, a whole drive, or the mirror `/dev/md/<array>`, named in `/etc/mdadm.conf`.
- **When encrypted:** a LUKS volume labelled with the volume group's name, with two keys: the keyfile `/etc/luks/<volume group>.key` (mode 0600) and the server's passphrase. `/etc/crypttab` lists it between `# BEGIN storage role` and `# END storage role`, with `nofail`.
- **The boot order:** libvirt's daemons start after the volumes (`/etc/systemd/system/virtqemud.service.d/`), and the kernel command line has `rd.luks.uuid=<the root's LUKS id>`, so the initramfs asks only for the root.

```
ssh root@<ip> 'cat /etc/crypttab; ls -l /etc/luks/; grubby --info=ALL | grep -c rd.luks.uuid; for d in $(blkid -t TYPE=crypto_LUKS -o device); do echo "$d $(cryptsetup luksDump $d | grep -c ": luks2")"; done'
```

## Reading the plan

- `actions` lists, in order, what the run would remove (libvirt pool, volume group, LUKS volume, array, partition, a whole drive with what it holds), resize and create.
- `notes` says what is held or opened: an array that is degraded, recovering or missing a member is left alone, and the rest of the plan goes ahead. A closed LUKS volume the run keeps shows as "would open".
- A closed LUKS volume the run doesn't keep is erased without being opened. A volume from an earlier install shows this way.
- Everything the `storage` block doesn't declare is removed: a drive it doesn't use, and anything undeclared on a drive it uses.

## A refusal

The plan refuses before any change, and names the command and the device:

- **A logical volume it would remove, re-create or shrink is open.** It names the VMs that use it. Remove the VMs with OpenTofu first.
- **The system drive isn't installimage's GPT layout, or isn't the drive under `/`.** Changing it is a reinstall.
- **Something doesn't fit:** a drive is missing, the slices are larger than the drive, or an array carries no volume group.
- **What it reads doesn't add up:** a command failed or printed nothing, or two tools disagree about a device. Run the named command by hand. When udev was still probing, a second run is enough.

A real run checks each device again right before removing it: still the planned one, nothing mounted or open on it, and not the root's, `/boot` or the volume group `system`. A check that fails stops the run there.

## Causes seen

- **`degraded` after a reboot, with a volume group missing:** its LUKS volume didn't open. `journalctl -b -u "systemd-cryptsetup@*"` says why; the keyfile or its `crypttab` line is missing. `scripts/ansible host <server> --apply` writes both again.
- **A server installed over an older install asks for the old volume's passphrase at boot:** see [host-boot-and-unlock.md](host-boot-and-unlock.md).

## Checking the passphrase stays off the server's disk

A storage run sends the passphrase over SSH's input, never as a file. To see it on a run that formats a LUKS volume:

```
scripts/ansible storage <server> --apply -- -vvv > /tmp/storage-run.log 2>&1
grep -c 'AnsiballZ_' /tmp/storage-run.log
rm /tmp/storage-run.log
```

The count is `0`. A `PUT … AnsiballZ_` line means a module went to the server as a file, with its arguments: tell an admin. The log itself holds no secret.
