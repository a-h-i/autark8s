# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Exercise the host action interfaces with Ansible's action base and offline transports."""

import json
import os
import subprocess
import sys
from types import SimpleNamespace

import pytest
from ansible.errors import AnsibleActionFail
from ansible.parsing.dataloader import DataLoader
from ansible.playbook.play_context import PlayContext
from ansible.template import Templar
from ansible_collections.autark8s.host.plugins.action import install_jump, install_prepare, wipe_follow
from ansible_collections.autark8s.host.plugins.plugin_utils.install_jump import BOOT_ID, CLEANUP, KEXEC
from ansible_collections.autark8s.host.plugins.plugin_utils.install_prepare import PLACEHOLDER

SSH = ["ssh", "root@192.0.2.10"]
SUMS = {"vmlinuz": "a" * 64, "initrd": "b" * 64}
PREPARE = {
    "ssh": SSH,
    "template": "kickstart.cfg.j2",
    "script": "true",
    "tree": "https://tree.example/os",
    "checksums": SUMS,
    "cmdline": "inst.ip=dhcp",
}
JUMP = {
    "ssh": SSH,
    "old_known_hosts": "/tmp/old_hosts",
    "installer_known_hosts": "/tmp/installer_hosts",
    "wait": 10,
    "tries": 1,
    "poll": 1,
}
WIPE = {
    "ssh": SSH,
    "drives": ["ata-A"],
    "disks": [{"id": "ata-A", "ids": ["ata-A"], "size": 1}],
    "wait": 10,
    "poll": 1,
}
CASES = [(install_prepare, PREPARE), (install_jump, JUMP), (wipe_follow, WIPE)]


class Clock:
    def __init__(self):
        self.seconds = 0

    def now(self):
        return self.seconds

    def sleep(self, seconds):
        self.seconds += seconds


def action(module, args, tmp_path, check=False):
    loader = DataLoader()
    task = SimpleNamespace(
        args=args,
        async_val=0,
        check_mode=check,
        action=module.__name__,
        get_search_path=lambda: [str(tmp_path)],
    )
    context = PlayContext()
    context.check_mode = check
    connection = SimpleNamespace(_shell=SimpleNamespace(tmpdir=None))
    return module.ActionModule(task, connection, context, loader, Templar(loader=loader))


def write_template(tmp_path, text="passphrase={{ install_ks_passphrase }}\n" + PLACEHOLDER + "\n"):
    templates = tmp_path / "templates"
    templates.mkdir()
    (templates / "kickstart.cfg.j2").write_text(text)


def forbid_work(module, monkeypatch):
    def forbidden(*unused, **kwargs):
        pytest.fail("action contacted a host or rendered a template")

    monkeypatch.setattr(module, "_run", forbidden)
    if module is install_prepare:
        monkeypatch.setattr(module.ActionModule, "_render", forbidden)


@pytest.mark.parametrize("module,args", CASES, ids=["prepare", "jump", "wipe"])
def test_valid_check_mode_does_no_work(module, args, tmp_path, monkeypatch):
    forbid_work(module, monkeypatch)
    result = action(module, args, tmp_path, check=True).run(task_vars={"inventory_hostname": "host-1"})
    assert result["skipped"] is True
    assert result["changed"] is False
    assert "check mode" in result["msg"]


@pytest.mark.parametrize("module,args", CASES, ids=["prepare", "jump", "wipe"])
@pytest.mark.parametrize("check", [False, True], ids=["apply", "check"])
def test_invalid_arguments_are_refused_before_work(module, args, check, tmp_path, monkeypatch):
    forbid_work(module, monkeypatch)
    if module is install_prepare:
        bad = {**args, "checksums": {"vmlinuz": "not a checksum"}}
        expected = "checksums must hold a sha256"
    elif module is install_jump:
        bad = {**args, "tries": 0}
        expected = "tries must be 1 or more"
    else:
        bad = {**args, "drives": "ata-A"}
        expected = "drives must be a list"
    with pytest.raises(AnsibleActionFail, match=expected):
        action(module, bad, tmp_path, check=check).run()


def test_prepare_renders_passphrase_in_memory_and_returns_only_public_key(tmp_path, monkeypatch):
    write_template(
        tmp_path, "passphrase={{ install_ks_passphrase }}\nhost={{ inventory_hostname }}\n" + PLACEHOLDER + "\n"
    )
    sent = []

    def ssh(argv, **kwargs):
        sent.append((argv, kwargs))
        return subprocess.CompletedProcess(argv, 0, b"", b"")

    monkeypatch.setattr(install_prepare, "run_ssh", ssh)
    result = action(install_prepare, PREPARE, tmp_path).run(
        task_vars={"luks_passphrase": "secret-marker", "inventory_hostname": "host-1"}
    )
    assert set(result) == {"changed", "key"}
    assert result["changed"] is True
    assert result["key"].startswith("ssh-ed25519 ")
    assert len(sent) == 1
    assert sent[0][1]["timeout"] == install_prepare.RUN_TIMEOUT
    assert b"passphrase=secret-marker" in sent[0][1]["stdin"]
    assert b"host=host-1" in sent[0][1]["stdin"]
    assert PLACEHOLDER.encode() not in sent[0][1]["stdin"]
    assert "secret-marker" not in repr(result)


