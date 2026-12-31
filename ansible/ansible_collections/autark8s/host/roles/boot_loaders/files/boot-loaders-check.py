#!/usr/bin/python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Compares the boot loaders of BIOS and UEFI with the installed packages, and prints what it finds as JSON. Changes nothing.

Each part has a state: current, old, missing or unreadable. The host is healthy when every part is current.
The system drives are the ones under /boot. both_loaders says whether one of them has the BIOS boot partition where
autark8s's install puts it, before the first megabyte; it is null when that can't be told.
"""

import glob
import hashlib
import json
import os
import subprocess
import tempfile

BY_ID = "/dev/disk/by-id/"
BOOT = "/boot"
EFI = "/boot/efi/"
# i386-pc is GRUB's name for BIOS.
PACKAGE = "/usr/lib/grub/i386-pc"
INSTALLED = "/boot/grub2/i386-pc"
BIOS_BOOT = "21686148-6449-6e6f-744e-656564454649"
# The bytes that grub2-install fills in. Boot code: the disk's parameters, where the core image starts, the drive, and the partition table.
BOOT_CODE_FILLED = [(3, 90), (92, 101), (102, 104), (440, 512)]
FAILURES = (OSError, ValueError, IndexError, subprocess.CalledProcessError)
# Core image: where the rest of it starts and its number of sectors, which are checked by themselves, and how long its redundancy is.
CORE_FILLED = [(500, 510), (528, 532)]


def call(*argv):
    """What the command prints; raises when it fails."""
    return subprocess.run(argv, capture_output=True, text=True, check=True).stdout


def reason(error):
    """Why a part is unreadable, in the words of the command that failed."""
    return (getattr(error, "stderr", None) or str(error)).strip()


def unreadable(part, error, **where):
    return {"part": part, **where, "state": "unreadable", "reason": reason(error)}


def read(path, size=-1, start=0):
    with open(path, "rb") as file:
        file.seek(start)
        return file.read(size)


def system_drives():
    source = call("findmnt", "-nvo", "SOURCE", "--target", BOOT).strip()
    rows = [line.split() for line in call("lsblk", "-snrpo", "NAME,TYPE", source).splitlines()]
    return sorted({row[0] for row in rows if row[1:] == ["disk"]})


def bios_partition_start(device):
    """The sector, of 512 bytes, at which the drive's BIOS boot partition starts, or None when it has none before the first megabyte."""
    rows = [line.split(" ") for line in call("lsblk", "-nrpo", "NAME,PARTTYPE,START", device).splitlines()]
    kinds = {int(start): kind.lower() for _name, kind, start in rows if start}
    if not any(kinds.values()):
        raise OSError("lsblk gives a type for none of its partitions")
    return next((start for start, kind in kinds.items() if kind == BIOS_BOOT and start < 2048), None)


def drive_id(device):
    """The name the drive has in a host file, or else the kernel's."""
    for link in sorted(glob.glob(BY_ID + "*")):
        name = os.path.basename(link)
        if os.path.realpath(link) == device and not name.startswith(("wwn-", "nvme-eui.", "nvme-nvme.")):
            return name
    return device


def probe(target):
    return call("grub2-probe", "--target", target, os.path.dirname(INSTALLED)).split()


def expected_core():
    """The core image that grub2-install would make of the installed package for this /boot."""
    drive, abstraction = probe("drive")[0], probe("abstraction")
    if not abstraction:
        # On a plain drive the image names only the partition: a device.map can give the drive any name.
        drive = "(," + drive.rsplit(",", 1)[1]
    prefix = drive + call("grub2-mkrelpath", os.path.dirname(INSTALLED)).strip()
    tables = [f"part_{table}" for table in dict.fromkeys(probe("partmap"))]
    modules = [*probe("fs"), *tables, *abstraction, "biosdisk"]
    with tempfile.TemporaryDirectory() as folder:
        image = os.path.join(folder, "core.img")
        call("grub2-mkimage", "-d", PACKAGE, "-p", prefix, "-o", image, "-O", "i386-pc", "-C", "auto", *modules)
        return read(image)


def without(data, filled):
    data = bytearray(data)
    for start, end in filled:
        data[start:end] = bytes(end - start)
    return bytes(data)


