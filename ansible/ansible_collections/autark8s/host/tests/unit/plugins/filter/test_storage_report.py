# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests for the storage role's normalized host report output."""

from ansible_collections.autark8s.host.plugins.filter.storage_plan import (
    ERASING,
    storage_changes,
    storage_erases,
    storage_plan,
)
from ansible_collections.autark8s.host.tests.unit.plugins.filter.test_storage_plan import (
    DEV_A,
    GIB,
    A,
    B,
    C,
    D,
    built,
    declared,
    edit,
    hdd_built,
    host,
    plan,
    system_parts,
    with_vgs,
)


def test_new_host_wipe_reports_drive_id_holds_and_incomplete_wiring():
    sc = host()
    sc["drives"][B]["content"] = {"fs": "ext4"}
    decl = declared(("data", {"on": B, "encrypted": True}), check_mode=True)
    result = plan(sc, decl)
    assert result["errors"] == []
    rep = result["report"]
    assert rep["errors"] == []
    assert "how the host unlocks and boots from its drives was not previewed" in rep["incomplete"]

    wipes = [c for c in rep["changes"] if c["action"] == "wipe"]
    assert len(wipes) == 1
    assert wipes[0] == {
        "action": "wipe",
        "kind": "drive",
        "name": B,
        "fields": [{"name": "holds", "was": "ext4"}],
        "loses": f"drive {B}",
    }
    assert any(c["action"] == "create" and c["kind"] == "volume_group" and c["name"] == "data" for c in rep["changes"])


def test_in_use_removal_emits_one_change_per_thing_lost_with_human_names():
    sc = built()
    decl = with_vgs(declared(check_mode=True), data={"on": B, "encrypted": True})
    result = plan(sc, decl)
    assert result["errors"] == []
    rep = result["report"]

    losing = [c for c in rep["changes"] if c.get("loses")]
    assert len(losing) == len(storage_erases(result["actions"]))
    by_kind = {(c["action"], c["kind"]): c for c in losing}
    assert by_kind[("remove", "storage_pool")]["name"] == "vms"
    assert by_kind[("remove", "volume_group")]["name"] == "vms"
    assert by_kind[("remove", "volume_group")]["loses"] == "volume group vms"
    assert by_kind[("erase", "luks")]["name"] == f"partition 4 of {A}"
    assert by_kind[("erase", "luks")]["loses"] == f"LUKS volume on partition 4 of {A}"
    assert by_kind[("remove", "partition")]["name"] == f"partition 4 of {A}"
    assert by_kind[("remove", "partition")]["loses"] == f"partition 4 of {A}"


def test_encrypted_array_removal_names_human_devices_not_kernel_paths():
    sc = hdd_built()
    decl = with_vgs(declared(hardware_drives=[A, B, C, D], check_mode=True))
    result = plan(sc, decl)
    assert result["errors"] == []
    rep = result["report"]

    losing = [c for c in rep["changes"] if c.get("loses")]
    assert len(losing) == len(storage_erases(result["actions"]))
    luks = [c for c in losing if c["action"] == "erase" and c["kind"] == "luks"]
    assert len(luks) == 1
    assert "/dev/" not in luks[0]["name"]
    assert luks[0]["loses"] == f"LUKS volume on {luks[0]['name']}"
    stopped = [c for c in losing if c["action"] == "stop" and c["kind"] == "array"]
    assert len(stopped) == 1
    assert C in stopped[0]["loses"] and D in stopped[0]["loses"]


def test_new_host_observation_failure_populates_report_errors():
    decl = declared(("data", {"on": B, "encrypted": True}), check_mode=True)
    result = storage_plan({"commands": {}}, decl)
    assert result["errors"]
    assert result["report"] == {
        "changes": [],
        "incomplete": [],
        "warnings": [],
        "errors": result["errors"],
    }


