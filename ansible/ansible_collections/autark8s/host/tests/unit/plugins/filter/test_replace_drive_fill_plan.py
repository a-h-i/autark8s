# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""What the replace_drive_plan filter decides for a drive to be filled, on readings of a stand-in server. vda is the good drive, vdc the new one."""

import copy
import os
import shutil

import pytest
from ansible_collections.autark8s.host.plugins.filter.replace_drive_plan import replace_drive_plan
from ansible_collections.autark8s.host.plugins.modules import replace_drive
from ansible_collections.autark8s.host.tests.unit.plugins.replace_drive_host import (
    GOOD,
    LOADER,
    NEW,
    OLD,
    ServerInUse,
    write,
)

PASSED = {"passed": True, "boot": False, "said": "PASS"}
STORAGE = {
    "system": {"on": "system"},
    "arrays": {"system": {"drives": [GOOD, OLD]}, "mirror": {"drives": ["virtio-DATA1", "virtio-DATA2"]}},
    "volume_groups": {"vms": {"on": "system"}, "scratch": {"on": "virtio-DATA3"}},
}
MAY_REBOOT = "m can start from either drive, and may be rebooted."


class Planned(ServerInUse):
    storage = STORAGE

    def plan(self, new=NEW, proof=None, shown=None):
        """Reads the server as the playbook does, and decides."""
        host = replace_drive.Host(self.root, self.run)
        look_at = {"new": new, "drives": self.storage["arrays"]["system"]["drives"]}
        reading = replace_drive.look(host, look_at)
        declared = {"host": "m", "storage": self.storage, "hardware_drives": [GOOD, OLD]}
        return replace_drive_plan(copy.deepcopy(reading), declared, None, proof, shown, new)

    def filled(self, new=NEW):
        """Runs the module to its end, and returns the plan after it."""
        host = replace_drive.Host(self.root, self.run)
        replace_drive.fill_drive(host, self.plan(new)["fill"], 30)
        self.tick(1)
        return self.plan(new)

    def also_named(self, link, disk="vdc"):
        """Gives a drive, the new one unless named, one more name under /dev/disk/by-id."""
        os.symlink(f"../../{disk}", os.path.join(self.root, "dev/disk/by-id", link))
        return link

    def refused(self, new=NEW, **given):
        plan = self.plan(new, **given)
        assert plan["fill"] is None and len(plan["refusals"]) == 1, plan["refusals"]
        return plan["refusals"][0]


@pytest.fixture(name="server")
def one_drive_and_a_used_one(tmp_path, monkeypatch):
    server = Planned(tmp_path)
    monkeypatch.setenv("PATH", f"{tmp_path}/bin", prepend=os.pathsep)
    monkeypatch.setattr(replace_drive.time, "sleep", server.tick)
    server.use()
    return server


@pytest.mark.parametrize("settled, serial", [(0, "serial VMNEW0001"), (1, "serial unknown")])
def test_a_drive_that_was_just_plugged_in_is_shown_once_udev_is_done_or_as_it_is_after_the_limit(
    server, settled, serial
):
    whole, run, limits = dict(server.fake.udev["vdc"]), server.run, []
    for key in ("ID_SERIAL_SHORT", "ID_SERIAL", "ID_MODEL"):
        server.fake.udev["vdc"].pop(key, None)
    server.fake._udevadm()

    def udev_works(argv, **more):
        if argv[:2] != ["udevadm", "settle"]:
            return run(argv, **more)
        limits.extend(argv[2:])
        if settled == 0:
            server.fake.udev["vdc"] = whole
            server.fake._udevadm()
        return settled, "", ""

    server.run = udev_works
    plan = server.plan()
    assert limits == ["--timeout=30"]
    assert plan["refusals"] == []
    assert serial in plan["lines"][1]


