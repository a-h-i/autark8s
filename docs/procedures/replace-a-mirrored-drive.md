# Replacing a drive of a mirrored host

Gives a host whose system is on a mirror a new drive in place of a failed one, without a reinstall. A host is mirrored when `storage.system.on` in its host file names an array.

- **Needs:** the host running on its good drive and reachable over SSH, its host file in `topology/hosts/`, and either of these:
  - the drive failed and is still in the host;
  - the drive failed and the provider has already replaced it with a blank one.
- **Leaves:** every array whole on both drives, the boot loader on both, and the host file naming the new drive. `autark8s host prove mirror <host>` prints `PASS`.
- **Covers a BIOS host.** On a UEFI host the steps refill every array, the EFI partition's included, but none gives the new drive a boot entry in the firmware, and `autark8s host prove mirror` fails until it has one. `Missing: no steps are recorded for a UEFI host's boot entry.`

Where each step runs:

- **On the host (`ssh root@<ip>`, as root):** steps 1–2, then a fresh root SSH shell after step 3's reboot for step 3's second bullet, steps 4–6, 8, and 9. Keep that shell open so it holds `GOOD`, `BAD`, `GK`, `BK`, and `NEW`; `<ip>` is `address` in the host file.
- **If you lose that shell:** re-run step 2's naming lines (`GOOD=` through `members`) and step 4's block through step 6 (until every array has its new member), or only `NEW=` from step 4 for step 8.
- **From the repo root:** `autark8s host unlock <host>` (step 3), step 7, and step 10.
- **Who runs what:** steps 2–6 and 8 change the host, step 3 asks the provider, and step 7 updates the host file in the repo, so a person runs them, or says OK to each. Steps 1, 9, and 10 only read.

Risks during the rebuild:

- **One drive until step 9 ends:** if the good drive fails too, the data is lost.
- **Rebuild time:** on HDDs, `/boot`, the root, and a 20 GiB volume group together take a few minutes; a volume group taking the rest of two 6 TB drives takes 9 to 14 hours (112 MB/s at start, 175 MB/s at 28%). The pools stay usable meanwhile, and a reboot only pauses the rebuild.
- **Avoid a reboot until step 8:** step 5 copies GRUB's boot code to the new drive and empties its BIOS boot partition, which stays empty until step 8, so if firmware tries the new drive first it finds no core image (whether it falls through to the good drive is untested).
- **If a reboot leaves the host down:** boot a rescue system and run step 8 there. A provider without one has no way back here but a reinstall ([the way back](../troubleshooting/host-boot-and-unlock.md#the-way-back)).

While a big array rebuilds, an `autark8s host configure` run is slow, not hung ([host-storage.md](../troubleshooting/host-storage.md#a-system-on-a-mirror)). What the playbook does, step by step: [host](../reference/playbooks/host.md).

When a step fails or refuses, [host-storage.md](../troubleshooting/host-storage.md) and [host-boot-and-unlock.md](../troubleshooting/host-boot-and-unlock.md) say what to look at.

## 1. Find the failed drive

```sh
cat /proc/mdstat
ls -l /dev/disk/by-id/<id 1> /dev/disk/by-id/<id 2>
```

`<id 1>` and `<id 2>` are the `drives` of the system array in the host file (`storage.arrays.<array>`).

- **A drive that is gone or dead:** every array with a member on it shows one member missing, `[2/1]` with `[U_]` or `[_U]`.
- **A drive that is failing:** only the arrays that hit errors show `[U_]` or `[_U]`, and the others still show `[UU]`. The failed drive is the one with a member marked `(F)`, such as `sdb3[1](F)`, or missing, in any array. Don't take a drive for the good one because some arrays are `[UU]`.
- The kernel's names, `sda` and `sdb`, can swap after any reboot. Map them to ids here, every time, and use only the ids after this step.
- Which id is that drive: `ls -l` prints each id as a link, `<id> -> ../../sdb`. The drive with the `(F)` or missing members is the id whose arrow ends in the same name, `sdb` for `sdb3[1](F)`. For a drive that is gone, it is the id `ls` doesn't find.
- Write down the failed drive's id and the other one's, the good drive's. The failed drive's serial is the last part of its id: `S0000001` in `ata-EXAMPLE_HDD_6TB_S0000001`.

## 2. Take the failed drive's members out of every array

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

If Hetzner has already replaced it, its members are gone, and the arrays only have to forget them:

```sh
[ "$ok" = yes ] && for b in /sys/block/md*; do mdadm /dev/"${b##*/}" --remove detached; done
```

- Nothing is printed for an array that has no member to forget.

Then `cat /proc/mdstat` shows every array that had a member on the failed drive with one member, `[2/1]`, and none `(F)`. An array on other drives only, such as a data mirror, stays `[UU]`.

## 3. The provider replaces the drive

Skip this step if the provider has already done it. Ask the provider to replace the drive, naming the host and the drive's serial from step 1; at Hetzner, ask support in Robot and name the host by `provider_id` in the host file. Ask for the same model or a drive at least as big. The host is powered down for it.

- When the host is back, unlock it from the repo root: `autark8s host unlock <host>`. It reaches the unlock as fast as usual, since the members removed in step 2 are not waited for. The initramfs waits only for a member the arrays still expect, such as a drive that died between a shutdown and the boot, and then starts the root's array without it (about two minutes). `autark8s host unlock` waits up to four minutes for the prompt.
- Open a new root SSH shell on the host, and run the naming lines and the check of step 2 again, with the same ids: the check must print `ok`, since `$BAD` is gone and `$GOOD` must still be the drive with the members. Then check that `cat /proc/mdstat` shows those arrays with one member.
- The removal commands of step 2 are not needed again.

## 4. Find the new drive

```sh
ls -l /dev/disk/by-id/ | grep -v -- -part
```

- The new drive is the id with the new serial in it, linked to a name that is not the good drive's (`$GK`). Its size is the good drive's or more: `lsblk -d -o NAME,SIZE,MODEL,SERIAL`.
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
new_add() { # adds the new drive's partition to each array that has the good drive's and not yet the new one's
  new_same || return 1
  local md part n has other
  other=$({ members "$GK" | sed 's/ .*/ good/'; members "$NK" | sed 's/ .*/ new/'; } | sort -u | awk '$2 == "good" { g[$1] } $2 == "new" && !($1 in g) { print $1 }')
  [ -z "$other" ] || { echo "STOP: $NEW holds a member of an old array: $other"; return 1; }
  for md in $(members "$GK" | cut -d' ' -f1 | sort -u); do
    part=$(members "$GK" | sed -n "s/^$md //p")
    n=$(cat "/sys/block/$GK/$part/partition") || { echo "STOP: $md has no single partition of $GOOD"; return 1; }
    has=$(members "$NK" | sed -n "s/^$md //p")
    if [ -z "$has" ]; then
      mdadm "/dev/$md" --add "$NEW-part$n" || { echo "STOP: $md didn't take $NEW-part$n"; return 1; }
    elif [ "$(cat "/sys/block/$NK/$has/partition")" = "$n" ]; then
      echo "$md has $has already: $(cat "/sys/block/$md/md/dev-$has/state")"
    else
      echo "STOP: $md has $has, not partition $n of $NEW"; return 1
    fi
  done
  echo "every array has its member on $NEW"
}
new_ok && echo ok
```

