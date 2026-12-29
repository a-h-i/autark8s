# The initramfs

What the Linux kernel accepts as an initramfs, and where the other notes cover what runs inside one. The kernel facts were read on 2026-12-05 in the kernel's documentation (the page for 7.4.0-rc5) and its source on `master`; the `L` facts were tried that day in QEMU with KVM, with Debian 13's kernel 6.12 and its initramfs built as `tests/host-vm/standin-debian` builds it.

## The buffer the kernel unpacks

- **An initramfs is a sequence of cpio archives,** each compressed or not, in any mix: `initramfs := ("\0" | cpio_archive | cpio_compressed_archive)*`. "The initramfs buffer contains a collection of compressed and/or uncompressed cpio archives (in the “newc” or “crc” formats)". V: https://www.kernel.org/doc/html/latest/driver-api/early-userspace/buffer-format.html
  - So files can be added to an existing initramfs by appending another archive. A later file replaces an earlier one at the same path. L: a `root/.ssh/authorized_keys` appended to Debian's initramfs is the one the booted system has.
- **Zero bytes may sit between archives:** "arbitrary amounts zero bytes (for padding) can be added between members". V: same page.
- **The format is `newc` or `crc`,** with the magic `070701` or `070702`. V: same page. `cpio -H newc` writes it.
- **Inside an archive every header and every file's data starts on a 4-byte boundary:** `cpio_file := ALGN(4) + cpio_header + filename + "\0" + ALGN(4) + data`. V: same page.

## An uncompressed archive must start at an offset divisible by four

- **The kernel takes the next bytes as an uncompressed archive only when they start with `0` at an aligned offset:** `if (*buf == '0' && !(this_header & 3))`. Anything else goes to the decompressor, which looks for a compression format's magic. V (code): `unpack_to_rootfs` in https://github.com/torvalds/linux/blob/master/init/initramfs.c
  - `this_header` is the offset so far. After a compressed archive it becomes the offset just past that archive: `this_header = saved_offset + my_inptr`. Each skipped zero byte adds one. V (code): same function.
- **So an uncompressed archive appended to a compressed one is read only if the compressed one's length is a multiple of four.** gzip gives no such length. When it is not, the kernel logs `Initramfs unpacking failed: invalid magic at start of compressed archive`, the appended files are missing, and the boot goes on with the first archive alone. L: one zero byte between Debian's gzip initramfs (83,998,400 bytes) and an uncompressed archive gave that message and no appended file; without the byte the file was there.
  - It shows only in the kernel's log. A system that then lacks an SSH key answers `Permission denied (publickey,password)`. V: observed in a GitHub Actions run of `tests/host-vm/install uefi-mirror`, 2026-12-05.
- **A compressed archive is read at any offset.** L: the same archive through `gzip`, appended after that one zero byte, was unpacked.
- **Zero bytes up to the next multiple of four also work,** by the two rules above. I. The install role pads this way before it appends the kickstart (`ansible/roles/install/files/prepare-jump.sh`).
- **AlmaLinux 10.3's installer initramfs is xz, and its length is a multiple of four** (81,697,104 bytes). L: `stat`, `xxd` on `images/pxeboot/initrd.img`. Whether the xz format guarantees that for every stream was not checked in its specification.

## Where the other notes cover an initramfs

| Topic                                                                                                            | Note                                                        |
| ---------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------- |
| A kickstart carried inside the installer's initramfs, and starting it with kexec                                 | [host-install.md](host-install.md#booting-the-installer)    |
| An SSH server in the installed system's initramfs (dracut-sshd): a locked root account, when its keys are copied | [host-install.md](host-install.md)                          |
| Unlocking LUKS over SSH from the initramfs, and its network from the kernel's parameters                         | [hetzner.md](hetzner.md)                                    |
| What dracut puts in: `hostonly`, `mdraid`, `rd.auto`                                                             | [host-storage.md](host-storage.md)                          |
| `rd.md.uuid`, the copy of `/etc/mdadm.conf`, and how long dracut waits for a degraded array                      | [md-and-the-boot.md](../mirrored-drives/md-and-the-boot.md) |
| NetworkManager keeping the initramfs's connection after boot                                                     | [hetzner.md](hetzner.md)                                    |
