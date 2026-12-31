#!/usr/bin/python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Writes the parts of the BIOS boot loader that autark8s-boot-loaders-check says are old or missing, one drive at a time.

It then checks again, and exits 1 naming each part, of UEFI too, that is still not current.
"""

import json
import subprocess
import sys

CHECK = "/usr/local/libexec/autark8s-boot-loaders-check"


def check():
    return json.loads(subprocess.run([CHECK], capture_output=True, text=True, check=True).stdout)


def grub_install(*argv):
    """Runs grub2-install, whose own words go to the journal; it puts /boot back as it was when it fails."""
    return subprocess.run(["grub2-install", "--target=i386-pc", *argv], check=False).returncode == 0


def repair(parts):
    written_by_grub = ("bios-files", "bios-boot-code", "bios-core-image")
    to_write = [part for part in parts if part["part"] in written_by_grub and part["state"] in ("old", "missing")]
    devices = {part["device"]: part["drive"] for part in parts if "device" in part}
    files_are_old = any(part["part"] == "bios-files" for part in to_write)
    if files_are_old and any(grub_install("--no-bootsector", device) for device in devices):
        print("wrote GRUB's files for BIOS in /boot", flush=True)
    for device in dict.fromkeys(part["device"] for part in to_write if "device" in part):
        if grub_install(device):
            subprocess.run(["sync", device], check=False)
            print(f"wrote the BIOS boot loader on {devices[device]}", flush=True)


def describe(part):
    details = [part.get("drive"), ", ".join(part.get("files", [])), part.get("reason")]
    return ": ".join([f"{part['part']} is {part['state']}", *filter(None, details)])


def main():
    found = check()
    if not found["healthy"]:
        repair(found["parts"])
        found = check()
    for part in found["parts"]:
        if part["state"] != "current":
            print(f"still not healthy: {describe(part)}", file=sys.stderr)
    return 0 if found["healthy"] else 1


if __name__ == "__main__":
    sys.exit(main())
