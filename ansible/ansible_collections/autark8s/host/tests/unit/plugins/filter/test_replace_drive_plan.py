# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""What the replace_drive_plan filter decides, on readings of mirrored hosts in VMs (tests/scripts/fixtures/replace-drive)."""

import copy
import json
from pathlib import Path

import pytest
from ansible_collections.autark8s.host.plugins.filter import replace_drive_plan as module

S1, S2 = "virtio-VMSYS0001", "virtio-VMSYS0002"
PASSED = {"passed": True, "boot": False, "said": "PASS"}
NO_LOADER = {"passed": False, "boot": True, "said": f"the BIOS boot partition of {S1} holds no GRUB core image"}
DECLARED = {
    "host": "vm-1",
    "storage": {
        "system": {"on": "system"},
        "arrays": {
            "system": {"raid": 1, "drives": [S1, S2]},
            "mirror": {"raid": 1, "drives": ["virtio-VMDATA0001", "virtio-VMDATA0002"]},
        },
        "volume_groups": {"vms": {"on": "system"}, "data": {"on": "mirror"}},
    },
    "hardware_drives": [S1, S2, "virtio-VMDATA0001", "virtio-VMDATA0002"],
}
LOOK = "autark8s host replace-drive vm-1"


def recorded(name):
    root = next(parent for parent in Path(__file__).parents if (parent / "tests/scripts/fixtures").is_dir())
    return json.loads((root / f"tests/scripts/fixtures/replace-drive/{name}.json").read_text(encoding="utf-8"))


@pytest.fixture(name="whole")
def whole_host():
    return recorded("bios-whole")


def arrays(reading):
    """Returns the arrays of the system by what is on them, in the reading's names."""
    found = {}
    for name, array in reading["arrays"].items():
        numbers = [member[-1] for member in array["members"] if member[:3] in ("vda", "vdb") and member[3:]]
        if numbers:
            found[{"2": "/boot", "3": "/", "4": "vms"}[numbers[0]]] = name
    return found


def member(reading, on, part):
    return reading["arrays"][arrays(reading)[on]]["members"][part]


def drop(reading, on, part):
    del reading["arrays"][arrays(reading)[on]]["members"][part]


def decide(reading, old=None, proof=PASSED, shown=None, **storage):
    declared = copy.deepcopy(DECLARED)
    declared["storage"].update(storage)
    return module.replace_drive_plan(reading, declared, old, proof, shown)


def refused(reading, old=S2, **given):
    decided = decide(reading, old, **given)
    assert decided["take_out"] is None
    assert len(decided["refusals"]) == 1, decided["refusals"]
    return decided["refusals"][0]


def advice(reading):
    decided = decide(reading)
    assert (decided["refusals"], decided["take_out"]) == ([], None)
    return decided["lines"][decided["lines"].index("", 5) + 1 :]


# --old: what is done.


@pytest.mark.parametrize("old, parts", [(S2, ("vdb4", "vdb2", "vdb3")), (S1, ("vda4", "vda2", "vda3"))])
def test_each_member_of_the_old_drive_goes_and_nothing_else(whole, old, parts):
    decided = decide(whole, old)
    assert decided["refusals"] == []
    names = arrays(whole)
    wanted = {(names["vms"], parts[0]), (names["/boot"], parts[1]), (names["/"], parts[2])}
    assert {(step["array"], step["member"]) for step in decided["take_out"]["steps"]} == wanted
    assert not any(step["gone"] or step["good_member"] in parts for step in decided["take_out"]["steps"])
    assert decided["take_out"]["old"]["disk"]["serial"] == old.removeprefix("virtio-")


def test_the_lines_name_the_drive_that_goes_the_one_that_stays_and_each_step(whole):
    lines = decide(whole, S2)["lines"]
    names = arrays(whole)
    assert lines[0] == f"This one goes: {S2}: vdb, serial VMSYS0002, 14 GiB"
    assert lines[1] == f"This one stays: {S1}: vda, serial VMSYS0001, 14 GiB"
    assert {
        f"  vdb4 leaves {names['vms']} (vms)",
        f"  vdb2 leaves {names['/boot']} (/boot)",
        f"  vdb3 leaves {names['/']} (/)",
    } == set(lines[-3:])


