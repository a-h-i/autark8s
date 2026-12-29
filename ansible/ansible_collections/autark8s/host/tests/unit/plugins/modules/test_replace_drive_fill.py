# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""The replace_drive module erasing a drive and giving it a table, against a host made of files. vda is the good drive, vdc the new one."""

import copy
import fcntl
import os
import re
import shutil
import subprocess

import pytest
from ansible_collections.autark8s.host.plugins.module_utils import drive_steps, new_drive
from ansible_collections.autark8s.host.plugins.modules import replace_drive
from ansible_collections.autark8s.host.tests.unit.plugins.replace_drive_host import (
    BIOS_BOOT,
    GOOD,
    NEW,
    OLD,
    RAID,
    FakeHost,
    group_uuid,
    write,
)

DECLARED = {"drives": [GOOD, OLD], "others": {}, "groups": ["vms"]}
OWN = [("/dev/dm-0", "aa-1", "system", group_uuid("system")), ("/dev/dm-2", "aa-2", "vms", group_uuid("vms"))]
THEIRS = "f" * 32


class Server:
    """The host with S2 gone and a used drive in its place, and tools that change its files as the real ones change a server."""

    def __init__(self, root):
        self.fake = FakeHost(root)
        self.root = str(root)
        self.writes, self.before, self.signatures, self.fails = [], {}, {}, {}
        self.nested, self.verified = [], "No problems found."
        self.fake.pull("vdb")
        for array, part in (("md125", "vdb4"), ("md126", "vdb2"), ("md127", "vdb3")):
            self.fake.without_member(array, part)
        self.fake.drive("vdc", NEW, 11, parts=(1, 2, 5))
        for number in (1, 2, 5):
            self.fake.udev[f"vdc{number}"] = {"ID_PART_ENTRY_UUID": f"theirs-{number}", "ID_PART_ENTRY_TYPE": "x"}
        os.truncate(self.path("dev/vdc"), 14 * 2**30)

    def path(self, name):
        return os.path.join(self.root, name)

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
        if tool in ("dmsetup", "pvs", "udevadm"):
            if argv[:2] == ["udevadm", "settle"]:
                return 0, "", ""
            done = subprocess.run([self.path(f"bin/{tool}")], capture_output=True, text=True, check=False)
            return done.returncode, done.stdout, done.stderr
        if argv[:2] == ["wipefs", "--json"]:
            rows = ", ".join(f'{{"type": "{kind}"}}' for kind in self.signatures.get(target, []))
            return 0, f'{{"signatures": [{rows}]}}' if rows else "", ""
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
        self.writes.append(f"{tool} {target} -> {self.drive_of(target)}")
        if tool in self.fails:
            return
        if tool == "vgchange":
            shutil.rmtree(self.path("sys/block/dm-9"))
            os.unlink(self.path("sys/block/md9/holders/dm-9"))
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
            start, size = (
                open(self.path(f"sys/block/{name}/{name}{number}/{file}"), encoding="utf-8").read().strip()
                for file in ("start", "size")
            )
            kind = BIOS_BOOT if number == 1 else RAID
            lines.append(f"/dev/{name}{number} : start={start}, size={size}, type={kind.upper()}, uuid=0A-{number}")
        return "\n".join(lines) + "\n"

    def shown(self):
        reading = replace_drive.Host(self.root, self.run).read_for_new(NEW)
        assert new_drive.why_not(reading, DECLARED, GOOD, NEW) == []
        drives = {drive: {"id": drive, "disk": reading["disks"][reading["links"][drive]]} for drive in (GOOD, NEW)}
        return {"good": drives[GOOD], "new": drives[NEW], "declared": DECLARED}

    def contents(self):
        return drive_steps.contents(replace_drive.Host(self.root, self.run).read_for_new(NEW), GOOD, NEW)

    def fill(self, shown):
        """Runs the module; before its reading number n, self.before[n] changes the host."""
        host = replace_drive.Host(self.root, self.run)
        readings, read = [], host.read_for_new

        def read_for_new(new):
            readings.append(new)
            self.before.get(len(readings), lambda: None)()
            return read(new)

        host.read_for_new = read_for_new
        return replace_drive.fill_drive(host, copy.deepcopy(shown))

    def stopped(self, shown):
        with pytest.raises(replace_drive.Stop) as stop:
            self.fill(shown)
        assert all(write.endswith("-> vdc") for write in self.writes), self.writes
        return str(stop.value)


