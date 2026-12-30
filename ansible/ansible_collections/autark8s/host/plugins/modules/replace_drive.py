#!/usr/bin/python
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Reads a mirrored host's drives and arrays, takes one drive out of them, and fills a new one."""

DOCUMENTATION = r"""
---
module: replace_drive
short_description: Read a mirrored host's drives and arrays, take one drive out of them, and fill a new one
description:
  - Reads the kernel's and udev's own records only, never a drive, so a drive that no longer answers can't hold it up.
  - With O(take_out) it takes the lock, reads again, compares with what was shown, and only then changes an array.
version_added: "1.0.0"
options:
  take_out:
    description:
      - What was shown and is to be done, as the C(replace_drive_plan) filter gives it.
      - C(good) and C(old) are the two drives, each with its C(id) and C(disk), which is null for a drive that is gone.
      - C(steps) are the members to take out, each with C(array), C(member), C(gone) and the good drive's C(good_member).
    type: dict
  wait:
    description: Seconds to wait for one member to leave its array.
    type: int
    default: 60
  fill:
    description:
      - Erases a drive, gives it the good drive's partition table with GUIDs of its own, the boot loader, and its place in each array.
      - C(good) and C(new) are the two drives as in O(take_out), and C(declared) is what the C(why_not) rules ask of the host file.
      - C(again) says that an earlier call of the same run has written the boot loader already.
      - Before each change it takes everything it knows of the host again, and stops when the drive may not be written.
      - It returns while an array is copied. The same call again goes on.
    type: dict
  look_at:
    description:
      - Reads also what only filling a drive needs. C(new) is its id, and C(drives) are the ids of the system's two.
    type: dict
  patience:
    description: Seconds that one call waits for a copy before it returns.
    type: int
    default: 20
  root:
    description: The folder that holds the host's C(sys), C(proc), C(dev), C(etc) and C(run).
    type: path
    default: /
author:
  - The autark8s authors (@a-h-i)
"""

EXAMPLES = r"""
- name: Read the drives and arrays
  autark8s.host.replace_drive:
  register: replace_drive_read

- name: Take the old drive out of its arrays
  autark8s.host.replace_drive:
    take_out: "{{ replace_drive_plan.take_out }}"
"""

RETURN = r"""
reading:
  description: The firmware, disks, links, arrays, mounts, and in C(problems) each thing that could not be read.
  type: dict
  returned: always
done:
  description: What was done, one text each.
  type: list
  elements: str
  returned: when O(take_out) or O(fill) is given
waiting:
  description: The array whose copy or comparison has to end before O(fill) goes on, or nothing.
  type: str
  returned: when O(fill) is given
"""

import contextlib
import fcntl
import hashlib
import json
import os
import re
import shutil
import subprocess
import tempfile
import time

from ansible_collections.autark8s.host.plugins.module_utils import boot_loader, drive_steps, new_drive

# The kernel shows at most one page of a list, less its closing byte.
LIST_LIMIT = 4095
# Every word the kernel has for what an array is doing.
ACTIONS = ("idle", "resync", "recover", "check", "repair", "reshape", "frozen")
RAID_MEMBER = "linux_raid_member"
IDENTITY = ("name", "size", "diskseq", "serial")
# Between two copies md is idle for a moment.
IDLE_LIMIT = 10
TOOLS = ("dmsetup", "pvs", "vgchange", "mdadm", "wipefs", "sfdisk", "sgdisk")


def _plain(uuid):
    """Returns an array's UUID without its separators: udev writes them in two ways."""
    return (uuid or "").replace("-", "").replace(":", "").lower()


def _array_of(seen):
    """Returns the array that a device is a member of, from its udev record."""
    return _plain(seen.get("ID_FS_UUID")) if seen.get("ID_FS_TYPE") == RAID_MEMBER else ""


class Stop(Exception):
    """The run stops; its text says why."""


