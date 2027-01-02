# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests for the host dry-run report builder and Ansible callback plugin."""

import json
import os
import stat
import subprocess
import sys
import types
from pathlib import Path

import pytest
from ansible_collections.autark8s.host.plugins.callback.report import CallbackModule
from ansible_collections.autark8s.host.plugins.plugin_utils.host_report import (
    ALLOWED_MODULE_ARGS,
    FORMAT_VERSION,
    MARKER_VAR,
    HostReportBuilder,
    classify_changed_task,
    safe_report_path,
    write_report,
)

SECRET = "SUPER_SECRET_TOKEN_987654"


def _mark_storage_and_network(builder, host="host-1"):
    for part in ("storage", "network"):
        builder.on_ok(
            host=host,
            task_id=f"mark-{part}",
            module="ansible.builtin.set_fact",
            task_name=f"{part} : plan",
            role=part,
            task_args={},
            task_vars={MARKER_VAR: {"part": part, "fact": f"{part}_plan"}},
            task_no_log=False,
            changed=False,
            result={
                "ansible_facts": {
                    f"{part}_plan": {"report": {"changes": [], "incomplete": [], "warnings": [], "errors": []}}
                }
            },
        )


def test_allowlist_and_secret_redaction_across_every_classified_module():
    cases = [
        ("ansible.builtin.copy", {"dest": "/etc/a.conf", "content": SECRET}, ("write", "file", "/etc/a.conf")),
        ("ansible.builtin.template", {"dest": "/etc/b.conf", "src": SECRET}, ("write", "file", "/etc/b.conf")),
        (
            "ansible.builtin.file",
            {"path": "/etc/dir", "state": "directory", "owner": SECRET},
            ("create", "directory", "/etc/dir"),
        ),
        (
            "ansible.builtin.file",
            {"path": "/etc/old", "state": "absent", "owner": SECRET},
            ("remove", "file", "/etc/old"),
        ),
        ("ansible.builtin.file", {"path": "/etc/f", "mode": "0600", "owner": SECRET}, ("update", "file", "/etc/f")),
        (
            "ansible.builtin.lineinfile",
            {"path": "/etc/sysconfig/alloy", "line": SECRET, "regexp": SECRET},
            ("update", "file", "/etc/sysconfig/alloy"),
        ),
        (
            "ansible.builtin.blockinfile",
            {"path": "/etc/crypttab", "block": SECRET},
            ("update", "file", "/etc/crypttab"),
        ),
        (
            "ansible.builtin.dnf",
            {"name": "epel-release", "state": "present", "enablerepo": SECRET},
            ("install", "package", "epel-release"),
        ),
        (
            "ansible.builtin.dnf",
            {"name": "firewalld", "state": "absent", "disablerepo": SECRET},
            ("remove", "package", "firewalld"),
        ),
        ("ansible.builtin.dnf", {"name": ["a", "b"], "state": "latest"}, ("update", "package", "a")),
        ("ansible.builtin.yum_repository", {"name": "grafana", "gpgkey": SECRET}, ("write", "repository", "grafana")),
        (
            "ansible.builtin.systemd_service",
            {"name": "sshd", "state": "restarted", "enabled": True, "scope": SECRET},
            ("restart", "service", "sshd"),
        ),
        ("ansible.builtin.systemd_service", {"daemon_reload": True, "scope": SECRET}, ("reload", "service", "systemd")),
        (
            "ansible.posix.sysctl",
            {"name": "net.ipv4.ip_forward", "value": "1", "sysctl_file": SECRET},
            ("set", "sysctl", "net.ipv4.ip_forward"),
        ),
        ("ansible.posix.authorized_key", {"user": "root", "key": SECRET}, ("update", "authorized_key", "root")),
        (
            "ansible.posix.selinux",
            {"state": "enforcing", "policy": "targeted", "configfile": SECRET},
            ("set", "selinux", "selinux"),
        ),
        (
            "community.general.seport",
            {"ports": [6443, 50000], "proto": "tcp", "setype": "http_port_t", "reload": SECRET},
            ("allow", "seport", "tcp/6443,50000"),
        ),
        (
            "community.libvirt.virt_pool",
            {"name": "images", "command": "define", "xml": SECRET},
            ("define", "storage_pool", "images"),
        ),
    ]
    assert {m for m, _, _ in cases} == set(ALLOWED_MODULE_ARGS)

    builder = HostReportBuilder()
    _mark_storage_and_network(builder)
    for idx, (module, args, expected) in enumerate(cases):
        dirty_args = dict(args, extra_secret=SECRET)
        dirty_result = {
            "changed": True,
            "diff": [{"before": SECRET, "after": SECRET}],
            "stdout": SECRET,
            "stderr": SECRET,
            "msg": SECRET,
            "item": SECRET,
            "_ansible_item_label": SECRET,
            "invocation": {"module_args": {"secret": SECRET}},
        }
        builder.on_ok(
            host="host-1",
            task_id=f"t-{idx}",
            module=module,
            task_name=f"role : task holding {SECRET}",
            role="some_role",
            task_args=dirty_args,
            task_vars={"unrelated_secret": SECRET},
            task_no_log=False,
            changed=True,
            result=dirty_result,
        )
        got = classify_changed_task(module, f"task {SECRET}", "some_role", dirty_args, False, dirty_result)
        assert (got[0]["action"], got[0]["kind"], got[0]["name"]) == expected

    report = builder.build("host-1", stats_changed=len(cases))
    assert report["ok"] is True
    assert SECRET not in json.dumps(report)


