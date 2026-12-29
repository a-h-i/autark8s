# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""A mirrored host as files: the parts of /sys, /proc, /dev and /etc that the replace_drive module reads, and a stand-in mdadm that changes them.

`replace_drive_host.py <folder>` makes the host in that folder, and its tools in <folder>/bin.
"""

import json
import os
import shutil
import stat
import sys

GOOD, OLD, NEW = "virtio-VMSYS0001", "virtio-VMSYS0002", "virtio-VMNEW0001"
BIOS_BOOT = "21686148-6449-6e6f-744e-656564454649"
RAID = "a19d880f-05fc-4d3b-a006-743f0f84911e"
GIB = 2097152
# Each array, the number of its partition on both drives, and what sits on it.
ARRAYS = {"md125": (4, "dm-2"), "md126": (2, None), "md127": (3, "dm-0")}


def member_uuid(number):
    """Returns the UUID of the array on the partitions of that number, as udev has it for a member."""
    return f"0000000{number}-0000-0000-0000-000000000000"


def group_uuid(name):
    """Returns the UUID of a volume's or a group's volume group."""
    return f"{name.split('-', maxsplit=1)[0]:0>32}"


MDADM = r"""#!/usr/bin/env python3
# Takes a member out as mdadm does. It records each call, with the drive behind the member at that moment.
import json, os, shutil, sys
root = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
array, asked = os.path.basename(sys.argv[1]), sys.argv[2:]
folder = f"{root}/sys/block/{array}/md"
def disk_of(part):
    for disk in os.listdir(f"{root}/sys/block"):
        if os.path.exists(f"{root}/sys/block/{disk}/{part}/partition"):
            return disk
    return "gone"
out = []
for flag, name in zip(asked[::2], asked[1::2]):
    for entry in sorted(os.listdir(folder)):
        part = entry.removeprefix("dev-")
        gone = entry.startswith("dev-") and not os.path.exists(f"{folder}/{entry}/block")
        if entry.startswith("dev-") and (part == os.path.basename(name) or (name == "detached" and gone)):
            out.append((flag, entry, part))
with open(f"{root}/calls", "a") as calls:
    print("mdadm", " ".join(sys.argv[1:]), "->", ",".join(sorted({disk_of(part) for _, _, part in out})) or "nothing", file=calls)
mode = open(f"{root}/mdadm-mode").read().strip() if os.path.exists(f"{root}/mdadm-mode") else ""
for flag, entry, part in out:
    if flag == "--fail":
        open(f"{folder}/{entry}/state", "w").write("faulty\n")
    elif mode == "hangs":
        import time; time.sleep(8)
    elif mode == "busy" or (mode == "busy once" and not os.path.exists(f"{root}/was-busy")):
        open(f"{root}/was-busy", "w").close()
        sys.exit(f"mdadm: hot remove failed for /dev/{part}: Device or resource busy")
    else:
        shutil.rmtree(f"{folder}/{entry}")
        open(f"{folder}/degraded", "w").write("1\n")
        print(f"mdadm: hot removed /dev/{part} from /dev/{array}", file=sys.stderr)