class Host:
    """What the kernel and udev say of a host. A question without an answer is a line of problems, never an empty answer."""

    def __init__(self, root, run):
        self.root = root
        self.run = run
        self.problems = []
        self.udev = {}

    def path(self, *parts):
        return os.path.join(self.root, *parts)

    def text(self, *parts, empty=False):
        """Returns a file's text without its closing space, or None and a problem."""
        path = self.path(*parts)
        try:
            with open(path, "rb") as file:
                text = file.read().decode("utf-8", "replace").strip()
        except OSError as error:
            self.problems.append(f"{path}: {error.strerror}")
            return None
        if not text and not empty:
            self.problems.append(f"{path}: it is empty")
            return None
        return text

    def number(self, *parts):
        text = self.text(*parts)
        if text is None:
            return None
        if not text.isdigit():
            self.problems.append(f"{self.path(*parts)}: {text!r} is not a number")
            return None
        return int(text)

    def word(self, known, *parts):
        """Returns a file's text when it is one of the known words, or a number where None is among them."""
        text = self.text(*parts)
        if text is None or text in known or (None in known and text.isdigit()):
            return text
        self.problems.append(f"{self.path(*parts)}: {text!r} is no answer of the kernel's")
        return None

    def names(self, *parts):
        """Returns the names in a folder, sorted, or none and a problem."""
        path = self.path(*parts)
        try:
            return sorted(os.listdir(path))
        except OSError as error:
            self.problems.append(f"{path}: {error.strerror}")
            return []

    def read(self):
        self.problems = []
        self.udev = udev = self._udev()
        mounted = self._mounted()
        blocks = self.names("sys/block")
        if not blocks:
            self.problems.append(f"{self.path('sys/block')}: it lists no drive")
        arrays = [name for name in blocks if os.path.isdir(self.path("sys/block", name, "md"))]
        disks = [name for name in blocks if self._is_disk(name)]
        return {
            "firmware": "uefi" if os.path.isdir(self.path("sys/firmware/efi")) else "bios",
            "installimage": os.path.exists(self.path("etc/dracut.conf.d/99-hetzner.conf")),
            "links": self._links(),
            "disks": {name: self._disk(name, udev) for name in disks},
            "arrays": {name: self._array(name, udev) for name in arrays},
            "mappings": {name: self._mapping(name) for name in blocks if name.startswith("dm-")},
            "mounted": mounted,
            "mounts": {target: source for source, target in mounted},
            "problems": self.problems,
        }

    def read_for_new(self, new):
        """Returns the reading with what only filling the drive new needs. LVM looks at every drive for it."""
        reading = self.read()
        missing = [tool for tool in TOOLS if shutil.which(tool) is None]
        if missing:
            self.problems.append(f"the drives without {' and '.join(missing)}: autark8s host configure installs it")
            return reading
        udev = self.udev
        for name, disk in reading["disks"].items():
            for device in (name, *(part["name"] for part in disk["partitions"])):
                seen = udev.get(device, {})
                unnamed = seen.get("ID_FS_TYPE") == RAID_MEMBER and not seen.get("ID_FS_UUID")
                # On the new drive wipefs is asked too, and why_not judges its answer.
                if "USEC_INITIALIZED" not in seen or (unnamed and name != reading["links"].get(new)):
                    self.problems.append(
                        f"which array {device} belongs to: udev does not say. "
                        f"On the server, run udevadm trigger --settle /dev/{device}, then give the same command again"
                    )
            table = udev.get(name, {})
            disk["sector"] = self.number("sys/block", name, "queue/logical_block_size")
            disk["guid"] = table.get("ID_PART_TABLE_UUID", "").lower()
            disk["holders"] = self.names("sys/block", name, "holders")
            for part in disk["partitions"]:
                part["start"] = self.number("sys/block", name, part["name"], "start")
                part["guid"] = udev.get(part["name"], {}).get("ID_PART_ENTRY_UUID", "").lower()
                part["holders"] = self.names("sys/block", name, part["name"], "holders")
        opened = self._open_counts() if reading["mappings"] else {}
        for name, mapping in reading["mappings"].items():
            mapping["uuid"] = self.text("sys/block", name, "dm/uuid") or ""
            mapping["open"] = opened.get(name)
            if mapping["open"] is None:
                self.problems.append(f"dmsetup info: it does not say how often {name} is open")
        disk = reading["disks"].get(reading["links"].get(new))
        if disk:
            names = [disk["name"], *(part["name"] for part in disk["partitions"])]
            found = {name: self._signatures(name) for name in names}
            disk["signatures"] = {
                name: list(dict.fromkeys(row["type"] for row in rows)) for name, rows in found.items()
            }
            disk["member_of"] = {
                name: [_plain(row.get("uuid")) for row in rows if row["type"] == RAID_MEMBER]
                for name, rows in found.items()
            }
        reading["swaps"] = self._swaps()
        reading["mdadm_conf"] = self._mdadm_conf()
        reading["lvm"] = {"volumes": self._volumes(), "devices_file": self._devices_file()}
        listed = [volume["group_uuid"].replace("-", "") for volume in reading["lvm"]["volumes"]]
        for name, mapping in reading["mappings"].items():
            # The kernel's id of an LVM mapping is LVM-, the UUID of its group and its own.
            if mapping["uuid"].startswith("LVM-") and mapping["uuid"][4:36] not in listed:
                self.problems.append(f"pvs: it leaves out the group of {mapping['name']}, which runs here")
        return reading

    def read_boot(self, reading, good, new):
        """Adds to a reading what its two drives have of a boot loader."""
        good_disk, disk = new_drive.disk_of(reading, good), new_drive.disk_of(reading, new)
        kinds = boot_loader.loaders(reading["firmware"], good_disk)
        reading["boot"] = {
            "grub": {"good": self._grub(good_disk), "new": self._grub(disk)} if "grub" in kinds else None,
            "entries": self._entries() if "entry" in kinds else None,
        }
        entries = reading["boot"]["entries"]
        if entries and not self.problems:
            self._loader_file(reading, good_disk, entries)
        return reading

    def _grub(self, disk):
        """Returns what the boot code of a drive looks for, and what its BIOS boot partition holds."""
        places = [part for part in disk["partitions"] if part["type"] == boot_loader.BIOS_BOOT]
        if len(places) != 1:
            self.problems.append(f"the boot loader of {disk['name']}: it has {len(places)} BIOS boot partitions")
            return None
        try:
            with open(self.path("dev", disk["name"]), "rb") as file:
                code = file.read(512)
            with open(self.path("dev", places[0]["name"]), "rb") as file:
                first = file.read(512)
                # The first sector of a core image says how many follow it, and where they are on its own drive.
                sectors = int.from_bytes(first[508:510], "little")
                core = file.read(sectors * 512)
        except OSError as error:
            self.problems.append(f"the boot loader of {disk['name']}: {error.strerror}")
            return None
        return {
            "code": b"GRUB" in code[:440],
            "points_to": int.from_bytes(code[92:100], "little"),
            "start": places[0]["start"],
            "sectors": sectors,
            "whole": len(first) == 512 and len(core) == sectors * 512,
            "sum": hashlib.sha256(core).hexdigest(),
        }

    def _entries(self):
        rc, out, err = self.run(["efibootmgr"])
        entries = boot_loader.parse_entries(out) if rc == 0 else None
        if entries is None:
            self.problems.append(f"efibootmgr: {err.strip() or 'it names no boot order'}")
        return entries

    def _loader_file(self, reading, good_disk, entries):
        """The loader that the good drive's entry names has to be on the EFI partition."""
        for part in good_disk["partitions"]:
            entry, _why = boot_loader.installed(entries, part["guid"])
            if entry and not os.path.isfile(self.path("boot/efi", *entry["loader"].strip("\\").split("\\"))):
                self.problems.append(f"the loader {entry['loader']}: it is not on the EFI partition")

    def _signatures(self, name):
        """Returns what wipefs finds on a device: a row for each, with its type and uuid."""
        rc, out, err = self.run(["wipefs", "--json", self.path("dev", name)])
        try:
            # It prints nothing at all for a device without a signature.
            found = json.loads(out)["signatures"] if out.strip() else []
            whole = all(row["type"] for row in found)
        except (ValueError, KeyError, TypeError):
            whole = False
        if rc != 0 or not whole:
            self.problems.append(f"wipefs {name}: {err.strip() or 'it is not a list of signatures'}")
            return []
        return found

    def _open_counts(self):
        command = ["dmsetup", "info", "-c", "--noheadings", "--separator", " ", "-o", "blkdevname,open"]
        rc, out, err = self.run(command)
        rows = [line.split() for line in out.splitlines()]
        if rc != 0 or not all(len(row) == 2 and row[1].isdigit() for row in rows):
            self.problems.append(f"dmsetup info: {err.strip() or 'it is not a list of counts'}")
            return {}
        return {name: int(count) for name, count in rows}

    def _swaps(self):
        """Returns the kernel names of the devices the host swaps to."""
        lines = (self.text("proc/swaps") or "").splitlines()
        if not lines or not lines[0].startswith("Filename"):
            self.problems.append(f"{self.path('proc/swaps')}: it is not a list of swaps")
        rows = [line.split() for line in lines[1:]]
        if any(len(row) != 5 for row in rows):
            self.problems.append(f"{self.path('proc/swaps')}: it has a row that is not a swap")
        return [self._kernel_name(row[0]) for row in rows if row and row[0].startswith("/dev/")]

    def _mdadm_conf(self):
        """Returns the UUIDs of the arrays the host names as its own."""
        # A line that starts with a space goes on with the one before it.
        text = re.sub(r"\n[ \t]+", " ", self.text("etc/mdadm.conf") or "")
        lines = re.findall(r"(?im)^ARRAY\b.*", text)
        found = [re.search(r"(?i)\bUUID=([0-9a-f:]+)", line) for line in lines]
        if not all(found) or not found:
            self.problems.append(f"{self.path('etc/mdadm.conf')}: it names no array, or one without its UUID")
        return [_plain(uuid[1]) for uuid in found if uuid]

    def _volumes(self):
        """Returns each LVM volume of every drive, also of those LVM was told to pass over."""
        columns = ("pv_name", "pv_uuid", "vg_name", "vg_uuid", "lv_count")
        rc, out, err = self.run(["pvs", "--devicesfile", "", "--reportformat", "json", "-o", ",".join(columns)])
        try:
            rows = [[row[column] for column in columns] for row in json.loads(out)["report"][0]["pv"]]
        except (ValueError, KeyError, IndexError, TypeError):
            rows = None
        if rc != 0 or rows is None:
            self.problems.append(f"pvs: {err.strip() or 'it is not a list of volumes'}")
            return []
        return [
            {
                # LVM lists a volume that it can't find as [unknown].
                "device": self._kernel_name(device) if device.startswith("/dev/") else "",
                "uuid": volume.replace("-", ""),
                "group": group,
                "group_uuid": group_uuid,
                "empty": count == "0",
            }
            for device, volume, group, group_uuid, count in rows
        ]

    def _devices_file(self):
        """Returns the ids of the volumes in LVM's devices file, or None on a host without one."""
        if not os.path.exists(self.path("etc/lvm/devices/system.devices")):
            return None
        found = re.findall(r"\bPVID=(\w+)", self.text("etc/lvm/devices/system.devices") or "")
        if not found:
            self.problems.append(f"{self.path('etc/lvm/devices/system.devices')}: it names no volume")
        return found

    def _kernel_name(self, device):
        return os.path.basename(os.path.realpath(self.path(device[1:])))

    def _is_disk(self, name):
        """Says whether a block device is a drive: it has hardware below it, and isn't one path of several to it."""
        folder = self.path("sys/block", name)
        hidden = os.path.join(folder, "hidden")
        if os.path.exists(hidden) and self.text("sys/block", name, "hidden") == "1":
            return False
        return os.path.exists(os.path.join(folder, "device"))

    def _udev(self):
        """Returns udev's properties of each block device, by its kernel name."""
        rc, out, err = self.run(["udevadm", "info", "--export-db"])
        found = {}
        for record in out.split("\n\n"):
            properties = dict(
                line[3:].split("=", 1) for line in record.splitlines() if line.startswith("E: ") and "=" in line
            )
            if properties.get("SUBSYSTEM") == "block" and "DEVNAME" in properties:
                found[os.path.basename(properties["DEVNAME"])] = properties
        if rc != 0 or not found:
            self.problems.append(f"udevadm info --export-db: {err.strip() or 'it names no block device'}")
        return found

    def _links(self):
        """Returns the kernel name behind each name of a whole drive in /dev/disk/by-id."""
        folder = "dev/disk/by-id"
        links = {}
        for name in self.names(folder):
            try:
                target = os.path.basename(os.readlink(self.path(folder, name)))
            except OSError as error:
                self.problems.append(f"{self.path(folder, name)}: {error.strerror}")
                continue
            if self._is_disk(target):
                links[name] = target
        if not links:
            self.problems.append(f"{self.path(folder)}: it names no drive")
        return links

    def _disk(self, name, udev):
        known = udev.get(name, {})
        partitions = []
        for part in self.names("sys/block", name):
            if not os.path.exists(self.path("sys/block", name, part, "partition")):
                continue
            seen = udev.get(part, {})
            partitions.append(
                {
                    "name": part,
                    "number": self.number("sys/block", name, part, "partition"),
                    "size": self._bytes("sys/block", name, part, "size"),
                    "type": seen.get("ID_PART_ENTRY_TYPE", "").lower(),
                    "array_uuid": _array_of(seen),
                }
            )
        return {
            "name": name,
            "array_uuid": _array_of(known),
            "size": self._bytes("sys/block", name, "size"),
            "diskseq": self.number("sys/block", name, "diskseq"),
            "serial": known.get("ID_SERIAL_SHORT") or known.get("ID_SERIAL") or "",
            "model": known.get("ID_MODEL", "").replace("_", " "),
            "partitions": sorted(partitions, key=lambda part: part["number"] or 0),
        }

    def _bytes(self, *parts):
        sectors = self.number(*parts)
        return None if sectors is None else sectors * 512

    def _array(self, name, udev):
        md = ("sys/block", name, "md")
        members = {}
        for entry in self.names(*md):
            if entry.startswith("dev-"):
                members[entry[len("dev-") :]] = self._member(name, entry)
        return {
            "level": self.text(*md, "level"),
            "slots": self.number(*md, "raid_disks"),
            "state": self.text(*md, "array_state"),
            "uuid": _plain(udev.get(name, {}).get("MD_UUID")),
            "action": self.word(ACTIONS, *md, "sync_action"),
            "resync_start": self.word(("none", None), *md, "resync_start"),
            "completed": self.text(*md, "sync_completed"),
            "holders": self.names("sys/block", name, "holders"),
            "members": members,
        }

    def _member(self, array, entry):
        folder = ("sys/block", array, "md", entry)
        lost = self.text(*folder, "bad_blocks", empty=True) or ""
        lines = lost.splitlines()
        # A list as long as the kernel can show may end inside a line.
        cut = len(lost) >= LIST_LIMIT - 1
        if cut:
            lines = lines[:-1]
        places = [line.split() for line in lines]
        if not all(len(place) == 2 and place[1].isdigit() for place in places):
            self.problems.append(f"{self.path(*folder, 'bad_blocks')}: it is not a list of places")
            places = []
        return {
            "state": self.text(*folder, "state"),
            "gone": not os.path.exists(self.path(*folder, "block")),
            "unreadable": sum(int(length) for _start, length in places) * 512,
            "unreadable_cut": cut,
        }

    def _mapping(self, name):
        return {"name": self.text("sys/block", name, "dm/name"), "holders": self.names("sys/block", name, "holders")}

    def _mounted(self):
        """Returns each mount of a block device: its kernel name and the place."""
        found = []
        for line in (self.text("proc/self/mountinfo") or "").splitlines():
            fields = line.split()
            if " - " not in line or len(fields) < 10:
                self.problems.append(f"{self.path('proc/self/mountinfo')}: {line!r} is not a mount")
                continue
            target, source = fields[4], fields[fields.index("-") + 2]
            if source.startswith("/dev/"):
                found.append([self._kernel_name(source), target])
        if "/" not in [target for _source, target in found]:
            self.problems.append(f"{self.path('proc/self/mountinfo')}: it names no root")
        return found