def test_no_log_task_hides_args_result_loop_item_and_task_name():
    builder = HostReportBuilder()
    _mark_storage_and_network(builder)
    dirty_args = {"path": f"/etc/{SECRET}", "line": f"PASSWORD={SECRET}"}
    censored = {"changed": True, "_ansible_no_log": True, "censored": "hidden"}
    builder.on_ok(
        host="host-1",
        task_id="secret-1",
        module="ansible.builtin.lineinfile",
        task_name=f"alloy : write {SECRET}",
        role="alloy",
        task_args=dirty_args,
        task_vars={"alloy_ingest_password": SECRET},
        task_no_log=True,
        changed=True,
        result=censored,
    )
    report = builder.build("host-1", stats_changed=1)
    assert report["ok"] is True
    assert report["changes"] == [{"action": "change", "kind": "hidden", "name": "alloy"}]
    assert report["incomplete"] == []
    assert SECRET not in json.dumps(report)


def test_no_log_failure_hides_secret_and_fails_report():
    builder = HostReportBuilder()
    _mark_storage_and_network(builder)
    builder.on_failed(
        host="host-1",
        task_name=f"alloy : fail {SECRET}",
        role="alloy",
        task_no_log=True,
        result={"_ansible_no_log": True, "msg": SECRET},
    )
    report = builder.build("host-1", stats_failures=1)
    assert report["ok"] is False
    assert report["errors"] == ["task failed: hidden task in alloy"]
    assert SECRET not in json.dumps(report)


def test_unclassified_changed_task_is_kept_under_task_name_without_leaking_args():
    builder = HostReportBuilder()
    _mark_storage_and_network(builder)
    builder.on_ok(
        host="host-1",
        task_id="u-1",
        module="ansible.builtin.debug",
        task_name="boot_loaders : Say which boot loaders are not current",
        role="boot_loaders",
        task_args={"msg": SECRET},
        task_vars={"other": SECRET},
        task_no_log=False,
        changed=True,
        result={"changed": True, "msg": SECRET},
    )
    report = builder.build("host-1", stats_changed=1)
    assert report["ok"] is True
    assert report["changes"] == [
        {"action": "change", "kind": "task", "name": "boot_loaders : Say which boot loaders are not current"}
    ]
    assert SECRET not in json.dumps(report)


def test_deduplicates_identical_changes_across_two_plays():
    builder = HostReportBuilder()
    _mark_storage_and_network(builder)
    for play in (1, 2):
        builder.on_ok(
            host="host-1",
            task_id=f"play-{play}-repo",
            module="ansible.builtin.template",
            task_name="autark8s_repo : Add the autark8s package repository",
            role="autark8s_repo",
            task_args={"dest": "/etc/yum.repos.d/autark8s.repo"},
            task_vars={},
            task_no_log=False,
            changed=True,
            result={"changed": True},
        )
    report = builder.build("host-1", stats_changed=2)
    assert report["ok"] is True
    assert report["changes"] == [{"action": "write", "kind": "file", "name": "/etc/yum.repos.d/autark8s.repo"}]


