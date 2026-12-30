# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Which drive may be erased, and why another must not be. sda is the good drive, sdc the new one, sdd a data drive."""

import copy

import pytest
from ansible_collections.autark8s.host.plugins.module_utils import new_drive

S1, S2, S3, DATA = "ata-S1", "ata-S2", "ata-S3", "ata-DATA"
DECLARED = {"drives": [S1, S2], "others": {DATA: "the array data"}, "groups": ["vms"]}
SIZE = 100 * 2**30


def part(drive, number, array="", **more):
    return {
        "name": f"{drive}{number}",
        "number": number,
        "start": number * 2048,
        "size": 1000,
        "type": "raid",
        "guid": f"{drive}-{number}",
        "array_uuid": array,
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
        "array_uuid": "",
        "signatures": {},
        "member_of": {},
    }


def array(uuid, *holders, **members):
    return {
        "uuid": uuid,
        "holders": list(holders),
        "members": {name: {"state": state} for name, state in members.items()},
    }


def mapping(name, *holders, kind="LVM-", open_count=None):
    count = len(holders) if open_count is None else open_count
    return {"name": name, "uuid": f"{kind}{name}", "holders": list(holders), "open": count}


def volume(device, uuid, group, group_uuid):
    return {"device": device, "uuid": uuid, "group": group, "group_uuid": group_uuid}


@pytest.fixture(name="host")
def one_drive_left():
    """The good drive alone in both arrays, its own group vms on md2, and an empty new drive."""
    return {
        "problems": [],
        "links": {S1: "sda", "wwn-S1": "sda", S3: "sdc", DATA: "sdd"},
        "disks": {
            "sda": disk("sda", part("sda", 1), part("sda", 2, "boot"), part("sda", 3, "root")),
            "sdc": disk("sdc"),
            "sdd": disk("sdd"),
        },
        "arrays": {"md1": array("boot", sda2="in_sync"), "md2": array("root", "dm-0", sda3="in_sync")},
        "mappings": {"dm-0": mapping("vms-a")},
        "mounted": [["md1", "/boot"]],
        "swaps": [],
        "mdadm_conf": ["boot", "root"],
        "lvm": {"volumes": [volume("md2", "pv-own", "vms", "vg-own")], "devices_file": None},
    }


def used(host, *partitions):
    host["disks"]["sdc"]["partitions"] = list(partitions)
    host["disks"]["sdc"]["member_of"] = {
        part["name"]: [part["array_uuid"]] for part in partitions if part["array_uuid"]
    }
    return host["disks"]["sdc"]


def why(host, new=S3):
    before = copy.deepcopy(host)
    said = new_drive.why_not(host, DECLARED, S1, new)
    assert host == before
    return said


def refused(host, words, new=S3):
    said = why(host, new)
    assert len(said) == 1 and words in said[0], said


def test_an_empty_drive_and_a_used_one_that_nothing_uses_may_be_erased(host):
    assert why(host) == []
    used(host, part("sdc", 1), part("sdc", 2, "theirs", holders=["md9"]))
    host["arrays"]["md9"] = array("theirs", "dm-9", sdc2="in_sync")
    host["mappings"]["dm-9"] = mapping("vms-b")
    host["lvm"]["volumes"].append(volume("md9", "pv-theirs", "vms", "vg-theirs"))
    assert why(host) == []


# Scenario 7: each row.


@pytest.mark.parametrize("name", [S1, "wwn-S1"])
def test_scenario_7_the_good_drive_by_any_of_its_names(host, name):
    refused(host, "holds the system. Name the new drive", name)


def test_scenario_7_a_data_drive_of_the_host_file(host):
    refused(host, "the host file has it for the array data", DATA)


@pytest.mark.parametrize("on", ["sdc", "sdc1", "md9", "dm-9"])
def test_scenario_7_something_of_it_is_mounted_or_swapped_to(host, on):
    used(host, part("sdc", 1, "theirs"))
    host["arrays"]["md9"] = array("theirs", "dm-9", sdc1="in_sync")
    host["mappings"]["dm-9"] = mapping("theirs-root")
    swapping = copy.deepcopy(host)
    host["mounted"].append([on, "/mnt"])
    refused(host, f"{on} is mounted at /mnt")
    swapping["swaps"].append(on)
    refused(swapping, f"the server swaps to {on}")