def same_drive(shown, link, disk):
    """Refuses a drive that isn't the one that was shown."""
    before = shown["disk"]
    if before is None:
        if link is not None:
            raise Stop(f"{shown['id']} was gone when this was shown, and is there now")
        return
    if link != before["name"] or disk is None or any(disk[key] != before[key] for key in IDENTITY):
        raise Stop(f"{shown['id']} is no longer the drive that was shown")


def check(reading, take_out, step):
    """Refuses a step unless the host still is as it was shown."""
    if reading["problems"]:
        raise Stop("can't read " + "; ".join(reading["problems"]))
    if step["member"] == step["good_member"]:
        raise Stop(f"{step['member']} is the copy of {step['array']} that has to stay")
    for shown in (take_out["good"], take_out["old"]):
        link = reading["links"].get(shown["id"])
        same_drive(shown, link, reading["disks"].get(link))
    array = reading["arrays"].get(step["array"], {})
    if array.get("action") == "resync" or array.get("resync_start", "none") != "none":
        raise Stop(f"{step['array']} compares its two drives after a crash")
    members = array.get("members", {})
    states = (members.get(step["good_member"], {}).get("state") or "").split(",")
    parts = [part["name"] for part in reading["disks"][take_out["good"]["disk"]["name"]]["partitions"]]
    if step["good_member"] not in parts or "in_sync" not in states or "faulty" in states:
        raise Stop(f"{take_out['good']['id']} has no whole copy of {step['array']} any more")
    member = members.get(step["member"])
    if member is None:
        return False
    if member["gone"] != step["gone"]:
        raise Stop(f"{step['member']} in {step['array']} is no longer what was shown")
    if not step["gone"]:
        parts = [part["name"] for part in reading["disks"][take_out["old"]["disk"]["name"]]["partitions"]]
        if step["member"] not in parts:
            raise Stop(f"{step['member']} in {step['array']} is not a partition of {take_out['old']['id']}")
    return True