def test_renamed_fact_missing_part_and_stats_mismatch_mark_report_broken():
    builder = HostReportBuilder()
    builder.on_ok(
        host="host-1",
        task_id="bad-fact",
        module="ansible.builtin.set_fact",
        task_name="storage : Plan the changes",
        role="storage",
        task_args={},
        task_vars={MARKER_VAR: {"part": "storage", "fact": "storage_plan_result"}},
        task_no_log=False,
        changed=False,
        result={"ansible_facts": {"renamed_var": {}}},
    )
    report = builder.build("host-1", stats_changed=2)
    assert report["ok"] is False
    assert any("marked fact storage_plan_result missing report" in b for b in report["broken"])
    assert any("changed task count mismatch" in b for b in report["broken"])
    assert "missing required part: storage" in report["broken"]
    assert "missing required part: network" in report["broken"]


def test_early_host_end_keeps_storage_required_and_allows_missing_network():
    builder = HostReportBuilder()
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
        result={
            "ansible_facts": {
                "storage_plan_result": {"report": {"changes": [], "incomplete": [], "warnings": [], "errors": []}}
            }
        },
    )
    builder.on_ok(
        host="host-1",
        task_id="end-host",
        module="ansible.builtin.debug",
        task_name="autark8s_repo : Say which packages a run would install",
        role="autark8s_repo",
        task_args={},
        task_vars={
            MARKER_VAR: {"part": "autark8s_repo", "incomplete": "autark8s-host is not installed yet", "ends_host": True}
        },
        task_no_log=False,
        changed=False,
        result={"changed": False},
    )
    report = builder.build("host-1")
    assert report["ok"] is True
    assert report["broken"] == []
    assert report["incomplete"] == ["autark8s-host is not installed yet"]

    without_storage = HostReportBuilder()
    without_storage.on_ok(
        host="host-1",
        task_id="end-host",
        module="ansible.builtin.debug",
        task_name="autark8s_repo : end",
        role="autark8s_repo",
        task_args={},
        task_vars={MARKER_VAR: {"part": "autark8s_repo", "incomplete": "missing packages", "ends_host": True}},
        task_no_log=False,
        changed=False,
        result={"changed": False},
    )
    broken_report = without_storage.build("host-1")
    assert broken_report["ok"] is False
    assert "missing required part: storage" in broken_report["broken"]

    quoted_false = HostReportBuilder()
    quoted_false.on_ok(
        host="host-1",
        task_id="storage",
        module="ansible.builtin.set_fact",
        task_name="storage : Plan the changes",
        role="storage",
        task_args={},
        task_vars={MARKER_VAR: {"part": "storage", "fact": "storage_plan_result"}},
        task_no_log=False,
        changed=False,
        result={
            "ansible_facts": {
                "storage_plan_result": {"report": {"changes": [], "incomplete": [], "warnings": [], "errors": []}}
            }
        },
    )
    quoted_false.on_ok(
        host="host-1",
        task_id="bad-ends-host",
        module="ansible.builtin.debug",
        task_name="autark8s_repo : bad marker",
        role="autark8s_repo",
        task_args={},
        task_vars={MARKER_VAR: {"part": "autark8s_repo", "ends_host": "false"}},
        task_no_log=False,
        changed=False,
        result={"changed": False},
    )
    bad_report = quoted_false.build("host-1")
    assert bad_report["ok"] is False
    assert f"{MARKER_VAR}.ends_host must be a boolean" in bad_report["broken"]
    assert "missing required part: network" in bad_report["broken"]


def test_role_report_errors_fail_report():
    builder = HostReportBuilder()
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
        result={
            "ansible_facts": {
                "storage_plan_result": {
                    "report": {
                        "changes": [],
                        "incomplete": [],
                        "warnings": [],
                        "errors": ["cannot read drive ata-1"],
                    }
                }
            }
        },
    )
    report = builder.build("host-1")
    assert report["ok"] is False
    assert report["errors"] == ["cannot read drive ata-1"]


