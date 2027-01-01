# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""The replace_drive module filling a drive, against a host made of files. vda is the good drive, vdc the new one."""

import copy
import fcntl
import json
import os
import shutil
from unittest import mock

import pytest
from ansible.module_utils.basic import AnsibleModule
from ansible.module_utils.testing import patch_module_args
from ansible_collections.autark8s.host.plugins.module_utils import boot_loader, drive_steps, new_drive
from ansible_collections.autark8s.host.plugins.modules import replace_drive
from ansible_collections.autark8s.host.tests.unit.plugins.replace_drive_host import (
    GOOD,
    LOADER,
    NEW,
    OLD,
    ServerInUse,
    write,
    RAID,
)

DRIVES = [GOOD, OLD]


class Server(ServerInUse):
    """The stand-in server, with the module run on it."""

    def shown(self):
        reading = replace_drive.Host(self.root, self.run).read_for_new(NEW)
        assert new_drive.why_not(reading, DRIVES, GOOD, NEW) == []
        drives = {drive: {"id": drive, "disk": reading["disks"][reading["links"][drive]]} for drive in (GOOD, NEW)}
        return {"good": drives[GOOD], "new": drives[NEW], "drives": DRIVES, "erases": True}

    def contents(self):
        return drive_steps.contents(replace_drive.Host(self.root, self.run).read_for_new(NEW), GOOD, NEW)

    def fill(self, shown, again=False):
        """Runs the module; before its reading number n, self.before[n] changes the host. Returns what was done."""
        host = replace_drive.Host(self.root, self.run)
        read, self.readings, self.waiting = host.read_for_new, 0, None

        def read_for_new(new):
            self.readings += 1
            self.before.get(self.readings, lambda: None)()
            return read(new)

        host.read_for_new = read_for_new
        with mock.patch.object(replace_drive.time, "sleep", self.tick):
            patience = 30 if self.copies else 0.05
            done, self.waiting = replace_drive.fill_drive(host, copy.deepcopy(shown) | {"again": again}, patience)
        return done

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
    "dmsetup dm-9 -> vdc",
    "mdadm md9 -> vdc",
    "wipefs vdc1 -> vdc",
    "wipefs vdc2 -> vdc",
    "wipefs vdc5 -> vdc",
    "wipefs vdc -> vdc",
]
TABLE = "sfdisk vdc -> vdc"
GRUB = "grub2-install vdc -> vdc"
MEMBERS = ["mdadm vdc2 -> vdc", "mdadm vdc3 -> vdc", "mdadm vdc4 -> vdc"]
ALL = [*ERASED, TABLE, GRUB, *MEMBERS]


def test_scenario_6_a_used_drive_is_erased_from_the_top_and_gets_the_good_drives_partitions(server):
    assert server.contents() == [
        "partition vdc1, 2.0 GiB: ext4",
        "partition vdc2, 2.0 GiB: linux_raid_member",
        "partition vdc5, 2.0 GiB: xfs",
        "array md9, without 1 of its drives",
        "volume vms-theirs",
    ]
    done = server.fill(server.shown())
    assert server.writes == ALL
    assert (done[6], done[-1], server.waiting) == ("write the partition table of vdc", "add vdc4 md125", None)
    disks = replace_drive.Host(server.root, server.run).read_for_new(NEW)["disks"]
    assert new_drive.has_table(disks["vda"], disks["vdc"], NEW)


def test_scenario_6_a_used_drive_whose_array_never_started_is_erased_too(server):
    shutil.rmtree(server.path("sys/block/dm-9"))
    server.fake.not_started("md9")
    assert "array md9" in server.contents()
    server.fill(server.shown())
    assert server.writes == ALL[1:]


def test_an_array_of_the_system_that_went_inactive_since_it_was_shown_stops_before_any_write(server):
    server.before[2] = lambda: server.fake.not_started("md125")
    assert "md125 is not running: it is inactive" in server.stopped(server.shown())
    assert server.writes == []


def test_the_new_table_may_start_as_early_as_the_good_drives(server):
    given, write_one = [], server.write

    def write(tool, argv, target, data):
        given.append(data)
        write_one(tool, argv, target, data)

    server.write = write
    server.fill(server.shown())
    assert "first-lba: 2048" in next(data for data in given if data).splitlines()