def remove(host, step, lock, wait):
    """Takes one member out of its array, and waits for the array to let go of it."""
    name = "detached" if step["gone"] else f"/dev/{step['member']}"
    entry = host.path("sys/block", step["array"], "md", f"dev-{step['member']}")
    deadline = time.monotonic() + wait
    ask = ["--fail", name, "--remove", name]
    said = None
    while True:
        answer = _mdadm([f"/dev/{step['array']}", *ask], lock, deadline)
        if not os.path.exists(entry):
            return
        said = answer if answer is not None else said
        # A member that writes still wait for is failed at once, and can be removed only after them.
        ask = ["--remove", name]
        time.sleep(1)
        if answer is None or time.monotonic() > deadline:
            break
    reason = "the drive does not answer" if said is None else f"mdadm says: {said}"
    raise Stop(
        f"{step['array']} did not let go of {step['member']}, {reason}. "
        "Switch the server off, have that drive taken out, and give the same command again"
    )


def _mdadm(arguments, lock, deadline):
    """Runs mdadm and returns what it said, or None when it hasn't ended by the deadline."""
    with tempfile.TemporaryFile() as out:
        # A process that waits for a dead drive can't be ended: it outlives this module, and keeps the lock.
        process = subprocess.Popen(
            ["mdadm", *arguments],
            stdin=subprocess.DEVNULL,
            stdout=out,
            stderr=out,
            start_new_session=True,
            pass_fds=[lock.fileno()],
        )
        while process.poll() is None:
            if time.monotonic() > deadline:
                return None
            time.sleep(0.1)
        out.seek(0)
        return out.read().decode("utf-8", "replace").strip()


