# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Decides how a drive of a mirrored system is replaced: a reading of the host and its host file in, what to say, the steps or the refusals out."""

import re

from ansible_collections.autark8s.host.plugins.module_utils import boot_loader, drive_steps, new_drive
from ansible_collections.autark8s.host.plugins.module_utils.new_drive import BY_HAND

DEGRADED = "https://autark8s.org/docs/latest/troubleshooting/host-storage/#an-array-is-degraded"
RUNNING = ("clean", "active", "active-idle", "write-pending", "read-auto")
IDENTITY = ("name", "size", "diskseq", "serial")
WRITE_LOADER = "write the boot loader"
SYSTEM_MOUNTS = ("/", "/boot", "/boot/efi")
# The drive ids a host file takes: the host picks its names, and one of them ends up in a command to paste.
DRIVE_ID = re.compile(r"[A-Za-z0-9][A-Za-z0-9._:+-]*")


def replace_drive_plan(reading, declared, old=None, proof=None, shown=None, new=None):
    """Returns {lines, refusals, take_out, fill}: what to tell the person, why nothing may be done, and the steps for the module.

    declared is {host, storage, hardware_drives}. old is the drive to take out, new the one to fill, and with neither it
    only looks. proof is what `host prove mirror` said of the drive that stays: {passed, boot, said}. shown is the
    take_out or the fill that the person said yes to.
    """
    reading = {**reading, "links": {link: name for link, name in reading["links"].items() if DRIVE_ID.fullmatch(link)}}
    if new is not None:
        return _FillPlan(reading, declared, new, proof, shown).run()
    return _Plan(reading, declared, old, proof, shown).run()