def test_scenario_1_it_shows_both_drives_what_is_erased_and_each_step(server):
    plan = server.plan()
    lines = plan["lines"]
    assert lines[0] == f"Copied from: {GOOD}: vda, QEMU disk, serial VMSYS0001, 14 GiB"
    assert lines[1] == f"Filled:      {NEW}: vdc, QEMU disk, serial VMNEW0001, 14 GiB"
    erased = lines[lines.index(f"This is on {NEW}, and will be erased:") + 1 :]
    assert erased[0] == "  partition vdc1, 2.0 GiB: ext4"
    assert "  volume vms-theirs" in erased
    assert plan["steps"] == [
        f"erase what is on {NEW}",
        "give it the partitions of the good drive",
        "write the boot loader",
        "copy md126 (/boot)",
        "copy md127 (/)",
        "copy md125 (vms)",
    ]
    assert lines[-1] == "Don't reboot m before the command says that you may."
    assert (plan["fill"]["good"]["id"], plan["fill"]["new"]["id"]) == (GOOD, NEW)
    assert plan["fill"]["drives"] == [GOOD, OLD]


def test_scenario_6_an_array_of_the_used_drive_that_never_started_is_shown_and_refuses_nothing(server):
    server.fake.not_started("md9")
    plan = server.plan()
    assert plan["refusals"] == [] and "  array md9" in plan["lines"]


def test_scenario_9_that_array_refuses_nothing_with_the_new_drive_in_the_host_file_already(server):
    server.storage = STORAGE | {"arrays": {"system": {"drives": [GOOD, NEW]}}}
    server.fake.not_started("md9")
    assert server.plan()["refusals"] == []


def test_an_array_of_the_system_that_is_not_started_is_refused_by_its_name(server):
    server.fake.not_started("md125")
    assert server.refused() == "md125 is not running: it is inactive"


def test_scenario_5_and_9_with_all_copied_nothing_is_left_and_it_says_what_to_edit(server):
    server.storage = STORAGE | {"volume_groups": {"vms": {"on": "system"}}}
    plan = server.filled()
    assert (plan["steps"], plan["lost"], plan["copying"]) == ([], [], [])
    assert f"{NEW} has every part of the system: nothing is left to do." in plan["lines"]
    assert plan["end"] == [
        MAY_REBOOT,
        "Then:",
        f"  in topology/hosts/m.yaml, put {NEW} in the place of {OLD}",
        "  autark8s host pull m",
        "  autark8s host prove mirror m, when every copy has ended",
    ]


def test_with_the_good_drive_second_in_the_host_file_the_other_one_is_replaced(server):
    server.storage = STORAGE | {"arrays": {"system": {"drives": [OLD, GOOD]}}}
    assert f"  in topology/hosts/m.yaml, put {NEW} in the place of {OLD}" in server.filled()["end"]


@pytest.mark.parametrize("name", ["virtio-VMNEW0001_1", "wwn-0x5000", "scsi-35000"])
def test_a_fill_under_another_name_says_to_record_the_name_host_pull_writes(server, name):
    server.also_named(name)
    end = server.filled(name)["end"]
    assert [line for line in end if "in the place of" in line] == [
        f"  in topology/hosts/m.yaml, put {NEW} in the place of {OLD}"
    ]


@pytest.mark.parametrize("started", [NEW, "wwn-0x5000"])
def test_another_name_of_the_new_drive_in_the_host_file_is_to_be_replaced_by_the_one_host_pull_writes(server, started):
    server.storage = STORAGE | {"arrays": {"system": {"drives": [GOOD, server.also_named("wwn-0x5000")]}}}
    end = server.filled(started)["end"]
    assert [line for line in end if "in the place of" in line] == [
        f"  in topology/hosts/m.yaml, put {NEW} in the place of wwn-0x5000"
    ]