def test_in_use_unreadable_drive_on_removal_populates_report_errors():
    sc = edit(built(), "wipefs:nvme1n1", {"rc": 1, "stdout": ""})
    decl = with_vgs(declared(check_mode=True), data={"on": B, "encrypted": True})
    result = plan(sc, decl)
    assert result["errors"]
    assert result["report"]["errors"] == result["errors"]
    assert result["report"]["changes"] == []
    assert result["report"]["incomplete"] == []


def test_closed_luks_in_check_mode_marks_incomplete():
    sc = built()
    sc["drives"][B]["content"]["luks"]["open"] = False
    result = plan(sc, declared(check_mode=True))
    assert result["errors"] == []
    assert any("closed" in reason for reason in result["report"]["incomplete"])


def test_unencrypted_host_with_no_volume_groups_or_actions_is_complete():
    parts = system_parts()
    parts[2]["content"] = {"pv": {"vg": "system", "lvs": [{"name": "root", "mount": "/", "extents": 100}]}}
    sc = {
        "drives": {A: {"dev": DEV_A, "size": 512 * GIB, "partitions": parts}},
        "crypttab": "",
        "domains": {},
    }
    decl = with_vgs(declared(hardware_drives=[A], check_mode=True))
    decl["storage"]["system"]["encrypted"] = False
    result = plan(sc, decl)
    assert result["errors"] == []
    assert result["report"]["changes"] == []
    assert result["report"]["incomplete"] == []


def test_every_erasing_action_and_replaces_sets_loses():
    for action_name in ERASING:
        sample = {
            "action": action_name,
            "target": "t",
            "drive": B,
            "number": 1,
            "at": {"drive": B},
            "holds": ["ext4"],
            "members": [{"drive": C}],
        }
        [change] = storage_changes([sample])
        assert change.get("loses"), f"{action_name} must set loses"

    [replaced] = storage_changes(
        [{"action": "format_luks", "target": "data", "at": {"drive": B}, "replaces": ["ext4"]}]
    )
    assert replaced["loses"] == f"ext4 on {B}"

    [unknown] = storage_changes([{"action": "future_erase", "target": "x", "replaces": ["ext4"]}])
    assert unknown["loses"] == "future_erase x"


def test_storage_changes_covers_resize_and_create_actions():
    changes = storage_changes(
        [
            {"action": "add_to_devices_file", "target": "/dev/vdb", "at": {"drive": B}},
            {"action": "close_luks", "target": "luks-1", "at": {"mapper": "luks-1", "on": {"drive": B}}},
            {"action": "resume_pvmove", "target": "data"},
            {"action": "pvmove", "target": "data", "source": "10-20", "dest": ["0-9"]},
            {"action": "resize_pv", "target": "data", "direction": "shrink", "size": 1024},
            {"action": "resize_luks", "target": "data", "direction": "grow", "size": None},
            {
                "action": "resize_partition",
                "target": "data",
                "at": {"drive": A, "number": 4},
                "direction": "shrink",
                "end": 9999,
            },
            {
                "action": "create_partition",
                "target": "data",
                "vg": "data",
                "drive": A,
                "number": 4,
                "start": 2048,
                "end": 9999,
                "new_table": True,
            },
            {"action": "create_array", "target": "hdd", "members": [{"drive": C}, {"drive": D}]},
            {"action": "open_luks", "target": "data", "at": {"drive": B}},
            {"action": "create_vg", "target": "plain", "at": {"drive": B}, "replaces": ["xfs"]},
        ]
    )
    assert [(c["action"], c["kind"], c["name"]) for c in changes] == [
        ("update", "physical_volume", B),
        ("close", "luks", "luks-1"),
        ("resume", "volume_group", "data"),
        ("move", "volume_group", "data"),
        ("resize", "physical_volume", "data"),
        ("resize", "luks", "data"),
        ("resize", "partition", f"partition 4 of {A}"),
        ("create", "partition", f"partition 4 of {A}"),
        ("create", "array", "hdd"),
        ("open", "luks", "data"),
        ("create", "volume_group", "plain"),
    ]
    assert changes[-1]["loses"] == f"xfs on {B}"
    assert all(not c.get("loses") for c in changes[:-1])