def test_scenario_9_given_again_it_does_nothing(server):
    server.fill(server.shown())
    server.writes.clear()
    assert (server.fill(server.shown()), server.writes, server.contents()) == ([], [], [])


@pytest.mark.parametrize("cut", range(1, len(ALL)))
def test_scenario_9_cut_off_after_any_write_the_same_command_goes_on(server, cut):
    def power_cut(*_):
        raise KeyboardInterrupt

    write_one = server.write
    server.write = lambda *args: power_cut() if len(server.writes) == cut else write_one(*args)
    with pytest.raises(KeyboardInterrupt):
        server.fill(server.shown())
    assert server.writes == ALL[:cut]
    server.write = write_one
    server.fill(server.shown())
    assert server.writes == ALL


@pytest.mark.parametrize("state", ["spare", "in_sync"])
def test_scenario_9_what_was_copied_is_never_erased(server, state):
    server.fill(server.shown())
    server.writes.clear()
    write(server.root, "sys/block/md126/md/dev-vdc2/state", state)
    server.fake.without_member("md127", "vdc3")
    server.signatures.update(vdc2=["linux_raid_member"], vdc3=["ext4"], vdc4=["linux_raid_member"])
    assert server.contents() == ["partition vdc3, 2.0 GiB: ext4"]
    server.fill(server.shown())
    assert server.writes == ["wipefs vdc3 -> vdc", "mdadm vdc3 -> vdc"]


def test_content_that_was_not_shown_is_not_erased(server):
    server.fill(server.shown())
    server.writes.clear()
    server.fake.without_member("md125", "vdc4")
    shown = server.shown() | {"erases": False}
    server.signatures["vdc4"] = ["ext4"]
    assert "vdc4 has content now that was not shown" in server.stopped(shown)
    assert server.writes == []
    server.signatures["vdc4"] = []
    server.fill(shown)
    assert server.writes == ["mdadm vdc4 -> vdc"]


def test_what_the_new_partitions_bring_back_is_cleared_but_for_the_bios_boot_partition(server):
    server.brought_back = {"vdc1": ["ext4"], "vdc3": ["xfs"]}
    server.fill(server.shown())
    assert server.writes == [*ERASED, TABLE, "wipefs vdc3 -> vdc", GRUB, *MEMBERS]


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
    "swapped to": (
        lambda s: write(s.root, "proc/swaps", "Filename Type Size Used Priority\n/dev/vdc partition 8 0 -2"),
        "swaps to vdc",
    ),
    "its name moved": (moved, "is no longer the drive that was shown"),
    "another drive in its place": (swapped, "is no longer the drive that was shown"),
    "no answer": (lambda s: write(s.root, "proc/self/mountinfo", ""), "can't read"),
    "dmsetup fails": (lambda s: write(s.root, "dmsetup-out", ""), "can't read dmsetup"),
}


@pytest.fixture(name="written_at", scope="module")
def reading_before_each_write(tmp_path_factory):
    """The number of the last reading before each write of a run that nothing disturbs."""
    server = Server(tmp_path_factory.mktemp("clean"))
    server.use()
    with mock.patch.dict(os.environ, PATH=f"{server.root}/bin{os.pathsep}{os.environ['PATH']}"):
        server.fill(server.shown())
    assert server.writes == ALL
    return server.written_at


@pytest.mark.parametrize("change", CHANGES)
@pytest.mark.parametrize("count", range(len(ALL)))
def test_scenario_7_and_8_a_change_before_any_write_stops_it_there(server, written_at, change, count):
    happens, words = CHANGES[change]
    shown = server.shown()
    server.before[written_at[count]] = lambda: happens(server)
    assert words in server.stopped(shown)
    assert server.writes == ALL[:count]


