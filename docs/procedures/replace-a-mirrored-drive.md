# Replacing a drive of a mirrored host

Gives a host whose system is on a mirror a new drive in place of a failed one, without a reinstall. A host is mirrored when `storage.system.on` in its host file names an array.

- **Needs:** the host running and reachable over SSH, and its host file in `topology/hosts/`.
- **Leaves:** every array whole on both drives, a boot loader on both, and the host file naming the new drive.
- **Covers a system on two drives,** on BIOS and on UEFI, when neither drive is shared with another array and the host was not installed by Hetzner `installimage` on UEFI. It ran in VMs only. For any other host the command refuses and names the [steps by hand](replace-a-mirrored-drive-by-hand.md).

Run every command from the repo root. The apps run on meanwhile, except while the provider swaps the drive.

- **Until the copies end there is one drive with the data.** If that one fails too, the data is lost.
- **A command that was cut off is given again.** It goes on where it was, and erases nothing that was copied.
- **When a command refuses or stops,** it says what to do first. Do that, and nothing else, to either drive. It says "nothing was changed" only where that is so.

## 1. Find the failed drive

```sh
autark8s host replace-drive <host>
```

- It shows both drives with their serials, what each one lacks, and the next command. It changes nothing.
- **A drive that is gone, or a part marked `failed`,** is the failed drive.
- **A part is missing, and the drive works:** the array only lost it. [Add it back](../troubleshooting/host-storage.md#an-array-is-degraded) instead of replacing the drive.
- **Nothing is missing, and a drive reports errors:** the drive with the errors is the one to replace. Its serial is in the alert or in `journalctl -k` on the host.

## 2. Take it out of use

Also when the provider has already swapped it:

```sh
autark8s host replace-drive <host> --old <id of the failed drive>
```

- It shows which drive goes and which one stays, and asks. Outside a terminal, give `--apply` too.
- It ends with the serial to have swapped, and the one that has to stay.
- **"Would not come up again after the swap":** the drive that stays has no boot loader. [Put it back](replace-a-mirrored-drive-by-hand.md#the-boot-loader-on-the-drive-that-stays), and give the command again.
- **"Does not answer":** check the failed drive's serial again, switch the host off, have that drive taken out and kept, and give the command again.

## 3. Have it swapped

Ask the provider to replace the drive with that serial, by one at least as big. Give both serials: the one to swap, and the one that has to stay. The host is switched off for it. At Hetzner, ask support in Robot.

- **When the host is back** and its root is encrypted: `autark8s host unlock <host>`. It can take two minutes before it answers.
- **It doesn't come back:** pick the drive that stayed in the firmware's boot menu.

## 4. Fill the new drive

**`--new` erases the drive you name, whatever is on it.** It first shows which drive it copies from, which one it fills, and what will be erased, and asks. Read all three.

```sh
autark8s host replace-drive <host>
autark8s host replace-drive <host> --new <id of the new drive>
```

- The first names each drive that could be the new one. Compare the serial with what the provider says.
- The second copies the system, which takes minutes, and shows how far it is. Ctrl-C is safe.
- **Don't reboot the host before it says that you may.**
- Large volumes may take hours more. The host works meanwhile, and a reboot only pauses the copy.
- **"The copy is not whole":** the drive that stayed has places that can't be read, and that data is gone. The rest was copied. The app on it restores from its replicas or its backup.
- **The new drive fails during the copy:** put its id in the host file in the place of the failed one, and start again at step 2 with it.

## 5. Record it, and prove it

Apply the `topology/hosts/<host>.yaml` drive-name replacements that `autark8s host replace-drive <host> --new` printed—for the new drive, and for the good drive too if listed—in `drives` under `storage.arrays`. Then:

```sh
autark8s host pull <host>
```

- It writes the new drive into the `hardware` block. Commit the host file in a pull request.

When every copy has ended, which `autark8s host replace-drive <host>` shows:

```sh
autark8s host prove mirror <host>
```

- It prints `PASS`, and the alert `ArrayDegraded` stops firing. If an array member lists unreadable places in `bad_blocks`, it prints `WARNING: the array <array> lists places it can't read in <partition> on <drive>: <n>` before `PASS` and still exits 0 ([An array is degraded](../troubleshooting/host-storage.md#an-array-is-degraded)).
- **It names the boot loader or a boot entry:** [write it by hand](replace-a-mirrored-drive-by-hand.md#8-put-the-boot-loader-on-the-new-drive).