@contextlib.contextmanager
def locked(host):
    """Holds the lock that one run at a time has on the host's drives."""
    with open(host.path("run/autark8s-replace-drive.lock"), "a", encoding="utf-8") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError as error:
            raise Stop(
                "another run works on this server's drives, or an earlier one still waits for a drive that does not answer. "
                "If no other run is under way, switch the server off, have the failed drive taken out, and give the same command again"
            ) from error
        yield lock


def take_drive_out(host, take_out, wait):
    """Takes each member out in turn, under the lock, and returns what was done."""
    done = []
    with locked(host) as lock:
        for step in take_out["steps"]:
            try:
                if check(host.read(), take_out, step):
                    remove(host, step, lock, wait)
                    done.append(f"{step['member']} is out of {step['array']}")
            except Stop as stop:
                raise Stop(f"{stop}. {_so_far(done)}") from stop
    return done


def _so_far(done, nothing="Nothing was taken out"):
    return f"Done before that: {', '.join(done)}" if done else nothing


def may_write(host, fill, boot=False):
    """Returns the host as it is now, or stops unless the shown drive is still there and may be written."""
    good, new = fill["good"], fill["new"]
    reading = host.read_for_new(new["id"])
    if drive_steps.failed(reading, new["id"]):
        raise Stop(drive_steps.failed(reading, new["id"]))
    if not reading["problems"]:
        if new["id"] not in reading["links"]:
            raise Stop(f"{new['id']} is gone from the server. {drive_steps.way_out(new['id'])}")
    reasons, whole = new_drive.why_not(reading, fill["declared"], good["id"], new["id"]), not reading["problems"]
    if boot and not reasons:
        reasons = [f"can't read {problem}" for problem in host.read_boot(reading, good["id"], new["id"])["problems"]]
    # Last, since the tools that were asked before it can take long.
    links = host._links()
    for shown in (good, new) if whole else ():
        link = links.get(shown["id"])
        same_drive(shown, link, host._disk(link, host.udev) if link else None)
    if reasons:
        raise Stop("; ".join(reasons))
    return reading


