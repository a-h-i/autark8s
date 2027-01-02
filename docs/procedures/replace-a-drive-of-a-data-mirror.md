# Replacing a drive of a data mirror by hand

Gives a data mirror a new drive in place of a failed one. A data mirror is an array of two whole drives beside the system's: an entry in `storage.arrays` of the host file that `storage.system.on` doesn't name.

- **Needs:** the host running and reachable over SSH, and its host file in `topology/hosts/`.
- **Leaves:** the array whole on two drives, and the host file naming the new one.
- **Covers a mirror of two drives.** The steps ran in a VM, not on a real drive that fails.
- **A drive that holds the host's system** is replaced with [`autark8s host replace-drive`](replace-a-mirrored-drive.md).
- **Until the copy ends, one drive has the only copy.**

Run the commands in a root shell on the host, except where a step says otherwise. `<array>` is the array's name in the host file, and an id is a name from its `drives` list. Don't use names like `nvme1n1` in a command: they can change at every boot.

**If a step shows something else, stop there.** Erase nothing, and leave the drives as they are: one of them has the only copy. There are no steps for your case yet.

## 1. Find the failed drive

```sh
mdadm --detail /dev/md/<array>
ls -l /dev/disk/by-id/<first id> /dev/disk/by-id/<second id>
lsblk -d -o NAME,SIZE,LOG-SEC,SERIAL,WWN,MODEL
journalctl -k | grep -i -e md/raid -e "I/O error"
```

- **The good drive's line in the first one's table says `active sync` and its name,** such as `/dev/nvme1n1`.
- `ls` shows which id that name belongs to, and `lsblk` its serial. Keep the list of serials for step 4.
- **An id that `ls` can't find** is a drive that is gone, when `lsblk` doesn't show it either. An id ends in the drive's serial, but one that starts with `wwn-` ends in its `WWN`. For such a drive, give the provider every serial in `lsblk`: the failed drive is the one that isn't among them.
- **The failed drive** is `faulty` or `missing`, or is the id that isn't in the table. When both are `active sync`, it is the one with the errors.
- **`spare rebuilding`:** the array is copying to that drive. Let it end.
- **The drive is there but not in the table, and the kernel logged no error on it:** the array only lost it. [Add it back](../troubleshooting/host-storage.md#an-array-is-degraded) instead, unless `--re-add` was refused already. The log starts at the last boot, so replace the drive when the array loses it again.

Write down the id and the serial of both: `<bad id>` and `<good id>`.

## 2. Take it out of the array

**Never give `--fail` the good drive's id.** When the other drive has failed already, the array then refuses every write until the host is rebooted.

Go by the failed drive's line in step 1. **`faulty`, with its name:**

```sh
mdadm /dev/md/<array> --remove /dev/disk/by-id/<bad id>
```

**`missing`:** the drive is gone from the host.

```sh
mdadm /dev/md/<array> --fail detached --remove detached
```

**`active sync`, with its name,** as the good drive's. Check first that the good drive lacks nothing:

```sh
mdadm --examine-badblocks /dev/disk/by-id/<good id>
```

- It prints `Bad-blocks list is empty`. If it lists places, stop: only the failed drive may still have what belongs there.

```sh
mdadm /dev/md/<array> --fail /dev/disk/by-id/<bad id> --remove /dev/disk/by-id/<bad id>
```

**Only `removed`:** the array has let go of it already, as after a reboot without the drive. There is nothing to do.

- Each command prints `mdadm: hot removed`. `mdadm --detail /dev/md/<array>` then shows the good drive as `active sync`, and `removed`.

## 3. Have it swapped

Skip this when it has been swapped already. Ask the provider to replace the drive with the failed one's serial, by one at least as big and with the same sector size (`LOG-SEC` in step 1). Give both serials: the one to swap, and the one that has to stay. The host is switched off for it. At Hetzner, ask support in Robot.

When the host is back and its root is encrypted, run `autark8s host unlock <host>` from the repo root.

## 4. Check the new drive

```sh
mdadm --detail /dev/md/<array>
ls -l /dev/disk/by-id/ | grep -v -E -e '-part[0-9]+ ->' -e '/(dm-|md)'
lsblk -o NAME,SIZE,LOG-SEC,SERIAL,MODEL,TYPE,MOUNTPOINTS
ls -l /dev/md/
```

- The array still has the good drive, `active sync`.
- **The new drive is the only one that passes all of these.** When none does, or more than one, stop, and ask the provider for the new drive's serial.
  - None of its ids is under `hardware.drives` in the host file, as last committed.
  - Its serial isn't in step 1's list. When the swap came before step 1, that list doesn't help: get the new drive's serial from the provider first.
  - Its serial is the one the provider gave, if they gave one.
- **`<new id>` is its id,** in the form that the good drive's has in the host file. An NVMe drive has more ids, which start with `nvme-nvme.` or end in `_1`: don't take those.
- It is at least as big as the good drive, with the same `LOG-SEC`. If not, ask the provider for another: `mdadm` doesn't compare them with the good drive's.
- **A blank drive has nothing below it in `lsblk`.** A used one may have partitions, and an array of its own that the host has started, such as `md127`. Stop if anything below it has a mount point.
- **The last command shows the name of each array,** such as `<array> -> ../md127`. Is the one below the new drive `<array>` itself? Then it copies to the drive already: erase and add nothing, and only watch the copy, as in step 5. Stop if it has another name from the host file.

Only when there is an array below the new drive, stop it:

```sh
mdadm --stop /dev/<the array below the new drive>
```

- It prints `mdadm: stopped`.

## 5. Copy to it

**This erases the new drive.** Compare the id with step 4 once more.

```sh
wipefs -a /dev/disk/by-id/<new id>
```

- It prints nothing for a blank drive, and a line for each signature it erased from a used one.
- **`probing initialization failed: Device or resource busy`:** it erased nothing. The host uses that drive, so it is the wrong one, or something on it was started: go back to step 4.

```sh
mdadm /dev/md/<array> --add /dev/disk/by-id/<new id>
mdadm --detail /dev/md/<array>
```

- It prints `mdadm: added`, and the table then shows `spare rebuilding` for the new drive, or `spare` for a moment before. `Rebuild Status` says how far the copy is. It takes about 3 hours for 2 TB.
- **The host works meanwhile,** and a reboot only pauses the copy.
- **The copy has ended** when both drives are `active sync`.
- **The new drive fails during the copy:** start again at step 2 with it as the failed one.
- **The good drive fails during the copy:** what the array held is lost. The apps on it restore from their replicas or their backups.

## 6. Record it

In the host file, put `<new id>` in the place of `<bad id>`, in `drives` under `storage.arrays`. Then, from the repo root:

```sh
autark8s host pull <host>
autark8s host configure <host>
```

- The first writes the new drive into the `hardware` block.
- The second is a dry run. Its storage plan has empty `actions`, `notes` and `refusals`. When it asks whether to apply, answer no: there is nothing to change.
- **A note says that the array is degraded or recovering:** look at `mdadm --detail /dev/md/<array>` on the host again. Wait only while it shows `spare rebuilding`. Otherwise a drive has failed: start again at step 1.

Commit the host file in a pull request. The alert `ArrayDegraded` stops firing.
