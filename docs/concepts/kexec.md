# kexec: how the install starts its installer

`kexec` lets a running Linux load another kernel and jump straight into it, without a reboot through the firmware. The install uses it to start AlmaLinux's installer from whatever Linux the server runs, so it needs no USB stick, virtual media, network boot or provider image. `autark8s host wipe` makes the same jump, with a kickstart that erases the drives and installs nothing.

## What happens

1. The workstation reads the tree's `.treeinfo` (`install_tree`) and takes the sha256 of the installer's kernel and initramfs from it. A tree it cannot read stops the run, the dry run too.
2. The workstation makes the installer's SSH host key and the kickstart, the installer's instructions written from the host file, in memory. It packs the kickstart, with the key's private half, into a cpio archive. The archive also holds a hook that runs after the installer's own and removes the rules by which the installer reads a driver disk from any drive labelled `OEMDRV`: whoever wrote to a drive of the server can set that label. A rule it cannot remove stops the installer, which powers the server off before anything is erased.
3. One ssh call sends the archive on standard input to a folder in the server's memory (`/run/autark8s-install`) and runs a script there. The script downloads the kernel and the initramfs from the tree, checks them against the workstation's sums, appends the archive to the initramfs, and writes the call that jumps.
4. The play runs that call, `kexec -f -i`: it loads the installer and jumps into it at once, with no shutdown. The play then waits to see which system answers. The running system stops as if the power had gone, and the installer starts with the server's address.
5. The installer erases the drives and installs the host — or, for `host wipe`, overwrites every drive and waits for the play to power it off. Nothing was erased before the jump.

Nothing stays loaded in the running system: before the jump the kickstart is only in the folder, and a jump that did not run leaves only the folder to remove.

## What it needs

- A kernel that allows kexec: some hardened systems switch it off (`kernel.kexec_load_disabled`), and the install refuses them. Start from a [rescue system](rescue-system.md) instead.
- `kexec`, `curl` and `sha256sum` on the running system. The install adds their packages where the system has `apt-get` or `dnf`, and the dry run names them. The key and the archive are made on the workstation, so neither `ssh-keygen` nor `cpio` is needed.
- A workstation that reaches `install_tree`: it reads the checksums there.

## How the install knows it jumped

The exit code of the jump says nothing: a jump that works ends the connection, and so does a refused one. The install decides from which system answers afterwards. Each probe runs on its own ssh connection, never one shared through the operator's ssh configuration.

- **The installer answers with a key made for this run.** The install holds that key before the jump, and it connects to nothing else with it.
- **The old system answers with the same boot and the folder still holds the jump.** The jump did not run. The install fires it again, a few times, and only after the old system has answered so in two rounds in a row.
- **The old system answers with the same boot and no folder, or the tries are used up.** The server did not jump. The install removes the folder with the kickstart from the server's memory, and counts it done only when the folder is gone.
- **The old system answers with another boot.** The server restarted, and its memory is gone.
- **The installer answers with this run's key and refuses the login.** The install may be running. The play stops and sends nothing more.
- **Another key, or nothing, until the wait ends.** The play cannot tell whether the server jumped, and says so. For another key it shows the fingerprint ssh printed.

The install never reboots the server to clean up: a reboot can land on a drive with nothing to boot. It sends nothing to a system whose key it does not hold.

The key and the kickstart (and, for an install, the passphrase) are made in memory and sent on standard input: no file on the workstation holds them.

Two limits:

- **A compromised old system.** It still receives the installer's private key (and, for an install, the passphrase), and it runs `kexec`. The keys tell systems apart; they do not make the old system trustworthy.
- **A dishonest mirror.** The checksum shows the server got the files the mirror publishes, and the workstation read the sums from the same mirror.

## Where to go next

- [install-a-host.md](../procedures/install-a-host.md): the install's steps.
- [host-install.md](../troubleshooting/host-install.md): an install that stops.