def fill_drive(host, fill, patience):
    """Does under the lock what is next on the new drive, until it is done or a copy takes longer. Returns what was done and that array."""
    done = []
    with locked(host):
        try:
            reading = may_write(host, fill)
            compared = drive_steps.comparing(reading, reading["disks"][fill["good"]["disk"]["name"]])
            if compared:
                time.sleep(patience)
                return done, compared[0]
            erase(host, fill, done)
            write_table(host, fill, done)
            # The new partitions can start where older content still is.
            erase(host, fill, done)
            return done, join(host, fill, done, patience)
        except Stop as stop:
            raise Stop(f"{stop}. {_so_far(done, 'Nothing was written')}") from stop


def join(host, fill, done, patience):
    """Makes the drive a part of the system, one change after the other. Returns the array it still waits for, or None."""
    before, grub_tried = None, bool(fill.get("again"))
    deadline = time.monotonic() + patience
    while True:
        step = drive_steps.next_join(
            may_write(host, fill, boot=True), fill["good"]["id"], fill["new"]["id"], grub_tried
        )
        if step is None:
            return None
        if step["does"] == "stop":
            raise Stop(step["why"])
        if step["does"] == "wait":
            if not watch(host, step["array"], deadline):
                return step["array"]
            continue
        if step == before:
            raise Stop(f"the step had no effect: {step['does']} {step.get('array', '')}".strip())
        change(host, join_command(host, fill, step))
        grub_tried = grub_tried or step["does"] == "write the boot loader"
        done.append(" ".join(str(step[key]) for key in ("does", "member", "array", "number") if key in step))
        before = step


