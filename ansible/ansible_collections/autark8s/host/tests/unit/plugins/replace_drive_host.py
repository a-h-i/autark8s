# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""A mirrored host as files: the parts of /sys, /proc, /dev and /etc that the replace_drive module reads, and a stand-in mdadm that changes them.

`replace_drive_host.py <folder>` makes the host in that folder, and its tools in <folder>/bin. `replace_drive_host.py <folder> new`
makes the one with a used drive to be filled.
"""

import json
import os
import pickle
import re
import shutil
import stat
import subprocess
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
# A copy ends after as many readings as <folder>/copying/<array>-<member> says.
for copy in "$root"/copying/*; do
  [ -e "$copy" ] || continue
  left=$(($(cat "$copy") - 1)) name=${copy##*/}
  echo "$left" >"$copy"
  [ "$left" -gt 0 ] || { md=$root/sys/block/${name%-*}/md; echo in_sync >"$md/dev-${name#*-}/state"; echo idle >"$md/sync_action"; rm "$copy"; }
done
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
        # The devices of which udev has nothing but their names.
        self.unseen = []
        write(self.root, "proc/self/mountinfo", "")
        for folder in ("etc", "run", "sys/firmware", "dev/disk/by-id", "bin"):
            os.makedirs(os.path.join(self.root, folder), exist_ok=True)
        self.drive("vda", GOOD, 9)
        self.drive("vdb", OLD, 10)
        self.grub("vda")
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
        columns = ("pv_name", "pv_uuid", "vg_name", "vg_uuid", "lv_count")
        report = {"report": [{"pv": [dict(zip(columns, (*row, "1"), strict=True)) for row in rows]}], "log": []}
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
            self.udev[f"{name}{number}"]["ID_PART_ENTRY_UUID"] = f"0{name[-1].upper()}-{number}"
            write(self.root, f"dev/{name}{number}", "")
            os.symlink(f"../../{name}{number}", os.path.join(self.root, "dev/disk/by-id", f"{link}-part{number}"))
        self._udevadm()

    def grub(self, name, core=b"core of the good drive"):
        """Writes on a drive what grub2-install does: boot code that names the start of partition 1, and the core image there."""
        with open(os.path.join(self.root, f"sys/block/{name}/{name}1/start"), encoding="utf-8") as file:
            start = int(file.read())
        code = bytearray(512)
        code[92:100] = start.to_bytes(8, "little")
        code[200:204] = b"GRUB"
        with open(os.path.join(self.root, f"dev/{name}"), "r+b") as file:
            file.write(code)
        first = bytearray(512)
        first[508:510] = (1).to_bytes(2, "little")
        with open(os.path.join(self.root, f"dev/{name}1"), "wb") as file:
            file.write(bytes(first) + core.ljust(512, b"\0"))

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
            lines += [] if name in self.unseen else ["E: USEC_INITIALIZED=1"]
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


OWN = [("/dev/dm-0", "aa-1", "system", group_uuid("system")), ("/dev/dm-2", "aa-2", "vms", group_uuid("vms"))]
THEIRS = "f" * 32
LOADER = "\\EFI\\almalinux\\shimx64.efi"


class ServerInUse:
    """The host with S2 gone and a used drive in its place, and tools that change its files as the real ones change a server."""

    def __init__(self, root):
        self.fake = FakeHost(root)
        self.root = str(root)
        self.writes, self.before, self.signatures, self.fails = [], {}, {}, {}
        self.nested, self.verified = [], "No problems found."
        self.entries, self.order, self.written_at = {}, [], []
        self.fake.pull("vdb")
        for array, part in (("md125", "vdb4"), ("md126", "vdb2"), ("md127", "vdb3")):
            self.fake.without_member(array, part)
        self.fake.drive("vdc", NEW, 11, parts=(1, 2, 5))
        for number in (1, 2, 5):
            self.fake.udev[f"vdc{number}"] = {"ID_PART_ENTRY_UUID": f"theirs-{number}", "ID_PART_ENTRY_TYPE": "x"}
        os.truncate(self.path("dev/vdc"), 14 * 2**30)

    def path(self, name):
        return os.path.join(self.root, name)

    def text(self, name):
        with open(self.path(name), encoding="utf-8") as file:
            return file.read().strip()

    def use(self):
        """Another customer's system: an array on vdc2 with a volume group vms that runs, and file systems on the other partitions."""
        self.fake.udev["md9"] = {"MD_UUID": "99999999:00000000:00000000:00000000"}
        self.fake.array("md9", ["vdc2"], "dm-9")
        self.map("dm-9", "vms-theirs", THEIRS)
        self.fake.volumes(*OWN, ("/dev/md9", "bb-1", "vms", THEIRS))
        self.signatures = {"vdc1": ["ext4"], "vdc2": ["linux_raid_member"], "vdc5": ["xfs"], "vdc": ["gpt", "PMBR"]}
        write(self.root, "dev/md9", "")
        self.fake._udevadm()

    def map(self, name, mapping, group):
        write(self.root, f"sys/block/{name}/dm/name", mapping)
        write(self.root, f"sys/block/{name}/dm/uuid", f"LVM-{group}{name:0>32}")
        os.makedirs(self.path(f"sys/block/{name}/holders"))
        with open(self.path("dmsetup-out"), "a", encoding="utf-8") as file:
            file.write(f"{name} 0\n")

    def run(self, argv, data=None):
        tool, target = argv[0], os.path.basename(argv[-1])
        if argv == ["efibootmgr"]:
            return 0, self.listing(), ""
        if tool in ("dmsetup", "pvs", "udevadm"):
            if argv[:2] == ["udevadm", "settle"]:
                return 0, "", ""
            done = subprocess.run([self.path(f"bin/{tool}")], capture_output=True, text=True, check=False)
            return done.returncode, done.stdout, done.stderr
        if argv[:2] == ["wipefs", "--json"]:
            rows = [
                {"type": kind, "uuid": self.member_of if kind == "linux_raid_member" else None}
                for kind in self.signatures.get(target, [])
            ]
            return 0, json.dumps({"signatures": rows}) if rows else "", ""
        if argv[:2] == ["sgdisk", "--verify"]:
            return 0, self.verified, ""
        if argv[:2] == ["sfdisk", "--dump"]:
            return 0, self.dump(target), ""
        self.write(tool, argv, target, data)
        return self.fails.get(tool, (0, "", ""))

    def write(self, tool, argv, target, data):
        """Records the drive that a write reaches, and changes the files as the tool would."""
        if tool == "vgchange":
            assert argv[1:3] == ["-an", "--devices"] and argv[5] == f"vg_uuid={THEIRS}"
            target = os.path.basename(argv[3])
        self.written_at.append(self.readings)
        if tool == "efibootmgr":
            self.writes.append(" ".join(argv).replace(self.root, ""))
            self.firmware(argv)
            return
        self.writes.append(f"{tool} {target} -> {self.drive_of(target)}")
        if tool in self.fails:
            return
        if tool == "vgchange":
            shutil.rmtree(self.path("sys/block/dm-9"))
            os.unlink(self.path("sys/block/md9/holders/dm-9"))
        elif tool == "grub2-install":
            assert argv[1] == "--target=i386-pc"
            self.fake.grub("vdc", self.core)
        elif tool == "mdadm" and argv[2] == "--add":
            array = os.path.basename(argv[1])
            self.fake.member(array, target, "spare")
            write(self.root, f"sys/block/{array}/md/sync_action", "recover")
            write(self.root, f"sys/block/{array}/md/sync_completed", "25 / 100")
            if self.slow:
                write(self.root, f"copying/{array}-{target}", str(self.slow))
        elif argv[:2] == ["mdadm", "--stop"]:
            shutil.rmtree(self.path(f"sys/block/{target}"))
            self.fake.volumes(*OWN)
        elif argv[:2] == ["wipefs", "-a"]:
            if target not in self.nested:
                self.signatures[target] = []
            if target == "vdc":
                self.partitions([])
        elif tool == "sfdisk":
            self.partitions(re.findall(r"(\d+) : start=(\d+), size=(\d+), type=(\S+), uuid=(\S+)", data))
            self.fake.udev["vdc"]["ID_PART_TABLE_UUID"] = re.search(r"label-id: (\S+)", data)[1]
            with open(self.path("dev/vdc"), "r+b") as file:
                file.seek(14 * 2**30 - 512)
                file.write(b"EFI PART")
            self.signatures.update(self.brought_back)
        else:
            raise AssertionError(argv)
        self.fake._udevadm()

    brought_back = {}
    # The array that wipefs reads on a member.
    member_of = "99999999-0000-0000-0000-000000000000"
    core = b"core of the good drive"
    # How many readings of the host a copy lasts; 0 leaves it to tick.
    slow = 0
    # Whether the copies that run have ended when a wait looks again.
    copies = True
    readings = 0

    def tick(self, _seconds):
        """A second passes: each copy that runs ends, unless copies is off."""
        for array in ("md124", "md125", "md126", "md127"):
            folder = self.path(f"sys/block/{array}/md")
            if self.copies and os.path.isdir(folder):
                write(self.root, f"sys/block/{array}/md/sync_action", "idle")
                for entry in os.listdir(folder):
                    if entry.startswith("dev-vdc"):
                        write(self.root, f"sys/block/{array}/md/{entry}/state", "in_sync")

    def listing(self):
        rows = [
            f"Boot{number}{'*' if active else ' '} {label}\tHD(1,GPT,{part},0x800,0x80000)/{loader}"
            for number, (active, label, part, loader) in self.entries.items()
        ]
        return "\n".join(["BootCurrent: 0002", f"BootOrder: {','.join(self.order)}", *rows, ""])

    def firmware(self, argv):
        if "--create-only" in argv:
            part = f"{os.path.basename(argv[argv.index('--disk') + 1])}{argv[argv.index('--part') + 1]}"
            label, loader = argv[argv.index("--label") + 1], argv[argv.index("--loader") + 1]
            self.entries["000B"] = (True, label, self.fake.udev[part]["ID_PART_ENTRY_UUID"].lower(), loader)
        elif "-a" in argv:
            self.entries[argv[-1]] = (True, *self.entries[argv[-1]][1:])
        elif "-o" in argv:
            self.order = argv[-1].split(",")
        elif "-B" in argv:
            del self.entries[argv[-1]]
            self.order = [number for number in self.order if number != argv[-1]]
        else:
            raise AssertionError(argv)

    def uefi(self):
        """Makes it a UEFI host: partition 1 of each drive is a part of the array under /boot/efi, and there is no GRUB in a partition."""
        os.makedirs(self.path("sys/firmware/efi"))
        self.kind = RAID
        self.fake.udev["vda1"] |= {"ID_PART_ENTRY_TYPE": RAID}
        self.fake.udev["md124"] = {"MD_UUID": "00000001:00000000:00000000:00000000"}
        self.fake.array("md124", ["vda1"])
        write(self.root, "dev/md124", "")
        write(self.root, "boot/efi/EFI/almalinux/shimx64.efi", "x")
        self.fake.mounts("/ /dev/dm-1", "/boot /dev/md126", "/boot/efi /dev/md124")
        self.entries = {
            "0002": (True, "AlmaLinux", "0a-1", LOADER),
            "0003": (True, "AlmaLinux", "0b-1", LOADER),
            "0004": (True, "UEFI OS", "0a-1", "\\EFI\\BOOT\\BOOTX64.EFI"),
        }
        self.order = ["0003", "0002", "0004", "0007"]
        self.fake._udevadm()

    kind = BIOS_BOOT

    def drive_of(self, device):
        """Follows a device down to the drive it is on, through its array."""
        members = self.path(f"sys/block/{device}/md")
        if os.path.isdir(members):
            parts = [entry[4:] for entry in os.listdir(members) if entry.startswith("dev-")]
            return ",".join(sorted({self.drive_of(part) for part in parts}))
        return next(
            d
            for d in os.listdir(self.path("sys/block"))
            if device == d or os.path.isdir(self.path(f"sys/block/{d}/{device}"))
        )

    def partitions(self, rows):
        for entry in os.listdir(self.path("sys/block/vdc")):
            if entry.startswith("vdc"):
                shutil.rmtree(self.path(f"sys/block/vdc/{entry}"))
                self.fake.udev.pop(entry, None)
        for number, start, size, kind, guid in rows:
            base = f"sys/block/vdc/vdc{number}"
            for file, text in {"partition": number, "start": start, "size": size}.items():
                write(self.root, f"{base}/{file}", text)
            os.makedirs(self.path(f"{base}/holders"))
            if not os.path.exists(self.path(f"dev/vdc{number}")):
                write(self.root, f"dev/vdc{number}", "")
            self.fake.udev[f"vdc{number}"] = {"ID_PART_ENTRY_UUID": guid.strip(), "ID_PART_ENTRY_TYPE": kind.lower()}

    def dump(self, name):
        lines = [
            "label: gpt",
            f"label-id: {name.upper()}-TABLE",
            f"device: /dev/{name}",
            "unit: sectors",
            "first-lba: 2048",
            "",
        ]
        for number in (1, 2, 3, 4):
            start, size = (self.text(f"sys/block/{name}/{name}{number}/{file}") for file in ("start", "size"))
            kind = self.kind if number == 1 else RAID
            lines.append(f"/dev/{name}{number} : start={start}, size={size}, type={kind.upper()}, uuid=0A-{number}")
        return "\n".join(lines) + "\n"

    def save(self):
        """Keeps the server in its folder, for the next tool that is called there."""
        with open(self.path("server"), "wb") as file:
            pickle.dump(self, file)

    def install_tools(self):
        """Puts the tools that write into <folder>/bin: each is this file, run on the kept server."""
        for tool in ("vgchange", "sfdisk", "sgdisk", "grub2-install", "wipefs", "efibootmgr", "mdadm"):
            path = self.path(f"bin/{tool}")
            write(
                self.root,
                f"bin/{tool}",
                f'#!/bin/sh\nexec python3 -I {os.path.realpath(__file__)} {self.root} run {tool} "$@"',
            )
            os.chmod(path, 0o755)