- It prints `ok`: `$NEW` is a whole drive other than the good one, holds no member of an array and no partition, and is as big as the good drive.
- A `STOP:` line says which part failed. Never go on with `$NEW` set to the good drive: the next step overwrites `$NEW`.
- If `$NEW` holds partitions from before, such as a drive Hetzner has used, and the only `STOP:` is "holds partitions", `new_safe && wipefs -a "$NEW"` removes its partition table, and `new_ok && echo ok` should then print `ok`. `new_safe` refuses when `$NEW` is missing, is the good drive, or holds a member of a running array, and then `wipefs` doesn't run. It also refuses a partition: `/sys/block/` lists only whole drives, and the good drive's BIOS boot partition is a member of no array.
- If a used drive's old superblocks were assembled by the kernel into an array of their own, `new_safe` stops with "holds a member of an array". `cat /proc/mdstat` shows it: an array with no member on the good drive (`$GK`), only on the new one. `new_clear` stops that array and wipes the drive's partitions; then wipe as above. It stops no array that has a member on another drive: step 5 says what each of its lines means.
- If `wipefs -a "$NEW"` prints `Device or resource busy`, something on an old partition is in use, such as a volume group. Run `new_clear`: it says what holds the drive, as step 5 lists, and once it prints `cleared`, wipe as above.
- Run again after step 5, the check stops with "holds partitions": those are the partitions step 5 copied. It isn't a reason to wipe.

## 5. Copy the partition table from the good drive

The checks run here again, in front of the command. In a new shell `new_ok` doesn't exist, and the command doesn't run.

```sh
new_ok && TABLE=$(mktemp) && sgdisk --backup="$TABLE" "$GOOD" && sgdisk --load-backup="$TABLE" --randomize-guids "$NEW"
```

