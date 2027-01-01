# Replacing a drive of a data mirror by hand

Gives a data mirror a new drive in place of a failed one. A data mirror is an array of two whole drives beside the system's: an entry in `storage.arrays` of the host file that `storage.system.on` doesn't name.

- **Needs:** the host running and reachable over SSH, and its host file in `topology/hosts/`.
- **Leaves:** the array whole on two drives, and the host file naming the new one.
- **Covers a mirror of two drives.** The steps ran in a VM, not on a real drive that fails.
- **A drive that holds the host's system** is replaced with [`autark8s host replace-drive`](replace-a-mirrored-drive.md), not with this page.
- **Until the copy ends, one drive has the only copy.** If that one fails too, what the array held is lost.

Run the commands in a root shell on the host, except where a step says otherwise. `<array>` is the array's name in the host file, and an id is a name from its `drives` list. Don't use names like `nvme1n1` in a command: they can change at every boot.

**If a step shows something else, stop there.** Erase nothing, and leave the drives as they are: one of them has the only copy. There are no steps for your case yet.

## 1. Find the failed drive

```sh
mdadm --detail /dev/md/<array>
ls -l /dev/disk/by-id/<first id> /dev/disk/by-id/<second id>
lsblk -d -o NAME,SIZE,LOG-SEC,SERIAL,MODEL
journalctl -k | grep -i -e md/raid -e "I/O error"
```

- The table at the end of the first has a line for each drive. **The good drive's says `active sync` and its name,** such as `/dev/nvme1n1`.
- `ls` shows which id that name belongs to, and `lsblk` its serial. An id that `ls` can't find is a drive that is gone; its serial is the last part of its id.
- **The failed drive** is `faulty` or `missing`, or is the id that isn't in the table. When both are `active sync`, it is the one with the errors.
- **`spare rebuilding`:** the array is copying to that drive. Let it end.
- **The drive is there but not in the table, and the kernel logged no error on it:** the array only lost it. [Add it back](../troubleshooting/host-storage.md#an-array-is-degraded) instead. The log starts at the last boot: after a reboot, errors from before it are gone, so replace the drive when the array loses it again.

Write down the id and the serial of both: `<bad id>` and `<good id>`.

## 2. Take it out of the array

**Never give `--fail` the good drive's id.** When the other drive has failed already, the array then refuses every write until the host is rebooted.

Go by the failed drive's line in step 1.

**`faulty`, with its name:**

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

- Each command prints `mdadm: hot removed`.

Then `mdadm --detail /dev/md/<array>` shows `active sync` for the good drive and `removed` for the other.

## 3. Have it swapped

Skip this when it has been swapped already. Ask the provider to replace the drive with the failed one's serial, by one at least as big and with the same sector size (`LOG-SEC` in step 1). Give both serials: the one to swap, and the one that has to stay. The host is switched off for it. At Hetzner, ask support in Robot.

When the host is back and its root is encrypted, run `autark8s host unlock <host>` from the repo root.

## 4. Check the new drive

```sh
mdadm --detail /dev/md/<array>
ls -l /dev/disk/by-id/ | grep -v -e -part -e /dm- -e /md
lsblk -o NAME,SIZE,LOG-SEC,SERIAL,MODEL,TYPE,MOUNTPOINTS
```

- The array still has the good drive, `active sync`.
- **`<new id>` is the id with the new drive's serial,** in the form that the good drive's has in the host file. An NVMe drive has more ids, which start with `nvme-nvme.` or end in `_1`: don't take those.
- It is at least as big as the good drive, with the same `LOG-SEC`. If not, ask the provider for another: `mdadm` refuses a smaller drive, but takes one with another `LOG-SEC`.
- **Nothing is below it in `lsblk`** on a blank drive. A used one may have partitions, and an array of its own that the host has started, such as `md127`. Nothing below it may have a mount point or be the host's.

Only when `lsblk` shows an array below the new drive, stop that array:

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
- **`Device or resource busy`:** nothing was erased. The host uses that drive, so it is the wrong one, or something on it was started: go back to step 4.

```sh
mdadm /dev/md/<array> --add /dev/disk/by-id/<new id>
mdadm --detail /dev/md/<array>
```

- It prints `mdadm: added`, and the table then shows `spare rebuilding` for the new drive, or `spare` for a moment before. `Rebuild Status` says how far the copy is. It takes about 3 hours for 2 TB.
- **The host works meanwhile,** and a reboot only pauses the copy.
- **The copy has ended** when both drives are `active sync`.
- **The new drive fails during the copy:** the good one still has everything. Start again at step 2 with the new drive as the failed one.
- **The good drive fails during the copy:** what the array held is lost, and no command brings it back. The apps on it restore from their replicas or their backups.

## 6. Record it

In the host file, put `<new id>` in the place of `<bad id>`, in `drives` under `storage.arrays`. Then, from the repo root:

```sh
autark8s host pull <host>
autark8s host configure <host>
```

- The first writes the new drive into the `hardware` block.
- The second is a dry run. Its storage plan has empty `actions`, `notes` and `refusals`: the host file and the drives agree. When it asks whether to apply, answer no: there is nothing to change.
- **A note says that the array is degraded or recovering:** the copy hasn't ended. Nothing on the array changes meanwhile.

Commit the host file in a pull request. The alert `ArrayDegraded` stops firing.