def test_prepare_failure_reports_the_safe_diagnostic(tmp_path, monkeypatch):
    write_template(tmp_path)
    sent = []

    def ssh(argv, **kwargs):
        sent.append(argv)
        return subprocess.CompletedProcess(argv, 1, b"", b"passphrase=secret-marker\nprepare-jump failed")

    monkeypatch.setattr(install_prepare, "run_ssh", ssh)
    with pytest.raises(AnsibleActionFail) as failed:
        action(install_prepare, PREPARE, tmp_path).run(task_vars={"luks_passphrase": "secret-marker"})
    assert len(sent) == 1
    assert "prepare-jump failed" in str(failed.value)
    assert "secret-marker" not in str(failed.value)


def test_prepare_refuses_a_rendered_template_without_the_key_before_ssh(tmp_path, monkeypatch):
    write_template(tmp_path, "no installer key\n")
    monkeypatch.setattr(install_prepare, "run_ssh", lambda *args, **kwargs: pytest.fail("ssh ran"))
    with pytest.raises(AnsibleActionFail, match="kickstart must hold the line"):
        action(install_prepare, PREPARE, tmp_path).run()


def test_jump_returns_the_real_verdict_from_offline_ssh(tmp_path, monkeypatch):
    calls = []

    def ssh(argv, **kwargs):
        calls.append((argv, kwargs))
        assert kwargs["timeout"] == install_jump.RUN_TIMEOUT
        assert kwargs["stdin"] == subprocess.DEVNULL
        command = argv[-1]
        if command == BOOT_ID:
            return subprocess.CompletedProcess(argv, 0, b"boot-1\n", b"")
        if command == KEXEC:
            return subprocess.CompletedProcess(argv, 255, b"", b"Connection closed")
        if command == "true":
            return subprocess.CompletedProcess(argv, 0, b"", b"")
        pytest.fail(f"unexpected ssh command: {command}")

    monkeypatch.setattr(install_jump, "run_ssh", ssh)
    result = action(install_jump, JUMP, tmp_path).run()
    assert result == {"verdict": "jumped", "detail": "", "fires": 1, "changed": True}
    assert [argv[-1] for argv, _ in calls] == [BOOT_ID, KEXEC, "true"]


def test_jump_ssh_timeouts_after_firing_are_silent_and_clean_nothing_up(tmp_path, monkeypatch):
    clock = Clock()
    calls = []

    def timeout(argv, **kwargs):
        calls.append(argv)
        assert kwargs["timeout"] == install_jump.RUN_TIMEOUT
        assert kwargs["stdin"] == subprocess.DEVNULL
        if argv[-1] == BOOT_ID:
            return subprocess.CompletedProcess(argv, 0, b"boot-1\n", b"")
        raise subprocess.TimeoutExpired(argv, kwargs["timeout"])

    monkeypatch.setattr(install_jump, "run_ssh", timeout)
    monkeypatch.setattr(install_jump, "time", SimpleNamespace(monotonic=clock.now, sleep=clock.sleep))
    result = action(install_jump, JUMP, tmp_path).run()
    assert result["verdict"] == "silent"
    assert result["fires"] == 1
    assert result["changed"] is True
    assert "ssh did not finish in 120 seconds" in result["detail"]
    assert [argv[-1] for argv in calls[:2]] == [BOOT_ID, KEXEC]
    assert not any(argv[-1] == CLEANUP for argv in calls)


def test_prepare_ssh_timeout_is_reported_without_leaking_the_archive(tmp_path, monkeypatch):
    write_template(tmp_path)
    calls = []

    def timeout(argv, **kwargs):
        calls.append((argv, kwargs))
        assert kwargs["timeout"] == install_prepare.RUN_TIMEOUT
        assert b"passphrase=secret-marker" in kwargs["stdin"]
        raise subprocess.TimeoutExpired(argv, kwargs["timeout"])

    monkeypatch.setattr(install_prepare, "run_ssh", timeout)
    with pytest.raises(AnsibleActionFail) as failed:
        action(install_prepare, PREPARE, tmp_path).run(task_vars={"luks_passphrase": "secret-marker"})
    assert len(calls) == 1
    assert f"ssh did not finish in {install_prepare.RUN_TIMEOUT} seconds" in str(failed.value)
    assert "secret-marker" not in str(failed.value)


@pytest.mark.parametrize(
    "module,stdin,expected_out", [(install_prepare, b"archive-probe", "archive-probe"), (install_jump, None, "empty")]
)
def test_ssh_runners_capture_non_utf8_output_from_a_failed_local_process(module, stdin, expected_out, tmp_path):
    script = tmp_path / "output.py"
    script.write_text(
        "import sys\n"
        "sys.stdout.buffer.write(sys.stdin.buffer.read() or b'empty')\n"
        "sys.stderr.buffer.write(b'lost \\xff')\n"
        "sys.exit(255)\n"
    )
    argv = [sys.executable, str(script)]
    result = module._run(argv, stdin) if stdin is not None else module._run(argv)
    assert result == (255, expected_out, "lost \ufffd")