def files_state(pairs):
    """The state of files, given as (path, whether it is the package's), and the ones that are not current."""
    states = {}
    for path, is_current in pairs:
        try:
            states[path] = "current" if is_current(path) else "old"
        except FileNotFoundError:
            states[path] = "missing"
        except OSError:
            states[path] = "unreadable"
    found = [state for state in ("unreadable", "missing", "old") if state in states.values()]
    return found[0] if found else "current", sorted(path for path, state in states.items() if state != "current")


def uefi():
    """The files of the packages on the EFI partition, except the ones that are configuration."""
    try:
        listed = call(
            "rpm", "-q", "--qf", "[%{FILENAMES}|%{FILEDIGESTS}|%{FILEFLAGS:fflags}\\n]", "shim-x64", "grub2-efi-x64"
        )
    except FAILURES as error:
        return unreadable("uefi", error)
    rows = [line.split("|") for line in listed.splitlines()]
    digests = {path: digest for path, digest, flags in rows if path.startswith(EFI) and digest and not flags}
    state, files = files_state(
        (path, lambda path, digest=digest: hashlib.sha256(read(path)).hexdigest() == digest)
        for path, digest in digests.items()
    )
    return {"part": "uefi", "state": state if digests else "unreadable", "files": files}


def bios_files():
    """What GRUB loads from /boot, and the boot code that it writes from there."""
    names = [os.path.basename(path) for path in glob.glob(PACKAGE + "/*.mod")] + ["boot.img"]
    state, files = files_state(
        (f"{INSTALLED}/{name}", lambda path, name=name: read(path) == read(f"{PACKAGE}/{name}")) for name in names
    )
    return {"part": "bios-files", "state": state if len(names) > 1 else "unreadable", "files": files}


def boot_code_state(device, start):
    actual = read(device, 512)
    if b"GRUB" not in actual[:440]:
        return "missing"
    if int.from_bytes(actual[92:100], "little") != start:
        return "old"
    same = without(actual, BOOT_CODE_FILLED) == without(read(PACKAGE + "/boot.img"), BOOT_CODE_FILLED)
    return "current" if same else "old"


def core_state(device, start, core):
    # Through the drive, as grub2-install writes it: the partition's own cache could be older.
    actual = read(device, len(core), start * 512)
    if not any(actual):
        return "missing"
    rest, sectors = int.from_bytes(actual[500:508], "little"), int.from_bytes(actual[508:510], "little")
    if rest != start + 1 or (sectors + 1) * 512 < len(core):
        return "old"
    return "current" if without(actual, CORE_FILLED) == without(core, CORE_FILLED) else "old"


def bios_drives(devices):
    """The parts of the BIOS boot loader on each drive, and whether one has the partition for it, or None when that can't be told."""
    parts, starts, unknown = [], {}, not devices
    for device in devices:
        where = {"drive": drive_id(device), "device": device}
        try:
            start = bios_partition_start(device)
        except FAILURES as error:
            unknown = True
            parts.append(unreadable("bios-boot-partition", error, **where))
            continue
        if start is None:
            parts.append({"part": "bios-boot-partition", **where, "state": "missing"})
        else:
            starts[device] = (start, where)
    core = None
    if starts:
        try:
            core = expected_core()
        except FAILURES as error:
            parts.append(unreadable("bios-expected-core-image", error))
    for device, (start, where) in starts.items():
        try:
            states = {"bios-boot-code": boot_code_state(device, start)}
            if core is not None:
                states["bios-core-image"] = core_state(device, start, core)
            parts += [{"part": part, **where, "state": state} for part, state in states.items()]
        except FAILURES as error:
            parts.append(unreadable("bios-boot-loader", error, **where))
    if not starts and unknown:
        return parts, None
    return parts, bool(starts)


def report():
    parts, devices = [uefi(), bios_files()], []
    try:
        devices = system_drives()
        if not devices:
            raise OSError(f"no drive is under {BOOT}")
    except FAILURES as error:
        parts.append(unreadable("drives", error))
    found, both_loaders = bios_drives(devices)
    parts += found
    return {"healthy": all(part["state"] == "current" for part in parts), "both_loaders": both_loaders, "parts": parts}


if __name__ == "__main__":
    print(json.dumps(report(), indent=2))
