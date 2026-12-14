# The install's jump, decided by evidence: plan

A plan, not a description of the repo: nothing here is built yet. Tracks #466.

**Goal:** the install learns whether the server jumped into the installer from which system answers afterwards. A jump that never ran is tried again, a server that stayed as it was has the kickstart removed, and the play says "cannot tell" only when nothing identifies the system.

**State:** decided (below). The iterations: [iterations.md](iterations.md).

## The problem

- **A jump and a refused connection give the same signal.** `kexec -e` runs inside the SSH session (`roles/install/tasks/jump.yml:74-83`), so a jump that works ends the session with exit code 255. ssh gives 255 for a refused connection too.
- **Both checks are negative.** The play takes a 255 and one failed `true` on the old system as a jump (`jump.yml:85-95`). A rate limit produces both.
- **The decision is made once, in an instant.** Whether the server jumped becomes knowable over the following seconds or minutes.
- **It is the last moment the play can clean up.** After it, the play trusts only the installer's key (`jump.yml:114-127`), so it cannot go back and remove the kickstart, which holds the host's LUKS passphrase.
- **The wait that follows sees the answer and discards it.** It tries every 5 seconds for `install_installer_wait` (`roles/install/tasks/wait.yml`), and the old system answering with its own key counts as "no answer yet".
- **The preparation leans on the server and on its output.** `prepare-jump.sh` makes the installer's host key on the server, the play reads its public half from the script's last line, and the checksums come from the same download as the files they check.

## The flow

1. **On the workstation:** the installer's key pair and the kickstart archive are made in memory. `.treeinfo` is fetched, and the kernel's and the initrd's checksums are taken from it.
2. **On the server, in one connection:** the archive and the checksums arrive on standard input. The server downloads the kernel and the initrd, checks them, appends the archive, and loads the installer with `kexec -l`.
3. **The jump:** the play reads the old system's boot ID (`/proc/sys/kernel/random/boot_id`), then runs `kexec -e`. That command's exit code decides nothing.
4. **The wait:** the play tries a connection every few seconds and classifies what answers.

| What answers                                                                                                   | Meaning                                                | The play                                                                                          |
| -------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------ | ------------------------------------------------------------------------------------------------- |
| The installer's key                                                                                            | It jumped                                              | Goes on to follow the install                                                                     |
| The old key, the same boot ID, the installer still loaded (`/sys/kernel/kexec_loaded`), in two rounds in a row | Nothing ran                                            | Runs the jump again, a few times                                                                  |
| The old key, the same boot ID, the tries used up or an error from `kexec`, in two rounds in a row              | It did not jump                                        | Runs `kexec -u; rm -rf /run/autark8s-install` on that connection, stops, and says it did not jump |
| The old key, another boot ID                                                                                   | The server restarted; its memory is gone               | Stops and says so                                                                                 |
| The installer's key, and the login is refused                                                                  | The installer is up and may be installing              | Stops, sends nothing more, and says the install may be running and erases the drives              |
| Any other key                                                                                                  | An unknown system, or the installer before it has ours | Sends nothing and keeps waiting; says which key answered when the wait runs out                   |
| Nothing, until the wait runs out                                                                               | Unknown                                                | Stops and says it cannot tell                                                                     |

## Decided

- **Positive evidence decides the jump.** The reboot after the install already works this way: the play pins the new system's key, lets the installer reboot, and waits for that key (`roles/install/tasks/follow.yml`, `prove.yml`).
- **One action plugin of the collection owns the jump:** it runs on the workstation, reads the boot ID, runs the jump, waits, tries again, cleans up, and returns the verdict as a field of its result. The separate wait for the installer's SSH server goes.
- **The logic lives in the collection, in Python,** beside the planners that are already filter plugins (`plugins/filter/install_guard.py`, `storage_plan.py`). The collection calls the `autark8s` command only for a verb an adopter also types and the CLI owns, as `playbooks/reboot.yml` calls `autark8s host unlock`. Logic only a play uses stays in the collection, so the install needs no `autark8s` on `PATH`.
- **Only the installer's key is made on the workstation.** The installed host's own key is still made on the host and read from the installer.
- **The cleanup is never a reboot.** A reboot can land on a disk with nothing to boot, is an outage on a system that was running, and on a system that uses kexec to reboot would start the install.
- **A system whose key the run does not hold is sent nothing.**
- **The server still downloads the kernel and the initrd.** They are public and large, and the installer needs the tree from the server anyway.
- **The checksums come from the workstation.**
- **Secrets are made in memory and sent on standard input.** Nothing that holds the passphrase or the installer's private key is written to a file on the workstation.

## Not in this plan

- **Checksums pinned in a release, or an installer image autark8s publishes.** Both belong with the work that makes outside services optional, which needs a copy of the tree.
- **An install with no installer,** from a disk image written by the rescue system, and AlmaLinux's image mode. A Secure Boot requirement would reopen them: lockdown refuses `kexec -l`.

## What the flow does not protect against

- **A compromised old system.** It still receives the installer's private key and the passphrase, and it runs `kexec`. The keys tell systems apart; they do not make the old system trustworthy.
- **A dishonest mirror.** The checksum shows the server got the files the mirror publishes.

## Open questions

- **How many tries, and how long between rounds.** The plan starts with three tries and the 5 seconds `wait.yml` uses.
- **Whether the installer answers with a key of its own before the kickstart installs the run's key.** The table is safe either way.
- **Whether a server that restarted into its old system deserves one more try.**
- **Whether the workstation can make an OpenSSH ed25519 key pair in memory** with what Ansible already depends on.
