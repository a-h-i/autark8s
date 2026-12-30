# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Which drive may be erased, and why another must not be. sda is the good drive, sdc the new one, sdd a data drive."""

import copy

import pytest
from ansible_collections.autark8s.host.plugins.module_utils import new_drive

S1, S2, S3, DATA = "ata-S1", "ata-S2", "ata-S3", "ata-DATA"
DRIVES = [S1, S2]
SIZE = 100 * 2**30


def part(drive, number, **more):
    return {
        "name": f"{drive}{number}",
        "number": number,
        "start": number * 2048,
        "size": 1000,
        "type": "raid",
        "guid": f"{drive}-{number}",
        "holders": [],
        **more,
    }


def disk(name, *partitions, size=SIZE, sector=512):
    return {
        "name": name,
        "size": size,
        "sector": sector,
        "guid": f"{name}-0",
        "partitions": list(partitions),
        "holders": [],
    }


def array(*holders, **members):
    return {
        "state": "clean",
        "holders": list(holders),
        "members": {name: {"state": state} for name, state in members.items()},
    }


def mapping(name, *holders, open_count=None):
    count = len(holders) if open_count is None else open_count
    return {"name": name, "holders": list(holders), "open": count}


@pytest.fixture(name="host")
def one_drive_left():
    """The good drive alone in both arrays, its own group vms on md2, and an empty new drive."""
    return {
        "problems": [],
        "links": {S1: "sda", "wwn-S1": "sda", S3: "sdc", DATA: "sdd"},
        "disks": {
            "sda": disk("sda", part("sda", 1), part("sda", 2), part("sda", 3)),
            "sdc": disk("sdc"),
            "sdd": disk("sdd"),
        },
        "arrays": {"md1": array(sda2="in_sync"), "md2": array("dm-0", sda3="in_sync")},
        "mappings": {"dm-0": mapping("vms-a")},
        "mounted": [["md1", "/boot"]],
        "swaps": [],
    }


def used(host, *partitions):
    host["disks"]["sdc"]["partitions"] = list(partitions)
    return host["disks"]["sdc"]


def why(host, new=S3):
    before = copy.deepcopy(host)
    said = new_drive.why_not(host, DRIVES, S1, new)
    assert host == before
    return said


def refused(host, words, new=S3):
    said = why(host, new)
    assert len(said) == 1 and words in said[0], said


def test_an_empty_drive_and_a_used_one_that_nothing_uses_may_be_erased(host):
    assert why(host) == []
    used(host, part("sdc", 1), part("sdc", 2, holders=["md9"]))
    host["arrays"]["md9"] = array("dm-9", sdc2="in_sync")
    host["mappings"]["dm-9"] = mapping("vms-b")
    assert why(host) == []


def test_a_drive_that_was_used_for_something_else_may_be_erased(host):
    assert why(host, DATA) == []
    host["disks"]["sdd"]["holders"] = ["md9"]
    host["arrays"]["md9"] = array("dm-9", sdd="in_sync", sde="in_sync")
    host["mappings"].update({"dm-9": mapping("luks-data", "dm-8"), "dm-8": mapping("data-a")})
    assert why(host, DATA) == []


# Scenario 7: each row.


@pytest.mark.parametrize("name", [S1, "wwn-S1"])
def test_scenario_7_the_good_drive_by_any_of_its_names(host, name):
    refused(host, "holds the system. Name the new drive", name)


@pytest.mark.parametrize("on", ["sdc", "sdc1", "md9", "dm-9"])
def test_scenario_7_something_of_it_is_mounted_or_swapped_to(host, on):
    used(host, part("sdc", 1))
    host["arrays"]["md9"] = array("dm-9", sdc1="in_sync")
    host["mappings"]["dm-9"] = mapping("theirs-root")
    swapping = copy.deepcopy(host)
    host["mounted"].append([on, "/mnt"])
    refused(host, f"{on} is mounted at /mnt")
    swapping["swaps"].append(on)
    refused(swapping, f"the server swaps to {on}")


def test_scenario_7_the_old_drive_still_in_use(host):
    host["links"][S2] = "sdb"
    host["disks"]["sdb"] = disk("sdb", part("sdb", 2))
    host["arrays"]["md1"]["members"]["sdb2"] = {"state": "faulty"}
    refused(host, f"Run --old {S2} first", S2)
    refused(host, f"{S2} still has a part of md1. Take it out first, with --old")