@pytest.mark.parametrize(
    "answer", [(1, "", "device error"), (0, "{}", ""), (0, '{"signatures": [{"type": null}]}', "")]
)
def test_scenario_8_what_is_on_the_drive_can_not_be_read(server, answer):
    shown, run = server.shown(), server.run
    server.run = lambda argv, **more: answer if argv[:2] == ["wipefs", "--json"] else run(argv, **more)
    assert "can't read wipefs vdc" in server.stopped(shown)
    assert server.writes == []


def test_udev_ends_its_work_before_the_first_reading_and_a_failure_stops_it(server):
    shown, run, asked = server.shown(), server.run, []
    server.run = lambda argv, **more: asked.append(argv) or run(argv, **more)
    server.fill(shown)
    assert asked[0] == ["udevadm", "settle"]
    server.writes.clear()
    server.run = lambda argv, **more: (1, "", "timed out") if argv == ["udevadm", "settle"] else run(argv, **more)
    assert "udevadm settle failed: timed out. Nothing was written in this round" in server.stopped(shown)
    assert server.writes == []


@pytest.mark.parametrize("fills, waits", [(False, [["--timeout=30"]]), (True, [])])
def test_only_the_reading_that_a_plan_is_shown_from_waits_for_udev_with_a_limit(server, capsys, fills, waits):
    asked, fill = [], server.shown()

    def run_command(_module, argv, data=None):
        asked.append(argv)
        return server.run(argv, data=data)

    given = {"root": server.root, "look_at": {"new": NEW, "drives": DRIVES}} | ({"fill": fill} if fills else {})
    with (
        patch_module_args(given),
        mock.patch.object(AnsibleModule, "run_command", run_command),
        mock.patch.object(replace_drive.time, "sleep", server.tick),
        pytest.raises(SystemExit),
    ):
        replace_drive.main()
    said = json.loads(capsys.readouterr().out)
    assert (said["reading"]["problems"], said["changed"]) == ([], fills)
    assert [argv[2:] for argv in asked if argv[:2] == ["udevadm", "settle"] and len(argv) > 2] == waits


def test_scenario_9_two_runs_at_once(server):
    shown = server.shown()
    with open(server.path("run/autark8s-replace-drive.lock"), "w", encoding="utf-8") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        assert "another run works on this server's drives" in server.stopped(shown)
    assert server.writes == []


def test_a_partition_with_a_table_of_its_own_inside_stops_it(server):
    server.nested = ["vdc1"]
    said = server.stopped(server.shown())
    assert "vdc1 is as it was after the step: erase" in said and "is erased by hand: https://" in said
    assert server.writes == ERASED[:3]


@pytest.mark.parametrize(
    "tool, count", [("dmsetup", 1), ("mdadm", 2), ("wipefs", 3), ("sfdisk", 7), ("grub2-install", 8)]
)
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
    server.verified = "Problem: the CRC is invalid"
    assert "its partitions are in use already" in server.stopped(server.shown())
    for array, part in (("md125", "vdc4"), ("md126", "vdc2"), ("md127", "vdc3")):
        server.fake.without_member(array, part)
    server.verified = "No problems found."
    server.fill(server.shown())
    assert server.writes == [TABLE, *MEMBERS]


def test_a_host_without_a_tool_names_the_command_that_brings_it(server, monkeypatch):
    monkeypatch.setattr(shutil, "which", lambda tool: None if tool == "sgdisk" else tool)
    reading = replace_drive.Host(server.root, server.run).read_for_new(NEW)
    said = new_drive.why_not(reading, DRIVES, GOOD, NEW)
    assert said == ["can't read the drives without sgdisk: autark8s host configure installs it"]


# The boot loaders and the arrays.


def test_scenario_5_the_boot_arrays_are_copied_before_the_root_and_the_root_before_the_rest(server):
    server.copies = False
    assert server.fill(server.shown())[-1] == "add vdc2 md126"
    assert server.waiting == "md126"
    assert server.fill(server.shown(), again=True) == []
    write(server.root, "sys/block/md126/md/dev-vdc2/state", "in_sync")
    write(server.root, "sys/block/md126/md/sync_action", "idle")
    assert server.fill(server.shown(), again=True) == ["add vdc3 md127"]
    assert server.waiting == "md127"
    write(server.root, "sys/block/md127/md/dev-vdc3/state", "in_sync")
    write(server.root, "sys/block/md127/md/sync_action", "idle")
    assert server.fill(server.shown(), again=True) == ["add vdc4 md125"]
    assert server.waiting is None