def test_required_part_marker_without_fact_or_with_empty_report_marks_broken():
    def with_network():
        b = HostReportBuilder()
        b.on_ok(
            host="host-1",
            task_id="net",
            module="ansible.builtin.set_fact",
            task_name="network : plan",
            role="network",
            task_args={},
            task_vars={MARKER_VAR: {"part": "network", "fact": "network_activation"}},
            task_no_log=False,
            changed=False,
            result={
                "ansible_facts": {
                    "network_activation": {"report": {"changes": [], "incomplete": [], "warnings": [], "errors": []}}
                }
            },
        )
        return b

    no_fact = with_network()
    no_fact.on_ok(
        host="host-1",
        task_id="storage",
        module="ansible.builtin.set_fact",
        task_name="storage : plan",
        role="storage",
        task_args={},
        task_vars={MARKER_VAR: {"part": "storage"}},
        task_no_log=False,
        changed=False,
        result={"ansible_facts": {}},
    )
    rep_no_fact = no_fact.build("host-1")
    assert rep_no_fact["ok"] is False
    assert "required part storage marker missing fact" in rep_no_fact["broken"]
    assert "missing required part: storage" in rep_no_fact["broken"]

    empty_report = with_network()
    empty_report.on_ok(
        host="host-1",
        task_id="storage",
        module="ansible.builtin.set_fact",
        task_name="storage : plan",
        role="storage",
        task_args={},
        task_vars={MARKER_VAR: {"part": "storage", "fact": "storage_plan_result"}},
        task_no_log=False,
        changed=False,
        result={"ansible_facts": {"storage_plan_result": {"report": {}}}},
    )
    rep_empty = empty_report.build("host-1")
    assert rep_empty["ok"] is False
    assert "marked fact storage_plan_result has invalid report in storage" in rep_empty["broken"]
    assert "missing required part: storage" in rep_empty["broken"]

    info = HostReportBuilder()
    _mark_storage_and_network(info)
    info.on_ok(
        host="host-1",
        task_id="boot",
        module="ansible.builtin.debug",
        task_name="boot_loaders : Say what a dry run can't show",
        role="boot_loaders",
        task_args={},
        task_vars={MARKER_VAR: {"part": "boot_loaders", "incomplete": "boot loader unit not installed yet"}},
        task_no_log=False,
        changed=False,
        result={"changed": False},
    )
    rep_info = info.build("host-1")
    assert rep_info["ok"] is True
    assert rep_info["incomplete"] == ["boot loader unit not installed yet"]


def test_check_mode_skip_vs_conditional_skip():
    builder = HostReportBuilder()
    _mark_storage_and_network(builder)
    builder.on_skipped(
        host="host-1",
        task_name="base : Turn on pressure stall information",
        task_no_log=False,
        result={"msg": "Command would have run if not in check mode"},
    )
    builder.on_skipped(
        host="host-1",
        task_name="base : Not needed",
        task_no_log=False,
        result={"skip_reason": "Conditional result was False"},
    )
    report = builder.build("host-1")
    assert report["ok"] is True
    assert report["incomplete"] == ["skipped in check mode: base : Turn on pressure stall information"]


def test_callback_catches_internal_exception_and_marks_report_broken(tmp_path):
    cb = CallbackModule()
    cb._report_dir = str(tmp_path)
    cb._builder = HostReportBuilder(required_parts=())

    class BadResult:
        host = types.SimpleNamespace(get_name=lambda: "host-1")

        @property
        def task(self):
            raise RuntimeError(f"boom {SECRET}")

    cb.v2_runner_on_ok(BadResult())
    stats = types.SimpleNamespace(processed={"host-1": 1}, changed={}, failures={}, dark={})
    cb.v2_playbook_on_stats(stats)

    data = json.loads((tmp_path / "host-1.json").read_text(encoding="utf-8"))
    assert data["format"] == FORMAT_VERSION
    assert data["ok"] is False
    assert data["broken"] == ["callback error in v2_runner_on_ok: RuntimeError"]
    assert SECRET not in json.dumps(data)


def test_write_report_is_atomic_mode_0600_and_rejects_bad_hostnames(tmp_path):
    dest = write_report(str(tmp_path), "host-1", {"format": FORMAT_VERSION, "host": "host-1"})
    assert Path(dest).name == "host-1.json"
    assert stat.S_IMODE(os.stat(dest).st_mode) == 0o600
    assert list(tmp_path.iterdir()) == [Path(dest)]

    for bad in ("", ".", "..", "../escape", "a/b", "a\\b"):
        with pytest.raises(ValueError):
            safe_report_path(str(tmp_path), bad)


def test_failed_write_removes_older_report_for_host(tmp_path, monkeypatch):
    stale = write_report(str(tmp_path), "host-1", {"format": FORMAT_VERSION, "host": "host-1", "ok": True})
    assert Path(stale).is_file()

    def boom(_src, _dst):
        raise OSError("disk full")

    monkeypatch.setattr(os, "replace", boom)
    with pytest.raises(OSError, match="disk full"):
        write_report(str(tmp_path), "host-1", {"format": FORMAT_VERSION, "host": "host-1", "ok": False})
    assert not Path(stale).exists()
    assert list(tmp_path.iterdir()) == []

    stale2 = tmp_path / "host-2.json"
    stale2.write_text('{"stale": true}\n', encoding="utf-8")
    cb = CallbackModule()
    cb._report_dir = str(tmp_path)
    cb._builder = HostReportBuilder(required_parts=())
    stats = types.SimpleNamespace(processed={"host-2": 1}, changed={}, failures={}, dark={})
    cb.v2_playbook_on_stats(stats)
    assert not stale2.exists()