class _Plan:
    roles = ("good", "old")
    new = None

    def __init__(self, reading, declared, old, proof, shown):
        self.reading = reading
        self.host = declared["host"]
        self.storage = declared["storage"]
        self.known_drives = declared.get("hardware_drives") or []
        self.old, self.proof, self.shown = old, proof, shown
        self.command = f"autark8s host replace-drive {self.host}"
        self.arrays = {}

    def run(self):
        refusals = self._scope() or self._unread() or self._inactive() or self._one_drive()
        if refusals:
            return self._result([], refusals)
        self.arrays = {name: array for name, array in self.reading["arrays"].items() if self._is_system(array)}
        if self.old is None:
            return self._result(self._drive_lines() + self._array_lines() + ["", *self._advice()])
        good = next(drive for drive in self.drives if drive != self.old)
        take_out = {"good": self._shown(good), "old": self._shown(self.old), "steps": self._steps(good)}
        refusals = self._other(take_out) or self._no_good_copy(good) or self._resync() or self._no_start(good)
        lines = self._drive_lines(good) + self._array_lines() + self._warnings(good)
        if refusals:
            return self._result(lines, refusals)
        steps = [f"  {step['member']} leaves {self._title(step['array'])}" for step in take_out["steps"]]
        lines += (
            ["", "To do:", *steps]
            if steps
            else ["", f"{self.old} is in no array of the system: nothing is left to take out."]
        )
        return self._result(lines, take_out=take_out)

    def _result(self, lines, refusals=(), take_out=None):
        return {"lines": lines, "refusals": list(refusals), "take_out": take_out, "fill": None}

    # What the command doesn't cover, and what could not be read.

    def _scope(self):
        """Refuses a host or a drive this command is not made for."""
        by_hand = f"Follow {BY_HAND} by hand"
        name = (self.storage.get("system") or {}).get("on")
        arrays = self.storage.get("arrays") or {}
        self.drives = (arrays.get(name) or {}).get("drives") or []
        if not self.drives:
            return [f"the system of {self.host} is not on an array: this command is for a mirrored system"]
        if len(self.drives) != 2:
            return [
                f"the system of {self.host} is on {len(self.drives)} drives, and this command knows a mirror of two. {by_hand}"
            ]
        for other, array in arrays.items():
            shared = [drive for drive in array["drives"] if drive in self.drives]
            if other != name and shared:
                return [f"{shared[0]} is also in the array {other}, which this command does not cover. {by_hand}"]
        if self.old is not None and self.old not in self.drives:
            return [
                f"{self.old} is not a drive of the system array of {self.host}, which has {' and '.join(self.drives)}"
            ]
        if self.reading["firmware"] == "uefi" and self.reading["installimage"]:
            return [
                f"{self.host} was installed by Hetzner's installimage and starts with UEFI, which this command does not know. {by_hand}"
            ]
        return []

    def _unread(self):
        return [f"can't read {problem}" for problem in self.reading["problems"]]

    def _inactive(self):
        """Refuses an array of the system that is not started. One that the new drive brought along is erased with it."""
        disks = [self._disk(drive) for drive in self.drives]
        brought = self._disk(self.new) if self.new else None
        return new_drive.not_started(self.reading, [disk for disk in disks if disk and disk != brought])

    def _one_drive(self):
        """Refuses a host file whose two ids are names of one drive."""
        first, second = (self.reading["links"].get(drive) for drive in self.drives)
        if first is None or first != second:
            return []
        return [
            f"the host file names one drive twice: {self.drives[0]} and {self.drives[1]} are both {first}. "
            f"Put the id of the other drive in topology/hosts/{self.host}.yaml"
        ]

    # The drives and the arrays.

    def _disk(self, drive):
        name = self.reading["links"].get(drive)
        return self.reading["disks"].get(name) if name else None

    def _shown(self, drive):
        return {"id": drive, "disk": self._disk(drive)}

    def _parts(self, drive):
        disk = self._disk(drive)
        return [part["name"] for part in disk["partitions"]] if disk else []

    def _is_system(self, array):
        parts = [part for drive in self.drives for part in self._parts(drive)]
        return any(member in parts for member in array["members"])

    def _members(self, array, drive):
        parts = self._parts(drive)
        return {
            name: member
            for name, member in self.arrays[array]["members"].items()
            if name in parts and not member["gone"]
        }

    def _whole(self, array, drive):
        """Returns the drive's member that has a whole copy of the array, or nothing."""
        for name, member in self._members(array, drive).items():
            states = member["state"].split(",")
            if "in_sync" in states and "faulty" not in states:
                return name
        return None

    def _lacks(self, drive):
        return [array for array in self.arrays if not self._whole(array, drive)]

    def _steps(self, good):
        """Returns each member that goes: the old drive's, and those whose drive is gone."""
        steps = []
        for array in self.arrays:
            good_member = self._whole(array, good)
            old = self._members(array, self.old)
            for name, member in self.arrays[array]["members"].items():
                if good_member and (name in old or member["gone"]):
                    steps.append({"array": array, "member": name, "gone": member["gone"], "good_member": good_member})
        return steps

    # Why nothing may be written.

    def _other(self, take_out):
        """Refuses drives that are not the ones the person said yes to."""
        if not self.shown:
            return []
        changed = []
        for role in self.roles:
            before, now = self.shown[role]["disk"], take_out[role]["disk"]
            if (before is None) != (now is None) or (now and any(before[key] != now[key] for key in IDENTITY)):
                changed.append(
                    f"{take_out[role]['id']} is no longer the drive that was shown. Look again: {self.command}"
                )
        return changed

    def _no_good_copy(self, good):
        """Refuses unless the drive that would stay has a whole copy of every array."""
        lacks = self._lacks(good)
        if not self.arrays:
            return ["neither drive has a part of an array: this is not the mirror the host file describes"]
        if not lacks:
            return self._odd_arrays()
        if self._lacks(self.old):
            return [self._split()]
        return [
            f"{self.old} is the drive {self.host} runs on, and it has to stay. "
            f"{good} is the one with parts missing: {self._titles(lacks)}"
        ]

    def _odd_arrays(self):
        """Refuses an array that is no running mirror of two."""
        odd = []
        for name, array in self.arrays.items():
            if array["level"] != "raid1" or array["slots"] != 2:
                odd.append(
                    f"{self._title(name)} is a {array['level']} of {array['slots']}, and this command knows a mirror of two"
                )
            elif array["state"] not in RUNNING:
                odd.append(f"{self._title(name)} is not running: it is {array['state']}")
        return odd

    def _split(self):
        only = [
            f"{self._titles(self._lacks(other))} only on {drive}" for drive, other in (self.drives, self.drives[::-1])
        ]
        return (
            f"neither drive is whole: {' and '.join(only)}. If both drives still work, add the missing parts back: {DEGRADED}. "
            "If not, install the host again, and the apps restore"
        )

    def _compared(self):
        """Names the arrays whose two drives are compared after a crash, and how far that is."""
        return ", ".join(
            f"{self._title(name)}{self._far(name)}"
            for name, array in self.arrays.items()
            if array["action"] == "resync" or array["resync_start"] != "none"
        )

    def _resync(self):
        """Refuses while the two drives are compared: until then nothing says which has the newer data."""
        if not self._compared():
            return []
        return [
            f"after a crash the server still compares its two drives: {self._compared()}. Run the same command again when that has ended"
        ]

    def _no_start(self, good):
        """Refuses unless `host prove mirror` said that the drive that stays can start the host."""
        if self.proof and self.proof["passed"]:
            return []
        said = self.proof["said"] if self.proof else "it was not asked"
        if self.proof and self.proof["boot"]:
            return [
                f"{self.host} would not come up again after the swap, for which it is switched off: {said}. "
                f"Put the boot loader on {good}, as {BY_HAND}#the-boot-loader-on-the-drive-that-stays says, and give the same command again"
            ]
        return [f"nothing shows that {self.host} can run on {good} alone: {said}"]

    # What a person reads.

    def _title(self, array):
        on = self._on(array)
        return f"{array} ({on})" if on else array

    def _titles(self, arrays):
        return ", ".join(self._title(array) for array in arrays)

    def _on(self, array):
        """Returns what is on an array: where it is mounted, or its volume group."""
        found, below = [], [array]
        for device in below:
            found += [target for target, source in self.reading["mounts"].items() if source == device]
            node = self.reading["mappings"].get(device) or self.arrays.get(device) or {}
            below += [holder for holder in node.get("holders", []) if holder not in below]
        system = [target for target in SYSTEM_MOUNTS if target in found]
        if system:
            return system[0]
        names = [(self.reading["mappings"].get(device) or {}).get("name", "") for device in below]
        groups = [
            group
            for group, declared in (self.storage.get("volume_groups") or {}).items()
            if declared["on"] == self.storage["system"]["on"]
        ]
        for group in groups:
            if _active(group, names):
                return group
        return groups[0] if len(groups) == 1 else ""

    def _far(self, array):
        done, _, total = (self.arrays[array]["completed"] or "").partition(" / ")
        if done.isdigit() and total.isdigit() and int(total):
            return f" {100 * int(done) // int(total)}%"
        return " waits for its turn"

    def _describe(self, drive):
        disk = self._disk(drive)
        if not disk:
            return f"{drive}: gone from the server"
        gib = disk["size"] / 2**30
        model = f"{disk['model']}, " if disk["model"] else ""
        return f"{drive}: {disk['name']}, {model}serial {disk['serial'] or 'unknown'}, {gib:.0f} GiB"

    def _drive_lines(self, good=None):
        if good is None:
            return ["The drives of the system:", *(f"  {self._describe(drive)}" for drive in self.drives)]
        return [f"This one goes: {self._describe(self.old)}", f"This one stays: {self._describe(good)}"]

    def _array_lines(self):
        lines = ["", "The arrays:"]
        for name, array in self.arrays.items():
            states = [f"{member} {self._state(data)}" for member, data in array["members"].items()]
            busy = f"; {array['action']}{self._far(name)}" if array["action"] in ("resync", "recover") else ""
            lines.append(f"  {self._title(name)}: {', '.join(states)}{busy}")
        return lines

    @staticmethod
    def _state(member):
        states = member["state"].split(",")
        for state, words in (("faulty", "failed"), ("in_sync", "whole")):
            if state in states:
                return f"{words}, its drive gone" if member["gone"] else words
        return "being copied"

    def _warnings(self, good, drives=None):
        """Says what a swap loses, and what is lost already. Neither is a refusal."""
        found = []
        for drive in drives or (self.old, good):
            disk = self._disk(drive)
            if not disk:
                found.append(f"{drive} can't be looked at: nobody knows whether it held anything outside the mirror")
                continue
            running = [array["uuid"] for array in self.arrays.values() if array["uuid"]]
            in_arrays = [member for array in self.reading["arrays"].values() for member in array["members"]]
            for part in disk["partitions"]:
                if (
                    part["name"] not in in_arrays
                    and part["type"] != boot_loader.BIOS_BOOT
                    and part["array_uuid"] not in running
                ):
                    found.append(f"{part['name']} on {drive} is in no array: it has no copy on the other drive")
        found += [f"{lost} can't be read on {good}: that data is lost" for lost in self._lost(good)]
        return ["", "Know before you go on:", *(f"  {line}" for line in found)] if found else []

    def _lost(self, good):
        """Returns how much of which array is known to be unreadable on the good drive."""
        found = []
        for array in self.arrays:
            member = self.arrays[array]["members"].get(self._whole(array, good))
            if member and (member["unreadable"] or member["unreadable_cut"]):
                least = "at least " if member["unreadable_cut"] else ""
                found.append(f"{least}{member['unreadable'] / 1024:.0f} KiB of {self._title(array)}")
        return found

    # No flag: the first of these that fits.

    def _advice(self):
        first, second = self.drives
        copying = [name for name, array in self.arrays.items() if array["action"] == "recover"]
        stranger = self._stranger()
        if not self.arrays:
            return [f"Neither drive has a part of an array. {BY_HAND} has the way on."]
        if not stranger and self._compared():
            return [
                f"After a crash the server compares its two drives: {self._compared()}. Until that has ended, no drive can be taken out. Then look again:",
                f"  {self.command}",
            ]
        if stranger or (copying and all(self._full(array) for array in self.arrays)):
            return self._being_copied(copying, stranger)
        if not self._lacks(first) and not self._lacks(second):
            return [
                "Nothing is missing. To take out a drive that reports errors, name it:",
                *(f"  {self.command} --old {drive}" for drive in self.drives),
            ]
        if self._lacks(first) and self._lacks(second):
            return [self._split()[0].upper() + self._split()[1:] + "."]
        bad = first if self._lacks(first) else second
        begun = self._stranger(any)
        if begun:
            return [
                "A new drive is being filled. Give the command that started it again: another id of the drive is refused. "
                "With the id offered here, it is:",
                *self._fill_commands(begun),
            ]
        if self._left(bad):
            return self._still_there(bad)
        return self._after_removal(bad)

    def _full(self, array):
        return len([member for member in self.arrays[array]["members"].values() if not member["gone"]]) == 2

    def _offered(self):
        """Returns the id to offer for each drive, by its kernel name: the one `host add` would write. A CD-ROM has none."""
        ids = {}
        for link, name in self.reading["links"].items():
            if not name.startswith("sr") and (name not in ids or _rank(link) < _rank(ids[name])):
                ids[name] = link
        return ids

    def _fill_commands(self, name):
        return [f"  {self.command} --new {self._offered()[name]}"]

    def _stranger(self, how_many=all):
        """Returns the drive outside the host file's mirror that has a member in every array, or in any, or nothing."""
        for link, name in self.reading["links"].items():
            parts = self._parts(link)
            mine = [self._disk(drive) for drive in self.drives]
            if self.reading["disks"][name] in mine or not parts:
                continue
            if how_many(any(member in parts for member in array["members"]) for array in self.arrays.values()):
                return name
        return None

    def _being_copied(self, copying, stranger):
        lines = [f"{self._title(array)} is being copied:{self._far(array)}" for array in copying] or [
            "Every array has both its parts."
        ]
        if stranger:
            missing = next((drive for drive in self.drives if self._lacks(drive)), self.drives[1])
            new = self._offered()[stranger]
            lines.append(
                f"In topology/hosts/{self.host}.yaml, put {new} in the place of {missing}, then run autark8s host pull {self.host}."
            )
        return [*lines, f"When every copy has ended: autark8s host prove mirror {self.host}"]

    def _left(self, bad):
        """Returns whether an array still has a member of that drive, or one whose drive is gone."""
        return any(
            self._members(array, bad) or any(m["gone"] for m in self.arrays[array]["members"].values())
            for array in self.arrays
        )

    def _still_there(self, bad):
        lines = [f"{bad} lacks its part of {self._titles(self._lacks(bad))}."]
        if not self._disk(bad):
            return [f"{bad} is gone from the server. Go on with:", f"  {self.command} --old {bad}"]
        return [
            *lines,
            f"The drive failed: {self.command} --old {bad}",
            f"The drive works, and the array only lost its part: add it back, {DEGRADED}",
            f"It is a new drive, and filling it was cut off: {self.command} --new {bad}",
        ]

    def _after_removal(self, bad):
        fresh = [link for name, link in self._offered().items() if not self._in_use(name)]
        again = f"  {self.command} --old {bad}"
        unnamed = [
            f"{name} has no name in /dev/disk/by-id that a host file takes, so no command fills it."
            for name in sorted(self.reading["disks"])
            if name not in self.reading["links"].values() and not name.startswith("sr") and not self._in_use(name)
        ]
        if not fresh:
            return [
                f"No array has a part of {bad}. This proves that the other drive can start the server, and says which one to have swapped:",
                again,
                *unnamed,
            ]
        return [
            f"No array has a part of {bad}, and the host file does not name these drives of the server:",
            *(f"  {self._describe(link)}" for link in fresh),
            "If one is the replacement, fill it:",
            *(f"  {self.command} --new {link}" for link in fresh),
            "If none is:",
            again,
            *unnamed,
        ]

    def _in_use(self, name):
        parts = [name, *(part["name"] for part in self.reading["disks"][name]["partitions"])]
        known = [self._disk(drive) for drive in [*self.known_drives, *self.drives]]
        used = [member for array in self.reading["arrays"].values() for member in array["members"]]
        return self.reading["disks"][name] in known or any(
            part in used or part in self.reading["mounts"].values() for part in parts
        )