"""

UDEVADM = r"""#!/bin/sh
# Every reading of the host asks udev first. Before reading number <n> it runs <folder>/before-<n>, which can change the host.
root=$(dirname "$(dirname "$(readlink -f "$0")")")
n=$(($(cat "$root/readings" 2>/dev/null || echo 0) + 1))
echo "$n" >"$root/readings"
[ ! -e "$root/before-$n" ] || (cd "$root" && sh "$root/before-$n")
cat "$root/udev-db"
"""


DMSETUP = r"""#!/bin/sh
# dmsetup info -c: the kernel name of each mapping, and how often it is open.
cat "$(dirname "$0")/../dmsetup-out"
"""

PVS = r"""#!/bin/sh
root=$(dirname "$0")/..
cat "$root/pvs-out"
[ ! -e "$root/pvs-fails" ] || { echo "WARNING: device error" >&2; exit 5; }
"""


# wipefs --json lists <folder>/signatures/<device>, a kind on each line, and prints nothing for a device without one.
WIPEFS = r"""#!/bin/sh
root=$(dirname "$0")/..
[ "$1" = --json ] || { echo "wipefs $*" >>"$root/calls"; exit 1; }
file=$root/signatures/$(basename "$2")
[ ! -s "$file" ] || sed '1s/^/{"signatures": [/; s/[a-zA-Z0-9_]*$/{"type": "&"}/; $!s/$/,/; $s/$/]}/' "$file"
"""


def write(root, path, text):
    path = os.path.join(root, path)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as file:
        file.write(f"{text}\n" if text else "")


class FakeHost:
    """A BIOS host whose system is on two drives: a BIOS boot partition, /boot, the root and the volume group vms on each."""

    def __init__(self, root):
        self.root = str(root)
        self.udev = {}
        write(self.root, "proc/self/mountinfo", "")
        for folder in ("etc", "run", "sys/firmware", "dev/disk/by-id", "bin"):
            os.makedirs(os.path.join(self.root, folder), exist_ok=True)
        self.drive("vda", GOOD, 9)
        self.drive("vdb", OLD, 10)
        for array, (number, holder) in ARRAYS.items():
            self.udev[array] = {"MD_UUID": f"0000000{number}:00000000:00000000:00000000"}
            self.array(array, [f"vda{number}", f"vdb{number}"], holder)
        for name, mapping, holder in (
            ("dm-0", "luks-root", "dm-1"),
            ("dm-1", "system-root", None),
            ("dm-2", "luks-vms", "dm-3"),
            ("dm-3", "vms-known", None),
        ):
            write(self.root, f"sys/block/{name}/dm/name", mapping)
            write(
                self.root,
                f"sys/block/{name}/dm/uuid",
                f"CRYPT-LUKS2-{name}" if "luks" in mapping else f"LVM-{group_uuid(mapping)}{name:0>32}",
            )
            self._holders(name, holder)
            write(self.root, f"dev/{name}", "")
        write(self.root, "dev/md126", "")
        self._udevadm()
        self.mounts("/ /dev/dm-1", "/boot /dev/md126", "/proc proc")
        write(self.root, "dmsetup-out", "dm-0 1\ndm-1 1\ndm-2 1\ndm-3 0")
        write(self.root, "proc/swaps", "Filename Type Size Used Priority")
        conf = [
            f"ARRAY /dev/md/{number} UUID=0000000{number}:00000000:00000000:00000000" for number, _ in ARRAYS.values()
        ]
        write(self.root, "etc/mdadm.conf", "\n".join(["MAILADDR root", *conf]))
        self.volumes(
            ("/dev/dm-0", "aa-1", "system", group_uuid("system")), ("/dev/dm-2", "aa-2", "vms", group_uuid("vms"))
        )
        self._tools()

    def volumes(self, *rows):
        columns = ("pv_name", "pv_uuid", "vg_name", "vg_uuid")
        report = {"report": [{"pv": [dict(zip(columns, row, strict=True)) for row in rows]}], "log": []}
        write(self.root, "pvs-out", json.dumps(report))

    def drive(self, name, link, diskseq, parts=(1, 2, 3, 4), serial=None):
        """Adds a drive of 14 GiB with those partitions."""
        serial = serial or link.split("-", 1)[1]
        base = f"sys/block/{name}"
        write(self.root, f"{base}/size", str(14 * GIB))
        write(self.root, f"{base}/diskseq", str(diskseq))
        write(self.root, f"{base}/queue/logical_block_size", "512")
        self._holders(name, None)
        os.makedirs(os.path.join(self.root, base, "device"), exist_ok=True)
        self.udev[name] = {"ID_SERIAL_SHORT": serial, "ID_MODEL": "QEMU_disk", "ID_PART_TABLE_UUID": f"{name}-table"}
        write(self.root, f"dev/{name}", "")
        os.symlink(f"../../{name}", os.path.join(self.root, "dev/disk/by-id", link))
        for number in parts:
            write(self.root, f"{base}/{name}{number}/partition", str(number))
            write(self.root, f"{base}/{name}{number}/size", str(2 * GIB))
            write(self.root, f"{base}/{name}{number}/start", str(number * 2 * GIB))
            os.makedirs(os.path.join(self.root, base, f"{name}{number}/holders"))
            member = {"ID_FS_TYPE": "linux_raid_member", "ID_FS_UUID": member_uuid(number), "ID_PART_ENTRY_TYPE": RAID}
            self.udev[f"{name}{number}"] = {"ID_PART_ENTRY_TYPE": BIOS_BOOT} if number == 1 else member
            self.udev[f"{name}{number}"]["ID_PART_ENTRY_UUID"] = f"{name.upper()}-{number}"
            os.symlink(f"../../{name}{number}", os.path.join(self.root, "dev/disk/by-id", f"{link}-part{number}"))
        self._udevadm()

    def array(self, name, members, holder=None):
        md = f"sys/block/{name}/md"
        for file, text in {
            "level": "raid1",
            "raid_disks": "2",
            "array_state": "clean",
            "sync_action": "idle",
            "resync_start": "none",
            "sync_completed": "none",
            "degraded": "0",
        }.items():
            write(self.root, f"{md}/{file}", text)
        self._holders(name, holder)
        for member in members:
            self.member(name, member)

    def member(self, array, part, state="in_sync"):
        folder = f"sys/block/{array}/md/dev-{part}"
        write(self.root, f"{folder}/state", state)
        write(self.root, f"{folder}/bad_blocks", "")
        disk = part.rstrip("0123456789")
        os.symlink(f"../../../{disk}/{part}", os.path.join(self.root, folder, "block"))

    def without_member(self, array, part):
        shutil.rmtree(os.path.join(self.root, f"sys/block/{array}/md/dev-{part}"))

    def pull(self, name):
        """Takes a drive out of the running host: its members stay in their arrays."""
        shutil.rmtree(os.path.join(self.root, f"sys/block/{name}"))
        links = os.path.join(self.root, "dev/disk/by-id")
        for link in os.listdir(links):
            if os.path.basename(os.readlink(os.path.join(links, link))).startswith(name):
                os.unlink(os.path.join(links, link))
        self.udev = {device: known for device, known in self.udev.items() if not device.startswith(name)}
        self._udevadm()

    def set(self, path, text):
        write(self.root, path, text)

    def mounts(self, *rows):
        """Each row is "<target> <source>"."""
        text = [
            f"2{n} 1 0:2{n} / {row.split()[0]} rw,relatime shared:{n} - xfs {row.split()[1]} rw"
            for n, row in enumerate(rows)
        ]
        write(self.root, "proc/self/mountinfo", "\n".join(text))

    def calls(self):
        path = os.path.join(self.root, "calls")
        if not os.path.exists(path):
            return []
        with open(path, encoding="utf-8") as file:
            return file.read().splitlines()

    def _holders(self, name, holder):
        folder = os.path.join(self.root, "sys/block", name, "holders")
        os.makedirs(folder, exist_ok=True)
        if holder:
            os.symlink(f"../../{holder}", os.path.join(folder, holder))

    def _udevadm(self):
        """udevadm info --export-db prints a record for each device."""
        records = []
        for name, known in self.udev.items():
            lines = [f"P: /devices/{name}", f"N: {name}", f"E: DEVNAME=/dev/{name}", "E: SUBSYSTEM=block"]
            records.append("\n".join(lines + [f"E: {key}={value}" for key, value in known.items()]))
        write(self.root, "udev-db", "\n\n".join(records))

    def _tools(self):
        for name in ("vgchange", "sfdisk", "sgdisk"):
            write(self.root, f"bin/{name}", f'#!/bin/sh\necho "{name} $*" >>"$(dirname "$0")/../calls"\nexit 1')
            os.chmod(os.path.join(self.root, "bin", name), 0o755)
        for name, text in {
            "mdadm": MDADM,
            "udevadm": UDEVADM,
            "dmsetup": DMSETUP,
            "pvs": PVS,
            "wipefs": WIPEFS,
        }.items():
            path = os.path.join(self.root, "bin", name)
            with open(path, "w", encoding="utf-8") as file:
                file.write(text)
            os.chmod(path, os.stat(path).st_mode | stat.S_IXUSR)


if __name__ == "__main__":
    FakeHost(sys.argv[1])
    print(json.dumps({"good": GOOD, "old": OLD}))