def join_command(host, fill, step):
    """Returns the command of a step. Each names the new drive, or a number of the firmware's list."""
    disk = host.path("dev", fill["new"]["disk"]["name"])
    return {
        "write the boot loader": lambda: ["grub2-install", "--target=i386-pc", disk],
        "add": lambda: ["mdadm", host.path("dev", step["array"]), "--add", host.path("dev", step["member"])],
        "make the boot entry": lambda: [
            *("efibootmgr", "-q", "--create-only", "--disk", disk, "--part", str(step["number"])),
            *("--label", step["label"], "--loader", step["loader"]),
        ],
        "activate the boot entry": lambda: ["efibootmgr", "-q", "-a", "-b", step["number"]],
        "put the boot entry in the boot order": lambda: ["efibootmgr", "-q", "-o", ",".join(step["order"])],
        "delete the dead boot entry": lambda: ["efibootmgr", "-q", "-B", "-b", step["number"]],
    }[step["does"]]()


def watch(host, name, deadline):
    """Waits until an array has ended its copy, and says whether it has. Stops when md does nothing for it any more."""
    idle = 0
    while True:
        array = host.read()["arrays"].get(name)
        if host.problems or array is None:
            raise Stop(f"can't read {'; '.join(host.problems) or name}")
        if all(member["state"] == "in_sync" for member in array["members"].values()) and array["action"] != "resync":
            return True
        if any("faulty" in member["state"] or member["gone"] for member in array["members"].values()):
            return True
        idle = idle + 1 if array["action"] in ("idle", "frozen") else 0
        if idle > IDLE_LIMIT:
            raise Stop(f"the server gave up copying {name}: the kernel's log says why (dmesg)")
        if time.monotonic() > deadline:
            return False
        time.sleep(1)


def erase(host, fill, done):
    """Stops or erases one thing, looks at the whole host again, and so on until nothing is left."""
    before = None
    while True:
        step = drive_steps.next_erase(may_write(host, fill), fill["good"]["id"], fill["new"]["id"])
        if step is None:
            return
        if not fill["erases"]:
            raise Stop(
                f"{step['device']} has content now that was not shown. Give the same command again: it shows it, and asks"
            )
        if step == before:
            raise Stop(
                f"{step['device']} is as it was after the step: {step['does']}. "
                f"A partition with a partition table of its own inside is erased by hand: {new_drive.BY_HAND}#4-find-the-new-drive"
            )
        device = host.path("dev", step["device"])
        if step["does"] == "stop the group":
            volumes = ",".join(host.path("dev", name) for name in step["on"])
            command = ["vgchange", "-an", "--devices", volumes, "--select", f"vg_uuid={step['uuid']}"]
        elif step["does"] == "stop the array":
            command = ["mdadm", "--stop", device]
        else:
            command = ["wipefs", "-a", device]
        change(host, command)
        done.append(f"{step['does']} {step['device']}")
        before = step


def write_table(host, fill, done):
    """Gives the new drive the good one's partitions, with the GUIDs worked out for it, unless it has them."""
    good, new = fill["good"], fill["new"]
    if has_whole_table(host, may_write(host, fill), good, new):
        return
    dump = change(host, ["sfdisk", "--dump", host.path("dev", good["disk"]["name"])])
    reading = may_write(host, fill)
    good_disk = reading["disks"][good["disk"]["name"]]
    if new_drive.set_aside(reading, good_disk, reading["disks"][new["disk"]["name"]], new["id"]):
        raise Stop(f"the partition table of {new['id']} is damaged, and its partitions are in use already")
    script = table_script(dump, good_disk, new["id"])
    keep = ["--quiet", "--wipe", "never", "--wipe-partitions", "never"]
    change(host, ["sfdisk", *keep, host.path("dev", new["disk"]["name"])], script)
    done.append(f"write the partition table of {new['disk']['name']}")
    if not has_whole_table(host, may_write(host, fill), good, new):
        raise Stop(f"the partition table of {new['id']} is not the one that was written")