def test_a_core_image_that_stays_different_is_written_once_in_a_run_and_holds_up_nothing(server):
    server.core = b"another one"
    server.fill(server.shown())
    assert server.writes == ALL
    server.fill(server.shown(), again=True)
    assert server.writes == ALL
    server.fill(server.shown())
    assert server.writes == [*ALL, GRUB]


@pytest.mark.parametrize(
    "place, number", [("sys/block/md126/md/dev-vda2/state", "2"), ("sys/block/md127/md/dev-vda3/state", "3")]
)
def test_a_good_drive_that_fails_during_the_copy_ends_the_run(server, place, number):
    server.copies = False
    server.fill(server.shown())
    write(server.root, place, "faulty")
    said = server.stopped(server.shown())
    assert (
        "the copy can't be finished. Install the host again" in said
        and f"no whole copy of md12{int(number) + 4}" in said
    )


def test_a_new_drive_that_fails_during_the_copy_is_named_with_the_way_out(server):
    server.copies = False
    server.fill(server.shown())
    shown = server.shown()
    write(server.root, "sys/block/md126/md/dev-vdc2/state", "faulty")
    # Nothing on it can be read any more.
    os.unlink(server.path("dev/vdc1"))
    said = server.stopped(shown)
    assert f"{NEW} failed while md126 was copied to it" in said and f"take it out with --old {NEW}" in said
    assert server.writes == ALL[:-2]


def test_a_new_drive_that_is_pulled_during_the_copy_is_named_with_the_way_out(server):
    server.copies = False
    server.fill(server.shown())
    shown = server.shown()
    server.fake.pull("vdc")
    assert f"{NEW} is gone from the server. Put its id in the host file" in server.stopped(shown)


def test_a_copy_that_the_server_gave_up_ends_the_wait(server):
    shown = server.shown()

    def gave_up(_seconds):
        write(server.root, "sys/block/md126/md/sync_action", "idle")

    server.tick = gave_up
    assert "the server gave up copying md126" in server.stopped(shown)


@pytest.mark.parametrize("state", ["in_sync,write_error,want_replacement", "in_sync,want_replacement"])
def test_a_copy_that_ended_on_a_drive_with_a_write_error_is_whole(server, state):
    shown = server.shown()

    def ended(_seconds):
        for array, part in (("md126", "vdc2"), ("md127", "vdc3")):
            if os.path.isdir(server.path(f"sys/block/{array}/md/dev-{part}")):
                write(server.root, f"sys/block/{array}/md/dev-{part}/state", state)
                write(server.root, f"sys/block/{array}/md/sync_action", "idle")

    server.tick = ended
    server.fill(shown)
    assert (server.writes, server.waiting) == (ALL, None)


def test_when_both_drives_failed_the_good_one_is_named(server):
    server.copies = False
    server.fill(server.shown())
    for member in ("vda2", "vdc2"):
        write(server.root, f"sys/block/md126/md/dev-{member}/state", "faulty")
    assert f"{GOOD} has no whole copy of md126" in server.stopped(server.shown())


@pytest.mark.parametrize("file, text", [("sync_action", "resync"), ("resync_start", "0")])
def test_scenario_9_after_a_crash_nothing_is_written_before_the_drives_are_compared(server, file, text):
    server.copies = False
    write(server.root, f"sys/block/md127/md/{file}", text)
    assert (server.fill(server.shown()), server.waiting, server.writes) == ([], "md127", [])


def test_an_array_that_nobody_writes_to_is_not_waited_for(server):
    write(server.root, "sys/block/md125/md/array_state", "read-auto")
    write(server.root, "sys/block/md125/md/resync_start", "0")
    server.fill(server.shown())
    assert server.writes == ALL


def test_an_array_with_a_third_place_is_not_filled(server):
    server.fill(server.shown())
    server.fake.without_member("md125", "vdc4")
    server.writes.clear()
    write(server.root, "sys/block/md125/md/raid_disks", "3")
    assert f"md125 has no free place for {NEW}" in server.stopped(server.shown())
    assert server.writes == []