def test_a_drive_pulled_from_a_running_host_is_forgotten_by_the_arrays_of_the_good_drive_only(whole):
    del whole["disks"]["vdb"], whole["links"][S2]
    for array in whole["arrays"].values():
        for name, data in array["members"].items():
            data["gone"] = name.startswith("vdb") or name == "vdd"
    decided = decide(whole, S2)
    assert {step["member"] for step in decided["take_out"]["steps"]} == {"vdb2", "vdb3", "vdb4"}
    assert all(step["gone"] for step in decided["take_out"]["steps"])
    assert decided["take_out"]["old"]["disk"] is None


def test_with_nothing_left_there_is_no_step_and_no_refusal():
    for reading in (recorded("bios-removed"), recorded("bios-gone")):
        decided = decide(reading, S2)
        assert (decided["refusals"], decided["take_out"]["steps"]) == ([], [])
        assert decided["lines"][-1] == f"{S2} is in no array of the system: nothing is left to take out."


def test_a_removed_drive_is_not_said_to_hold_something_that_has_no_copy():
    assert not any("is in no array: it has no copy" in line for line in decide(recorded("bios-removed"), S2)["lines"])


def test_a_partition_that_left_its_array_and_holds_something_else_is_said(whole):
    drop(whole, "vms", "vdb4")
    part = next(part for part in whole["disks"]["vdb"]["partitions"] if part["name"] == "vdb4")
    assert not any("vdb4 on" in line for line in decide(whole, S2)["lines"])
    for held in ("", "0" * 32):
        part["array_uuid"] = held
        decided = decide(whole, S2)
        assert decided["refusals"] == []
        assert f"  vdb4 on {S2} is in no array: it has no copy on the other drive" in decided["lines"]


def test_what_has_no_copy_or_is_lost_already_is_said_and_refuses_nothing(whole):
    whole["disks"]["vdb"]["partitions"].append({"name": "vdb5", "number": 5, "size": 1, "type": "x", "array_uuid": ""})
    member(whole, "vms", "vda4").update(unreadable=12288)
    member(whole, "/", "vda3").update(unreadable=2048000, unreadable_cut=True)
    member(whole, "/", "vdb3").update(unreadable=4096)
    decided = decide(whole, S2)
    names = arrays(whole)
    assert decided["refusals"] == []
    start = decided["lines"].index("Know before you go on:")
    assert set(decided["lines"][start + 1 : start + 4]) == {
        f"  vdb5 on {S2} is in no array: it has no copy on the other drive",
        f"  12 KiB of {names['vms']} (vms) can't be read on {S1}: that data is lost",
        f"  at least 2000 KiB of {names['/']} (/) can't be read on {S1}: that data is lost",
    }


def test_on_uefi_the_efi_partitions_array_loses_its_member_too():
    reading = recorded("uefi-whole")
    good, old = "nvme-QEMU_NVMe_Ctrl_VMSYS0001", "nvme-QEMU_NVMe_Ctrl_VMSYS0002"
    decided = decide(reading, old, arrays={"system": {"raid": 1, "drives": [good, old]}})
    gone = reading["links"][old]
    assert decided["refusals"] == []
    assert {step["member"] for step in decided["take_out"]["steps"]} == {f"{gone}p{number}" for number in (1, 2, 3, 4)}
    assert any("/boot/efi" in line and "leaves" in line for line in decided["lines"])


# --old: what is refused.


def test_the_drive_the_server_runs_on_is_refused(whole):
    for on, part in (("vms", "vdb4"), ("/boot", "vdb2")):
        member(whole, on, part)["state"] = "faulty"
    said = refused(whole, S1)
    assert said.startswith(f"{S1} is the drive vm-1 runs on, and it has to stay. {S2} is the one with parts missing: ")
    assert f"{arrays(whole)['vms']} (vms)" in said and f"{arrays(whole)['/boot']} (/boot)" in said


def test_the_good_drive_is_refused_when_the_failed_one_is_gone():
    assert refused(recorded("bios-gone"), S1).startswith(f"{S1} is the drive vm-1 runs on, and it has to stay.")


@pytest.mark.parametrize("state", ["faulty", "in_sync,faulty", "spare", ""])
def test_a_drive_whose_part_failed_or_is_being_copied_never_stays_alone(whole, state):
    member(whole, "vms", "vda4")["state"] = state
    assert refused(whole, S2).startswith(f"{S2} is the drive vm-1 runs on, and it has to stay.")


