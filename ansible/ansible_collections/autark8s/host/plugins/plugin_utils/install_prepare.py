# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Makes the installer's host key and the kickstart's archive in memory and sends them in one ssh call."""

import re
import shlex
import sys

try:
    from cryptography.hazmat.primitives import serialization
    from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
except ImportError as error:
    CRYPTOGRAPHY_ERROR = error
else:
    CRYPTOGRAPHY_ERROR = None

from ansible_collections.autark8s.host.plugins.plugin_utils.install_jump import NOSHARE

PLACEHOLDER = "@INSTALLER_HOST_KEY@"
FOLDER = "/run/autark8s-install"
ARGUMENTS = ("ssh", "template", "script", "tree", "checksums", "cmdline")
REQUIRED = tuple(name for name in ARGUMENTS if name != "template")
DEFAULT_TEMPLATE = "kickstart.cfg.j2"
SUM = re.compile(r"^[0-9a-f]{64}$")
ERROR_LINES = 3
ERROR_CHARS = 500
SECRET_LINE = 16
FILE_MODE = 0o100600
HOOK_MODE = 0o100755
# Sorts after the installer's own pre-trigger hooks, which write the rules, and runs before udev is told of the drives.
OEMDRV_HOOK = "usr/lib/dracut/hooks/pre-trigger/99-autark8s-no-oemdrv.sh"
NO_OEMDRV = b"""#!/usr/bin/bash
command -v die >/dev/null || . /lib/dracut-lib.sh
for autark8s_file in /etc/udev/rules.d/*.rules; do
    [ -f "$autark8s_file" ] && sed -i '/OEMDRV/d' "$autark8s_file"
done
unset autark8s_file
if grep -rqs OEMDRV /etc/udev/rules.d /run/udev/rules.d; then
    die "autark8s: a udev rule still reads a drive labelled OEMDRV, which the install never does"
fi
"""


def check_arguments(args):
    """Returns (ssh, template, script, tree, checksums, cmdline) from the task's arguments, or raises ValueError."""
    unknown = sorted(set(args) - set(ARGUMENTS))
    if unknown:
        raise ValueError(f"unknown arguments: {', '.join(unknown)}")
    missing = [name for name in REQUIRED if name not in args]
    if missing:
        raise ValueError(f"missing arguments: {', '.join(missing)}")
    ssh = args["ssh"]
    if not isinstance(ssh, list) or len(ssh) < 2:
        raise ValueError("ssh must be a list: the ssh command, its options and the host")
    checksums = args["checksums"]
    if not isinstance(checksums, dict) or not all(
        isinstance(checksums.get(name), str) and SUM.match(checksums[name]) for name in ("vmlinuz", "initrd")
    ):
        raise ValueError("checksums must hold a sha256 for vmlinuz and for initrd")
    return (
        [str(a) for a in ssh],
        str(args.get("template", DEFAULT_TEMPLATE)),
        str(args["script"]),
        str(args["tree"]),
        {"vmlinuz": checksums["vmlinuz"], "initrd": checksums["initrd"]},
        str(args["cmdline"]),
    )


def _key_pair():
    """Returns (private key as an OpenSSH PEM, public key as "ssh-ed25519 <key>")."""
    private = Ed25519PrivateKey.generate()
    pem = private.private_bytes(
        serialization.Encoding.PEM, serialization.PrivateFormat.OpenSSH, serialization.NoEncryption()
    )
    public = private.public_key().public_bytes(serialization.Encoding.OpenSSH, serialization.PublicFormat.OpenSSH)
    return pem.decode(), public.decode()


def _entry(name, mode, data):
    """Returns one cpio newc entry: the header, the NUL-ended name and the data, each padded to four bytes."""
    encoded = name.encode() + b"\0"
    fields = [0, mode, 0, 0, 1, 0, len(data), 0, 0, 0, 0, len(encoded), 0]
    header = b"070701" + b"".join(b"%08X" % f for f in fields)
    head = header + encoded
    head += b"\0" * (-len(head) % 4)
    return head + data + b"\0" * (-len(data) % 4)


def _archive(name, data):
    """Returns a cpio newc archive of that file, mode 0600, the hook that reads no drive by its label, and the trailer."""
    return _entry(name, FILE_MODE, data) + _entry(OEMDRV_HOOK, HOOK_MODE, NO_OEMDRV) + _entry("TRAILER!!!", 0, b"")


def _command(script, tree, checksums, cmdline):
    words = [tree, checksums["vmlinuz"], checksums["initrd"], cmdline]
    return (
        f"umask 077; rm -rf {FOLDER}; mkdir {FOLDER} && cd {FOLDER} && cat >ks.cpio && "
        f"sh -c {shlex.quote(script)} prepare-jump {' '.join(shlex.quote(w) for w in words)}"
    )


def _error(stderr, kickstart):
    """Returns the last lines of ssh's error, without any line that holds a line of the kickstart."""
    secret = {line.strip() for line in kickstart.splitlines() if len(line.strip()) >= SECRET_LINE}
    lines = [
        line.strip() for line in stderr.splitlines() if line.strip() and not any(known in line for known in secret)
    ]
    return "\n".join(lines[-ERROR_LINES:])[-ERROR_CHARS:]


def prepare(ssh, kickstart, script, tree, checksums, cmdline, run):
    """Prepares the jump on the server and returns {changed, key}; `run(argv, stdin)` gives (rc, stdout, stderr)."""
    if CRYPTOGRAPHY_ERROR:
        raise RuntimeError(
            "Failed to import the required Python library (cryptography) on the workstation's Python "
            f"{sys.executable}. Install it for the Python that runs ansible-core."
        ) from CRYPTOGRAPHY_ERROR
    if [line.strip() for line in kickstart.splitlines()].count(PLACEHOLDER) != 1:
        raise ValueError(f"the kickstart must hold the line {PLACEHOLDER} once")
    private, public = _key_pair()
    lines = [private.rstrip("\n") if line.strip() == PLACEHOLDER else line for line in kickstart.split("\n")]
    archive = _archive("ks.cfg", "\n".join(lines).encode())
    argv = ssh[:1] + NOSHARE + ssh[1:] + [_command(script, tree, checksums, cmdline)]
    rc, _, err = run(argv, archive)
    if rc != 0:
        raise RuntimeError(_error(err, "\n".join(lines)) or f"ssh exited with code {rc}")
    return {"changed": True, "key": public}