- **`--backup=` reads the last argument,** `$GOOD`, into a file. **`--load-backup=` overwrites the last argument,** `$NEW`, from that file. With the two drives swapped, the second command destroys the good drive's partition table, and the host's only copy of its data with it.
- `--randomize-guids` gives the new drive its own disk and partition GUIDs, in the same write as the table, so the two drives never have the same ones. Two that do confuse the kernel and GRUB, and the storage plan refuses to change either.
- Both print `The operation has completed successfully.` The second may print before it `Creating new GPT entries in memory.` and `Warning: The kernel is still using the old partition table.`, the warning over three lines: the check below shows the kernel has the new one. On a bigger `$NEW` it also prints `Warning! Current disk size doesn't match that of the backup!`, which is expected.

Check the copy, in the table and in the kernel:

```sh
udevadm settle
new_same && echo same
```

- It prints `same`: both drives have the same partition numbers, start sectors and sizes, the new drive's disk and partition GUIDs are its own, and the kernel has the new drive's partitions as its table does.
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
- On a used drive it first prints `mdadm: stopped /dev/<array>` for each array whose every member is a partition of the new drive and that `/etc/mdadm.conf` doesn't name, then a line for each signature `wipefs` erased, such as `/dev/sdb3: 4 bytes were erased at offset 0x00001000 (linux_raid_member): fc 4e 2b a9`.
- Skipped, an old array makes step 6 stop with "holds a member of an old array", and an old file system's signature stays next to the new member's, where the storage plan refuses it as "carries several signatures".
- A `STOP:` line says why it ended early:
  - **"a name is empty"** or **"is missing, isn't a whole drive, or is the good drive":** `$NEW` is wrong. Run the naming lines of step 2 and step 4 again. Nothing was stopped or wiped.
  - **"has a member that isn't a partition of":** an array holds something of `$NEW` and something else: a partition of another drive, or a whole drive. Nothing was stopped or wiped. After step 6 that is expected: the members are added, and there is nothing to clear. Before step 6, `cat /proc/mdstat` shows the array's members: if it is one of the host's, `$NEW` names a drive the host uses, so check it against step 4.
  - **"is one of the host's arrays":** an array on `$NEW` alone is named in `/etc/mdadm.conf`, so it is the host's own and running on one drive. Nothing was stopped or wiped. `$NEW` names a drive the host uses: check it against step 4.
  - **"can't tell whether":** `mdadm --detail` gives no UUID for that array, or `/etc/mdadm.conf` is missing or can't be read. Nothing was stopped or wiped. Look at both by hand, and go on only when the file can be read: without it, one of the host's arrays looks like an old one.
  - **"is in use":** `mdadm --stop` failed, since something on that old array was started. `lsblk "/dev/$NK"` shows what, such as a volume group, which `vgchange -an <volume group>` stops. `mdadm` prints `Cannot get exclusive access to /dev/<array>` before it. The old arrays listed before it are already stopped, and nothing was wiped. Then run `new_clear` again.
  - **"holds a member of an array":** an old array came up after the others were stopped. Nothing was wiped. Run `new_clear` again.
  - **"wipefs failed on":** something holds that partition open, such as an old volume group made on it directly; `lsblk "/dev/$NK"` shows it, and `vgchange -an <volume group>` stops one. The partitions before it are wiped. Then run `new_clear` again.

Empty the new drive's BIOS boot partition. On a used drive it may hold an old core image:

```sh
new_safe && BB=$(lsblk -rno NAME,PARTTYPE "/dev/$NK" | awk 'tolower($2) == "21686148-6449-6e6f-744e-656564454649" { print $1; exit }') &&
  [ -n "$BB" ] && [ -b "/dev/$BB" ] &&
  dd if=/dev/zero of="/dev/$BB" bs=512 count="$(blockdev --getsz "/dev/$BB")" status=none && echo "emptied /dev/$BB"
```

- It prints `emptied /dev/<name>`, where `<name>` is partition 1 of the new drive, such as `sdb1` or `nvme1n1p1`. `new_safe` sets the drive it looks on, so it is never a partition of the good drive (`$GK`).
- It prints nothing when the new drive has no BIOS boot partition. On a UEFI host that is expected; on a BIOS host, look at the partition list above again.

## 6. Add each member back

```sh
new_add
```

