# Findings

What was run for this plan on 2026-12-24. The first spike is [on #1171](https://github.com/a-h-i/autark8s/issues/1171#issuecomment-8015156682). All runs used OpenTofu 1.13.12 and the real libvirt provider 0.9.9.

| Setup       | Host                                                                        | VM                                                       |
| ----------- | --------------------------------------------------------------------------- | -------------------------------------------------------- |
| **`barn`**  | the workstation, `qemu:///system`                                           | one control plane VM, Talos v1.14.7                      |
| **`gobag`** | the test rig, over ssh as root; Fedora, SELinux enforcing, a directory pool | the same                                                 |
| **Module**  | `barn`, with a trial copy of the module, no ssh                             | 256 MiB and an empty Talos ISO, so **no Talos ran** here |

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

- **The provider has no other way** (by reading, dmacvicar/libvirt v0.9.9, `internal/provider/`): a volume's update always fails (`volume_resource.go:473`), a domain's update stops the VM and defines it again (`domain_resource.go`), and no code there calls libvirt to change a device of a running VM.
- **QEMU does not see the volume grow** (run on `barn`): after an ISO of 495,616 bytes was written over one of 395,264, Talos still logged `size 395 kB`, and read the new config. It does not matter for a config: the ISO ends in about 300 KB of padding.
- **On Linux the build takes no config over 128 KiB** (`argument list too long`, run with 600 KB). Other systems have other limits.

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

## Verified before it is written

Module setup, with the host's part of the step as a script: the whole ISO in `/dev/shm`, its hash, then the write and the read-back. An input with the wrong hash ended with exit code 1, and the volume still held the ISO it had. Nothing was left in `/dev/shm`.

## The upgrade

A VM made by today's module, then the new one:

- **The same config** (module setup): 1 to add, 0 to change, 2 to destroy, the VM not restarted, and the next plan empty.
- **With Talos, a new config and a reset** (`gobag`): the same plan, and the node came back on the new config.
- **Today's module had stopped,** at the VM's first start or before the upload with the build folder wiped: one sync with a new config made the VM with the right ISO.

## A sync that stopped

Module setup. The plan after each retry was empty, where it was run:

| What stopped it                                                                  | The retry                                                                          |
| -------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| The VM's first start failed, on a bridge that does not exist; ISO v1 was written | 2 to add, 1 to destroy: v2 is written, then the VM is made                         |
| The write failed; then the build folder was wiped                                | 1 to add, 1 to destroy: the step is `tainted` and runs again with the newer config |
| The write failed, and the config stayed the same                                 | 1 to add, 1 to destroy: written                                                    |

## A volume deleted under a running VM

**With no check** (`gobag`, Talos): the sync made and filled the volume, and the next plan was empty. After a reset the node came back on the **old** config.

**With the check** (module setup, the volume deleted with `virsh vol-delete`):

| Step                                         | The volume           | The sync                                                  |
| -------------------------------------------- | -------------------- | --------------------------------------------------------- |
| A config change on a healthy VM              | has an ISO, `qemu`'s | writes it                                                 |
| The volume is deleted                        | new, empty, root's   | fails with the message, writes nothing                    |
| The same sync again                          | the same             | fails again                                               |
| The guest is reset, in the same QEMU process | the same             | fails again                                               |
| The VM is stopped and started by hand        | empty, `qemu`'s      | writes the ISO, and the next plan is empty                |
| Deleted again, and the VM only stopped       | new, empty, root's   | writes the ISO, starts the VM, and the next plan is empty |

- **The owner** is what `virsh vol-dumpxml` says, as a user in the `libvirt` group. On `gobag` too, a new volume was `root:root` until a VM had it, and `qemu:qemu` after.
- **The message is shown** in OpenTofu's error, after the text of the whole command.
- **A VM that is not there:** `virsh domstate` ends with exit code 1, as it does for any other failure.

**By reading:**

- libvirt v12.6.0, `src/security/security_dac.c`: the owner is set at a start only with `dynamic_ownership`, which is the default. For a read-only disk, such as this drive, the old owner is not put back at the stop. Nothing below `ansible/` sets the option.
- The libvirt provider v0.9.9, `internal/provider/domain_resource.go`: it compares a VM's state with `running` only, and tries to start a VM in any other state, a paused one too.

## One step fails, with stand-ins

A scratch root with `terraform_data` for each resource and the platform's dependencies: two VMs, each waiting for its ISO step, and two machines, both waiting for all VMs.

- **All well:** both ISO steps ran before both machines.
- **One ISO step failed:** the other VM's ISO step ran, and neither machine did. The next plan had the failed step and both machines.

## The state is lost

Module setup. Config v3 was written, and the state from before that, with v2, was put back:

- With v3 still wanted, the next plan writes it again.
- With v2 wanted again, the plan is empty and the volume holds **v3**. `-replace` on the step wrote v2.

**The read-back can come from memory** (by reading, libvirt v12.6.0): the code that takes an upload, `src/util/virfdstream.c`, has no call that flushes the file to the disk.

## The cost of asking the host

One `ssh` with one `virsh` call, `barn` to `gobag` in the same network: 0.26 s, and 0.7 s the first time. Four ISOs read and hashed on `barn` itself: 0.08 s together.

## Other cases

Module setup, unless it says otherwise:

- **A new `storage_pool` and a new config in one sync:** the disk is replaced, the ISO written and the VM restarted, and the ISO holds the new config. That the node installs it was not seen, since no Talos ran.
- **A VM that is off:** the ISO is written and the sync starts the VM, as today.
- **The volume's file deleted with `rm`:** the plan fails with `Failed to Get Volume XML` until `virsh pool-refresh` (`gobag`).
- **A volume on the host and not in the state:** `Volume Creation Failed`, on each sync.

## The step in a container

Rootless podman 6.2.1 on `barn`, the image of [#1263](https://github.com/a-h-i/autark8s/pull/1263) with AlmaLinux's libvirt 12.5.0, a pool in a folder, no QEMU, and the host's part of the step as a script:

- **Cost:** about 16 s to add the packages to the image, once, and 75 MB. The host was ready in 0.7 s, and a run of all cases took 3 s.
- **These did what the design says:** a write without ssh, over ssh, and over ssh with another user and port; an input that was cut, refused before the write; a volume that is not there; a host key that is not known; `virtqemud` stopped.
- **Other bytes in the volume:** while a loop wrote one byte of it, the read-back failed in 10 of 10 writes.
- **Another user than root** is refused by libvirt there, since polkit does not start in the container. With `auth_unix_rw = "none"` for `virtqemud` and `virtstoraged` it works.
- **No VM can be defined** without QEMU: `No emulator found`.
- **`vol-upload` makes a volume that is too small larger** and succeeds, so only the step's own check refuses an ISO over 512 KiB.
- **A full disk** fails the upload, but only when libvirt's keepalive ends, after about half a minute. No test is planned for it.
- **Not tried there:** a host key that is wrong, `keyfile` with a leading `~/`, and the run in CI.

## Not run

- A new system disk with Talos.
- The checksum after the write with a running VM, and over ssh.
- With Talos: a retry with the same config after a failed write, and the sync after a restart when a volume was deleted.
- An AlmaLinux host, or any host set up by our playbook; so also which owner libvirt gives the volume there.
- A paused VM whose volume was deleted.
- A `libvirt_uri` with a port or a socket; `keyfile` and `knownhosts` as `ssh` options.
- A host that can't be reached, a host that crashes during the write, and two syncs at once.
- macOS as the workstation.
