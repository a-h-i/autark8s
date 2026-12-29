# Replacing a drive of a mirrored host

Gives a host whose system is on a mirror a new drive in place of a failed one, without a reinstall. A host is mirrored when `storage.system.on` in its host file names an array.

- **Needs:** the host running on its good drive and reachable over SSH, its host file in `topology/hosts/`, and either of these:
  - the drive failed and is still in the host;
  - the drive failed and the provider has already replaced it with a blank one.
- **Leaves:** every array whole on both drives, the boot loader on both, and the host file naming the new drive. `autark8s host prove mirror <host>` prints `PASS`.
- **Covers BIOS and UEFI.** It ran on a real BIOS host with HDDs. The UEFI steps, the replacement of either drive of the pair, a used drive and the rescue route ran only in VMs.

Where each step runs:

- **On the host (`ssh root@<ip>`, as root; `<ip>` is `address` in the host file):** steps 1–2, 4–6, 8 and 9, in one shell. It holds the names and functions the steps use, and step 3's reboot ends it.
- **In a new shell:** paste step 2's first block, then step 4's block from `NEW=` on. Before step 4, step 2's block is enough.
- **From the repo root:** `autark8s host replace-drive <host>` (steps 1 and 2), `autark8s host unlock <host>` (step 3, an encrypted root only), step 7, and step 10.
- **Who runs what:** steps 2–6 and 8 change the host, step 3 asks the provider, and step 7 updates the host file in the repo, so a person runs them, or says OK to each. Steps 1, 9, and 10 only read.

Risks during the rebuild:

- **One drive until step 9 ends:** if the good drive fails too, the data is lost.
- **Rebuild time:** on HDDs, `/boot`, the root, and a 20 GiB volume group together take a few minutes; a volume group taking the rest of two 6 TB drives takes 9 to 14 hours (112 MB/s at start, 175 MB/s at 28%). The pools stay usable meanwhile, and a reboot only pauses the rebuild.
- **On BIOS, don't reboot between step 5 and the end of step 8.** Step 5 copies GRUB's boot code to the new drive, and only step 8 gives it the rest. A firmware that tries the new drive first stops at `GRUB` and never goes on to the good drive.
- **If a reboot leaves the host down:** pick the good drive in the firmware's boot menu. Without a console, [write the boot loader from a rescue system](../troubleshooting/host-boot-and-unlock.md#write-the-boot-loader-from-a-rescue-system). With neither, only a reinstall is left.