def test_scenario_7_the_old_drive_still_in_use(host):
    host["links"][S2] = "sdb"
    host["disks"]["sdb"] = disk("sdb", part("sdb", 2, "boot"))
    host["arrays"]["md1"]["members"]["sdb2"] = {"state": "faulty"}
    refused(host, f"Run --old {S2} first", S2)
    refused(host, f"{S2} still has a part of md1. Take it out first, with --old")


def test_scenario_7_another_drive_is_being_filled(host):
    host["links"]["ata-S4"] = "sde"
    host["disks"]["sde"] = disk("sde", part("sde", 2, "boot"))
    host["arrays"]["md1"]["members"]["sde2"] = {"state": "spare"}
    refused(host, "ata-S4 is being filled already: go on with that drive")


def test_a_member_whose_drive_is_gone_goes_first(host):
    host["arrays"]["md1"]["members"]["sdb2"] = {"state": "faulty"}
    refused(host, "Take it out first, with --old")


def test_scenario_7_a_volume_group_shared_with_another_drive(host):
    used(host, part("sdc", 1))
    host["lvm"]["volumes"] += [volume("sdc1", "a", "big", "vg-big"), volume("sdd", "b", "big", "vg-big")]
    refused(host, "the volume group big is on ata-S3 and also on sdd")


def test_scenario_7_the_only_group_of_a_name_of_the_host_file(host):
    used(host, part("sdc", 1), part("sdc", 2))
    host["lvm"]["volumes"] = [volume("sdc1", "a", "vms", "vg-1")]
    refused(host, "this one may be it")
    # A second group of that name on the same drive proves nothing.
    host["lvm"]["volumes"].append(volume("sdc2", "b", "vms", "vg-2"))
    refused(host, "this one may be it")
    # Nor does one on another drive that the host file does not name: that may be a second used drive.
    host["links"]["ata-S4"] = "sde"
    host["disks"]["sde"] = disk("sde", part("sde", 1))
    host["lvm"]["volumes"].append(volume("sde1", "c", "vms", "vg-3"))
    refused(host, "this one may be it")
    host["lvm"]["volumes"].append(volume("", "d", "vms", "vg-own"))
    refused(host, "this one may be it")


@pytest.mark.parametrize("device", ["sda1", "md2", "sdd"])
def test_the_hosts_own_group_on_a_drive_of_the_host_file_shows_that_the_other_is_not(host, device):
    used(host, part("sdc", 1))
    host["lvm"]["volumes"] = [volume("sdc1", "a", "vms", "vg-1"), volume(device, "b", "vms", "vg-own")]
    assert why(host) == []


def test_scenario_7_a_drive_that_is_too_small_or_of_another_kind(host):
    host["disks"]["sdc"]["size"] = SIZE - 512
    refused(host, "ask for one at least as big")
    host["disks"]["sdc"].update(size=SIZE, sector=4096)
    refused(host, "has sectors of 4096 bytes")


# What makes a used drive this host's.


def test_an_array_that_is_also_on_another_drive(host):
    used(host, part("sdc", 1, "shared"))
    host["disks"]["sdd"]["partitions"] = [part("sdd", 1, "shared")]
    refused(host, "the array shared is on ata-S3 and also on sdd1")
    host["disks"]["sdd"]["partitions"] = []
    host["arrays"]["md9"] = array("shared", sdc1="in_sync", sdd="in_sync")
    refused(host, "md9 is on ata-S3 and also on sdd")


def test_an_array_of_mdadm_conf_unless_the_good_drive_runs_it(host):
    used(host, part("sdc", 1, "root"))
    assert why(host) == []
    host["arrays"]["md2"]["members"]["sda3"]["state"] = "faulty"
    refused(host, "the array root is on ata-S3 and also on sda3")
    host["disks"]["sda"]["partitions"][2]["array_uuid"] = ""
    refused(host, "named in /etc/mdadm.conf")


