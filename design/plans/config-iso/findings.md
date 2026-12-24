# Findings

What was run for this plan on 2026-12-24. The first spike is [on #1171](https://github.com/a-h-i/autark8s/issues/1171#issuecomment-8015156682). All runs used OpenTofu 1.13.12 and the real libvirt provider 0.9.9.

| Setup       | Host                                                                             | VM                                                       |
| ----------- | -------------------------------------------------------------------------------- | -------------------------------------------------------- |
| **`barn`**  | the workstation, `qemu:///system`                                                | one control plane VM, Talos v1.14.7                      |
| **`gobag`** | the test rig, over ssh as root; Fedora, SELinux enforcing, a directory pool      | the same                                                 |
| **Module**  | `barn`, with a trial copy of the module as [design.md](design.md) has it, no ssh | 256 MiB and an empty Talos ISO, so **no Talos ran** here |

The Talos VMs were never bootstrapped: they installed, took configs and were reset, and ran no cluster.

## Ways to give a running VM a new ISO

On `barn`. Each time the config was changed, the ISO written, and STATE wiped with `talosctl reset`. None restarted the VM (same domain ID, same QEMU process), and the next plan was empty each time.

| Way                                                             | The node came back on                                                    |
| --------------------------------------------------------------- | ------------------------------------------------------------------------ |
| The provider replaces the volume                                | the **old** config: QEMU keeps the deleted file open, also over a reboot |
| `virsh change-media --update`, or `update-device`, same volume  | not reset: both report success, and QEMU did not open the file again     |
| Replace the volume, then eject and insert                       | the current config                                                       |
| `virsh vol-upload` into the same volume                         | the current config                                                       |
| The same with a config 100 KB larger than the VM was started on | the current config                                                       |

- **The provider has no other way** (by reading): a volume's update always fails, and a domain's update shuts the VM down.
- **QEMU does not see the volume grow.** It does not matter for a config: the ISO ends in about 300 KB of padding, and the script can't take a config over 128 KiB (`argument list too long`).

## Three ways to send it to a remote host

On `gobag`: `virsh` on the workstation, the pipe to `virsh` on the host, and scp. With each, the running VM read the new config after a reset, with no restart and an empty next plan. The file kept its inode, owner, mode and SELinux label.

- **`virsh` ignores `knownhosts` in the URI,** where the provider honours it.
- **scp has no way in on a `qemu:///system` host:** `Permission denied` on the pool's folder as a user. `virsh vol-upload` works there.

## A transfer that breaks off

On `gobag`, on volumes that no VM used:

| Case                                                                      | What the volume holds             | Exit code |
| ------------------------------------------------------------------------- | --------------------------------- | --------- |
| Pipe, ssh killed                                                          | the new start and the old end     | not 0     |
| Pipe, input ends early                                                    | the same                          | **0**     |
| Pipe to a temporary file, hash compared, then written: killed, or cut off | the old ISO, whole                | not 0     |
| scp killed                                                                | the new start and the old end     | not 0     |
| `virsh` on the workstation, killed early or late                          | the old ISO, or all of the config | not 0     |

**A broken ISO under a running VM:** after a reset the node did not come up, and Talos kept reading the ISO. The next sync's write was picked up in the same boot.

## The checksum after the write

On `barn`, on a volume of 512 KiB that no VM used, with an ISO's size of random bytes: `vol-upload` from standard input, then `virsh vol-download --length <size>` to `/dev/stdout` into `sha256sum`. A whole input passed. One cut off after 100 KB failed the check, though `vol-upload` had reported success.

## The volume is made empty

- With `capacity = 524288`, format `iso` and no `create`, the next plan is empty before and after the volume is filled.
- **A VM made from nothing** that way came up on its config (`gobag`). The volume was made first, then written, then the VM was made.

## The upgrade

A VM made by today's module, then the new one:

- **The same config** (module setup): 1 to add, 0 to change, 2 to destroy, the VM not restarted, and the next plan empty.
- **With Talos, a new config and a reset** (`gobag`): the same plan, and the node came back on the new config.
- **Today's module had stopped,** at the VM's first start or before the upload with the build folder wiped: one sync with a new config made the VM with the right ISO.

## A sync that stopped

Module setup. The config was changed each time before the retry, and the plan after it was empty:

| What stopped it                                                                  | The retry                                                                          |
| -------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| The VM's first start failed, on a bridge that does not exist; ISO v1 was written | 2 to add, 1 to destroy: v2 is written, then the VM is made                         |
| The write failed; then the build folder was wiped                                | 1 to add, 1 to destroy: the step is `tainted` and runs again with the newer config |

## Other cases

Module setup, unless it says otherwise:

- **A new `storage_pool` and a new config in one sync:** the disk is replaced, the ISO written and the VM restarted, and the ISO holds the new config. That the node installs it was not seen, since no Talos ran.
- **A VM that is off:** the ISO is written and the sync starts the VM, as today.
- **The volume deleted with `virsh vol-delete`:** made and filled again. The running VM still held the deleted file, and came back on the old config after a reset; eject and insert fixed it without a restart (both on `gobag`).
- **The volume's file deleted with `rm`:** the plan fails with `Failed to Get Volume XML` until `virsh pool-refresh` (`gobag`).
- **A volume on the host and not in the state:** `Volume Creation Failed`, on each sync.

## Not run

- A new system disk with Talos.
- The checksum after the write with a running VM, and over ssh.
- An AlmaLinux host, or any host set up by our playbook.
- macOS as the workstation.
