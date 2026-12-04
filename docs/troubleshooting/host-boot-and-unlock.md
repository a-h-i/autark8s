# A host doesn't come back after a reboot, or its unlock doesn't work

## Healthy

A host with an encrypted root boots in two stages:

1. About two minutes after the reboot, the initramfs answers on port 22 with the installed system's host key, and asks for the root's passphrase, and for no other volume.
2. `scripts/unlock <host>` prints `<ip>: passphrase accepted`. Port 22 then refuses connections for about a minute, until the system's own SSH answers. The other encrypted volume groups open by their keyfiles.

The first boot after an install is different: it relabels the files for SELinux and reboots by itself after about half a minute, so the host asks a second time.

A host whose system is on a mirror (`storage.system.on` names an array) boots the same way:

- The boot loader is on every drive of the mirror, so the firmware boots from either.
- The initramfs assembles the root's array, and only it (`rd.md.uuid=` on the command line), then asks for the root's passphrase.
- With a drive whose members were removed from the arrays first (`mdadm --fail --remove`), it doesn't wait: the root's array starts a few seconds into the boot. Only a member the arrays still expect and that is missing, such as a drive that died between a shutdown and the boot, makes it wait, up to two thirds of `rd.retry`, before it starts the root's array degraded. That wait is not measured.

## Which stage is it in

```
ssh root@<ip> 'test -e /etc/initrd-release && echo initramfs || systemctl is-system-running'
```

- **No answer at all:** it is rebooting, in the minute after an unlock, or the initramfs has no network. `scripts/robot host status <host>` shows whether anything answers.
- **`initramfs`:** go on below.
- **`running`:** it booted. `degraded` or `starting`: `systemctl --failed`, then [host-storage.md](host-storage.md).

## In the initramfs

```
ssh root@<ip> 'grep -h "^Message=" /run/systemd/ask-password/ask.*; ls /dev/mapper; cat /proc/cmdline; systemctl list-jobs --no-pager'
```

- `Message=` names the volume that is asked for. The root's volume shows with the drive's model; its id is the `rd.luks.uuid=` value on the command line.
- `/dev/mapper` lists `luks-<id>` once a volume is open.
- The command line holds `rd.neednet=1 ip=<address>::<gateway>:<netmask>::<interface>:none` and `rd.luks.uuid=<the root's LUKS id>`.
- On a mirrored system, it also holds `rd.md.uuid=<the root's array>`, and `cat /proc/mdstat` shows that array, `[UU]`, or `[U_]` with a drive gone.

## Causes seen

- **It asks again a minute after `passphrase accepted`, once, after an install:** the SELinux relabel reboot. Unlock again.
- **It asks for a volume that isn't the root's, and the root is never asked for:** the command line has no `rd.luks.uuid`, and a LUKS volume on another drive is asked for first. The prompt waits forever. Stopping its unit lets the boot go on (this changes the running initramfs only): `systemctl stop "systemd-cryptsetup@luks\x2d<id with each - written as \x2d>.service"`. Then set the argument for good by running `scripts/ansible host <host> --apply`.
- **A mirrored host with a drive gone asks for nothing for a few minutes:** the drive went missing without its members being removed from the arrays first, and the initramfs waits for them before it starts the root's array degraded. Wait, then check again.
- **A mirrored host assembles arrays other than the root's in the initramfs, or asks for their volumes:** the command line has no `rd.md.uuid`. `scripts/ansible host <host> --apply` sets it, beside `rd.luks.uuid`.
- **`scripts/unlock` says the host asked for no passphrase:** nothing was sent. The host is already unlocked, still rebooting, or not reachable.
- **`scripts/unlock` says the host asked again, or is still asking:** the passphrase in `ansible/inventory/host_vars/<host>.sops.yaml` doesn't open the volume named in the message.
- **SSH refuses the host key:** after an install by hand, or a restored `known_hosts`, the address still has the old key. `ssh-keygen -F <ip>` lists what your `known_hosts` holds for it.
- **The host doesn't boot at all after a run that wrote the system drive's partition table:** GRUB's first stage sits in the same sector as the table. From the rescue system, with the root unlocked and mounted, `grub2-install --target=i386-pc /dev/disk/by-id/<system drive>` writes it again. To compare before a reboot: `dd if=/dev/disk/by-id/<system drive> bs=440 count=1 status=none | sha256sum` before and after the run. On a mirrored system, do it for every drive of the mirror: the storage role adds a partition per volume group to each.

## The way back

Robot's rescue system: `scripts/robot host rescue <host> --reset --confirm <host>`. It stops what runs on the host. From there the root opens with `cryptsetup open /dev/<root partition> root`, and the passphrase typed by a person. On a mirrored system, `mdadm --assemble --scan` first; the root's LUKS volume is on the array of about `root_gib` that `cat /proc/mdstat` lists.