While a big array rebuilds, an `autark8s host configure` run is slow, not hung ([host-storage.md](../troubleshooting/host-storage.md#a-system-on-a-mirror)). What the playbook does, step by step: [host](../reference/playbooks/host.md).

When a step fails or refuses, [host-storage.md](../troubleshooting/host-storage.md) and [host-boot-and-unlock.md](../troubleshooting/host-boot-and-unlock.md) say what to look at.

## 1. Find the failed drive

```sh
cat /proc/mdstat
ls -l /dev/disk/by-id/<id 1> /dev/disk/by-id/<id 2>
```

`autark8s host replace-drive <host>`, from the repo root, shows the same with each drive's id and serial, and changes nothing.

`<id 1>` and `<id 2>` are the `drives` of the system array in the host file (`storage.arrays.<array>`).

- **A drive that is gone or dead:** every array with a member on it shows one member missing, `[2/1]` with `[U_]` or `[_U]`.
- **A drive that is failing:** only the arrays that hit errors show `[U_]` or `[_U]`, and the others still show `[UU]`. The failed drive is the one with a member marked `(F)`, such as `sdb3[1](F)`, or missing, in any array. Don't take a drive for the good one because some arrays are `[UU]`.
- `ls -l` prints each id as a link, `<id> -> ../../sdb`. The failed drive is the id whose arrow ends in the name with the `(F)` or missing members, `sdb` for `sdb3[1](F)`, or the id `ls` doesn't find. The kernel's names can swap after any reboot: map them here, every time, and use only the ids after this step.
- Write down the failed drive's id and the other one's, the good drive's. The failed drive's serial is the last part of its id: `S0000001` in `ata-EXAMPLE_HDD_6TB_S0000001`.

## 2. Take the failed drive's members out of every array

From the repo root, whether the drive is still in the host or already gone:

```sh
autark8s host replace-drive <host> --old <bad id>
```

- It shows which drive goes, which one stays and what it would do, and asks before it does it. Outside a terminal, give `--apply` too.
- It refuses, and changes nothing, while the good drive lacks a part, can't start the host ([put its boot loader back](#the-boot-loader-on-the-drive-that-stays)), or is still being compared after a crash. The message says what to do first.
- It ends with the serial to have swapped and the one that has to stay. Go on at step 3.
- **When it says to switch the server off,** the failed drive doesn't answer any more. Do that, have the drive taken out and kept, and give the same command again. A host in that state may take a connection and then say nothing, for minutes: the look without `--old` then ends in an error of Ansible's.

By hand, the rest of this step does the same without looking at the boot loader.

Name the drives. `<good id>` and `<bad id>` are the ids from step 1:

```sh
GOOD=/dev/disk/by-id/<good id>
BAD=/dev/disk/by-id/<bad id>
GK=$(basename "$(readlink -f "$GOOD")")
BK=$(basename "$(readlink -f "$BAD")")
members() { # prints "<array> <member>" for the drive of that kernel name and each of its partitions that is in an array
  local s n
  for s in /sys/block/md*/slaves/*; do
    n=${s##*/}
    [ -n "$1" ] && { [ "$n" = "$1" ] || [ -e "/sys/block/$1/$n/partition" ]; } || continue
    s=${s%/slaves/*}; echo "${s##*/} $n"
  done
}
ok=yes
[ -n "$GK" ] && [ -n "$BK" ] && [ "$GK" != "$BK" ] || { echo "STOP: the two ids name the same drive, or one is empty"; ok=no; }
for md in $({ members "$GK"; members "$BK"; } | cut -d' ' -f1 | sort -u); do
  part=$(members "$GK" | sed -n "s/^$md //p")
  grep -qs in_sync "/sys/block/$md/md/dev-$part/state" || { echo "STOP: $md has no in_sync member on $GOOD"; ok=no; }
done
[ "$ok" = yes ] && echo ok
```

- It prints `ok`: `$GOOD` and `$BAD` are different drives, and every array that has a member on either of them has an in-sync member on `$GOOD`. So nothing below takes away an array's last good copy.
- If it prints a `STOP:` line, or nothing, stop: `$GOOD` is not the good drive, or an id is wrong. Go back to step 1.

If the drive is still in the host, fail and remove each of its members. A drive that holds no member of any array, such as a wiped drive after a reboot, has none to remove: go on to step 4.

```sh
[ "$ok" = yes ] && for md in $(members "$BK" | cut -d' ' -f1 | sort -u); do
  for part in $(members "$BK" | sed -n "s/^$md //p"); do
    mdadm "/dev/$md" --fail "/dev/$part" --remove "/dev/$part"
  done
done
```

- Each array prints only `mdadm: hot removed /dev/<part> from /dev/<array>`.

If the drive is gone from the host, such as one Hetzner has already replaced, the arrays only have to forget its members:

```sh
[ "$ok" = yes ] && for b in /sys/block/md*; do mdadm /dev/"${b##*/}" --fail detached --remove detached; done
```

- Nothing is printed for an array that has no member to forget.

Then `cat /proc/mdstat` shows every array that had a member on the failed drive with one member, `[2/1]`, and none `(F)`. An array on other drives only, such as a data mirror, stays `[UU]`.

### The boot loader on the drive that stays

Only when the command says that the good drive can't start the host. In a root shell on the host, with `<good id>` from step 1:

```sh
GOOD=/dev/disk/by-id/<good id>
```

**On a BIOS host:**

```sh
[ -b "$(readlink -f "${GOOD:?}")" ] && grub2-install --target=i386-pc "$(readlink -f "$GOOD")"
```

- It prints `Installation finished. No error reported.`

**On a UEFI host,** where the firmware has lost the good drive's boot entry:

```sh
efibootmgr -q --create --disk "${GOOD:?}" --part 1 --label AlmaLinux --loader '\EFI\almalinux\shimx64.efi'
efibootmgr
```

- The new entry is the first in `BootOrder`. A warning that others have the same label is fine.

Then give the command of step 2 again. If it still refuses for the same reason, the host runs until its next reboot and no longer: move its apps away and install it again.

## 3. The provider replaces the drive

Skip this step if the provider has already done it. Ask the provider to replace the drive, naming the host and the drive's serial from step 1; at Hetzner, ask support in Robot and name the host by `provider_id` in the host file. Ask for the same model or a drive at least as big. The host is powered down for it.

- When the host is back, and its root is encrypted, unlock it from the repo root: `autark8s host unlock <host>`. When members were not removed first, as after a drive that died between a shutdown and the boot, it asks for the passphrase after about two minutes.
- **It doesn't come back at all:** the firmware may try the new, blank drive first and stop there. Pick the good drive in its boot menu.
- Open a new root SSH shell on the host, and run the naming lines and the check of step 2 again, with the same ids: the check must print `ok`, since `$BAD` is gone and `$GOOD` must still be the drive with the members. Then check that `cat /proc/mdstat` shows those arrays with one member.
- **The new drive is a used one, and volumes of the host are missing:** an old volume group on it with the name of one of the host's can have started in its place. This concerns a host without `/etc/lvm/devices/system.devices`. Our own install writes that file. A host that Hetzner's `installimage` installed has none, also when autark8s ran it, before its first release. `pvs --devicesfile "" -o pv_name,vg_name,vg_uuid` then warns `VG name <group> is used by VGs`, and `lsblk -o NAME,SERIAL` shows which `pv_name` is on the new drive. Unmount what is mounted from that one, stop it, and start the host's own (run in a VM):

  ```sh
  vgchange -an --devices <old pv> --select vg_uuid=<old uuid>
  vgchange -ay --devices <own pv> --select vg_uuid=<own uuid>
  mount -a
  ```

## 4. Find the new drive

```sh
ls -l /dev/disk/by-id/ | grep -vE -- '-part|/(dm-|md)'
```

- The new drive is the id with the new serial in it, in the form the failed drive's id has in the host file. An NVMe drive also has ids that start with `nvme-nvme.` or end in `_1`: don't take those. It is linked to a name that is not the good drive's (`$GK`). It is at least as big as the good drive: `lsblk -d -o NAME,SIZE,MODEL,SERIAL`.
- When the new drive is the failed drive, wiped, it has the failed drive's id.

Name it, and define the checks and the changes the next steps use. `<new id>` is that id:

```sh
NEW=/dev/disk/by-id/<new id>
new_drive() { # sets NK, and refuses a $NEW that isn't a whole drive other than the good one
  [ -n "$GOOD" ] && [ -n "$GK" ] && [ -n "$NEW" ] && declare -F members >/dev/null ||
    { echo "STOP: a name is empty: run the naming lines of step 2 and step 4"; return 1; }
  NK=$(basename "$(readlink -f "$NEW")")
  { [ -b "/dev/$NK" ] && [ -e "/sys/block/$NK" ] && [ "$NK" != "$GK" ]; } ||
    { echo "STOP: $NEW is missing, isn't a whole drive, or is the good drive"; return 1; }
}
new_safe() { # refuses a drive with a member in an array
  new_drive || return 1
  [ -z "$(members "$NK")" ] || { echo "STOP: $NEW holds a member of an array"; return 1; }
}
new_ok() { # refuses a drive that isn't blank, or is too small
  new_safe || return 1
  [ "$(lsblk -n "/dev/$NK" | wc -l)" = 1 ] &&
    [ "$(blockdev --getsize64 "/dev/$NK")" -ge "$(blockdev --getsize64 "/dev/$GK")" ] ||
    { echo "STOP: $NEW holds partitions, or is smaller than the good drive"; return 1; }
}
table_of() { # prints "<number> <start> <size> <GUID>" of each partition in a drive's table, in sectors of 512 bytes
  local f
  f=$(($(blockdev --getss "/dev/$1") / 512))
  sfdisk --dump "/dev/$1" |
    sed -nE 's/^.*[^0-9]([0-9]+) : start= *([0-9]+), size= *([0-9]+), type=[^,]+, uuid=([0-9A-Fa-f-]+).*/\1 \2 \3 \4/p' |
    awk -v f="$f" '{ printf "%d %.0f %.0f %s\n", $1, $2 * f, $3 * f, tolower($4) }' | sort -n
}
kernel_of() { # prints the same of each partition as the kernel has it
  local p
  for p in "/sys/block/$1"/*/partition; do
    [ -e "$p" ] || continue
    p=${p%/partition}
    echo "$(cat "$p/partition") $(cat "$p/start") $(cat "$p/size") $(sed -n 's/^PARTUUID=//p' "$p/uevent")"
  done | sort -n
}
new_same() { # refuses a drive whose partitions aren't the good drive's with GUIDs of their own, in its table and in the kernel
  new_drive || return 1
  local good new
  good=$(table_of "$GK"); new=$(table_of "$NK")
  [ -n "$good" ] || { echo "STOP: the partition table of $GOOD can't be read"; return 1; }
  [ -n "$new" ] || { echo "STOP: $NEW has no partitions, or its table can't be read"; return 1; }
  [ "$(echo "$good" | cut -d' ' -f1-3)" = "$(echo "$new" | cut -d' ' -f1-3)" ] ||
    { echo "STOP: $NEW has other partitions than $GOOD"; return 1; }
  [ -z "$({ echo "$good"; echo "$new"; } | cut -d' ' -f4 | sort | uniq -d)" ] &&
    [ "$(sfdisk --disk-id "/dev/$GK")" != "$(sfdisk --disk-id "/dev/$NK")" ] ||
    { echo "STOP: $NEW has a GUID of $GOOD, or one twice"; return 1; }
  [ "$new" = "$(kernel_of "$NK")" ] || { echo "STOP: the kernel has other partitions on $NEW than its table"; return 1; }
}
old_array() { # refuses an array, by its kernel name, that isn't on the new drive's partitions alone, or may be the host's
  new_drive || return 1
  local s found=unknown
  [ -n "$1" ] && [ -e "/sys/block/$1/slaves" ] || { echo "STOP: $1 isn't an array"; return 1; }
  for s in "/sys/block/$1"/slaves/*; do
    [ -e "/sys/block/$NK/${s##*/}/partition" ] || { echo "STOP: $1 has a member that isn't a partition of $NEW"; return 1; }
  done
  s=$(mdadm --detail --export "/dev/$1" | sed -n 's/^MD_UUID=//p')
  [ -z "$s" ] || { grep -qiF -- "$s" /etc/mdadm.conf 2>/dev/null; found=$?; }
  case $found in
    1) ;;
    0) echo "STOP: $1 is one of the host's arrays, in /etc/mdadm.conf"; return 1 ;;
    *) echo "STOP: can't tell whether $1 is one of the host's arrays: its UUID or /etc/mdadm.conf can't be read"; return 1 ;;
  esac
}
new_stop() { # stops each array on the new drive, once old_array passes all of them
  new_drive || return 1
  local old="" m
  udevadm settle
  for m in $(members "$NK" | cut -d' ' -f1 | sort -u); do
    old_array "$m" || return 1
    old="$old $m"
  done
  for m in $old; do mdadm --stop "/dev/$m" || { echo "STOP: $m is in use"; return 1; }; done
  udevadm settle
  new_safe
}
new_clear() { # stops those arrays, and erases the signatures on the new drive's partitions
  local p
  new_stop || return 1
  for p in "/sys/block/$NK"/*/partition; do
    [ -e "$p" ] || continue
    p=${p%/partition}
    wipefs -a "/dev/${p##*/}" || { echo "STOP: wipefs failed on /dev/${p##*/}"; return 1; }
  done
  udevadm settle
  echo "cleared $NEW"
}
new_whole() { # waits until the arrays of partitions 1 to 3 (/boot/efi, /boot and the root) are rebuilt on the new drive
  local md part n
  [ -n "$(members "$GK")" ] || { echo "STOP: no array has a member on $GOOD"; return 1; }
  members "$GK" | while read -r md part; do
    n=$(cat "/sys/block/$GK/$part/partition") || { echo "STOP: $md has no partition of $GOOD"; exit 1; }
    [ "$n" -le 3 ] || continue
    while :; do
      part=$(members "$NK" | sed -n "s/^$md //p")
      case $(cat "/sys/block/$md/md/dev-$part/state" 2>/dev/null) in
        "") echo "STOP: $md has no member on $NEW any more"; exit 1 ;;
        *faulty*) echo "STOP: the member of $md on $NEW failed"; exit 1 ;;
        *in_sync*) echo "$md is whole"; break ;;
      esac
      echo "$md: $(cat "/sys/block/$md/md/sync_action") $(grep -A2 "^$md " /proc/mdstat | grep -oE '(recovery|resync) *=.*')"
      sleep 10
    done
  done
}
new_add() { # adds the new drive's partition to each array that has the good drive's and not yet the new one's, the volume groups' last
  new_same || return 1
  local md part n has state other waited=
  other=$({ members "$GK" | sed 's/ .*/ good/'; members "$NK" | sed 's/ .*/ new/'; } | sort -u | awk '$2 == "good" { g[$1] } $2 == "new" && !($1 in g) { print $1 }')
  [ -z "$other" ] || { echo "STOP: $NEW holds a member of an old array: $other"; return 1; }
  for md in $(members "$GK" | while read -r md part; do echo "$(cat "/sys/block/$GK/$part/partition") $md"; done | sort -n | cut -d' ' -f2); do
    part=$(members "$GK" | sed -n "s/^$md //p")
    n=$(cat "/sys/block/$GK/$part/partition") || { echo "STOP: $md has no single partition of $GOOD"; return 1; }
    [ "$n" -le 3 ] || [ -n "$waited" ] || { new_whole && waited=yes; } || return 1
    has=$(members "$NK" | sed -n "s/^$md //p")
    if [ -z "$has" ]; then
      mdadm "/dev/$md" --add "$NEW-part$n" || { echo "STOP: $md didn't take $NEW-part$n"; return 1; }
    elif [ "$(cat "/sys/block/$NK/$has/partition")" = "$n" ]; then
      state=$(cat "/sys/block/$md/md/dev-$has/state"); echo "$md has $has already: $state"
      case $state in "" | *faulty*) echo "STOP: the member of $md on $NEW failed"; return 1 ;; esac
    else
      echo "STOP: $md has $has, not partition $n of $NEW"; return 1
    fi
  done
  [ -n "$waited" ] || new_whole || return 1
  echo "every array has its member on $NEW"
}
new_ok && echo ok
```

- It prints `ok`: `$NEW` is a whole drive other than the good one, holds no member of an array and no partition, and is as big as the good drive.
- A `STOP:` line says which part failed. Never go on with `$NEW` set to the good drive: the next step overwrites `$NEW`.
- **A used drive.** Be sure first that `$NEW` is the replacement:
  - **The only `STOP:` is "holds partitions":** `new_safe && wipefs -a "$NEW"` removes its partition table, and `new_ok && echo ok` should then print `ok`. `new_safe` runs first, so `wipefs` never runs on the good drive, a partition, or a drive with a member in a running array.
  - **"holds a member of an array":** the kernel assembled its old arrays. `cat /proc/mdstat` shows them, with no member on the good drive (`$GK`). `new_clear` stops them and wipes the drive's partitions; then wipe as above. It stops no array that has a member on another drive. Step 5 lists its `STOP:` lines.
  - **`wipefs` prints `Device or resource busy`:** something on an old partition is in use, such as a volume group. Run `new_clear`, and wipe once it prints `cleared`.
  - **`wipefs` prints `ignoring nested`:** an old partition has a partition table of its own inside, and nothing of it was erased. Check with `lsblk` that nothing of it is mounted, then `new_safe && wipefs -a --force /dev/<that partition of the new drive>`.
- Run again after step 5, the check stops with "holds partitions": those are the partitions step 5 copied. It isn't a reason to wipe.

## 5. Copy the partition table from the good drive

The checks run here again, in front of the command. In a new shell `new_ok` doesn't exist, and the command doesn't run.

```sh
new_ok && TABLE=$(mktemp) && sgdisk --backup="$TABLE" "$GOOD" && sgdisk --load-backup="$TABLE" --randomize-guids "$NEW"
```

- **`--backup=` reads the last argument,** `$GOOD`, into a file. **`--load-backup=` overwrites the last argument,** `$NEW`, from that file. With the two drives swapped, the second command destroys the good drive's partition table, and the host's only copy of its data with it.
- `--randomize-guids` gives the new drive GUIDs of its own. Two drives with the same ones confuse the kernel and GRUB, and the storage plan refuses to change either.
- Both print `The operation has completed successfully.` The second may print before it `Creating new GPT entries in memory.` and `Warning: The kernel is still using the old partition table.`, the warning over three lines: the check below shows the kernel has the new one. On a bigger `$NEW` it also prints `Warning! Current disk size doesn't match that of the backup!`, which is expected.

Check the copy, in the table and in the kernel:

```sh
udevadm settle
new_same && echo same
```

- It prints `same`: the partitions match the good drive's, with GUIDs of their own, and the kernel has them as the table does.
- **After an interruption,** such as a lost connection, name the drives again (steps 2 and 4), run the check above, and go by what it prints. Erase nothing on `$NEW` before it prints `same`, except as a line below says:
  - **`same`:** the copy is complete. Go on below.
  - **"has no partitions":** the copy didn't run. Run it. If `new_ok` stops it with "holds partitions", do as for "has other partitions".
  - **"has other partitions than":** `new_stop && wipefs -a "$NEW"`, then the copy again.
  - **"has a GUID of",** as `sgdisk --replicate` leaves them: `new_stop && sgdisk --randomize-guids "$NEW"`, then the check again.
  - **"the kernel has other partitions":** what the kernel calls a partition of `$NEW` may be another place on it. `new_stop && blockdev --rereadpt "$NEW"`, then the check again. If that prints `Device or resource busy`, `lsblk "/dev/$NK"` shows what holds the drive, such as an old volume group, which `vgchange -an <volume group>` stops. If nothing helps, stop here: a reboot reads the table again, and the start of this page says what it risks before step 8.
  - **"the partition table of … can't be read":** `$GOOD` is wrong or failing. Write nothing. Go back to step 1.
- `new_stop` stops the arrays that `new_clear` stops, and ends with the same `STOP:` lines, listed below. After step 6 has begun it stops nothing: go on with step 6.

If `$NEW` is bigger than `$GOOD`, put the backup table at its end, also after an interruption:

```sh
new_same && [ "$(blockdev --getsize64 "/dev/$NK")" -gt "$(blockdev --getsize64 "/dev/$GK")" ] && sgdisk --move-second-header "$NEW"
```

- It prints `The operation has completed successfully.` It prints nothing when the drives are the same size. Running it twice changes nothing.

Clear what the new drive's partitions held before. On a used drive whose old partitions sat at the same places, the copied table brings their contents back, and the kernel may have assembled old members into arrays:

```sh
new_same && new_clear
```

- It ends with `cleared <new drive>`. On a blank drive that is all it prints.
- On a used drive it first prints each old array it stopped and each signature `wipefs` erased.
- Skipped, an old array makes step 6 stop, and an old file system's signature stays, where the storage plan refuses it as "carries several signatures".
- A `STOP:` line says why it ended early:
  - **"a name is empty"** or **"is missing, isn't a whole drive, or is the good drive":** `$NEW` is wrong. Run the naming lines of step 2 and step 4 again. Nothing was stopped or wiped.
  - **"has a member that isn't a partition of":** an array holds something of `$NEW` and something else. Nothing was stopped or wiped. After step 6 that is expected: there is nothing to clear. Before it, `cat /proc/mdstat` shows the array's members: if it is one of the host's, `$NEW` names a drive the host uses, so check it against step 4.
  - **"is one of the host's arrays":** an array on `$NEW` alone is named in `/etc/mdadm.conf`, so it is the host's own and running on one drive. Nothing was stopped or wiped. `$NEW` names a drive the host uses: check it against step 4.
  - **"can't tell whether":** `mdadm --detail` gives no UUID for that array, or `/etc/mdadm.conf` is missing or can't be read. Nothing was stopped or wiped. Look at both by hand, and go on only when the file can be read: without it, one of the host's arrays looks like an old one.
  - **"is in use":** something on that old array was started. `lsblk "/dev/$NK"` shows what, such as a volume group, which `vgchange -an <volume group>` stops. The old arrays before it are already stopped, and nothing was wiped. Then run `new_clear` again.
  - **"holds a member of an array":** an old array came up after the others were stopped. Nothing was wiped. Run `new_clear` again.
  - **"wipefs failed on":** something holds that partition open, such as an old volume group made on it directly. `lsblk "/dev/$NK"` shows it, and `vgchange -an <volume group>` stops it. The partitions before it are wiped. Then run `new_clear` again.

Empty the new drive's BIOS boot partition. On a used drive it may hold an old core image:

```sh
new_safe && BB=$(lsblk -rno NAME,PARTTYPE "/dev/$NK" | awk 'tolower($2) == "21686148-6449-6e6f-744e-656564454649" { print $1; exit }') &&
  [ -n "$BB" ] && [ -b "/dev/$BB" ] &&
  dd if=/dev/zero of="/dev/$BB" bs=512 count="$(blockdev --getsz "/dev/$BB")" status=none && echo "emptied /dev/$BB"
```

- It prints `emptied /dev/<name>`, where `<name>` is the new drive's BIOS boot partition, never one of the good drive: partition 1, such as `sdb1`, or 4 on a host that Hetzner's `installimage` installed.
- It prints nothing when the new drive has no BIOS boot partition. On a UEFI host that is expected; on a BIOS host, look at the partition list above again.

## 6. Add each member back

```sh
new_add
```

- It adds the new drive's partitions in order. After `/boot/efi`, `/boot` and the root it waits until they are rebuilt, a few minutes on HDDs, and prints how far each one is every 10 seconds, then `<array> is whole`. Only then does it add the volume groups' partitions, whose rebuild can take hours and would hold up step 8.
- It prints `mdadm: added /dev/disk/by-id/<new id>-part<n>` once for each array, and ends with `every array has its member on <new id>`.
- **After an interruption, or when one array failed,** run it again. For an array that has its new member it prints `<array> has <part> already:` and the member's state, `spare` while it rebuilds and `in_sync` after, and it adds only the missing ones. In a new shell, run the naming lines of step 2 and step 4's block first; step 4's `new_ok` then stops with "holds a member of an array", which is expected here. Don't clear anything: the new members are already rebuilding.
- **Ctrl-C is safe during the wait:** the rebuild goes on without it, and `new_add` run again waits on.
- **The number stands still for some minutes:** press Ctrl-C and look at `dmesg` for errors of either drive. With errors on `$GOOD`, look at that drive before anything else. With none, `echo idle >/sys/block/<array>/md/sync_action` starts the rebuild again. `resync=DELAYED` is no fault: that array waits for another one.
- **If a volume group's array rebuilds while `/boot` or the root waits,** as when its partition was added by hand, this makes it give way. Among the arrays that wait the kernel picks any, so run it again if that one gets another turn:

  ```sh
  echo idle >/sys/block/<the volume group's array>/md/sync_action
  ```

- A `STOP:` line says why it ended early. The arrays before it have their new member:
  - **"holds a member of an old array",** with the array's name: the array has no member on the good drive. If the drive's old contents made it, `new_clear` stops and clears it, unless an array already has a new member: then run `old_array <array> && mdadm --stop /dev/<array>` for that one array, such as `md125`, and `new_add` again. `old_array` makes the checks of `new_clear`, and a `STOP:` line from it means the same as in step 5. **"is one of the host's arrays"** here can also be an array that has lost its member on the good drive: the new drive then holds its only copy, so stop, and look at `$GOOD` before anything else.
  - **"has no member on … any more"** or **"the member of … failed":** the new drive was lost during the rebuild, and the good one still has the data. `dmesg` says why. Replace the new drive: go back to step 2 with its id as `<bad id>`.
  - **"didn't take":** `mdadm` prints the reason before it.
  - **"not partition … of":** an array got another partition of `$NEW` than the good drive's number. Stop and look at `cat /proc/mdstat`.
  - The lines of `new_same`: step 5 says what each means. Once an array has its new member, erase nothing on `$NEW`.

## 7. Record the new drive

From the repo root:

```sh
autark8s host pull <host>
```

- It reads the host over SSH and writes the `hardware` block of the host file again. It prints the failed drive's `hardware.drives` entry taken out (`-`) and the new drive's put in (`+`), with its `id`, size and model. At Hetzner, check `provider_id`, `region` and `address` against Robot and edit them by hand if needed.

Then in the host file, change the `drives` of `storage.arrays.<array>` from the failed drive's id to the new drive's id, in the same place in the list.

```sh
autark8s host pull <host>
```

- It prints that the hardware block matches the server. Commit the host file in a pull request.

## 8. Put the boot loader on the new drive

As soon as step 6 ends, without waiting for the volume groups' arrays. This shows that the arrays under `/boot`, the root and, on a UEFI host, `/boot/efi` are whole:

```sh
for t in /boot/efi /boot /; do
  src=$(findmnt -no SOURCE "$t") || continue
  for md in $(lsblk -rnso NAME,TYPE "$src" | awk '$2 == "raid1" { print $1 }'); do
    echo "$t $md $(grep -A1 "^$md " /proc/mdstat | grep -o '\[[U_]*\]')"
  done
done
```

- It prints a line for each, ending in `[UU]`, such as `/boot md126 [UU]`. A line ending in `[U_]` or `[_U]` is still rebuilding: run it again in a minute.

**On a BIOS host:**

```sh
[ -b "$(readlink -f "${NEW:?name NEW again: step 4}")" ] && grub2-install --target=i386-pc "$(readlink -f "$NEW")"
```

- In a new shell, set only `NEW=` as in step 4. Step 4's check isn't needed here, and stops with "holds a member of an array" now: that is expected.
- It prints `Installing for i386-pc platform.` and `Installation finished. No error reported.`
- It can take a minute during a rebuild. It may print ``warning: Couldn't find physical volume `(null)'`` twice: the core image is the same as the good drive's either way, and step 10 checks that.

**On a UEFI host** step 6 has refilled the EFI partition, but the firmware's boot entries name each drive's by its id, and the new one has a new id. Many firmwares start such a drive anyway, from the fallback loader in `EFI/BOOT`; the entry is for those that don't. List the boot order, and the entries by the partition they name, since their label is the same for both drives:

```sh
entries() { # prints "<number> <partition>" of each boot entry that loads AlmaLinux, or "<number> dead" when its partition is gone
  efibootmgr | sed -n 's/^Boot\([0-9A-F]\{4\}\)[* ] .*HD([0-9]*,GPT,\([0-9a-f-]*\),.*\\almalinux\\.*/\1 \2/p' | while read -r n id; do
    if [ -b "/dev/disk/by-partuuid/$id" ]; then echo "$n $(readlink -f "/dev/disk/by-partuuid/$id")"; else echo "$n dead"; fi
  done
}
echo "good: $(readlink -f "$GOOD-part1"), new: $(readlink -f "$NEW-part1")"; efibootmgr | grep BootOrder; entries
```

- It prints the good drive's entry, and a `dead` one, the failed drive's. Write down the whole `BootOrder` line and both numbers.
- In a new shell, run step 2's naming lines and set `NEW=` as in step 4 first.

Make the new drive's entry, unless the list already has one for its partition:

```sh
efibootmgr -q --create-only --disk "${NEW:?name NEW again: step 4}" --part 1 --label AlmaLinux --loader '\EFI\almalinux\shimx64.efi'
entries
```

- The list now has an entry for the new drive's partition. A warning that others have the same label is fine.

Set the boot order: the numbers you wrote down, all of them, with the new one right after the good drive's. `0003,0002,0000` becomes `0003,0002,000B,0000` when `0002` is the good drive's and `000B` the new one:

```sh
efibootmgr -q -o <the numbers>
efibootmgr | grep -E 'BootOrder|almalinux'
```

- **Every number that was in `BootOrder` before is still in it,** and the new one is too. A lost one, such as the network's, may be the way into a rescue system: set the order again.
- Both drives' entries have a `*` after the number. One without it is not used: `efibootmgr -q -b <number> -a`.

Only then delete the `dead` entry, by its number:

```sh
efibootmgr -q -b <dead number> -B
efibootmgr | grep BootOrder; entries
```

- The dead number is gone from both, and nothing else is.

## 9. Wait for the rebuild

```sh
watch -n 60 cat /proc/mdstat
```

- Each array in turn shows `recovery = <n>%`, then `[UU]`. At the end every array is `[UU]`, and the alert `ArrayDegraded` stops firing.

## 10. Prove it

From the repo root:

```sh
autark8s host prove mirror <host>
```

- It prints `PASS`: every array whole, the root, `/boot`, `/boot/efi` (when mounted) and the volume groups on them, the boot loader on both drives (on BIOS the same core image on each, on UEFI a boot entry for each one's EFI partition), `mdadm.conf` naming every array, and `mdmonitor` active.
- Before step 9 ends it prints `FAIL: array <name> is busy with recover: wait for it to end`.
- `FAIL: the BIOS boot partition of <new id> holds no GRUB core image`, `FAIL: no boot loader ...`, or a boot code that looks for its core image at another sector than its BIOS boot partition's start: step 8 didn't write the boot loader to `$NEW`. Run it.
- `FAIL: the core image of <id> differs from the one on <other id>` means the two drives' core images were not written by the same GRUB on this system. It doesn't say which drive is wrong.
  - Run step 8: a used drive keeps its old core image when the emptying in step 5 and step 8 were both skipped.
  - If it still fails, the `grub2` packages were updated since the good drive's core image was written. Run step 8's command for the good drive too, with `$GOOD` in place of `$NEW`. This case is untested.
- On a UEFI host, `FAIL: no active entry in the firmware's boot order names the EFI partition <name> of <new id>` has three causes: the new drive has no entry, its entry isn't active, or it isn't in the boot order. Look at them before you make another. `FAIL: the boot entry <number> names a partition that is gone` means that the failed drive's entry is still there.
- Any other line names what is wrong.
