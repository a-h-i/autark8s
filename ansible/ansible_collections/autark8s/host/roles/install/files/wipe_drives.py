# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Writes zeros over every disk of the server, each by itself, and writes how far each one is to STATUS.

Runs in AlmaLinux's installer, which has Python's standard library.
"""

import concurrent.futures
import glob
import json
import os
import subprocess
import threading

BY_ID = "/dev/disk/by-id/"
STATUS = "/run/autark8s-wipe.json"
PIECE = 1 << 30
ZEROS = memoryview(bytes(1 << 24))


class Status:
    """What the workstation reads while the disks are overwritten; every change replaces the file."""

    def __init__(self):
        self.lock = threading.Lock()
        self.state = {"ended": False, "problems": [], "drives": {}}
        self._change(lambda: None)

    def drive(self, device, **changes):
        self._change(lambda: self.state["drives"].setdefault(device, {}).update(changes))

    def problem(self, text):
        self._change(lambda: self.state["problems"].append(text))

    def end(self):
        self._change(lambda: self.state.update(ended=True))

    def _change(self, change):
        with self.lock:
            change()
            with open(STATUS + ".new", "w") as f:
                json.dump(self.state, f)
            os.replace(STATUS + ".new", STATUS)


def call(*argv):
    return subprocess.run(argv, capture_output=True, text=True, check=False)


def release_disks():
    """Takes down what holds the disks: a disk that is still in use can't be opened, and fails there."""
    call("udevadm", "settle")
    call("vgchange", "-an")
    call("mdadm", "--stop", "--scan")
    call("udevadm", "settle")


def list_disks():
    """Returns every whole disk as {device: its by-id names}; zram is memory."""
    listed = call("lsblk", "-dnpo", "NAME,TYPE")
    rows = [line.split() for line in listed.stdout.splitlines()]
    disks = {row[0]: [] for row in rows if row[1:] == ["disk"] and not row[0].startswith("/dev/zram")}
    if listed.returncode != 0 or not disks:
        raise OSError(f"the installer lists no disk: {listed.stderr.strip() or 'lsblk names none'}")
    for link in sorted(glob.glob(BY_ID + "*")):
        if os.path.realpath(link) in disks:
            disks[os.path.realpath(link)].append(os.path.basename(link))
    return disks


def write_zeros(fd, length):
    while length:
        length -= os.write(fd, ZEROS[:length])


def overwrite(device, status):
    """Overwrites one disk from start to end; records why it failed and never raises, so the others go on."""
    try:
        fd = os.open(device, os.O_WRONLY | os.O_EXCL)
        try:
            size = os.lseek(fd, 0, os.SEEK_END)
            if size == 0:
                raise OSError("it shows a size of 0")
            os.lseek(fd, 0, os.SEEK_SET)
            for start in range(0, size, PIECE):
                status.drive(device, state="overwriting", done=start, size=size)
                write_zeros(fd, min(PIECE, size - start))
                os.fsync(fd)
        finally:
            os.close(fd)
        status.drive(device, state="overwritten")
    except Exception as error:
        status.drive(device, state="failed", error=str(error))


def main():
    status = Status()
    try:
        release_disks()
        disks = list_disks()
        for device, ids in disks.items():
            status.drive(device, state="waiting", ids=ids)
        with concurrent.futures.ThreadPoolExecutor(len(disks)) as pool:
            list(pool.map(lambda device: overwrite(device, status), disks))
    except Exception as error:
        status.problem(f"the wipe stopped: {error}")
    status.end()
