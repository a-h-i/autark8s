# kexec: how the install starts its installer

`kexec` lets a running Linux load another kernel and jump straight into it, without a reboot through the firmware. The install uses it to start AlmaLinux's installer from whatever Linux the server runs, so it needs no USB stick, virtual media, network boot or provider image.

## What happens

1. The install connects to the running system over SSH.
2. It downloads the installer's kernel and its initramfs from the AlmaLinux tree (`install_tree`), and checks them against the checksums the tree publishes.
3. It packs the kickstart, the installer's instructions written from the host file, into that initramfs.
4. It loads both with `kexec -l`, then jumps with `kexec -e`, and waits to see which system answers. The running system stops at once, as if the power had gone, and the installer starts with the server's address.
5. The installer erases the drives and installs the host. Nothing was erased before the jump.

## What it needs

- A kernel that allows kexec: some hardened systems switch it off (`kernel.kexec_load_disabled`), and the install refuses them. Start from a [rescue system](rescue-system.md) instead.
- `kexec` and a few other tools on the running system. The install adds their packages where the system has `apt-get` or `dnf`, and the dry run names them.

## How the install knows it jumped

The exit code of `kexec -e` says nothing: a jump that works ends the connection, and so does a refused one. The install decides from which system answers afterwards. Each probe runs on its own ssh connection, never one shared through the operator's ssh configuration.

- **The installer answers with a key made for this run.** The install holds that key before the jump, and it connects to nothing else with it.
- **The old system answers with the same boot and the installer still loaded.** The jump did not run. The install fires it again, a few times, and only after the old system has answered so in two rounds in a row.
- **The old system answers with the same boot and nothing loaded, or the tries are used up.** The server did not jump. The install removes the kickstart from its memory and unloads the installer, and counts it done only when the old system reports nothing loaded.
- **The old system answers with another boot.** The server restarted, and its memory is gone.
- **The installer answers with this run's key and refuses the login.** The install may be running. The play stops and sends nothing more.
- **Another key, or nothing, until the wait ends.** The play cannot tell whether the server jumped, and says so. For another key it shows the fingerprint ssh printed.

The install never reboots the server to clean up.

Two limits:

- **A compromised old system.** It still receives the installer's private key and the passphrase, and it runs `kexec`. The keys tell systems apart; they do not make the old system trustworthy.
- **A dishonest mirror.** The checksum shows the server got the files the mirror publishes.

## Where to go next

- [install-a-host.md](../procedures/install-a-host.md): the install's steps.
- [host-install.md](../troubleshooting/host-install.md): an install that stops.