def test_wipe_labels_progress_and_returns_the_host_result(tmp_path, monkeypatch):
    shown = []
    monkeypatch.setattr(wipe_follow, "Display", lambda: SimpleNamespace(display=shown.append))
    status = json.dumps(
        {
            "ended": True,
            "problems": [],
            "drives": {"/dev/sda": {"ids": ["ata-A"], "state": "overwritten"}},
        }
    )
    calls = []

    def ssh(argv, **kwargs):
        calls.append(argv)
        assert kwargs["timeout"] == install_jump.RUN_TIMEOUT
        assert kwargs["stdin"] == subprocess.DEVNULL
        return subprocess.CompletedProcess(argv, 0, status.encode(), b"")

    monkeypatch.setattr(install_jump, "run_ssh", ssh)
    result = action(wipe_follow, WIPE, tmp_path).run(task_vars={"inventory_hostname": "host-1"})
    assert result == {"changed": True, "erased": ["ata-A"], "problems": [], "absent": []}
    assert shown == ["host-1: ata-A overwritten"]
    assert calls == [SSH + ["cat /run/autark8s-wipe.json"]]


def test_wipe_ssh_timeouts_return_a_host_result_without_false_progress(tmp_path, monkeypatch):
    clock = Clock()
    shown = []
    calls = []
    monkeypatch.setattr(wipe_follow, "Display", lambda: SimpleNamespace(display=shown.append))

    def timeout(argv, **kwargs):
        calls.append(argv)
        assert kwargs["timeout"] == install_jump.RUN_TIMEOUT
        assert kwargs["stdin"] == subprocess.DEVNULL
        raise subprocess.TimeoutExpired(argv, kwargs["timeout"])

    monkeypatch.setattr(install_jump, "run_ssh", timeout)
    monkeypatch.setattr(
        wipe_follow,
        "time",
        SimpleNamespace(monotonic=clock.now, sleep=clock.sleep),
    )
    result = action(wipe_follow, WIPE, tmp_path).run(task_vars={"inventory_hostname": "host-2"})
    assert result == {
        "changed": True,
        "erased": [],
        "problems": [
            "the wipe did not end, and nothing changed for 10 seconds; the last error: ssh did not finish in 120 seconds",
            "no disk is known to be erased",
        ],
        "absent": [],
    }
    assert shown == []
    assert len(calls) > 1
    assert all(argv == SSH + ["cat /run/autark8s-wipe.json"] for argv in calls)


@pytest.fixture
def proxy(tmp_path, monkeypatch):
    """The proxy holds stderr until the test releases it or its safety timeout expires."""
    stop = tmp_path / "stop"
    os.mkfifo(stop)
    monkeypatch.setenv("PROXY_STOP", str(stop))
    monkeypatch.setattr(install_jump, "RUN_TIMEOUT", 5)
    monkeypatch.setattr(install_prepare, "RUN_TIMEOUT", 5)
    script = tmp_path / "ssh"
    script.write_text(
        """#!/usr/bin/env bash
exec 3<>"$PROXY_STOP"
(read -r -t 30 <&3) >/dev/null &
exec bash -c "$1"
"""
    )
    script.chmod(0o700)
    yield str(script)
    with os.fdopen(os.open(stop, os.O_WRONLY | os.O_NONBLOCK), "w") as pipe:
        pipe.write("\n")


def test_prepare_finishes_sending_the_archive_and_keeps_the_last_output_with_a_lingering_proxy(proxy):
    archive = b"k" * 5_000_000
    command = "sleep 0.6; wc -c; head -c 3000000 /dev/zero; echo end >&2"
    rc, out, err = install_prepare._run([proxy, command], archive)
    assert rc == 0
    assert out.lstrip() == "5000000\n" + "\0" * 3_000_000
    assert err == "end\n"


def test_jump_keeps_a_failed_ssh_result_with_a_lingering_proxy(proxy):
    command = "echo boot; printf 'denied\\r\\n' >&2; exit 7"
    assert install_jump._run([proxy, command]) == (7, "boot\n", "denied\n")


def test_wipe_follows_the_last_report_with_a_lingering_proxy(proxy, tmp_path):
    status = '{"ended":true,"problems":[],"drives":{"/dev/sda":{"ids":["ata-A"],"state":"overwritten"}}}'
    args = {**WIPE, "ssh": [proxy, f"echo '{status}'"], "wait": 0}
    assert action(wipe_follow, args, tmp_path).run() == {
        "changed": True,
        "erased": ["ata-A"],
        "problems": [],
        "absent": [],
    }


@pytest.mark.parametrize("module", [install_prepare, install_jump])
def test_only_a_running_ssh_times_out(module, monkeypatch):
    monkeypatch.setattr(module, "RUN_TIMEOUT", 0.2)
    argv = ["sleep", "30"]
    result = module._run(argv, b"archive") if module is install_prepare else module._run(argv)
    assert result == (255, "", "ssh did not finish in 0.2 seconds")