class _FillPlan(_Plan):
    """The plan to fill a new drive from the good one."""

    roles = ("good", "new")

    def __init__(self, reading, declared, new, proof, shown):
        super().__init__(reading, declared, None, proof, shown)
        self.new = new

    def run(self):
        failed = drive_steps.failed(self.reading, self.new)
        refusals = (
            self._scope() or ([failed] if failed else []) or self._unread() or self._inactive() or self._one_drive()
        )
        if refusals:
            return self._result([], refusals)
        self.arrays = {name: array for name, array in self.reading["arrays"].items() if self._is_system(array)}
        good = drive_steps.good_drive(self.reading, self.drives, self.new)
        if good is None:
            return self._result([], self._no_source())
        parts = self._parts(good)
        self.arrays = {n: array for n, array in self.arrays.items() if any(m in parts for m in array["members"])}
        fill = {"good": self._shown(good), "new": self._shown(self.new), "drives": self.drives}
        refusals = (
            self._other(fill)
            or self._odd_arrays()
            or new_drive.why_not(self.reading, self.drives, good, self.new)
            or self._unproven(good)
        )
        if refusals:
            return self._result([], refusals)
        good_disk, disk = fill["good"]["disk"], fill["new"]["disk"]
        ours = new_drive.has_table(good_disk, disk, self.new)
        self.rows = drive_steps.members(self.reading, good_disk, disk if ours else {"partitions": []})
        steps = self._to_do(good, good_disk, disk, ours)
        erases = not ours or bool(drive_steps.contents(self.reading, good, self.new))
        # A real run erases only when that was shown.
        fill["erases"] = self.shown["erases"] if self.shown else erases
        plan = self._result(self._fill_lines(good, steps, ours))
        lost = self._lost(good)
        return plan | {
            "fill": fill,
            "steps": steps,
            # A boot loader that stays different is said in end.
            "left": [step for step in steps if step != WRITE_LOADER],
            "comparing": self._compared() if drive_steps.comparing(self.reading, good_disk) else "",
            "copying": self._copying(),
            "end": self._end(good),
            "lost": lost,
        }

    def _no_source(self):
        """Says why there is nothing to copy from."""
        if not self._disk(self.new):
            return [f"{self.new} is not a drive of the server"]
        if not self.arrays:
            return ["neither drive has a part of an array: this is not the mirror the host file describes"]
        for drive in self.drives:
            if self._disk(drive) == self._disk(self.new) and not self._lacks(drive):
                return [f"{self.new} holds the system. Name the new drive"]
        return [self._split()]

    def _unproven(self, good):
        """Refuses a run that would write without the proof that the good drive can start the host."""
        if not self.shown or (self.proof and self.proof["passed"]):
            return []
        return [
            f"nothing shows that {self.host} can start from {good}: {(self.proof or {}).get('said', 'it was not asked')}"
        ]

    def _to_do(self, good, good_disk, disk, ours):
        """Returns a line for each step that is left."""
        steps = []
        if drive_steps.contents(self.reading, good, self.new):
            steps.append(f"erase what is on {self.new}")
        if not ours:
            steps.append("give it the partitions of the good drive")
        boot = self.reading.get("boot") or {}
        kinds = boot_loader.loaders(self.reading["firmware"], good_disk)
        if "grub" in kinds and not (boot and boot_loader.same_grub(boot["grub"])):
            steps.append(WRITE_LOADER)
        steps += [f"copy {self._title(name)}" for name, row in self.rows.items() if row["state"] is None]
        if "entry" in kinds and self._entry_left(boot, good_disk, disk):
            steps.append("put it in the firmware's boot order")
        if steps in ([], [WRITE_LOADER]):
            left = drive_steps.next_join(self.reading, good, self.new, True)
            if left and left["does"] == "wait":
                steps.append(f"wait until {self._title(left['array'])} is whole on both drives")
        return steps

    def _entry_left(self, boot, good_disk, disk):
        efi = next((row for row in self.rows.values() if row["on"] == "/boot/efi"), None)
        if not boot or not efi or not efi["new"]:
            return True
        guids = {part["name"]: part["guid"] for part in good_disk["partitions"] + disk["partitions"]}
        ids = drive_steps.partition_ids(self.reading)
        return boot_loader.next_entry(boot["entries"], ids, guids[efi["good"]], guids[efi["new"]]) is not None

    def _copying(self):
        return [
            f"{self._title(name)}{self._far(name)}"
            for name, row in self.rows.items()
            if row["state"] is not None and "in_sync" not in row["state"].split(",")
        ]

    # What a person reads.

    def _fill_lines(self, good, steps, ours):
        contents = drive_steps.contents(self.reading, good, self.new)
        lines = [f"Copied from: {self._describe(good)}", f"Filled:      {self._describe(self.new)}"]
        lines += self._array_lines() + self._warnings(good, [good])
        if contents:
            lines += ["", f"This is on {self.new}, and will be erased:", *(f"  {line}" for line in contents)]
            lines.append("  Content that no tool here recognises is not listed, and goes too.")
        elif not ours:
            lines += ["", f"Nothing that a tool here recognises is on {self.new}."]
        if self._compared():
            lines += ["", f"First the server ends comparing its two drives after a crash: {self._compared()}"]
        if not steps:
            return [*lines, "", f"{self.new} has every part of the system: nothing is left to do."]
        return [
            *lines,
            *("", "To do:"),
            *(f"  {step}" for step in steps),
            *("", f"Don't reboot {self.host} before the command says that you may."),
        ]

    def _end(self, good):
        """Returns what to say once every step is done."""
        boot = self.reading.get("boot") or {}
        notes = []
        if boot.get("grub") and not boot_loader.same_grub(boot["grub"]):
            notes.append(
                f"The boot loader on {self.new} is not the one of {good}, so the server may not start from it: "
                f"write it as {BY_HAND}#8-put-the-boot-loader-on-the-new-drive says."
            )
        if boot.get("entries"):
            guids = [part["guid"] for part in self._disk(good)["partitions"]]
            ids = drive_steps.partition_ids(self.reading)
            dead = {e["number"] for guid in guids for e in boot_loader.dead_entries(boot["entries"], ids, guid)}
            if dead:
                notes.append(
                    f"These boot entries may be of drives that are gone, and were left: {', '.join(sorted(dead))}. "
                    f"{BY_HAND}#8-put-the-boot-loader-on-the-new-drive says how to delete one."
                )
        lines = notes or [f"{self.host} can start from either drive, and may be rebooted."]
        if self._copying():
            lines += [
                f"Still being copied, while the server works: {', '.join(self._copying())}",
                "When that has ended, give the same command again: it then says whether every place could be read.",
            ]
        for group in self._not_started():
            lines.append(
                f"The volume group {group} has no active volume. If one is missing, {BY_HAND}#3-the-provider-replaces-the-drive says how to start it."
            )
        lines.append("Then:")
        # The array takes the names `host pull` writes, whichever it has now.
        offered = self._offered()
        replaced = next(drive for drive in self.drives if drive != good)
        for held, drive in ((replaced, self.new), (good, good)):
            name = offered[self.reading["links"][drive]]
            if held != name:
                lines.append(f"  in topology/hosts/{self.host}.yaml, put {name} in the place of {held}")
        return [
            *lines,
            f"  autark8s host pull {self.host}",
            f"  autark8s host prove mirror {self.host}, when every copy has ended",
        ]

    def _not_started(self):
        """Returns the host file's volume groups of which no volume is active."""
        names = [mapping["name"] for mapping in self.reading["mappings"].values()]
        return [group for group in self.storage.get("volume_groups") or {} if not _active(group, names)]


def _rank(link):
    """Ranks a by-id name of a drive as `host add` picks one: a name it never writes is last, after wwn- and scsi-."""
    if link.startswith(("nvme-eui.", "nvme-nvme.")) or (link[-1].isdigit() and link[-2:-1] == "_"):
        return 3
    if link.startswith("scsi-"):
        return 2
    return 1 if link.startswith("wwn-") else 0


def _active(group, names):
    """Says whether one of these mappings is a volume of the group: LVM doubles a hyphen of a name, and sets one between the two."""
    return any(name.startswith(group.replace("-", "--") + "-") for name in names)


class FilterModule:
    """The replace_drive_plan filter."""

    def filters(self):
        return {"replace_drive_plan": replace_drive_plan}
