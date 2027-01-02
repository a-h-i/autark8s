# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Run ssh on the workstation without waiting for a proxy to close its copies of the pipes."""

import subprocess
import time

SSH_ENDED = 255
POLL = 0.5


def run(argv, *, timeout, stdin=None):
    """Return ssh's exit code, stdout and stderr, treating a timeout as a lost connection."""
    source = subprocess.DEVNULL if stdin is None else subprocess.PIPE
    with subprocess.Popen(argv, stdin=source, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as ssh:
        try:
            out, err = _communicate(ssh, stdin, timeout)
        except subprocess.TimeoutExpired:
            return SSH_ENDED, "", f"ssh did not finish in {timeout} seconds"
        finally:
            if ssh.returncode is None:
                ssh.kill()
        return ssh.returncode, _decode(out), _decode(err)


def _decode(raw):
    return raw.decode(errors="replace").replace("\r\n", "\n").replace("\r", "\n")


def _communicate(ssh, data, timeout):
    deadline = time.monotonic() + timeout
    draining = False
    while True:
        wait = POLL if draining else min(POLL, deadline - time.monotonic())
        try:
            return ssh.communicate(data, timeout=wait)
        except subprocess.TimeoutExpired as seen:
            # communicate resumes the first input and reports all output read so far.
            data = None
            if draining:
                return seen.output or b"", seen.stderr or b""
            if ssh.poll() is not None:
                # Read once more for bytes written between the timeout and poll.
                draining = True
            elif time.monotonic() >= deadline:
                raise