@pytest.mark.parametrize("old", [S1, S2])
def test_neither_drive_is_let_go_when_each_has_the_only_copy_of_something(whole, old):
    names = arrays(whole)
    member(whole, "/boot", "vdb2")["state"] = "faulty"
    drop(whole, "vms", "vda4")
    said = refused(whole, old)
    assert f"{names['/boot']} (/boot) only on {S1} and {names['vms']} (vms) only on {S2}" in said


@pytest.mark.parametrize("old", [None, S1, S2])
def test_two_ids_of_one_drive_are_refused_in_the_look_too(whole, old):
    whole["links"][S2] = "vda"
    said = refused(whole, old)
    assert said.startswith(
        f"the host file names one drive twice: {S1} and {S2} are both vda. Put the id of the other drive in"
    )


@pytest.mark.parametrize("old", [S1, S2])
def test_both_are_refused_while_the_drives_are_compared_after_a_crash(whole, old):
    root = whole["arrays"][arrays(whole)["/"]]
    root.update(action="resync", resync_start="4000", completed="8000 / 16000")
    whole["arrays"][arrays(whole)["vms"]].update(action="idle", resync_start="0", completed="none")
    said = refused(whole, old)
    assert f"{arrays(whole)['/']} (/) 50%" in said and f"{arrays(whole)['vms']} (vms) waits for its turn" in said
    assert said.endswith("Run the same command again when that has ended")


def test_a_good_drive_that_cannot_start_the_server_is_refused_with_the_step(whole):
    said = refused(whole, proof=NO_LOADER)
    assert said.startswith(
        f"vm-1 would not come up again after the swap, for which it is switched off: {NO_LOADER['said']}. Put the boot loader on {S1}"
    )
    assert "replace-a-mirrored-drive-by-hand/#the-boot-loader-on-the-drive-that-stays" in said


@pytest.mark.parametrize(
    "proof, words",
    [
        (None, "it was not asked"),
        ({"passed": False, "boot": False, "said": "mdmonitor is inactive"}, "mdmonitor is inactive"),
    ],
)
def test_without_a_proof_that_passed_nothing_is_taken_out(whole, proof, words):
    assert refused(whole, proof=proof) == f"nothing shows that vm-1 can run on {S1} alone: {words}"


def test_naming_the_wrong_drive_is_said_before_anything_about_its_boot_loader(whole):
    member(whole, "vms", "vdb4")["state"] = "faulty"
    assert "has to stay" in refused(whole, S1, proof=NO_LOADER)


@pytest.mark.parametrize(
    "change, words",
    [
        ({"level": "raid0"}, "is a raid0 of 2"),
        ({"slots": 3}, "is a raid1 of 3"),
        ({"state": "inactive"}, "is not running: it is inactive"),
    ],
)
def test_an_array_that_is_no_running_mirror_of_two_is_refused(whole, change, words):
    whole["arrays"][arrays(whole)["vms"]].update(change)
    assert words in refused(whole)


@pytest.mark.parametrize("role, drive, name", [("good", S1, "vda"), ("old", S2, "vdb")])
@pytest.mark.parametrize("key, value", [("name", "vdz"), ("size", 1), ("diskseq", 99), ("serial", "other")])
def test_another_drive_than_the_one_that_was_shown_is_refused(whole, role, drive, name, key, value):
    shown = decide(copy.deepcopy(whole), S2)["take_out"]
    assert decide(whole, S2, shown=shown)["refusals"] == []
    whole["disks"][name][key] = value
    assert refused(whole, shown=shown) == f"{drive} is no longer the drive that was shown. Look again: {LOOK}"


def test_a_drive_that_went_since_it_was_shown_is_refused(whole):
    shown = decide(copy.deepcopy(whole), S2)["take_out"]
    assert "no longer the drive that was shown" in refused(recorded("bios-gone"), shown=shown)


def test_each_thing_that_could_not_be_read_is_a_refusal_with_and_without_a_drive(whole):
    whole["problems"] = ["/proc/self/mountinfo: it is empty", "/sys/block/vda/size: Input/output error"]
    wanted = ["can't read /proc/self/mountinfo: it is empty", "can't read /sys/block/vda/size: Input/output error"]
    assert decide(whole, S2)["refusals"] == wanted
    assert decide(whole)["refusals"] == wanted


