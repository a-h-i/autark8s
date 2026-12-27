# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Answers a host's initramfs passphrase prompt over SSH; run by autark8s-unlock."""

import os
import pty
import select
import subprocess
import sys
import time

PROMPT_WAIT = 30
QUIET = 0.5
AFTER_WAIT = 60
SETTLE = float(os.environ.get("AUTARK8S_UNLOCK_SETTLE", "8"))
# How long an initramfs that answers SSH may take to ask: with a mirror's drive gone, dracut waits 120 seconds for it.
ASK_WAIT = float(os.environ.get("AUTARK8S_UNLOCK_ASK_WAIT", "240"))
# ssh takes the first value it is given for an option, so these hold whatever follows them.
CHECKED = ["-o", "StrictHostKeyChecking=yes", "-o", "BatchMode=yes"]
PENDING = 'test -e /etc/initrd-release && grep -h "^Message=" /run/systemd/ask-password/ask.* 2>/dev/null'
INITRAMFS = "test -e /etc/initrd-release"


def read_until(fd, done, timeout):
    """Reads the terminal until done(seen) holds, EOF, or the timeout; returns (seen, eof)."""
    seen = b""
    while not done(seen):
        ready, _, _ = select.select([fd], [], [], timeout)
        if not ready:
            return seen, False
        try:
            chunk = os.read(fd, 4096)
        except OSError:
            return seen, True
        if not chunk:
            return seen, True
        seen += chunk
    return seen, False


def drain_quiet(fd):
    """Reads until the terminal has been quiet for QUIET seconds; returns what arrived."""
    seen, _ = read_until(fd, lambda _: False, QUIET)
    return seen


def in_initramfs(address, options):
    """Whether the host answers from its initramfs."""
    check = subprocess.run(
        ["ssh"] + CHECKED + ["-o", "ConnectTimeout=5"] + options + ["root@" + address, INITRAMFS],
        capture_output=True,
        check=False,
    )
    return check.returncode == 0


def main(address, vars_file, options):
    decrypt = subprocess.run(
        ["sops", "-d", "--extract", '["luks_passphrase"]', vars_file], capture_output=True, check=False
    )
    if decrypt.returncode != 0 or not decrypt.stdout.strip():
        sys.exit(f"cannot decrypt luks_passphrase from {vars_file}")
    passphrase = decrypt.stdout.rstrip(b"\n")

    deadline = time.monotonic() + ASK_WAIT
    waiting = False
    while True:
        pid, fd = pty.fork()
        if pid == 0:
            os.execvp(
                "ssh",
                ["ssh", "-tt"]
                + CHECKED
                + ["-o", "ConnectTimeout=10"]
                + options
                + ["root@" + address, "systemd-tty-ask-password-agent", "--query"],
            )

        seen, eof = read_until(fd, lambda s: b"passphrase" in s.lower(), PROMPT_WAIT)
        if b"passphrase" in seen.lower():
            break
        if not eof:
            os.kill(pid, 15)
        _, status = os.waitpid(pid, 0)
        os.close(fd)
        answered = eof and os.waitstatus_to_exitcode(status) == 0
        if answered and time.monotonic() < deadline and in_initramfs(address, options):
            if not waiting:
                waiting = True
                print(
                    f"{address} does not ask for its passphrase yet: waiting up to {ASK_WAIT / 60:.0f} minutes. "
                    "With a drive of its mirror gone, it asks after about two.",
                    file=sys.stderr,
                )
            time.sleep(2)
            continue
        sys.stderr.write(seen.decode(errors="replace"))
        sys.exit(f"{address} asked for no passphrase: nothing was sent")
    drain_quiet(fd)

    os.write(fd, passphrase + b"\r")
    after, eof = read_until(fd, lambda s: b"passphrase" in s.lower(), AFTER_WAIT)
    if not eof:
        os.kill(pid, 15)
        os.waitpid(pid, 0)
        if b"passphrase" in after.lower():
            sys.exit(f"{address} asked again: the passphrase was not accepted")
        sys.exit(f"{address} did not finish within {AFTER_WAIT} s of the passphrase")
    _, status = os.waitpid(pid, 0)
    code = os.waitstatus_to_exitcode(status)
    if code != 0:
        sys.exit(f"ssh to {address} ended with exit code {code} after the passphrase")
    time.sleep(SETTLE)
    pending = subprocess.run(
        ["ssh"] + CHECKED + ["-o", "ConnectTimeout=5"] + options + ["root@" + address, PENDING],
        capture_output=True,
        check=False,
    )
    asking = [
        line[len("Message=") :]
        for line in pending.stdout.decode(errors="replace").splitlines()
        if line.startswith("Message=")
    ]
    if pending.returncode == 0 and asking:
        sys.exit(
            f"{address} is still asking, so the passphrase opened nothing, or another volume asks first:\n  {'\n  '.join(asking)}"
        )
    print(f"{address}: passphrase accepted")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2], sys.argv[3:])