def test_another_name_of_the_good_drive_in_the_host_file_is_to_be_replaced_too(server):
    server.storage = STORAGE | {"arrays": {"system": {"drives": [server.also_named("wwn-0x1000", "vda"), OLD]}}}
    end = server.filled()["end"]
    assert [line for line in end if "in the place of" in line] == [
        f"  in topology/hosts/m.yaml, put {NEW} in the place of {OLD}",
        f"  in topology/hosts/m.yaml, put {GOOD} in the place of wwn-0x1000",
    ]


def test_a_host_whose_system_is_on_one_drive_is_refused(server):
    server.storage = STORAGE | {"system": {"on": GOOD}}
    assert server.refused() == "the system of m is not on an array: this command is for a mirrored system"


def test_scenario_9_with_the_new_drive_in_the_host_file_already_it_goes_on(server):
    server.storage = STORAGE | {"arrays": {"system": {"drives": [GOOD, NEW]}}}
    assert server.plan()["fill"]["good"]["id"] == GOOD
    end = server.filled()["end"]
    assert MAY_REBOOT in end and not any("in the place of" in line for line in end)


def test_scenario_5_a_large_volume_is_still_copied_at_the_end_with_how_far_it_is(server):
    server.filled()
    write(server.root, "sys/block/md125/md/dev-vdc4/state", "spare")
    write(server.root, "sys/block/md125/md/sync_action", "recover")
    plan = server.plan()
    assert (plan["steps"], plan["copying"]) == ([], ["md125 (vms) 25%"])
    assert "Still being copied, while the server works: md125 (vms) 25%" in plan["end"]


@pytest.mark.parametrize("array, part, what", [("md126", "vdc2", "/boot"), ("md127", "vdc3", "/")])
def test_scenario_9_cut_off_in_the_last_copy_the_system_needs_it_still_waits(server, array, part, what):
    server.filled()
    write(server.root, f"sys/block/{array}/md/dev-{part}/state", "spare")
    write(server.root, f"sys/block/{array}/md/sync_action", "recover")
    plan = server.plan()
    assert plan["steps"] == [f"wait until {array} ({what}) is whole on both drives"]
    assert plan["left"] == plan["steps"]
    assert plan["fill"]["erases"] is False
    assert not any("nothing is left to do" in line for line in plan["lines"])


def test_what_was_not_shown_as_erased_is_not_erased_by_the_real_run(server):
    assert server.plan()["fill"]["erases"] is True
    server.filled()
    shown = server.plan()["fill"]
    server.fake.without_member("md125", "vdc4")
    server.signatures["vdc4"] = ["ext4"]
    assert server.plan()["fill"]["erases"] is True
    assert server.plan(shown=shown, proof=PASSED)["fill"]["erases"] is False


def test_scenario_6_a_group_of_the_host_that_is_not_started_is_named(server):
    server.storage = STORAGE | {"volume_groups": {"vms": {"on": "system"}}}
    shutil.rmtree(server.path("sys/block/dm-3"))
    os.unlink(server.path("sys/block/dm-2/holders/dm-3"))
    assert any("The volume group vms has no active volume" in line for line in server.filled()["end"])


@pytest.mark.parametrize("name", [GOOD, "wwn-0x1"])
def test_scenario_7_the_drive_with_the_system_is_refused_under_any_name(server, name):
    if name != GOOD:
        os.symlink("../../vda", server.path(f"dev/disk/by-id/{name}"))
    assert server.refused(name) == f"{name} holds the system. Name the new drive"


def test_a_drive_that_is_not_there_is_refused_and_one_that_the_host_file_has_for_something_else_is_not(server):
    assert server.refused("virtio-NONE") == "virtio-NONE is not a drive of the server"
    server.fake.drive("vdd", "virtio-DATA1", 12, parts=())
    assert server.plan("virtio-DATA1")["refusals"] == []


def test_scenario_8_what_can_not_be_read_is_named(server):
    write(server.root, "proc/swaps", "")
    assert "can't read" in server.plan()["refusals"][0] and "proc/swaps" in server.plan()["refusals"][0]