def run_tool(root, argv):
    with open(os.path.join(root, "server"), "rb") as file:
        server = pickle.load(file)
    before = len(server.writes)
    rc, out, err = server.run(argv, sys.stdin.read() if argv[0] == "sfdisk" and argv[1] != "--dump" else None)
    if server.writes[before:]:
        with open(server.path("calls"), "a", encoding="utf-8") as file:
            file.writelines(f"{line}\n" for line in server.writes[before:])
        # What <folder>/after-<tool> has happens once, when that tool has written.
        after = server.path(f"after-{argv[0]}" + ("-add" if "--add" in argv else ""))
        if os.path.exists(after):
            subprocess.run(["sh", after], cwd=root, check=True)
            os.unlink(after)
    server.save()
    sys.stdout.write(out)
    sys.stderr.write(err)
    return rc


if __name__ == "__main__":
    if sys.argv[2:3] == ["run"]:
        sys.exit(run_tool(sys.argv[1], sys.argv[3:]))
    if sys.argv[2:3] == ["new"]:
        # <folder> new: S2 is gone, and vdc is a used drive. The copies end by themselves.
        used = ServerInUse(sys.argv[1])
        used.use()
        used.slow = 12
        used.install_tools()
        used.save()
        sys.exit()
    FakeHost(sys.argv[1])
    print(json.dumps({"good": GOOD, "old": OLD}))