def test_an_array_that_did_not_take_the_member_stops_it(server, monkeypatch):
    monkeypatch.setattr(server.fake, "member", lambda *_: None)
    assert "the step had no effect: add md126" in server.stopped(server.shown())


def test_a_good_drive_with_two_bios_boot_partitions_is_not_judged(server):
    server.fill(server.shown())
    server.writes.clear()
    for part in ("vda2", "vdc2"):
        server.fake.udev[part] |= {"ID_PART_ENTRY_TYPE": boot_loader.BIOS_BOOT}
    server.fake._udevadm()
    assert "can't read the boot loader of vda: it has 2 BIOS boot partitions" in server.stopped(server.shown())
    assert server.writes == []


def test_the_good_drive_is_the_one_with_a_whole_copy_of_an_array(server):
    reading = replace_drive.Host(server.root, server.run).read_for_new(NEW)
    assert drive_steps.good_drive(reading, [OLD, GOOD], NEW) == GOOD
    reading["arrays"]["md127"]["members"]["vda3"]["state"] = "in_sync,faulty"
    assert drive_steps.good_drive(reading, [OLD, GOOD], NEW) is None
    reading["arrays"] = {}
    assert drive_steps.good_drive(reading, [OLD, GOOD], NEW) is None


SAME = {"code": True, "points_to": 2048, "start": 2048, "whole": True, "sectors": 60, "sum": "a"}


@pytest.mark.parametrize(
    "other, same",
    [
        ({}, True),
        ({"code": False}, False),
        ({"points_to": 34}, False),
        ({"whole": False}, False),
        ({"sum": "b"}, False),
    ],
)
def test_the_new_drives_grub_is_the_good_drives(other, same):
    assert boot_loader.same_grub({"good": SAME, "new": SAME | other}) is same


@pytest.mark.parametrize(
    "firmware, types, found",
    [
        ("uefi", [RAID, boot_loader.BIOS_BOOT], ["grub", "entry"]),
        ("bios", [RAID, boot_loader.BIOS_BOOT], ["grub"]),
        ("uefi", [RAID], ["entry"]),
    ],
)
def test_the_new_drive_gets_each_boot_loader_that_the_good_one_has_a_place_for(firmware, types, found):
    assert boot_loader.loaders(firmware, {"partitions": [{"type": kind} for kind in types]}) == found


def test_two_drives_without_a_core_image_are_not_the_same_grub():
    none = SAME | {"sectors": 0}
    assert not boot_loader.same_grub({"good": none, "new": none})


@pytest.fixture(name="uefi")
def a_uefi_server(server):
    server.uefi()
    return server


MAKE = f"efibootmgr -q --create --disk /dev/vdc --part 1 --label AlmaLinux --loader {LOADER}"
HALF = "efibootmgr -q -B -b 000B"
DEAD = "efibootmgr -q -B -b 0003"


def test_scenario_5_on_uefi_the_new_drive_gets_an_entry_and_the_dead_one_goes(uefi):
    uefi.fill(uefi.shown())
    boot = ["mdadm vdc1 -> vdc", "mdadm vdc2 -> vdc"]
    assert uefi.writes == [*ERASED, TABLE, *boot, MAKE, DEAD, *MEMBERS[1:]]
    assert uefi.order == ["000B", "0002", "0004", "0007"]
    uefi.writes.clear()
    assert (uefi.fill(uefi.shown()), uefi.writes) == ([], [])


@pytest.mark.parametrize("half", [{"active": False}, {"in_order": False}])
def test_scenario_9_a_boot_entry_that_was_cut_off_half_made_is_made_again(uefi, half):
    uefi.fill(uefi.shown())
    uefi.writes.clear()
    uefi.entries["000B"] = (half.get("active", True), *uefi.entries["000B"][1:])
    if not half.get("in_order", True):
        uefi.order.remove("000B")
    uefi.fill(uefi.shown())
    assert uefi.writes == [HALF, MAKE]
    assert (uefi.entries["000B"][0], uefi.order[0]) == (True, "000B")