def test_a_new_drive_that_failed_is_named_before_what_can_not_be_read_on_it(server):
    server.filled()
    write(server.root, "sys/block/md125/md/dev-vdc4/state", "faulty")
    os.unlink(server.path("dev/vdc1"))
    assert server.refused().startswith(f"{NEW} failed while md125 was copied to it. Put its id in the host file")


def test_a_host_without_a_whole_copy_has_nothing_to_copy_from(server):
    write(server.root, "sys/block/md126/md/dev-vda2/state", "faulty")
    assert "neither drive is whole" in server.refused()


def test_a_real_run_needs_the_proof_and_the_drives_that_were_shown(server):
    shown = server.plan()["fill"]
    assert "nothing shows that m can start from" in server.refused(shown=shown)
    failed = {"passed": False, "boot": True, "said": "no loader"}
    assert server.refused(shown=shown, proof=failed).endswith("no loader")
    assert server.plan(shown=shown, proof=PASSED)["refusals"] == []
    write(server.root, "sys/block/vdc/diskseq", "44")
    assert server.refused(shown=shown, proof=PASSED).startswith(f"{NEW} is no longer the drive that was shown")


def test_scenario_9_after_a_crash_it_says_that_the_comparison_ends_first(server):
    write(server.root, "sys/block/md127/md/sync_action", "resync")
    plan = server.plan()
    assert plan["comparing"] == "md127 (/) waits for its turn"
    assert "First the server ends comparing its two drives after a crash: md127 (/) waits for its turn" in plan["lines"]


def test_an_array_that_nobody_writes_to_is_not_said_to_be_compared(server):
    write(server.root, "sys/block/md125/md/array_state", "read-auto")
    write(server.root, "sys/block/md125/md/resync_start", "0")
    assert server.plan()["comparing"] == ""


def test_scenario_10_what_can_not_be_read_on_the_good_drive_is_listed_and_counted_as_lost(server):
    write(server.root, "sys/block/md125/md/dev-vda4/bad_blocks", "60000 8\n70000 16")
    plan = server.plan()
    assert f"  12 KiB of md125 (vms) can't be read on {GOOD}: that data is lost" in plan["lines"]
    assert plan["lost"] == ["12 KiB of md125 (vms)"]


def test_a_boot_loader_that_differs_is_said_and_the_server_is_not_called_ready(server):
    server.core = b"another"
    plan = server.filled()
    assert (plan["steps"], plan["left"]) == (["write the boot loader"], [])
    write(server.root, "sys/block/md127/md/dev-vdc3/state", "spare")
    assert server.plan()["left"] == ["wait until md127 (/) is whole on both drives"]
    assert "is not the one of" in plan["end"][0] and MAY_REBOOT not in plan["end"]


def test_dead_boot_entries_that_were_left_are_named(server):
    server.uefi()
    server.entries["0009"] = (True, "AlmaLinux", "dead-9", LOADER)
    assert server.plan()["steps"][-1] == "put it in the firmware's boot order"
    plan = server.filled()
    assert plan["steps"] == []
    assert "were left: 0003, 0009" in plan["end"][0]


def test_with_all_copied_a_boot_entry_that_went_is_still_to_be_made(server):
    server.uefi()
    assert server.filled()["steps"] == []
    del server.entries["000B"]
    assert server.plan()["steps"] == ["put it in the firmware's boot order"]


def test_the_look_names_the_drive_that_is_being_filled(server):
    host = replace_drive.Host(server.root, server.run)
    replace_drive.fill_drive(host, server.plan()["fill"], 30)
    server.fake.without_member("md125", "vdc4")
    plan = replace_drive_plan(host.read(), {"host": "m", "storage": STORAGE, "hardware_drives": [GOOD, OLD]})
    assert plan["lines"][-2:] == [
        "A new drive is being filled. Give the command that started it again: another id of the drive is refused. "
        "With the id offered here, it is:",
        f"  autark8s host replace-drive m --new {NEW}",
    ]
