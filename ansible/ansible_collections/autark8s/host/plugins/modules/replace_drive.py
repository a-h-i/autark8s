#!/usr/bin/python
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Reads a mirrored host's drives and arrays, and takes one drive's members out of their arrays."""

DOCUMENTATION = r"""
---
module: replace_drive
short_description: Read a mirrored host's drives and arrays, and take one drive out of them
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
  description: The members that were taken out, one text each.
  type: list
  elements: str
  returned: when O(take_out) is given
"""

import fcntl
import os
import subprocess
import tempfile
import time

# The kernel shows at most one page of a list, less its closing byte.
LIST_LIMIT = 4095
# Every word the kernel has for what an array is doing.
ACTIONS = ("idle", "resync", "recover", "check", "repair", "reshape", "frozen")
IDENTITY = ("name", "size", "diskseq", "serial")


def _plain(uuid):
    """Returns an array's UUID without its separators: udev writes them in two ways."""
    return (uuid or "").replace("-", "").replace(":", "").lower()


class Stop(Exception):
    """The run stops; its text says why."""


class Host:
    """What the kernel and udev say of a host. A question without an answer is a line of problems, never an empty answer."""

    def __init__(self, root, run):
        self.root = root
        self.run = run
        self.problems = []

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
        udev = self._udev()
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
            "mounts": self._mounts(),
            "problems": self.problems,
        }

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
            of_array = seen.get("ID_FS_UUID") if seen.get("ID_FS_TYPE") == "linux_raid_member" else None
            partitions.append(
                {
                    "name": part,
                    "number": self.number("sys/block", name, part, "partition"),
                    "size": self._bytes("sys/block", name, part, "size"),
                    "type": seen.get("ID_PART_ENTRY_TYPE", "").lower(),
                    "array_uuid": _plain(of_array),
                }
            )
        return {
            "name": name,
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

    def _mounts(self):
        """Returns the kernel name of the block device mounted at each place."""
        mounts = {}
        for line in (self.text("proc/self/mountinfo") or "").splitlines():
            fields = line.split()
            if " - " not in line or len(fields) < 10:
                self.problems.append(f"{self.path('proc/self/mountinfo')}: {line!r} is not a mount")
                continue
            target, source = fields[4], fields[fields.index("-") + 2]
            if source.startswith("/dev/"):
                mounts[target] = os.path.basename(os.path.realpath(self.path(source[1:])))
        if "/" not in mounts:
            self.problems.append(f"{self.path('proc/self/mountinfo')}: it names no root")
        return mounts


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


def take_drive_out(host, take_out, wait):
    """Takes each member out in turn, under the lock, and returns what was done."""
    done = []
    with open(host.path("run/autark8s-replace-drive.lock"), "a", encoding="utf-8") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError as error:
            raise Stop(
                "another run works on this server's drives, or an earlier one still waits for a drive that does not answer. "
                "If no other run is under way, switch the server off, have the failed drive taken out, and give the same command again"
            ) from error
        for step in take_out["steps"]:
            try:
                if check(host.read(), take_out, step):
                    remove(host, step, lock, wait)
                    done.append(f"{step['member']} is out of {step['array']}")
            except Stop as stop:
                raise Stop(f"{stop}. {_so_far(done)}") from stop
    return done


def _so_far(done):
    return f"Done before that: {', '.join(done)}" if done else "Nothing was taken out"


def main():
    from ansible.module_utils.basic import AnsibleModule

    module = AnsibleModule(
        argument_spec={
            "take_out": {"type": "dict"},
            "wait": {"type": "int", "default": 60},
            "root": {"type": "path", "default": "/"},
        },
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
    module.exit_json(reading=host.read(), **result)


if __name__ == "__main__":
    main()