- For each array with a member on the good drive, it adds the new drive's partition of the same number, unless the array has it already. It prints `mdadm: added /dev/disk/by-id/<new id>-part<n>` once for each array, and ends with `every array has its member on <new id>`.
- **After an interruption, or when one array failed,** run it again. For an array that has its new member it prints `<array> has <part> already:` and the member's state, `spare` while it rebuilds and `in_sync` after, and it adds only the missing ones. In a new shell, run the naming lines of step 2 and step 4's block first; step 4's `new_ok` then stops with "holds a member of an array", which is expected here. Don't clear anything: the new members are already rebuilding.
- A state with `faulty` in it means the new drive failed. Its kernel log (`dmesg`) says why.
- `cat /proc/mdstat` shows one array with `recovery = <n>%` and a finish time. The others wait with `resync=DELAYED` and start one after another.
- A `STOP:` line says why it ended early. The arrays before it have their new member:
  - **"holds a member of an old array",** with the array's name: the array has no member on the good drive. If the drive's old contents made it, `new_clear` stops and clears it, unless an array already has a new member: then run `old_array <array> && mdadm --stop /dev/<array>` for that one array, such as `md125`, and `new_add` again. `old_array` makes the checks of `new_clear`, and a `STOP:` line from it means the same as in step 5. **"is one of the host's arrays"** here can also be an array that has lost its member on the good drive: the new drive then holds its only copy, so stop, and look at `$GOOD` before anything else.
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

Run it as soon as the arrays under `/boot`, the root and, on a UEFI host, `/boot/efi` are whole again, a few minutes after step 6. Don't wait for the volume groups' arrays: they may still be rebuilding, for hours. The arrays are found by their mounts, not by their `md<n>` names:

```sh
for t in /boot/efi /boot /; do
  src=$(findmnt -no SOURCE "$t") || continue
  for md in $(lsblk -rnso NAME,TYPE "$src" | awk '$2 == "raid1" { print $1 }'); do
    echo "$t $md $(grep -A1 "^$md " /proc/mdstat | grep -o '\[[U_]*\]')"
  done
done
```

- It prints a line for `/boot` and one for `/`, and on a UEFI host one for `/boot/efi`, each ending in `[UU]`, such as `/boot md126 [UU]`. A line ending in `[U_]` or `[_U]` is still rebuilding: run it again in a minute.

Then, on a BIOS host:

```sh
[ -b "$(readlink -f "${NEW:?name NEW again: step 4}")" ] && grub2-install --target=i386-pc "$(readlink -f "$NEW")"
```

- In a new shell, set only `NEW=` as in step 4. Step 4's check isn't needed here, and stops with "holds a member of an array" now: that is expected.
- It prints `Installing for i386-pc platform.` and `Installation finished. No error reported.`
- It may also print, twice, ``grub2-install: warning: Couldn't find physical volume `(null)'. Some modules may be missing from core image..`` It does when run while the arrays are rebuilding, and not when run after every array is whole. Whether it appears with only the volume groups' arrays rebuilding is not known. The core image it writes is the same as the good drive's either way, and step 10 checks that.
- It writes the boot code into the first 440 bytes of the new drive and GRUB's core image into its BIOS boot partition (partition 1), which step 5 copied.

On a UEFI host the EFI partition is one of the arrays and step 6 refills it. The firmware's boot entries name each drive's EFI partition by its id, and the new drive's partition has a new one, so by the install's scripts the new drive has no entry and the failed drive's entry points at nothing. That isn't proven on a host: `efibootmgr -v` shows the entries, and this procedure has no step for them.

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
- `FAIL: the BIOS boot partition of <new id> holds no GRUB core image` means step 8 didn't run. Step 5 copied the good drive's 440 bytes of boot code with the partition table, so the drive's first bytes name GRUB; only `grub2-install` writes the core image. Run step 8.
- `FAIL: the core image of <id> differs from the one on <other id>` means the two drives' core images were not written by the same GRUB on this system. It doesn't say which drive is wrong.
  - Run step 8: a used drive keeps its old core image when the emptying in step 5 and step 8 were both skipped.
  - If it still fails, the `grub2` packages were updated since the good drive's core image was written. Run step 8's command for the good drive too, with `$GOOD` in place of `$NEW`. This case is untested.
- On a UEFI host, `FAIL: no active entry in the firmware's boot order names the EFI partition <name> of <new id>` has three causes: the new drive has no entry, its entry isn't active, or it isn't in the boot order. Look at them before you make another. `FAIL: the boot entry <number> names a partition that is gone` means that the failed drive's entry is still there.
- Any other line names what is wrong. `FAIL: no boot loader ...`, or a boot code that looks for its core image at another sector than its BIOS boot partition's start, means step 8 didn't write the boot loader to `$NEW`: run it again.
