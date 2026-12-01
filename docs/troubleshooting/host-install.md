# The install playbook refuses, or installimage fails

`scripts/ansible install <host> -- -e install_host=<host>` is the dry run: it reads the host, prints the plan and every refusal, and changes nothing. Start there.

## Healthy

- The dry run's plan has an empty `refusals` list, a `target` that is the host file's system drive, and a `config` ending in the `IMAGE` line (and `CRYPTPASSWORD <from luks_passphrase, not shown>` for an encrypted root).
- The real run prints installimage's output with `INSTALLATION COMPLETE`, reboots the host, and ends with the next commands.

## A refusal

The play lists every reason at once. Each belongs to one of these:

| The play says the host | Look at |
|---|---|
| isn't named, or is named differently by `install_host`, `erase_confirmed` and `--limit` | The command line: one host, the same name in each place |
| isn't in the rescue system | `ssh root@<ip> 'hostname; cat /proc/cmdline; findmnt -no SOURCE /'`: the hostname is `rescue`, the command line has `BOOTIF=`, and the root isn't a block device. After a completed install the rescue system carries the server's name: boot it again with `scripts/robot host rescue <host> --reset --confirm <host>` |
| doesn't match its host file | `scripts/robot host probe <ip> --name <host>` against `hardware` in the host file: the drives by their by-id names, the uplink's MAC, the address |
| isn't the one Robot knows | `scripts/robot host status <host> --no-ssh`: the Robot number, the address, and not cancelled |
| has no valid target, image or passphrase | `storage.system.drive` is one of `hardware.drives`; the config's image exists (`ls /root/.oldroot/nfs/images/`; Hetzner renames images); `luks_passphrase` is one line, at least 20 characters, without `PASSWD` |
| is in use | `ssh root@<ip> 'findmnt; pgrep -a "qemu|libvirtd|virtqemud|installimage"'`: nothing on its drives mounted, none of these running. An installimage from a stopped run may still be going |
| gave no answer to a command | The refusal names the command. Run it by hand over SSH and read its error |

## installimage fails

The host stays in the rescue system, and the play has removed the config and the passphrase copy.

- **installimage's own log:** `ssh root@<ip> 'tail -40 /root/debug.txt'`.
- **post-install's output** goes to its own file: `ssh root@<ip> 'cat /root/postinstall_debug.txt'`. An encrypted root needs it to end with one `AUTARK8S-HOSTKEY` line: without it the play won't reboot, because nobody could unlock the root.
- **`Cancelled.` right after the config is printed:** installimage rejected the config. `debug.txt` says which line; an invalid `IMAGE` shows as "no valid FILETYPE for images".
- **Nothing printed for a long time:** the play shows installimage's output only at the end. `ssh root@<ip> tail -f /root/<host>.log` shows it meanwhile.

Running the install again is safe once the cause is fixed. After installimage has completed once, boot the rescue system again first.

## After installimage

- **The play refuses to reboot because rescue is armed:** `scripts/robot host rescue <host> --off`, then `ssh root@<ip> reboot`.
- **The play waits for the rescue system to stop answering:** the reboot didn't happen. `ssh root@<ip> uptime` shows it; `ssh root@<ip> reboot` lets the waiting play carry on.
- **The key that answers isn't the one post-install printed:** something else answers on that address, or the server booted another system. `scripts/robot host status <host>` shows which system runs. The play wrote nothing to your `known_hosts`.
- **The play was stopped on your machine:** installimage carries on, and its job removes the config and the passphrase copy when it ends. Its output stays in `/root/<host>.log` until the next run.
- **On the installed system,** `/installimage.conf` holds the passphrase line until `scripts/ansible host <host> --apply` removes it.
