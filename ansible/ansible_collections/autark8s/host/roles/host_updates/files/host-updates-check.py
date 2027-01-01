#!/usr/bin/python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Looks whether security updates wait and whether a reboot is due, and writes that as metrics for Alloy. Installs nothing.

A look that fails writes no zero and keeps the time of the last good one, and the program still ends well.
"""

import os
import subprocess
import sys
import tempfile
import time

METRICS = "/var/lib/autark8s-host-updates/host-updates.prom"
PROC = "/proc"
SECURITY = "autark8s_host_security_updates_waiting"
REBOOT = "autark8s_host_reboot_due"
SUCCESS = "autark8s_host_updates_check_success_timestamp_seconds"
HELP = {
    SECURITY: "Packages with a security update that is not installed.",
    REBOOT: "Whether a process runs replaced code, or the kernel, firmware or microcode changed since the boot.",
    SUCCESS: "When the last look that succeeded ended, 0 when none has.",
}
# A repository's own skip_if_unavailable beats an option without `*.`.
# Grafana's repository wants its key accepted on a fresh cache, and holds only Alloy, which moves with a release.
UPDATES = [
    "dnf",
    "--quiet",
    "--refresh",
    "--setopt=*.skip_if_unavailable=False",
    "--disablerepo=grafana",
    "updateinfo",
    "list",
    "--security",
    "--available",
]
INSTALLED = ["rpm", "-qa", "--qf", "%{NEVRA}\\n"]
CORE = ["dnf", "--quiet", "--disablerepo=*", "needs-restarting", "-r"]
TIMEOUT = 900


class LookFailed(Exception):
    """dnf answered in a way that says nothing."""


FAILURES = (OSError, ValueError, subprocess.SubprocessError, LookFailed)


def run(argv):
    # The answers are read as English words, and a question has nobody to answer it.
    environment = {**os.environ, "LC_ALL": "C", "LANGUAGE": "C"}
    return subprocess.run(
        argv, capture_output=True, text=True, timeout=TIMEOUT, check=False, env=environment, stdin=subprocess.DEVNULL
    )


def failure(done):
    said = done.stderr.strip() or done.stdout.strip()
    return LookFailed(f"{' '.join(done.args)} exited with {done.returncode}: {said}")


def security_updates():
    """The number of packages that a security update waits for."""
    done = run(UPDATES)
    if done.returncode != 0:
        raise failure(done)
    rpm = run(INSTALLED)
    if rpm.returncode != 0:
        raise failure(rpm)
    # dnf lists a kernel that is installed and not yet running as available too.
    installed = set(rpm.stdout.split())
    packages = set()
    for line in done.stdout.splitlines():
        # <advisory> <severity>/Sec. <name>-<version>-<release>.<arch>
        fields = line.split()
        if len(fields) != 3 or not (fields[1] == "security" or fields[1].endswith("/Sec.")):
            raise LookFailed(f"unexpected line from dnf updateinfo: {line!r}")
        name, _version, release = fields[2].rsplit("-", 2)
        if fields[2] not in installed:
            packages.add((name, release.rsplit(".", 1)[-1]))
    return len(packages)


def core_changed():
    """Whether the kernel, firmware, microcode or another core package was installed since the boot."""
    done = run(CORE)
    # An error exits with 1 too, so the answer is in the words.
    if done.returncode == 0 and "Reboot should not be necessary." in done.stdout:
        return False
    if done.returncode == 1 and "Reboot is required" in done.stdout:
        return True
    raise failure(done)


def runs_deleted_code():
    """Whether a process runs code from a file under /usr that has been replaced or removed."""
    for pid in os.listdir(PROC):
        if not pid.isdigit():
            continue
        try:
            with open(f"{PROC}/{pid}/maps", errors="replace") as maps:
                lines = maps.read().splitlines()
        except (FileNotFoundError, ProcessLookupError):
            continue
        for line in lines:
            # <addresses> <permissions> <offset> <device> <inode> <path>
            fields = line.split(None, 5)
            if (
                len(fields) == 6
                and "x" in fields[1]
                and fields[5].startswith("/usr/")
                and fields[5].endswith(" (deleted)")
            ):
                return True
    return False


def attempt(look):
    """What the look found, or None when it failed."""
    try:
        return look()
    except FAILURES as error:
        print(f"{look.__name__} failed: {error}", file=sys.stderr)
        return None


def look():
    """What is found, None for what could not be told, and whether every look succeeded."""
    security = attempt(security_updates)
    reasons = [attempt(runs_deleted_code), attempt(core_changed)]
    succeeded = None not in [security, *reasons]
    # One reason is enough, whether or not the other look succeeded.
    reboot = 1 if True in reasons else None if None in reasons else 0
    return {SECURITY: security, REBOOT: reboot}, succeeded


def read(path):
    """The values of the metrics file, by name; none when there is no file yet."""
    try:
        with open(path) as file:
            lines = file.read().splitlines()
    except FileNotFoundError:
        return {}
    return {name: int(value) for name, value in (line.split() for line in lines if not line.startswith("#"))}


def merge(previous, found, succeeded, now):
    """The values to write. After a failed look, a zero is left out and the last good time stays."""
    values = {}
    for name, value in found.items():
        if value is None:
            value = previous.get(name)
        if value or (succeeded and value == 0):
            values[name] = value
    values[SUCCESS] = int(now) if succeeded else previous.get(SUCCESS, 0)
    return values


def write(path, values):
    """Replaces the file in one move, so that it is never read half written."""
    text = "".join(
        f"# HELP {name} {HELP[name]}\n# TYPE {name} gauge\n{name} {value}\n" for name, value in values.items()
    )
    handle, temporary = tempfile.mkstemp(dir=os.path.dirname(path), suffix=".tmp")
    try:
        with os.fdopen(handle, "w") as file:
            file.write(text)
            file.flush()
            os.fsync(file.fileno())
        os.chmod(temporary, 0o644)
        os.replace(temporary, path)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def main():
    found, succeeded = look()
    try:
        previous = read(METRICS)
    except (OSError, ValueError) as error:
        print(f"can't read {METRICS}: {error}", file=sys.stderr)
        previous = {}
    values = merge(previous, found, succeeded, time.time())
    write(METRICS, values)
    print(" ".join(f"{name}={value}" for name, value in values.items()))


if __name__ == "__main__":
    main()