@pytest.mark.parametrize(
    "arrays_declared, words",
    [
        ({}, "is not on an array"),
        ({"system": {"drives": [S1, S2, "virtio-VMDATA0001"]}}, "is on 3 drives"),
        (
            {"system": {"drives": [S1, S2]}, "mirror": {"drives": [S2, "virtio-VMDATA0001"]}},
            f"{S2} is also in the array mirror",
        ),
        ({"system": {"drives": [S1, "virtio-VMDATA0001"]}}, f"{S2} is not a drive of the system array of vm-1"),
    ],
)
def test_a_host_or_a_drive_the_command_is_not_made_for_is_refused(whole, arrays_declared, words):
    assert words in refused(whole, arrays=arrays_declared)


def test_an_installimage_host_is_refused_on_uefi_only(whole):
    whole["installimage"] = True
    assert decide(whole, S2)["refusals"] == []
    whole["firmware"] = "uefi"
    assert "installed by Hetzner's installimage and starts with UEFI" in refused(whole)


# No flag: the first that fits.


def test_a_whole_mirror_offers_either_drive(whole):
    assert advice(whole) == [
        "Nothing is missing. To take out a drive that reports errors, name it:",
        f"  {LOOK} --old {S1}",
        f"  {LOOK} --old {S2}",
    ]


def test_a_failed_member_asks_whether_the_drive_or_the_array_is_at_fault(whole):
    member(whole, "vms", "vdb4")["state"] = "faulty"
    assert advice(whole)[:2] == [
        f"{S2} lacks its part of {arrays(whole)['vms']} (vms).",
        f"The drive failed: {LOOK} --old {S2}",
    ]


def test_a_drive_that_is_gone_has_one_way_on(whole):
    del whole["disks"]["vdb"], whole["links"][S2]
    for array in whole["arrays"].values():
        for name, data in array["members"].items():
            data["gone"] = name.startswith("vdb")
    whole["arrays"][arrays(whole)["vms"]]["members"]["vdb4"]["state"] = "faulty"
    for on, part in (("/", "vdb3"), ("/boot", "vdb2")):
        member(whole, on, part)["state"] = "faulty"
    assert advice(whole) == [f"{S2} is gone from the server. Go on with:", f"  {LOOK} --old {S2}"]


@pytest.mark.parametrize("name", ["bios-removed", "bios-gone"])
def test_after_the_removal_the_same_command_proves_the_good_drive(name):
    lines = advice(recorded(name))
    assert lines[0].startswith(f"No array has a part of {S2}. This proves that the other drive can start the server")
    assert lines[1:] == [f"  {LOOK} --old {S2}"]


def with_new_drive(reading, parts=()):
    reading["links"]["virtio-VMNEW0001"] = "vde"
    partitions = [{"name": f"vde{n}", "number": n, "size": 1, "type": "x", "array_uuid": ""} for n in parts]
    reading["disks"]["vde"] = {
        "name": "vde",
        "size": 15032385536,
        "diskseq": 9,
        "serial": "VMNEW0001",
        "model": "",
        "partitions": partitions,
    }
    return reading


def test_a_drive_the_host_file_does_not_name_is_listed_as_a_possible_replacement():
    lines = advice(with_new_drive(recorded("bios-gone")))
    assert "  virtio-VMNEW0001: vde, serial VMNEW0001, 14 GiB" in lines
    assert f"  {LOOK} --new virtio-VMNEW0001" in lines


@pytest.mark.parametrize(
    "names, offered",
    [
        (["nvme-Model_SERIAL", "nvme-Model_SERIAL_1", "nvme-eui.0001", "nvme-nvme.1b36-0001"], "nvme-Model_SERIAL"),
        (["ata-Model_SERIAL", "scsi-35000", "wwn-0x5000"], "ata-Model_SERIAL"),
        (["scsi-35000", "wwn-0x5000"], "wwn-0x5000"),
        (["nvme-eui.0001", "scsi-35000"], "scsi-35000"),
        (["nvme-eui.0001"], "nvme-eui.0001"),
    ],
)
def test_a_drive_with_several_names_is_offered_once_under_the_one_host_add_writes(names, offered):
    reading = with_new_drive(recorded("bios-gone"))
    del reading["links"]["virtio-VMNEW0001"]
    reading["links"].update(dict.fromkeys(names, "vde"))
    lines = advice(reading)
    assert [line for line in lines if "VMNEW0001" in line] == [f"  {offered}: vde, serial VMNEW0001, 14 GiB"]
    assert [line for line in lines if " --new " in line] == [f"  {LOOK} --new {offered}"]


