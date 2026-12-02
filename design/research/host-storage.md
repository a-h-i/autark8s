# Host storage: mdadm, LUKS and dracut on AlmaLinux 10

What mdadm, cryptsetup, dracut and systemd do on a host's drives and boot, for the `storage` role. Checked 2026-11-17 on a host (AlmaLinux 10.2: mdadm 4.4, cryptsetup 2.8.1, dracut 107, systemd 257).

## mdadm

- **mdadm 4.4 asks whether to add a write-intent bitmap** when it creates an array, and adds none if the answer is anything but `y`. Run without a terminal, it adds none. Pass `--bitmap=internal` to skip the question. V (as built).
- **A bitmap can't be added while the array syncs:** `mdadm --grow --bitmap=internal` fails with "Cannot add bitmap while array is resyncing or reshaping etc." V (as built).
- **Without a bitmap,** an unclean shutdown makes the whole array sync again. With one, only the regions written since the last clean point. V: https://man7.org/linux/man-pages/man8/mdadm.8.html (`--bitmap`)
- **`mdadm --detail --brief /dev/md/<name>`** prints the array's `ARRAY` line for `/etc/mdadm.conf`, such as `ARRAY /dev/md/hdd metadata=1.2 UUID=...`. With it there, the array assembles as `/dev/md/<name>` at boot. V (as built).
- **`mdmonitor.service`** runs only when `/etc/mdadm.conf` exists (`ConditionPathExists`), and reports to syslog (`--syslog`). V (as built: `systemctl cat mdmonitor`).

## LUKS

- **cryptsetup reads a key from stdin when the key file is `-`,** for the existing key (`--key-file`) and for a new one (`--new-keyfile`), without stopping at a newline. V: https://man7.org/linux/man-pages/man8/cryptsetup-luksAddKey.8.html
- **community.crypto's `luks_device` tests the new key before adding it,** and adds it only when it's missing. So the existing key is needed only when the new one is absent. Idempotent since community.crypto 1.4.0. V (code): https://github.com/ansible-collections/community.crypto/blob/3.5.1/plugins/modules/luks_device.py (`luks_add_key`)
- **`luks_device` with `state: present` formats a device that isn't LUKS.** It doesn't check what else the device holds. V: same page.

## Boot

- **Hetzner's installimage builds a generic initramfs:** its `/etc/dracut.conf.d/99-hetzner.conf` sets `hostonly="no"`, so every dracut module goes in, `mdraid` included. dracut's default is host-only, which installs only what this host needs to boot. V (as built); https://man7.org/linux/man-pages/man5/dracut.conf.5.html (`hostonly`)
- **installimage also sets `rd.auto=1`,** which makes the initramfs assemble every md array and open every LUKS volume it finds. So it assembled the HDD mirror, before the hostname was set and without `/etc/mdadm.conf`, as `/dev/md/<host>:hdd` rather than `/dev/md/hdd`. It then asked for the mirror's passphrase before root's, and the keyfile in `crypttab` went unused. V (as built: the boot journal); https://man7.org/linux/man-pages/man7/dracut.cmdline.7.html (`rd.auto`)
- **`omit_dracutmodules+=" mdraid "` keeps md out of the initramfs.** The arrays then assemble after root, under their names in `/etc/mdadm.conf`, and their volumes open by keyfile. It works only while root isn't on md. `dracut --force --regenerate-all` rebuilds every kernel's initramfs; the rescue image keeps its modules. V (as built); https://man7.org/linux/man-pages/man5/dracut.conf.5.html (`omit_dracutmodules`)
- **One typed passphrase opens every volume that shares it:** systemd-cryptsetup caches it in the kernel keyring for 2.5 minutes (`password-cache=`, default `yes`), and the next volume opened with it without asking. V: https://www.freedesktop.org/software/systemd/man/257/crypttab.html (`password-cache=`); the reuse across volumes as built (the boot journal).
- **systemd names each `crypttab` volume's unit `systemd-cryptsetup@<name>.service`, with each `-` of the name escaped as `\x2d`:** `luks-324736c9-…` becomes `systemd-cryptsetup@luks\x2d324736c9\x2d….service`. An `After=` must use the escaped form, with one backslash: `systemd-escape --template=systemd-cryptsetup@.service <name>` prints it. A name with two backslashes is a unit systemd reports as `not-found`, and the ordering silently does nothing. V (as built: `systemctl list-units --all 'systemd-cryptsetup@*'`).
- **`nofail` in `crypttab` drops the volume's ordering before `cryptsetup.target`,** so services that need it order themselves after its unit. V: https://www.freedesktop.org/software/systemd/man/257/crypttab.html (`nofail`)
