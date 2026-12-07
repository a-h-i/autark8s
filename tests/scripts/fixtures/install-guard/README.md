# Install guard fixtures

The install playbook's guard (`ansible/ansible_collections/autark8s/host/plugins/filter/install_guard.py`) reads two documents:

- `observed`: `{"commands": {<key>: {"rc": <exit code>, "stdout": <raw output>, "stderr": <raw errors>}}}`, one entry per command below. The play runs each on the server with `raw`.
- `declared`: the host's inventory variables (`name`, `ansible_host`, `hardware_drives`, `uplink_mac`, `storage`), `clusters` (the names of the clusters that list it), `has_passphrase`, `passphrase_errors`, and `nameservers` (the role's `install_nameservers`).

`python3 -I install_guard.py observed.json declared.json` prints `{"ok", "errors", "notes", "targets", "destroys", "erases", "facts"}`. `targets` is a list of `{id, device}`, one per system drive, in the host file's order. `facts` is what the kickstart needs from the server: `firmware` (`uefi` or `bios`), `uplink` (the card's `name` and `mac`, and its `address`, `prefix`, `netmask`, `gateway` and `dns`) and `boot_order` (the firmware's boot order as `Boot####` numbers).

## Files

- `render.py <scenario.json>` prints `observed` for a server described compactly: its root mount, the drives by by-id name with what lsblk shows under each, the system drive or drives, the network cards, the gateway and resolvers, the firmware and its boot order, the physical volumes and the VM processes. A scenario's `rc` and `stderr` set a command's exit code and errors; `tools_missing` lists tools the server lacks.
- `host-1-rescue.json`: `host-1` running from memory, with blank drives.
- `host-1-rescue-with-signatures.json`: the same after an earlier unencrypted install: GPT, `/boot`, the volume group `system` on the system drive, and a LUKS partition on the other.
- `host-1-installed.json`: the same host running its installed system.
- `host-1.declared.json`: its inventory variables.
- `host-2-rescue.json`, `host-2.declared.json`: `host-2` running from memory with two blank HDDs, and its inventory variables. Its system is the array of the two HDDs.
- `invariant.py <observed.json> <declared.json> <result.json>` checks a result's destroy list against the system drives and what lsblk shows under them, and that its erase list names none of them.

The outputs follow the tools' formats as documented and as printed on a workstation (util-linux 2.41, iproute2), not as captured from a server.

## Observation keys

`<drive>` is every system drive: `storage.system.on`, or each drive of the array it names, by its by-id name.

| Key         | Command                                                                                                                       |
| ----------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `root`      | `findmnt -n -o SOURCE,FSTYPE /`                                                                                               |
| `tools`     | each of `kexec curl cpio sha256sum ssh-keygen` that `command -v` doesn't find, `+apt-get` where that is there, then `checked` |
| `firmware`  | `uefi` when `/sys/firmware/efi` exists, `bios` otherwise                                                                      |
| `bootorder` | `od -An -v -tx1` of the firmware's `BootOrder` variable, or `none`                                                            |
| `lsblk`     | `lsblk --json --bytes --paths -o NAME,TYPE,SIZE,FSTYPE,PTTYPE,MOUNTPOINTS`                                                    |
| `by-id`     | each link in `/dev/disk/by-id/` and `readlink -e` of it                                                                       |
| `nics`      | each entry of `/sys/class/net` that has a `device`                                                                            |
| `addr`      | `ip -j -d addr show`                                                                                                          |
| `route`     | `ip -j route show default`                                                                                                    |
| `resolv`    | `cat /etc/resolv.conf`                                                                                                        |
| `wipefs`    | `wipefs --json /dev/disk/by-id/<drive>`, with every system drive named                                                        |
| `pvs`       | `pvs --reportformat json -o pv_name,vg_name`                                                                                  |
| `processes` | the names in `/proc/[0-9]*/comm` that start with `qemu`, `libvirtd` or `virtqemud`                                            |