@pytest.mark.parametrize("odd", ["ata-DISK_S3$(touch${IFS}ran)", "ata-DISK;reboot", "ata-DISK S3", "-ata", "ata-`id`"])
def test_a_name_that_a_host_file_does_not_take_is_never_in_a_command(odd):
    reading = with_new_drive(recorded("bios-gone"))
    reading["links"] = {odd: "vde", **reading["links"]}
    lines = advice(reading)
    assert not [line for line in lines if odd in line]
    assert [line for line in lines if " --new " in line] == [f"  {LOOK} --new virtio-VMNEW0001"]


def test_a_drive_with_no_name_that_a_host_file_takes_is_named_and_not_offered():
    reading = with_new_drive(recorded("bios-gone"))
    del reading["links"]["virtio-VMNEW0001"]
    reading["links"]["ata-DISK_S3$(touch${IFS}ran)"] = "vde"
    lines = advice(reading)
    assert not [line for line in lines if " --new " in line or "$(" in line]
    assert "vde has no name in /dev/disk/by-id that a host file takes, so no command fills it." in lines


def test_a_fill_that_may_have_begun_under_another_name_asks_for_the_command_that_started_it():
    reading = with_new_drive(recorded("bios-gone"), (1, 2, 3, 4))
    del reading["links"]["virtio-VMNEW0001"]
    reading["links"].update({"scsi-35000": "vde", "wwn-0x5000": "vde"})
    member = {"gone": False, "state": "spare", "unreadable": 0, "unreadable_cut": False}
    reading["arrays"][arrays(reading)["vms"]]["members"]["vde4"] = member
    assert advice(reading) == [
        "A new drive is being filled. Give the command that started it again: another id of the drive is refused. "
        "With the id offered here, it is:",
        f"  {LOOK} --new wwn-0x5000",
    ]


def test_a_cd_drive_is_not_offered():
    reading = recorded("bios-gone")
    reading["links"]["ata-QEMU_DVD-ROM_QM00001"] = "sr0"
    reading["disks"]["sr0"] = {
        "name": "sr0",
        "size": 49152,
        "diskseq": 8,
        "serial": "QM00001",
        "model": "",
        "partitions": [],
    }
    assert advice(reading)[1:] == [f"  {LOOK} --old {S2}"]


def test_a_copy_onto_the_replacement_says_how_far_it_is_and_what_to_edit():
    reading = with_new_drive(recorded("bios-gone"), (1, 2, 3, 4))
    reading["links"] = {"nvme-eui.0001": "vde"} | reading["links"]
    for array in arrays(reading).values():
        part = "vde" + next(name for name in reading["arrays"][array]["members"])[-1]
        reading["arrays"][array]["members"][part] = {
            "gone": False,
            "state": "spare",
            "unreadable": 0,
            "unreadable_cut": False,
        }
    names = arrays(reading)
    reading["arrays"][names["vms"]].update(action="recover", completed="1000 / 4000")
    assert advice(reading) == [
        f"{names['vms']} (vms) is being copied: 25%",
        f"In topology/hosts/vm-1.yaml, put virtio-VMNEW0001 in the place of {S2}, then run autark8s host pull vm-1.",
        "When every copy has ended: autark8s host prove mirror vm-1",
    ]


def test_a_comparison_after_a_crash_is_not_called_a_copy(whole):
    root = arrays(whole)["/"]
    whole["arrays"][root].update(action="resync", resync_start="4000", completed="8000 / 16000")
    assert advice(whole) == [
        f"After a crash the server compares its two drives: {root} (/) 50%. Until that has ended, no drive can be taken out. Then look again:",
        f"  {LOOK}",
    ]


def test_each_drive_with_the_only_copy_of_something_is_said(whole):
    member(whole, "/boot", "vdb2")["state"] = "faulty"
    drop(whole, "vms", "vda4")
    assert advice(whole)[0].startswith("Neither drive is whole: ")


def test_a_host_with_no_array_on_its_drives_says_so(whole):
    whole["arrays"] = {}
    assert decide(whole)["lines"][-1].startswith("Neither drive has a part of an array.")
    assert "this is not the mirror the host file describes" in refused(whole)