def test_real_ansible_playbook_check_mode_writes_report_and_keeps_secret_out(tmp_path):
    report_dir = tmp_path / "reports"
    play = tmp_path / "play.yml"
    play.write_text(
        f"""---
- hosts: localhost
  connection: local
  gather_facts: false
  vars:
    planted_secret: "{SECRET}"
  tasks:
    - name: Emit storage part
      ansible.builtin.set_fact:
        storage_plan_result:
          report:
            changes:
              - action: wipe
                kind: drive
                name: ata-EXAMPLE
                fields:
                  - name: holds
                    was: ext4
                loses: true
            incomplete: []
            warnings: []
            errors: []
      vars:
        autark8s_host_report:
          part: storage
          fact: storage_plan_result

    - name: Emit network part
      ansible.builtin.set_fact:
        network_activation:
          report:
            changes: []
            incomplete: []
            warnings: []
            errors: []
      vars:
        autark8s_host_report:
          part: network
          fact: network_activation

    - name: Write file with secret in content and name {SECRET}
      ansible.builtin.copy:
        content: "{{{{ planted_secret }}}}"
        dest: "{tmp_path}/written.conf"

    - name: Loop dirs with secret in name {SECRET}
      ansible.builtin.file:
        path: "{tmp_path}/dir-{{{{ item }}}}"
        state: directory
      loop: [one, two]

    - name: Hidden task {SECRET}
      ansible.builtin.copy:
        content: "{{{{ planted_secret }}}}"
        dest: "{tmp_path}/hidden.conf"
      no_log: true

    - name: Command skipped by check mode
      ansible.builtin.command: echo hi
      changed_when: true

    - name: Hidden command skipped by check mode {SECRET}
      ansible.builtin.command: echo {SECRET}
      no_log: true

    - name: Hidden command skipped by when {SECRET}
      ansible.builtin.command: echo {SECRET}
      no_log: true
      when: false

    - name: Marker for hidden step not previewed
      ansible.builtin.debug:
        msg: hidden step skipped in dry run
      vars:
        autark8s_host_report:
          part: hidden_step
          incomplete: hidden step was not previewed
      when: ansible_check_mode
""",
        encoding="utf-8",
    )

    collection_root = Path(__file__).resolve().parents[7]
    env = os.environ.copy()
    env["ANSIBLE_COLLECTIONS_PATH"] = str(collection_root)
    env["ANSIBLE_CALLBACKS_ENABLED"] = "autark8s.host.report"
    env["AUTARK8S_HOST_REPORT_DIR"] = str(report_dir)

    ansible_playbook = Path(sys.executable).with_name("ansible-playbook")
    proc = subprocess.run(
        [str(ansible_playbook), "--check", "-i", "localhost,", str(play)],
        capture_output=True,
        text=True,
        env=env,
        check=False,
    )
    assert proc.returncode == 0, proc.stdout + proc.stderr
    report_file = report_dir / "localhost.json"
    assert report_file.is_file()
    raw = report_file.read_text(encoding="utf-8")
    assert SECRET not in raw

    data = json.loads(raw)
    assert data["format"] == FORMAT_VERSION
    assert data["ok"] is True
    assert data["broken"] == []
    assert data["errors"] == []
    assert data["changes"] == [
        {
            "action": "wipe",
            "kind": "drive",
            "name": "ata-EXAMPLE",
            "fields": [{"name": "holds", "was": "ext4"}],
            "loses": True,
        },
        {"action": "write", "kind": "file", "name": f"{tmp_path}/written.conf"},
        {"action": "create", "kind": "directory", "name": f"{tmp_path}/dir-one"},
        {"action": "create", "kind": "directory", "name": f"{tmp_path}/dir-two"},
        {"action": "change", "kind": "hidden", "name": "hidden"},
    ]
    assert data["incomplete"] == [
        "skipped in check mode: Command skipped by check mode",
        "hidden step was not previewed",
    ]
