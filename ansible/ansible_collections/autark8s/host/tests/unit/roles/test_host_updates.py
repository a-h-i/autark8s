# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the look whether a host is due for updates or a reboot. The answers of dnf and the lines of
/proc/<pid>/maps were recorded on AlmaLinux 10.3."""

import importlib.util
import os
import pathlib
import subprocess

import pytest

PROGRAM = pathlib.Path(__file__).parents[3] / "roles/host_updates/files/host-updates-check.py"

# Updates waiting: one advisory names four packages.
WAITING = """\
ALSA-2026:120680 Important/Sec. kernel-6.12.0-264.29.1.el10_3.x86_64
ALSA-2026:120680 Important/Sec. kernel-core-6.12.0-264.29.1.el10_3.x86_64
ALSA-2026:120680 Important/Sec. kernel-modules-6.12.0-264.29.1.el10_3.x86_64
ALSA-2026:120680 Important/Sec. kernel-modules-core-6.12.0-264.29.1.el10_3.x86_64
ALSA-2026:111468 Important/Sec. openssl-libs-1:3.5.10-1.el10_3.alma.1.x86_64
ALSA-2026:120622 Important/Sec. sqlite-libs-3.46.1-8.el10_3.x86_64
"""
# After `host update`, before the reboot: the new kernel is installed, and dnf still lists it.
INSTALLED_NOT_RUNNING = "".join(WAITING.splitlines(keepends=True)[:4])
RPM = """\
kernel-6.12.0-264.29.1.el10_3.x86_64
kernel-core-6.12.0-264.29.1.el10_3.x86_64
kernel-modules-6.12.0-264.29.1.el10_3.x86_64
kernel-modules-core-6.12.0-264.29.1.el10_3.x86_64
openssl-libs-1:3.5.9-1.el10_3.alma.1.x86_64
"""
KEY_IMPORT = """\
Importing GPG key 0x10458545:
 Userid     : "Grafana Labs <engineering@grafana.com>"
"""
NOT_DUE = "No core libraries or services have been updated since boot-up.\nReboot should not be necessary.\n"
DUE = """\
Core libraries or services have been updated since boot-up:
  * kernel-core

Reboot is required to fully utilize these updates.
More information: https://access.redhat.com/solutions/27943
"""
UNREACHABLE = (
    "Error: Failed to download metadata for repo 'baseos': Cannot download repomd.xml: "
    "Cannot download repodata/repomd.xml: All mirrors were tried\n"
)
NO_PLUGIN = """\
No such command: needs-restarting. Please use /usr/bin/dnf --help
It could be a DNF plugin command, try: "dnf install 'dnf-command(needs-restarting)'"
"""

SSHD = """\
55d16fe28000-55d16fe59000 r-xp 00005000 fd:01 10549020                   /usr/sbin/sshd
7f3f18800000-7f3f18854000 r--p 00000000 fd:01 4496830                    /usr/lib64/libcrypto.so.3.5.9 (deleted)
"""
OLD_OPENSSL = (
    SSHD
    + """\