@pytest.fixture(name="server")
def one_drive_and_a_used_one(tmp_path, monkeypatch):
    server = Server(tmp_path)
    monkeypatch.setenv("PATH", f"{tmp_path}/bin", prepend=os.pathsep)
    server.use()
    return server


ERASED = [
    "vgchange md9 -> vdc",
    "mdadm md9 -> vdc",
    "wipefs vdc1 -> vdc",
    "wipefs vdc2 -> vdc",
    "wipefs vdc5 -> vdc",
    "wipefs vdc -> vdc",
]
TABLE = "sfdisk vdc -> vdc"


def test_scenario_6_a_used_drive_is_erased_from_the_top_and_gets_the_good_drives_partitions(server):
    assert server.contents() == [
        "partition vdc1, 2.0 GiB: ext4",
        "partition vdc2, 2.0 GiB: linux_raid_member",
        "partition vdc5, 2.0 GiB: xfs",
        f"array md9 (99999999{'0' * 24}), without 1 of its drives",
        f"volume group vms ({THEIRS})",
    ]
    done = server.fill(server.shown())
    assert server.writes == [*ERASED, TABLE]
    assert done[-1] == "write the partition table of vdc"
    disks = replace_drive.Host(server.root, server.run).read_for_new(NEW)["disks"]
    assert new_drive.has_table(disks["vda"], disks["vdc"], NEW)


def test_scenario_9_given_again_it_does_nothing(server):
    server.fill(server.shown())
    server.writes.clear()
    assert (server.fill(server.shown()), server.writes, server.contents()) == ([], [], [])


@pytest.mark.parametrize("cut", range(1, len(ERASED) + 1))
def test_scenario_9_cut_off_after_any_write_the_same_command_goes_on(server, cut):
    def power_cut():
        raise KeyboardInterrupt

    server.before[cut + 1] = power_cut
    with pytest.raises(KeyboardInterrupt):
        server.fill(server.shown())
    assert server.writes == ERASED[:cut]
    server.before.clear()
    server.fill(server.shown())
    assert server.writes == [*ERASED, TABLE]


@pytest.mark.parametrize("state", ["spare", "in_sync"])
def test_scenario_9_what_was_copied_is_never_erased(server, state):
    server.fill(server.shown())
    server.writes.clear()
    server.fake.member("md126", "vdc2", state)
    server.signatures.update(vdc2=["linux_raid_member"], vdc3=["ext4"])
    assert server.contents() == ["partition vdc3, 2.0 GiB: ext4"]
    server.fill(server.shown())
    assert server.writes == ["wipefs vdc3 -> vdc"]


def test_what_the_new_partitions_bring_back_is_cleared_but_for_the_bios_boot_partition(server):
    server.brought_back = {"vdc1": ["ext4"], "vdc3": ["LVM2_member"]}
    server.fill(server.shown())
    assert server.writes == [*ERASED, TABLE, "wipefs vdc3 -> vdc"]


# Scenario 7: between the yes and any write, the drive comes into use or its name moves.


def moved(server):
    """The name of the new drive now names the data drive vdd, blank and as big: every other rule would let it be erased."""
    server.fake.drive("vdd", "virtio-VMOTHER", 12, parts=(), serial=NEW.split("-")[1])
    link = server.path(f"dev/disk/by-id/{NEW}")
    os.unlink(link)
    os.symlink("../../vdd", link)