def test_an_array_that_does_not_say_which_it_is(host):
    used(host, part("sdc", 1))
    host["arrays"]["md9"] = array("", sdc1="in_sync")
    refused(host, "can't read which array md9")


@pytest.mark.parametrize("device", ["sdc", "sdc1"])
def test_a_member_of_an_array_that_can_not_be_told(host, device):
    used(host, part("sdc", 1))["member_of"][device] = [""]
    refused(host, f"can't read which array {device} on {S3} belongs to")
    refused(host, "erase this drive by hand: https://")


def test_a_whole_drive_that_is_a_member_counts_like_a_partition(host):
    host["disks"]["sdc"]["member_of"]["sdc"] = ["shared"]
    assert why(host) == []
    host["disks"]["sdd"]["array_uuid"] = "shared"
    refused(host, "the array shared is on ata-S3 and also on sdd")
    host["mdadm_conf"].append("shared")
    host["disks"]["sdd"]["array_uuid"] = ""
    refused(host, "named in /etc/mdadm.conf")


def test_a_volume_whose_group_can_not_be_told(host):
    new = used(host, part("sdc", 1))
    new["signatures"]["sdc1"] = ["LVM2_member"]
    refused(host, f"can't read which volume group sdc1 on {S3} belongs to")
    host["lvm"]["volumes"].append(volume("sdc1", "a", "[unknown]", ""))
    refused(host, f"can't read which volume group sdc1 on {S3} belongs to")
    host["lvm"]["volumes"][-1]["group"] = ""
    assert why(host) == []


def test_a_volume_inside_a_member_of_an_array_is_not_expected_in_lvms_list(host):
    used(host, part("sdc", 1, "theirs"))["signatures"]["sdc1"] = ["linux_raid_member", "LVM2_member"]
    assert why(host) == []


def test_a_volume_in_the_devices_file(host):
    used(host, part("sdc", 1))
    host["lvm"]["volumes"].append(volume("sdc1", "listed", "theirs", "vg-theirs"))
    host["lvm"]["devices_file"] = ["other"]
    assert why(host) == []
    host["lvm"]["devices_file"].append("listed")
    refused(host, "this server's list of LVM devices")


@pytest.mark.parametrize(
    "holder, words",
    [
        (mapping("luks-1", kind="CRYPT-LUKS2-"), "luks-1 is opened on it"),
        (mapping("theirs-a", open_count=1), "theirs-a is held open"),
        (None, "does not know what that is"),
    ],
)
def test_what_holds_it(host, holder, words):
    used(host, part("sdc", 1, holders=["dm-9"]))
    if holder:
        host["mappings"]["dm-9"] = holder
    refused(host, words)


def test_no_answer_is_never_nothing_there(host):
    host["problems"] = ["/proc/self/mountinfo: it is empty"]
    refused(host, "can't read /proc/self/mountinfo: it is empty")
    host["problems"] = []
    refused(host, "is not a drive of the server", "ata-NONE")
    del host["links"][S1], host["links"]["wwn-S1"]
    refused(host, "is gone from the server")


# What an earlier run did.


@pytest.fixture(name="begun")
def begun_host(host):
    """The new drive has the computed table, and /boot is being copied to it."""
    table = new_drive.table(host["disks"]["sda"], S3)
    new = used(host, *(part("sdc", p["number"]) | p for p in table["partitions"]))
    new["guid"] = table["guid"]
    new["partitions"][1]["array_uuid"] = "boot"
    host["arrays"]["md1"]["members"]["sdc2"] = {"state": "spare"}
    return host


def test_scenario_9_what_an_earlier_run_joined_is_set_aside(begun):
    good, new = begun["disks"]["sda"], begun["disks"]["sdc"]
    assert why(begun) == []
    assert new_drive.set_aside(begun, good, new, S3) == ["sdc2"]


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
