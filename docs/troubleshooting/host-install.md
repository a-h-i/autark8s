# The install playbook refuses, or installimage fails

`scripts/ansible install <host> -- -e install_host=<host>` is the dry run: it reads the host, prints the plan and every refusal, and changes nothing. Start there.

## Healthy

- The dry run's plan has an empty `refusals` list, `targets` that are the host file's system drives (one, or each drive of the system array, in the host file's order), and a `config` ending in the `IMAGE` line (and `CRYPTPASSWORD <from luks_passphrase, not shown>` for an encrypted root).
- The real run prints installimage's output with `INSTALLATION COMPLETE`, reboots the host, and ends with the next commands.

## A refusal

The play lists every reason at once. Each belongs to one of these:

| The play says the host | Look at |
|---|---|
| isn't named, or is named differently by `install_host`, `erase_confirmed` and `--limit` | The command line: one host, the same name in each place |
| isn't in the rescue system | `ssh root@<ip> 'hostname; cat /proc/cmdline; findmnt -no SOURCE /'`: the hostname is `rescue`, the command line has `BOOTIF=`, and the root isn't a block device. After a completed install the rescue system carries the server's name: boot it again with `scripts/robot host rescue <host> --reset --confirm <host>` |
| doesn't match its host file | `scripts/robot host probe <ip> --name <host>` against `hardware` in the host file: the drives by their by-id names, the uplink's MAC, the address |
| isn't the one Robot knows | `scripts/robot host status <host> --no-ssh`: the Robot number, the address, and not cancelled |
| has no valid target, image or passphrase | `storage.system.on` is one of `hardware.drives`, or an array of them; the config's image exists (`ls /root/.oldroot/nfs/images/`; Hetzner renames images); `luks_passphrase` is one line, at least 20 characters, without `PASSWD` |
| says "the root is encrypted and luks_passphrase isn't set", although `ansible/inventory/host_vars/<host>.sops.yaml` holds it | `ls ansible/collections/`: a fresh worktree or checkout has no collections, so the sops vars plugin doesn't load and no `*.sops.yaml` host variable is read. `mise run ansible-deps` installs them |
| says "the config's drives are ..., not the system drives ..." | The config's `DRIVE<n>` lines aren't the system drives' devices, in the host file's order: a `DRIVE2` missing, one too many, or the wrong device. The drives' kernel names (`sda`, `sdb`) change between boots, so don't read them from an earlier run: `scripts/robot host installimage <host>` asks the host again |
| says "the config names 2 drives without SWRAID 1" | The config has several `DRIVE` lines and not `SWRAID 1`. Generate it again with `scripts/robot host installimage <host>`; a mirrored system always has `SWRAID 1` |
| says "the system drive <id> isn't on the host" | One drive of the system array isn't there: a drive that failed or was replaced has a new `id`. `ls /dev/disk/by-id/` on the rescue system, and `scripts/robot host probe <host> --write --force` records the new one. The host file's array must name it too |
| says "the system array <name> lists the drive <id> twice", or "has <n> drive(s); a mirror needs two or more" | `storage.arrays.<name>.drives` in the host file: each system drive once, and at least two of them. A mirror of one drive, or of a drive with itself, isn't one |
| is in use | `ssh root@<ip> 'findmnt; pgrep -a "qemu|libvirtd|virtqemud|installimage"'`: nothing on its drives mounted, none of these running. An installimage from a stopped run may still be going |
| gave no answer to a command | The refusal names the command. Run it by hand over SSH and read its error |

## installimage fails

The host stays in the rescue system, and the play has removed the config and the passphrase copy.

- **installimage's own log:** `ssh root@<ip> 'tail -40 /root/debug.txt'`.
- **post-install's output** goes to its own file: `ssh root@<ip> 'cat /root/postinstall_debug.txt'`. An encrypted root needs it to end with one `AUTARK8S-HOSTKEY` line: without it the play won't reboot, because nobody could unlock the root.
- **"the system drive is X now, not DRIVE<n> Y", or "the config has N DRIVE lines, not the M system drives":** the play checks each system drive and the config once more right before installimage runs, and refused. A drive's kernel name changed since the dry run, or the config isn't the one the dry run judged. installimage didn't run, so the system drives are as they were. The other drives of the host were already erased before this check, as the dry run said. Run the dry run again.
- **`Cancelled.` right after the config is printed:** installimage rejected the config. `debug.txt` says which line; an invalid `IMAGE` shows as "no valid FILETYPE for images".
- **Nothing printed for a long time:** the play shows installimage's output only at the end. `ssh root@<ip> tail -f /root/<host>.log` shows it meanwhile.

Running the install again is safe once the cause is fixed. After installimage has completed once, boot the rescue system again first.

## After installimage

- **The play refuses to reboot because rescue is armed:** `scripts/robot host rescue <host> --off`, then `ssh root@<ip> reboot`.
- **The play waits for the rescue system to stop answering:** the reboot didn't happen. `ssh root@<ip> uptime` shows it; `ssh root@<ip> reboot` lets the waiting play carry on.
- **The key that answers isn't the one post-install printed:** something else answers on that address, or the server booted another system. `scripts/robot host status <host>` shows which system runs. The play wrote nothing to your `known_hosts`.
- **The play was stopped on your machine:** installimage carries on, and its job removes the config and the passphrase copy when it ends. Its output stays in `/root/<host>.log` until the next run.
- **On the installed system,** `/installimage.conf` holds the passphrase line until `scripts/ansible host <host> --apply` removes it.