def swapped(server):
    write(server.root, "sys/block/vdc/diskseq", "12")


CHANGES = {
    "mounted": (lambda s: s.fake.mounts("/ /dev/dm-1", "/mnt /dev/vdc"), "is in use: vdc is mounted at /mnt"),
    "swapped to": (lambda s: write(s.root, "proc/swaps", "Filename Type\n/dev/vdc partition"), "swaps to vdc"),
    "its name moved": (moved, "is no longer the drive that was shown"),
    "another drive in its place": (swapped, "is no longer the drive that was shown"),
    "no answer": (lambda s: write(s.root, "proc/self/mountinfo", ""), "can't read"),
    "LVM fails": (lambda s: write(s.root, "pvs-fails", "x"), "can't read pvs"),
}


@pytest.mark.parametrize("change", CHANGES)
@pytest.mark.parametrize("reading", range(1, len(ERASED) + 4))
def test_scenario_7_and_8_a_change_before_any_write_stops_it_there(server, change, reading):
    happens, words = CHANGES[change]
    shown = server.shown()
    server.before[reading] = lambda: happens(server)
    assert words in server.stopped(shown)
    # Each write follows its own reading; before the table there are two more.
    assert server.writes == ERASED[: reading - 1]


def test_scenario_9_two_runs_at_once(server):
    shown = server.shown()
    with open(server.path("run/autark8s-replace-drive.lock"), "w", encoding="utf-8") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        assert "another run works on this server's drives" in server.stopped(shown)
    assert server.writes == []


def test_a_partition_with_a_table_of_its_own_inside_stops_it(server):
    server.nested = ["vdc1"]
    said = server.stopped(server.shown())
    assert "vdc1 is as it was after the step: erase" in said and "step 4 of the procedure" in said
    assert server.writes == ERASED[:3]


@pytest.mark.parametrize("tool, count", [("vgchange", 1), ("mdadm", 2), ("wipefs", 3), ("sfdisk", 7)])
def test_scenario_8_a_tool_that_fails_stops_it(server, tool, count):
    server.fails[tool] = (1, "", "Device or resource busy")
    assert "failed: Device or resource busy" in server.stopped(server.shown())
    assert len(server.writes) == count


@pytest.mark.parametrize("cut", ["", "label: gpt\n", "line 4", "uuid"])
def test_scenario_8_a_table_of_the_good_drive_that_was_not_read_whole_is_not_written(server, monkeypatch, cut):
    dump = server.dump("vda")
    text = {"line 4": dump[: dump.index("/dev/vda4")], "uuid": dump.replace("uuid=0A-3", "")}.get(cut, cut)
    monkeypatch.setattr(server, "dump", lambda name: text)
    assert "can't read the good drive's partition table" in server.stopped(server.shown())
    assert server.writes == ERASED


def test_a_table_whose_second_copy_is_lost_is_written_again_but_never_under_a_member(server):
    server.fill(server.shown())
    server.writes.clear()
    with open(server.path("dev/vdc"), "r+b") as file:
        file.seek(14 * 2**30 - 512)
        file.write(b"\0" * 8)
    server.fill(server.shown())
    assert server.writes == [TABLE]
    server.fake.member("md126", "vdc2", "spare")
    server.verified = "Problem: the CRC is invalid"
    assert "its partitions are in use already" in server.stopped(server.shown())
    assert server.writes == [TABLE]


def test_a_host_without_a_tool_names_the_command_that_brings_it(server, monkeypatch):
    monkeypatch.setattr(shutil, "which", lambda tool: None if tool == "sgdisk" else tool)
    reading = replace_drive.Host(server.root, server.run).read_for_new(NEW)
    said = new_drive.why_not(reading, DECLARED, GOOD, NEW)
    assert said == ["can't read the drives without sgdisk: autark8s host configure installs it"]
