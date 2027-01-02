# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests for the storage role's normalized host report output."""

import json

import pytest
from ansible_collections.autark8s.host.plugins.filter.storage_plan import (
    CREATE_ORDER,
    ERASING,
    REMOVE_ORDER,
    RESIZE_ORDER,
    Planner,
    storage_changes,
    storage_erases,
    storage_plan,
)
from ansible_collections.autark8s.host.plugins.plugin_utils.host_report import (
    MARKER_VAR,
    HostReportBuilder,
)
from ansible_collections.autark8s.host.tests.unit.plugins.filter.test_storage_plan import (
    DATA_LUKS,
    DEV_A,
    DEV_D,
    GIB,
    PLAIN_SHRUNK,
    A,
    B,
    C,
    D,
    built,
    declared,
    edit,
    hdd_built,
    hdd_declared,
    host,
    lv,
    plain_declared,
    plain_vms,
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
    assert wipes == [
        {
            "action": "wipe",
            "kind": "drive",
            "name": B,
            "fields": [{"name": "holds", "was": "ext4"}],
            "loses": True,
        }
    ]
    assert any(
        c["action"] == "create" and c["kind"] == "volume_group" and c["name"] == "data" and "loses" not in c
        for c in rep["changes"]
    )


def test_in_use_removal_emits_one_change_per_thing_lost_with_human_names():
    sc = built()
    decl = with_vgs(declared(check_mode=True), data={"on": B, "encrypted": True})
    result = plan(sc, decl)
    assert result["errors"] == []
    rep = result["report"]

    losing = [c for c in rep["changes"] if c.get("loses") is True]
    assert len(losing) == len(storage_erases(result["actions"]))
    by_kind = {(c["action"], c["kind"]): c for c in losing}
    assert by_kind[("remove", "storage_pool")] == {
        "action": "remove",
        "kind": "storage_pool",
        "name": "vms",
        "loses": True,
    }
    assert by_kind[("remove", "volume_group")]["name"] == "vms"
    assert by_kind[("erase", "luks")]["name"] == f"partition 4 of {A}"
    assert by_kind[("remove", "partition")]["name"] == f"partition 4 of {A}"


def test_encrypted_array_removal_names_human_devices_not_kernel_paths():
    sc = hdd_built()
    decl = with_vgs(declared(hardware_drives=[A, B, C, D], check_mode=True))
    result = plan(sc, decl)
    assert result["errors"] == []
    rep = result["report"]

    losing = [c for c in rep["changes"] if c.get("loses") is True]
    assert len(losing) == len(storage_erases(result["actions"]))
    luks = [c for c in losing if c["action"] == "erase" and c["kind"] == "luks"]
    assert len(luks) == 1
    assert "/dev/" not in luks[0]["name"]
    stopped = [c for c in losing if c["action"] == "stop" and c["kind"] == "array"]
    assert len(stopped) == 1
    members = next(f["was"] for f in stopped[0]["fields"] if f["name"] == "members")
    assert C in members and D in members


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


def test_closed_luks_with_another_vg_inside_fails_report_without_breaking_terminal_check():
    sc = built()
    sc["drives"][B]["content"]["luks"]["content"] = {"pv": {"vg": "other", "lvs": []}}
    sc["drives"][B]["content"]["luks"]["open"] = False
    result = plan(sc, declared(check_mode=True))
    assert result["errors"] == []
    assert any("would open it" in n for n in result["notes"])
    rep = result["report"]
    assert rep["changes"] == []
    assert rep["incomplete"] == []
    assert any("data:" in e and "open it on the host, then run the preview again" in e for e in rep["errors"])
    assert not any("would open it" in e for e in rep["errors"])
    assert rep["warnings"] == []


def test_closed_luks_with_filesystem_inside_fails_report():
    sc = built()
    sc["drives"][B]["content"]["luks"]["content"] = {"fs": "ext4"}
    sc["drives"][B]["content"]["luks"]["open"] = False
    result = plan(sc, declared(check_mode=True))
    assert result["errors"] == []
    rep = result["report"]
    assert rep["changes"] == []
    assert rep["incomplete"] == []
    assert any("data:" in e and "open it on the host, then run the preview again" in e for e in rep["errors"])
    assert rep["warnings"] == []


def test_unassembled_array_in_check_mode_fails_report():
    sc = hdd_built()
    del sc["arrays"]["hdd"]["dev"]
    decl = hdd_declared()
    decl["check_mode"] = True
    result = plan(sc, decl)
    assert result["errors"] == []
    assert any("would assemble it" in n for n in result["notes"])
    rep = result["report"]
    assert rep["changes"] == []
    assert rep["incomplete"] == []
    assert any("hdd:" in e and "assemble it on the host" in e and "run the preview again" in e for e in rep["errors"])
    assert not any("would assemble it" in e for e in rep["errors"])
    assert rep["warnings"] == []


def test_degraded_array_is_a_warning_not_an_error_or_incomplete():
    sc = hdd_built()
    sc["arrays"]["hdd"]["degraded"] = 1
    decl = hdd_declared()
    decl["check_mode"] = True
    result = plan(sc, decl)
    assert result["errors"] == []
    rep = result["report"]
    assert rep["errors"] == []
    assert any("degraded" in w for w in rep["warnings"])
    assert not any("degraded" in inc for inc in rep["incomplete"])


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


def test_every_planned_action_is_mapped_and_unknown_raises():
    sample_fields = {
        "add_to_devices_file": {"target": "/dev/vdb", "at": {"drive": B}},
        "retire_pool": {"target": "data", "undefine": True},
        "remove_vg": {"target": "data", "overwrites": "1.00 GiB"},
        "close_luks": {"target": "luks-1", "at": {"mapper": "luks-1", "on": {"drive": B}}},
        "erase_luks": {"target": "/dev/vdb", "at": {"drive": B}, "keyfile": "data"},
        "stop_array": {"target": "/dev/md127", "members": [{"drive": C}, {"drive": D}]},
        "delete_partition": {"target": f"{A}:4", "drive": A, "number": 4},
        "wipe_drive": {"target": B, "drive": B, "holds": ["ext4"]},
        "drop_overwrite": {"target": "data", "vg": "data"},
        "resume_pvmove": {"target": "data"},
        "pvmove": {"target": "data", "source": "10-20", "dest": ["0-9"]},
        "overwrite_moved": {"target": "data", "vg": "data", "size": 2 * GIB},
        "resize_pv": {"target": "data", "direction": "shrink", "size": 1024},
        "resize_luks": {"target": "data", "direction": "grow", "size": None},
        "resize_partition": {"target": "data", "at": {"drive": A, "number": 4}, "direction": "shrink", "end": 9999},
        "create_partition": {
            "target": "data",
            "vg": "data",
            "drive": A,
            "number": 4,
            "start": 2048,
            "end": 9999,
            "new_table": True,
        },
        "create_array": {"target": "hdd", "members": [{"drive": C}, {"drive": D}]},
        "format_luks": {"target": "data", "at": {"drive": B}, "replaces": []},
        "open_luks": {"target": "data", "at": {"drive": B}},
        "create_vg": {"target": "data", "at": {"drive": B}, "replaces": []},
    }
    all_actions = REMOVE_ORDER + RESIZE_ORDER + CREATE_ORDER
    for name in all_actions:
        assert name in sample_fields, f"missing test sample for {name}"
        changes = storage_changes([{"action": name, **sample_fields[name]}])
        assert changes
        if name in ERASING:
            assert any(c.get("loses") is True for c in changes), f"{name} must set loses=True"
        else:
            assert all("loses" not in c for c in changes), f"{name} should not set loses"

    assert storage_changes([{"action": "retire_pool", "target": "data", "undefine": False}]) == [
        {"action": "stop", "kind": "storage_pool", "name": "data"}
    ]

    with pytest.raises(ValueError, match="unknown storage action"):
        storage_changes([{"action": "future_action", "target": "x"}])


def test_partition_table_on_open_luks_mapping_reports_erase_with_loses():
    sc = built()
    sc["drives"][B]["content"]["luks"]["content"] = None
    edit(
        sc,
        f"wipefs:luks-{DATA_LUKS}",
        json.dumps({"signatures": [{"type": "gpt", "uuid": None}, {"type": "PMBR", "uuid": None}]}),
    )
    result = plan(sc, declared(check_mode=True))
    assert result["errors"] == []
    rep = result["report"]
    assert rep["errors"] == []
    assert any(
        c["action"] == "erase"
        and c["kind"] == "luks"
        and c.get("loses") is True
        and any(f["name"] == "holds" and "partition table" in f["was"] for f in c.get("fields") or [])
        for c in rep["changes"]
    )
    assert any(
        c["action"] == "create" and c["kind"] == "volume_group" and c["name"] == "data" and "loses" not in c
        for c in rep["changes"]
    )


def test_undeclared_unassembled_array_fails_preview_until_assembled():
    # Plain VG with an LV inside an undeclared array.
    sc = hdd_built()
    sc["arrays"]["hdd"]["content"] = {"pv": {"vg": "archives", "lvs": [{"name": "db", "extents": 2048}]}}
    del sc["arrays"]["hdd"]["dev"]
    decl = with_vgs(declared(hardware_drives=[A, B, C, D], check_mode=True))
    result = plan(sc, decl)
    assert result["errors"] == []
    rep = result["report"]
    assert rep["changes"] == []
    assert any("assemble it on the host (mdadm --assemble --scan)" in e for e in rep["errors"])

    # Once assembled, the preview succeeds and lists VG removal and LV zeroing.
    sc["arrays"]["hdd"]["dev"] = "/dev/md127"
    assembled = plan(sc, decl)
    assert assembled["report"]["errors"] == []
    vg_rm = [c for c in assembled["report"]["changes"] if c["action"] == "remove" and c["kind"] == "volume_group"]
    assert len(vg_rm) == 1
    assert vg_rm[0]["name"] == "archives"
    assert vg_rm[0]["loses"] is True
    assert any(f["name"] == "overwrites" and "db" in f["is"] for f in vg_rm[0]["fields"])

    # Encrypted undeclared array (LUKS + keyfile) also fails preview until assembled.
    enc = hdd_built()
    del enc["arrays"]["hdd"]["dev"]
    enc_res = plan(enc, decl)
    assert enc_res["errors"] == []
    assert enc_res["report"]["changes"] == []
    assert any("assemble it on the host (mdadm --assemble --scan)" in e for e in enc_res["report"]["errors"])

    enc["arrays"]["hdd"]["dev"] = "/dev/md127"
    enc_assembled = plan(enc, decl)
    assert enc_assembled["report"]["errors"] == []
    assert any(
        c["action"] == "erase" and c["kind"] == "luks" and c.get("loses") is True
        for c in enc_assembled["report"]["changes"]
    )


def test_rebuilding_vg_stops_pool_without_loses_while_keeping_vg_and_luks_loss():
    sc = built()
    decl = with_vgs(
        declared(check_mode=True),
        vms={"on": A, "size_gib": 100, "encrypted": True},
        data={"on": B, "encrypted": False},
    )
    result = plan(sc, decl)
    assert result["errors"] == []
    rep = result["report"]
    assert rep["errors"] == []
    pool = [c for c in rep["changes"] if c["kind"] == "storage_pool" and c["name"] == "data"]
    assert pool == [{"action": "stop", "kind": "storage_pool", "name": "data"}]
    assert any(
        c["action"] == "remove" and c["kind"] == "volume_group" and c["name"] == "data" and c.get("loses") is True
        for c in rep["changes"]
    )
    assert any(c["action"] == "erase" and c["kind"] == "luks" and c.get("loses") is True for c in rep["changes"])


def test_crypttab_error_in_report_omits_line_fields_while_keeping_file_and_remedy():
    canary_key = "/etc/secret/CANARY_KEYFILE_99"
    canary_opt = "CANARY_OPT_99"
    sc = built()
    sc["crypttab"] = f"old-data UUID={DATA_LUKS} {canary_key} luks,{canary_opt}\n"
    decl = with_vgs(declared(check_mode=True), vms={"on": A, "size_gib": 100, "encrypted": True})
    result = plan(sc, decl)
    assert any(canary_key in e and canary_opt in e for e in result["errors"])

    builder = HostReportBuilder(required_parts=())
    builder.on_ok(
        host="host-1",
        task_id="storage",
        module="ansible.builtin.set_fact",
        task_name="storage : Plan the changes",
        role="storage",
        task_args={},
        task_vars={MARKER_VAR: {"part": "storage", "fact": "storage_plan_result"}},
        task_no_log=False,
        changed=False,
        result={"ansible_facts": {"storage_plan_result": result}},
    )
    report = builder.build("host-1")
    serialized = json.dumps(report)
    assert report["ok"] is False
    assert canary_key not in serialized
    assert canary_opt not in serialized
    assert any("/etc/crypttab" in e and "old-data" in e and "sed -i" in e for e in report["errors"])


def test_drop_overwrite_and_overwrite_moved_report_changes_without_loses():
    sc = plain_vms(
        [lv("autark8s-overwrite", (0, 512), tags="autark8s.temporary"), lv("b", (20000, 512))],
        "0-511",
    )
    decl = {**PLAIN_SHRUNK, "check_mode": True}
    result = plan(sc, decl)
    assert result["errors"] == []
    rep = result["report"]
    assert rep["errors"] == []
    assert {
        "action": "remove",
        "kind": "logical_volume",
        "name": "autark8s-overwrite",
        "fields": [{"name": "volume_group", "is": "vms"}],
    } in rep["changes"]
    assert {
        "action": "overwrite",
        "kind": "volume_group",
        "name": "vms",
        "fields": [{"name": "size", "is": "2.00 GiB"}],
    } in rep["changes"]
    assert all("loses" not in c for c in rep["changes"])


def test_overwrite_moved_with_nothing_left_reports_record_removal_and_taken_warning():
    sc = plain_vms([lv("taken", (20000, 512))], "20000-20511")
    decl = {**plain_declared(), "check_mode": True}
    result = plan(sc, decl)
    assert result["errors"] == []
    rep = result["report"]
    assert rep["errors"] == []
    assert rep["changes"] == [
        {
            "action": "overwrite",
            "kind": "volume_group",
            "name": "vms",
            "fields": [{"name": "size", "is": "nothing left; only the record goes"}],
        }
    ]
    assert any("taken" in w and "20000-20511" in w for w in rep["warnings"])


def test_invalid_overwrite_tag_omits_raw_tag_text_from_report():
    canary = "CANARY_TAG_SECRET_77"
    sc = plain_vms([lv("a", (0, 512))], canary)
    decl = {**plain_declared(), "check_mode": True}
    result = plan(sc, decl)
    assert any(canary in e for e in result["errors"])

    builder = HostReportBuilder(required_parts=())
    builder.on_ok(
        host="host-1",
        task_id="storage",
        module="ansible.builtin.set_fact",
        task_name="storage : Plan the changes",
        role="storage",
        task_args={},
        task_vars={MARKER_VAR: {"part": "storage", "fact": "storage_plan_result"}},
        task_no_log=False,
        changed=False,
        result={"ansible_facts": {"storage_plan_result": result}},
    )
    report = builder.build("host-1")
    serialized = json.dumps(report)
    assert report["ok"] is False
    assert canary not in serialized
    assert any("vms" in e and "vgs -o vg_tags" in e for e in report["errors"])


def test_unknown_action_in_plan_fails_report_without_breaking_real_run(monkeypatch):
    monkeypatch.setattr(Planner, "_ordered", lambda self: [{"action": "future_action", "target": "x"}])
    result = plan(built(), declared(check_mode=True))
    assert result["errors"] == []
    assert result["actions"] == [{"action": "future_action", "target": "x"}]
    assert result["report"]["changes"] == []
    assert result["report"]["errors"] == ["unknown storage action: 'future_action'"]

    builder = HostReportBuilder(required_parts=())
    builder.on_ok(
        host="host-1",
        task_id="storage",
        module="ansible.builtin.set_fact",
        task_name="storage : Plan the changes",
        role="storage",
        task_args={},
        task_vars={MARKER_VAR: {"part": "storage", "fact": "storage_plan_result"}},
        task_no_log=False,
        changed=False,
        result={"ansible_facts": {"storage_plan_result": result}},
    )
    report = builder.build("host-1")
    assert report["ok"] is False
    assert "unknown storage action: 'future_action'" in report["errors"]


def test_unwritten_mirror_member_warning_reaches_report_warnings():
    sc = hdd_built()
    sc["arrays"]["hdd"].update(degraded=1, failed=[DEV_D])
    decl = with_vgs(declared(hardware_drives=[A, B, C, D], check_mode=True))
    result = plan(sc, decl)
    assert result["errors"] == []
    rep = result["report"]
    assert rep["errors"] == []
    assert any(D in w and "doesn't write to" in w for w in rep["warnings"])


def test_replaces_emits_erase_per_item_before_create():
    changes = storage_changes(
        [
            {"action": "format_luks", "target": "data", "at": {"drive": B}, "replaces": ["ext4", "zfs_member"]},
            {
                "action": "create_vg",
                "target": "plain",
                "at": {"drive": A, "number": 4, "partuuid": "p", "start": 2048},
                "replaces": ["xfs"],
            },
        ]
    )
    assert changes == [
        {"action": "erase", "kind": "drive", "name": B, "fields": [{"name": "holds", "was": "ext4"}], "loses": True},
        {
            "action": "erase",
            "kind": "drive",
            "name": B,
            "fields": [{"name": "holds", "was": "zfs_member"}],
            "loses": True,
        },
        {"action": "create", "kind": "luks", "name": "data", "fields": [{"name": "on", "is": B}]},
        {
            "action": "erase",
            "kind": "partition",
            "name": f"partition 4 of {A}",
            "fields": [{"name": "holds", "was": "xfs"}],
            "loses": True,
        },
        {
            "action": "create",
            "kind": "volume_group",
            "name": "plain",
            "fields": [{"name": "on", "is": f"partition 4 of {A}"}],
        },
    ]