7f3f18854000-7f3f18bb9000 r-xp 00054000 fd:01 4496830                    /usr/lib64/libcrypto.so.3.5.9 (deleted)
"""
)
OLD_QEMU = "55703cb45000-55703d2f3000 r-xp 00000000 fd:01 4576093                    /usr/libexec/qemu-kvm (deleted)\n"
# Deleted, and not code under /usr: dbus-broker's log, and the same line made executable.
MEMFD = "7feb5ac9a000-7feb5ae9a000 rw-s 00000000 00:01 38                         /memfd:dbus-broker-log (deleted)\n"
MEMFD_EXECUTABLE = MEMFD.replace("rw-s", "r-xs")
CURRENT = "55d16fe28000-55d16fe59000 r-xp 00005000 fd:01 10549020                   /usr/sbin/sshd\n"

SECURITY = "autark8s_host_security_updates_waiting"
REBOOT = "autark8s_host_reboot_due"
SUCCESS = "autark8s_host_updates_check_success_timestamp_seconds"


def load():
    spec = importlib.util.spec_from_file_location("host_updates_check", PROGRAM)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def answer(code=0, out="", err=""):
    return code, out, err


class Host:
    """A host whose dnf gives recorded answers, and whose processes are files."""

    def __init__(self, folder, monkeypatch):
        self.check = load()
        self.proc = folder / "proc"
        self.proc.mkdir()
        self.metrics = folder / "state/host-updates.prom"
        self.metrics.parent.mkdir()
        self.updates = answer()
        self.core = answer(0, NOT_DUE)
        self.rpm = answer(0, "openssl-libs-1:3.5.9-1.el10_3.alma.1.x86_64\n")
        self.now = 1_000_000
        self.asked = []
        monkeypatch.setattr(self.check, "PROC", str(self.proc))
        monkeypatch.setattr(self.check, "METRICS", str(self.metrics))
        monkeypatch.setattr(self.check.subprocess, "run", self.dnf)
        monkeypatch.setattr(self.check.time, "time", lambda: self.now)
        self.process(1, CURRENT)
        (self.proc / "meminfo").write_text("")

    def dnf(self, argv, **options):
        assert options["timeout"] > 0
        assert options["env"]["LC_ALL"] == options["env"]["LANGUAGE"] == "C"
        assert options["stdin"] == subprocess.DEVNULL
        if argv[0] == "rpm":
            assert argv == ["rpm", "-qa", "--qf", "%{NEVRA}\\n"]
        self.asked.append(argv)
        given = self.rpm if argv[0] == "rpm" else self.updates if "updateinfo" in argv else self.core
        if isinstance(given, Exception):
            raise given
        return subprocess.CompletedProcess(argv, *given)

    def process(self, pid, maps):
        (self.proc / str(pid)).mkdir()
        (self.proc / str(pid) / "maps").write_text(maps)

    def look(self):
        self.check.main()
        return self.values()

    def values(self):
        lines = self.metrics.read_text().splitlines()
        return {name: int(value) for name, value in (line.split() for line in lines if not line.startswith("#"))}


@pytest.fixture
def host(tmp_path, monkeypatch):
    return Host(tmp_path, monkeypatch)


def test_a_host_with_nothing_due_reports_zeros_and_the_time(host):
    assert host.look() == {SECURITY: 0, REBOOT: 0, SUCCESS: 1_000_000}


def test_it_counts_the_packages_that_wait_not_the_notices(host):
    host.updates = answer(0, WAITING, KEY_IMPORT)
    assert host.look()[SECURITY] == 6


def test_a_kernel_that_is_installed_and_not_running_no_longer_waits(host):
    host.updates, host.rpm = answer(0, INSTALLED_NOT_RUNNING), answer(0, RPM)
    assert host.look()[SECURITY] == 0


def test_rpm_that_fails_reports_no_zero(host):
    host.rpm = answer(1, err="error: rpmdb open failed\n")
    assert host.look() == {SUCCESS: 0}


def test_a_package_that_two_notices_name_counts_once(host):
    host.updates = answer(
        0,
        "ALSA-1 Moderate/Sec. openssl-libs-1:3.5.9-1.el10.x86_64\n"
        "ALSA-2 security openssl-libs-1:3.5.10-1.el10.x86_64\n",
    )
    assert host.look()[SECURITY] == 1


def test_it_asks_the_repositories_anew_and_needs_none_for_the_reboot(host):
    host.look()
    updates, core = [argv for argv in host.asked if argv[0] == "dnf"]
    assert {"--refresh", "--setopt=*.skip_if_unavailable=False", "--disablerepo=autark8s,grafana", "--security"} <= set(
        updates
    )
    assert "--available" in updates and "--assumeyes" not in updates and "-y" not in updates
    assert "--disablerepo=*" in core and "-r" in core


@pytest.mark.parametrize("maps", [OLD_OPENSSL, OLD_QEMU])
def test_a_process_that_runs_replaced_code_makes_a_reboot_due(host, maps):
    host.process(2, maps)
    assert host.look()[REBOOT] == 1


@pytest.mark.parametrize("maps", [MEMFD, MEMFD_EXECUTABLE, SSHD, ""])
def test_replaced_data_and_files_outside_usr_do_not(host, maps):
    host.process(2, maps)
    assert host.look()[REBOOT] == 0


def test_a_new_kernel_makes_a_reboot_due(host):
    host.core = answer(1, DUE)
    assert host.look()[REBOOT] == 1


def test_a_process_that_ends_while_it_is_read_is_no_error(host, monkeypatch):
    (host.proc / "7").mkdir()
    real = open

    def gone(path, *args, **kwargs):
        if str(path) == f"{host.proc}/7/maps":
            raise ProcessLookupError(3, "No such process")
        return real(path, *args, **kwargs)

    monkeypatch.setattr("builtins.open", gone)
    (host.proc / "8").mkdir()
    assert host.look() == {SECURITY: 0, REBOOT: 0, SUCCESS: 1_000_000}


def test_a_process_that_cannot_be_read_fails_the_look(host, monkeypatch, capsys):
    real = open

    def denied(path, *args, **kwargs):
        if str(path) == f"{host.proc}/1/maps":
            raise PermissionError(13, "Permission denied")
        return real(path, *args, **kwargs)

    monkeypatch.setattr("builtins.open", denied)
    assert host.look() == {SUCCESS: 0}
    assert "runs_deleted_code failed" in capsys.readouterr().err


@pytest.mark.parametrize(
    "failure",
    [
        answer(1, err=UNREACHABLE),
        answer(0, "Is this ok [y/N]: \n"),
        answer(0, "ALSA-1 Important/Sec. nodashes\n"),
        subprocess.TimeoutExpired("dnf", 900),
        FileNotFoundError(2, "No such file or directory: 'dnf'"),
    ],
    ids=["unreachable", "unexpected-line", "unexpected-name", "hangs", "missing"],
)
def test_a_failed_look_for_updates_reports_no_zero_and_keeps_the_time(host, failure):
    host.look()
    host.updates, host.now = failure, 2_000_000
    assert host.look() == {SUCCESS: 1_000_000}


@pytest.mark.parametrize(
    "failure",
    [
        answer(1, err=NO_PLUGIN),
        answer(1, err=UNREACHABLE),
        answer(0, "something else\n"),
        subprocess.TimeoutExpired("dnf", 900),
    ],
    ids=["no-plugin", "error-exits-1", "unexpected-words", "hangs"],
)
def test_a_failed_look_for_the_reboot_reports_no_zero(host, failure):
    host.core = failure
    assert host.look() == {SUCCESS: 0}


def test_a_failed_look_keeps_what_was_found_due(host):
    host.updates, host.core = answer(0, WAITING), answer(1, DUE)
    host.look()
    host.updates = host.core = answer(1, err=UNREACHABLE)
    host.now = 2_000_000
    assert host.look() == {SECURITY: 6, REBOOT: 1, SUCCESS: 1_000_000}


def test_a_reboot_seen_not_due_clears_while_the_updates_cannot_be_looked_at(host):
    host.core = answer(1, DUE)
    host.look()
    host.updates, host.core = answer(1, err=UNREACHABLE), answer(0, NOT_DUE)
    assert host.look() == {SUCCESS: 1_000_000}


def test_a_replaced_process_is_reported_when_the_other_look_fails(host):
    host.process(2, OLD_OPENSSL)
    host.core = answer(1, err=NO_PLUGIN)
    assert host.look() == {REBOOT: 1, SUCCESS: 0}


def test_a_file_that_cannot_be_parsed_is_written_anew(host, capsys):
    host.metrics.write_text("not a metric\n")
    assert host.look() == {SECURITY: 0, REBOOT: 0, SUCCESS: 1_000_000}
    assert "can't read" in capsys.readouterr().err


def test_the_file_is_replaced_in_one_move_and_readable_by_alloy(host):
    host.look()
    before = host.metrics.stat()
    host.look()
    after = host.metrics.stat()
    assert after.st_ino != before.st_ino
    assert after.st_mode & 0o777 == 0o644
    assert os.listdir(host.metrics.parent) == [host.metrics.name]
    assert host.metrics.read_text().startswith(f"# HELP {SECURITY} ")


def test_a_write_that_fails_leaves_the_old_file_whole(host, monkeypatch):
    host.look()
    old = host.metrics.read_text()

    def full(*_):
        raise OSError(28, "No space left on device")

    monkeypatch.setattr(host.check.os, "replace", full)
    host.now = 2_000_000
    with pytest.raises(OSError):
        host.look()
    assert host.metrics.read_text() == old
    assert os.listdir(host.metrics.parent) == [host.metrics.name]