def test_the_entry_of_another_system_is_no_dead_one(uefi):
    uefi.entries["0009"] = (True, "Other", "dead-9", "\\EFI\\other\\shimx64.efi")
    uefi.fill(uefi.shown())
    assert DEAD in uefi.writes and "0009" in uefi.entries


def test_of_two_dead_entries_none_is_deleted(uefi):
    uefi.entries["0009"] = (True, "AlmaLinux", "dead-9", LOADER)
    uefi.fill(uefi.shown())
    assert DEAD not in uefi.writes and {"0003", "0009"} <= set(uefi.entries)


def test_an_entry_whose_partition_may_still_be_there_is_not_deleted(uefi):
    uefi.fake.drive("vdd", "virtio-VMOTHER", 12, parts=(1,))
    del uefi.fake.udev["vdd1"]["ID_PART_ENTRY_UUID"]
    uefi.fake._udevadm()
    uefi.fill(uefi.shown())
    assert DEAD not in uefi.writes


@pytest.mark.parametrize(
    "change, words",
    [
        (lambda s: s.entries.pop("0002"), "no boot entry of the good drive names a loader"),
        (
            lambda s: s.entries.update({"0002": (False, *s.entries["0002"][1:])}),
            "no boot entry of the good drive names a loader",
        ),
        (lambda s: s.entries.update({"0007": (True, "x", "0a-1", "\\EFI\\other\\a.efi")}), "name two loaders"),
        (lambda s: os.unlink(s.path("boot/efi/EFI/almalinux/shimx64.efi")), "it is not on the EFI partition"),
        (lambda s: s.order.clear(), "it names no boot order"),
    ],
)
def test_without_one_loader_on_the_good_drive_no_entry_is_written(uefi, change, words):
    shown = uefi.shown()
    change(uefi)
    assert words in uefi_stop(uefi, shown)


def uefi_stop(server, shown):
    with pytest.raises(replace_drive.Stop) as stop:
        server.fill(shown)
    assert not any(line.startswith("efibootmgr") for line in server.writes)
    return str(stop.value)


@pytest.mark.parametrize("tool", ["dmsetup", "wipefs"])
def test_scenario_7_a_drive_swapped_after_it_was_read_is_not_written(server, written_at, tool):
    shown, run = server.shown(), server.run

    def run_and_swap(argv, **more):
        if argv[0] == tool and server.readings == written_at[0]:
            swapped(server)
        return run(argv, **more)

    server.run = run_and_swap
    said = server.stopped(shown)
    assert "is no longer the drive that was shown" in said and said.endswith("Nothing was written in this round")
    assert server.writes == []


def test_scenario_7_a_name_that_moves_to_another_drive_and_back_erases_neither(server, written_at):
    shown, run, link = server.shown(), server.run, server.path(f"dev/disk/by-id/{NEW}")
    server.fake.drive("vdd", "virtio-VMOTHER", 12, parts=(1,))
    server.signatures["vdd1"] = ["ext4"]

    def point_to(name):
        os.unlink(link)
        os.symlink(f"../../{name}", link)

    def run_and_move_back(argv, **more):
        # The names were read by now.
        if argv[0] == "dmsetup" and os.readlink(link).endswith("vdd"):
            point_to("vdc")
        return run(argv, **more)

    server.before[written_at[0]] = lambda: point_to("vdd")
    server.run = run_and_move_back
    assert "is no longer the drive that was shown" in server.stopped(shown)
    assert (os.path.basename(os.readlink(link)), server.writes) == ("vdc", [])


def test_scenario_8_each_reading_asks_for_the_mounts_once_and_refuses_a_list_without_the_root(server):
    asked = []

    class Counting(replace_drive.Host):
        def _mounted(self):
            asked.append(1)
            return super()._mounted()

    reading = Counting(server.root, server.run).read_for_new(NEW)
    assert len(asked) == 1
    assert reading["mounts"] == {target: source for source, target in reading["mounted"]}
    shown = server.shown()
    server.before[3] = lambda: server.fake.mounts("/proc proc")
    assert "it names no root" in server.stopped(shown)
