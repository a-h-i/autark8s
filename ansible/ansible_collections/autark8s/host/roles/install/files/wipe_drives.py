# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Erases drives, each by itself, and writes how far each one is to STATUS.

Runs in AlmaLinux's installer, which has Python's standard library and neither blkdiscard nor fallocate.
"""

import concurrent.futures
import fcntl
import json
import os
import struct
import subprocess
import threading

BY_ID = "/dev/disk/by-id/"
STATUS = "/run/autark8s-wipe.json"
# linux/fs.h
BLKDISCARD = 0x1277
BLKZEROOUT = 0x127F
PIECE = 1 << 30
EDGE = 1 << 24
SAMPLE = 1 << 16


class Status:
    """What the workstation reads while the drives are erased; every change replaces the file."""

    def __init__(self, ids):
        self.lock = threading.Lock()
        drives = {did: {"state": "waiting"} for did in ids}
        self.state = {"ended": False, "problems": [], "luks": [], "drives": drives}
        self._change(lambda: None)

    def drive(self, did, state, **more):
        self._change(lambda: self.state["drives"].update({did: {"state": state, **more}}))

    def problem(self, text):
        self._change(lambda: self.state["problems"].append(text))

    def key(self, volume):
        self._change(lambda: self.state["luks"].append(volume))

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


def release_drives(status):
    """Erases the key of every LUKS volume, then takes down what holds the drives: volume groups and arrays."""
    call("udevadm", "settle")
    # An array that lacks a member, or a volume group on one, can hide a LUKS volume until it is started.
    call("mdadm", "--incremental", "--run", "--scan")
    call("vgchange", "-ay")
    call("udevadm", "settle")
    listed = call("lsblk", "-nlpo", "NAME,FSTYPE")
    if listed.returncode != 0:
        status.problem(f"the LUKS volumes could not be listed: {listed.stderr.strip()}")
    rows = [line.split() for line in listed.stdout.splitlines()]
    for volume in dict.fromkeys(row[0] for row in rows if row[1:] == ["crypto_LUKS"]):
        erased = call("cryptsetup", "erase", "--batch-mode", volume)
        if erased.returncode == 0:
            status.key(volume)
        else:
            status.problem(f"the LUKS key on {volume} was not erased: {erased.stderr.strip()}")
    # A drive one of these leaves in use can't be opened for its erase, and fails there.
    call("vgchange", "-an")
    call("mdadm", "--stop", "--scan")
    call("udevadm", "settle")


def open_drive(did):
    """Opens a drive by its by-id name; refuses one that isn't a whole disk, or that anything still uses."""
    device = os.path.realpath(BY_ID + did)
    if not os.path.exists(BY_ID + did):
        raise OSError("it isn't on the server")
    if call("lsblk", "-dno", "TYPE", device).stdout.strip() != "disk":
        raise OSError(f"it is {device}, not a whole disk")
    return os.open(device, os.O_RDWR | os.O_EXCL)


def each_piece(fd, size, request, progress):
    """Has the kernel discard, or fill with zeros, the whole drive, a piece at a time from its start."""
    for start in range(0, size, PIECE):
        progress(done=start, size=size)
        fcntl.ioctl(fd, request, struct.pack("QQ", start, min(PIECE, size - start)))
    os.fsync(fd)


def reads_empty(fd, size):
    """Says whether the drive's first and last 16 MiB, and a sample of every 16 MiB between, hold only zeros."""
    reads = [(0, EDGE), (max(size - EDGE, 0), EDGE)] + [(at, SAMPLE) for at in range(EDGE, size, EDGE)]
    return not any(any(os.pread(fd, length, at)) for at, length in reads)


def discard(fd, size, progress):
    """Discards the drive, and says whether it did: a drive can refuse, or take the request and keep its data."""
    try:
        each_piece(fd, size, BLKDISCARD, progress)
    except OSError:
        return False
    return reads_empty(fd, size)


def erase(did, status):
    """Erases one drive and records how, or why it failed; never raises, so the other drives go on."""
    try:
        fd = open_drive(did)
        try:
            size = os.lseek(fd, 0, os.SEEK_END)
            if discard(fd, size, lambda **at: status.drive(did, "discarding", **at)):
                status.drive(did, "discarded")
                return
            each_piece(fd, size, BLKZEROOUT, lambda **at: status.drive(did, "overwriting", **at))
            if not reads_empty(fd, size):
                raise OSError("it still holds data after it was overwritten")
            status.drive(did, "overwritten")
        finally:
            os.close(fd)
    except Exception as error:
        status.drive(did, "failed", error=str(error))


def main(ids):
    status = Status(ids)
    try:
        release_drives(status)
        with concurrent.futures.ThreadPoolExecutor(len(ids)) as pool:
            list(pool.map(lambda did: erase(did, status), ids))
    except Exception as error:
        status.problem(f"the wipe stopped: {error}")
    status.end()