def table_script(dump, good_disk, new):
    """Turns the good drive's table, as sfdisk prints it, into the new drive's: no device named, and GUIDs of its own."""
    table = new_drive.table(good_disk, new)
    guids = {part["number"]: part["guid"] for part in table["partitions"]}
    numbers = {part["name"]: part["number"] for part in good_disk["partitions"]}
    lines, found = ["label: gpt", f"label-id: {table['guid']}"], []
    for line in dump.splitlines():
        if line.startswith("first-lba:"):
            lines.append(line)
        device, colon, fields = line.partition(" : ")
        if colon:
            number = numbers.get(os.path.basename(device.strip()))
            fields, count = re.subn(r"\buuid=[0-9A-Fa-f-]+", f"uuid={guids.get(number)}", fields)
            if number is None or count != 1:
                raise Stop(f"can't read the good drive's partition table: {line!r}")
            lines.append(f"{number} : {fields}")
            found.append(number)
    if sorted(found) != sorted(guids):
        raise Stop("can't read the good drive's partition table: it has other partitions than the kernel")
    return "\n".join([*lines, ""])


def has_whole_table(host, reading, good, new):
    """Says whether the new drive has its table, in the kernel and on the drive, with the second one at its very end."""
    disk = reading["disks"][new["disk"]["name"]]
    if not new_drive.has_table(reading["disks"][good["disk"]["name"]], disk, new["id"]):
        return False
    path = host.path("dev", disk["name"])
    try:
        with open(path, "rb") as file:
            file.seek(disk["size"] - disk["sector"])
            end = file.read(8)
    except OSError as error:
        raise Stop(f"can't read the end of {new['id']}: {error.strerror}") from error
    return end == b"EFI PART" and "No problems found" in change(host, ["sgdisk", "--verify", path])


def change(host, command, data=None):
    """Runs one command, waits until udev has seen what it did, and returns what it printed."""
    rc, out, err = host.run(command, data=data)
    if rc != 0:
        raise Stop(f"{' '.join(command[:2])} {command[-1]} failed: {err.strip() or out.strip() or rc}")
    rc, _out, err = host.run(["udevadm", "settle"])
    if rc != 0:
        raise Stop(f"udevadm settle failed: {err.strip() or rc}")
    return out


def look(host, look_at):
    """Returns the reading that the plan needs: all of it only when a new drive is named."""
    if look_at is None:
        return host.read()
    new = look_at["new"]
    reading = host.read_for_new(new)
    good = None if reading["problems"] else drive_steps.good_drive(reading, look_at["drives"], new)
    disk = new_drive.disk_of(reading, new)
    if good and disk and new_drive.has_table(new_drive.disk_of(reading, good), disk, new):
        host.read_boot(reading, good, new)
    return reading


def main():
    from ansible.module_utils.basic import AnsibleModule

    module = AnsibleModule(
        argument_spec={
            "take_out": {"type": "dict"},
            "wait": {"type": "int", "default": 60},
            "fill": {"type": "dict"},
            "look_at": {"type": "dict"},
            "patience": {"type": "int", "default": 20},
            "root": {"type": "path", "default": "/"},
        },
        mutually_exclusive=[("take_out", "fill")],
        supports_check_mode=True,
    )
    host = Host(module.params["root"], module.run_command)
    result = {"changed": False}
    take_out = module.params["take_out"]
    if take_out is not None:
        if module.check_mode:
            module.exit_json(changed=bool(take_out["steps"]), done=[], reading=host.read())
        try:
            result["done"] = take_drive_out(host, take_out, module.params["wait"])
        except Stop as stop:
            module.fail_json(msg=f"{stop}.")
        result["changed"] = bool(result["done"])
    fill = module.params["fill"]
    if fill is not None and not module.check_mode:
        try:
            result["done"], result["waiting"] = fill_drive(host, fill, module.params["patience"])
        except Stop as stop:
            module.fail_json(msg=f"{stop}.")
        result["changed"] = bool(result["done"])
    module.exit_json(reading=look(host, module.params["look_at"]), **result)


if __name__ == "__main__":
    main()