def test_scenario_7_a_whole_drive_in_one_of_the_systems_arrays(host):
    host["arrays"]["md1"]["members"]["sdc"] = {"state": "in_sync"}
    refused(host, f"{S3} still has a part in the system's arrays. Run --old {S3} first")


def test_scenario_7_another_drive_is_being_filled(host):
    host["links"]["ata-S4"] = "sde"
    host["disks"]["sde"] = disk("sde", part("sde", 2))
    host["arrays"]["md1"]["members"]["sde2"] = {"state": "spare"}
    refused(host, "ata-S4 is being filled already: go on with that drive")


def test_a_member_whose_drive_is_gone_goes_first(host):
    host["arrays"]["md1"]["members"]["sdb2"] = {"state": "faulty"}
    refused(host, "Take it out first, with --old")


def test_scenario_7_a_drive_that_is_too_small_or_of_another_kind(host):
    host["disks"]["sdc"]["size"] = SIZE - 512
    refused(host, "ask for one at least as big")
    host["disks"]["sdc"].update(size=SIZE, sector=4096)
    refused(host, "has sectors of 4096 bytes")


@pytest.mark.parametrize(
    "holder, words",
    [
        (mapping("theirs-a", open_count=1), "theirs-a is held open"),
        (None, "does not know what that is"),
    ],
)
def test_what_holds_it(host, holder, words):
    used(host, part("sdc", 1, holders=["dm-9"]))
    if holder:
        host["mappings"]["dm-9"] = holder
    refused(host, words)


def test_what_holds_the_whole_drive(host):
    host["disks"]["sdc"]["holders"] = ["dm-9"]
    host["mappings"]["dm-9"] = mapping("theirs")
    host["mounted"].append(["dm-9", "/mnt"])
    refused(host, "dm-9 is mounted at /mnt")


def test_no_answer_is_never_nothing_there(host):
    host["problems"] = ["/proc/self/mountinfo: it is empty"]
    refused(host, "can't read /proc/self/mountinfo: it is empty")
    host["problems"] = []
    refused(host, "is not a drive of the server", "ata-NONE")
    del host["links"][S1], host["links"]["wwn-S1"]
    refused(host, "is gone from the server")


@pytest.mark.parametrize("key", ["guid", "type"])
def test_scenario_8_a_table_of_the_good_drive_without_an_answer(host, key):
    host["disks"]["sda"]["partitions"][1][key] = ""
    refused(host, f"can't read the partition table of {S1}: udev does not say. On the server, run udevadm trigger")


def test_scenario_8_the_good_drives_own_id_without_an_answer(host):
    host["disks"]["sda"]["guid"] = ""
    refused(host, f"can't read the partition table of {S1}")


# What an earlier run did.


@pytest.fixture(name="begun")
def begun_host(host):
    """The new drive has the computed table, and /boot is being copied to it."""
    table = new_drive.table(host["disks"]["sda"], S3)
    new = used(host, *(part("sdc", p["number"]) | p for p in table["partitions"]))
    new["guid"] = table["guid"]
    host["arrays"]["md1"]["members"]["sdc2"] = {"state": "spare"}
    return host


def test_scenario_9_what_an_earlier_run_joined_is_set_aside(begun):
    good, new = begun["disks"]["sda"], begun["disks"]["sdc"]
    assert why(begun) == []
    assert new_drive.set_aside(begun, good, new, S3) == ["sdc2"]


def test_a_partition_in_the_array_of_another_is_not_what_an_earlier_run_joined(begun):
    begun["arrays"]["md2"]["members"]["sdc2"] = begun["arrays"]["md1"]["members"].pop("sdc2")
    refused(begun, f"Run --old {S3} first")


@pytest.mark.parametrize("key, value", [("guid", "x"), ("start", 1), ("size", 1), ("type", "x"), ("number", 9)])
def test_without_the_computed_table_a_member_is_from_before(begun, key, value):
    begun["disks"]["sdc"]["partitions"][0][key] = value
    refused(begun, f"Run --old {S3} first")


def test_the_table_is_the_new_drives_own(host):
    good = host["disks"]["sda"]
    guids = [
        [t["guid"], *(p["guid"] for p in t["partitions"])]
        for t in (new_drive.table(good, S3), new_drive.table(good, S2))
    ]
    assert len({*guids[0], *guids[1], good["guid"], *(p["guid"] for p in good["partitions"])}) == 12
    assert new_drive.table(good, S3) == new_drive.table(good, S3)
