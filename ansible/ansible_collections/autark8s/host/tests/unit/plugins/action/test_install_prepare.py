# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the install's preparation: the key and the archive made in memory, and the one ssh call, with ssh given as a function."""

import os
import shlex
import shutil
import subprocess

import pytest
from cryptography.hazmat.primitives import serialization

from ansible_collections.autark8s.host.plugins.plugin_utils.install_jump import NOSHARE
from ansible_collections.autark8s.host.plugins.plugin_utils.install_prepare import (
    PLACEHOLDER,
    check_arguments,
    prepare,
)

SSH = ["ssh", "-o", "BatchMode=yes", "-p", "22", "-l", "root", "192.0.2.10"]
KICKSTART = f"text\nautopart --passphrase=made-up-passphrase\ncat > /etc/ssh/key << 'KEY'\n{PLACEHOLDER}\nKEY\n"
SCRIPT = 'set -eu\necho "it\'s a script"\n'
SUMS = {"vmlinuz": "a" * 64, "initrd": "b" * 64}
ARGS = {
    "ssh": SSH,
    "template": "kickstart.cfg.j2",
    "script": SCRIPT,
    "tree": "https://tree.example/9",
    "checksums": SUMS,
    "cmdline": "inst.ip=dhcp console=ttyS0,115200",
}


class Remote:
    """A stand-in for ssh: keeps the argv and the standard input, answers (rc, stdout, stderr)."""

    def __init__(self, answer=(0, "", "")):
        self.answer = answer
        self.argv = self.stdin = None
        self.calls = 0

    def run(self, argv, stdin):
        self.calls += 1
        self.argv, self.stdin = argv, stdin
        return self.answer


HOOK = "usr/lib/dracut/hooks/pre-trigger/55-driver-updates-genrules.sh"


def newc(archive):
    """Parses a cpio newc archive into {name: (mode, data)}, checking its framing."""
    files, at = {}, 0
    while True:
        assert archive[at : at + 6] == b"070701"
        fields = [int(archive[at + 6 + 8 * i : at + 14 + 8 * i], 16) for i in range(13)]
        mode, size, namesize = fields[1], fields[6], fields[11]
        name_at = at + 110
        name = archive[name_at : name_at + namesize - 1].decode()
        assert archive[name_at + namesize - 1 : name_at + namesize] == b"\0"
        data_at = (name_at + namesize + 3) & ~3
        assert set(archive[name_at + namesize : data_at]) <= {0}
        if name == "TRAILER!!!":
            end = data_at
            assert end % 4 == 0 and set(archive[end:]) <= {0}
            return files
        files[name] = (mode, archive[data_at : data_at + size])
        at = (data_at + size + 3) & ~3
        assert set(archive[data_at + size : at]) <= {0}


def prepared(**changes):
    remote = Remote()
    args = {**ARGS, "kickstart": KICKSTART, **changes}
    result = prepare(
        args["ssh"], args["kickstart"], args["script"], args["tree"], args["checksums"], args["cmdline"], remote.run
    )
    return remote, result


def test_the_archive_holds_the_kickstart_with_the_private_key_in_place_of_the_placeholder():
    remote, result = prepared()
    files = newc(remote.stdin)
    assert list(files) == ["ks.cfg", HOOK]
    mode, data = files["ks.cfg"]
    assert mode == 0o100600
    text = data.decode()
    assert PLACEHOLDER not in text
    assert text.startswith("text\nautopart --passphrase=made-up-passphrase\n")
    assert text.endswith("KEY\n")
    pem = text.split("<< 'KEY'\n")[1].rsplit("KEY\n", 1)[0]
    assert pem.startswith("-----BEGIN OPENSSH PRIVATE KEY-----\n")
    assert result["changed"] is True


def test_the_returned_key_is_the_public_half_of_the_private_key_in_the_archive():
    remote, result = prepared()
    pem = newc(remote.stdin)["ks.cfg"][1].decode().split("<< 'KEY'\n")[1].rsplit("KEY\n", 1)[0]
    private = serialization.load_ssh_private_key(pem.encode(), password=None)
    public = private.public_key().public_bytes(serialization.Encoding.OpenSSH, serialization.PublicFormat.OpenSSH)
    assert result["key"] == public.decode()
    assert result["key"].startswith("ssh-ed25519 AAAA")
    assert " " not in result["key"].split(" ", 1)[1]


def test_every_call_makes_another_key():
    _, first = prepared()
    _, second = prepared()
    assert first["key"] != second["key"]


@pytest.mark.skipif(shutil.which("bash") is None, reason="bash is not installed")
def test_the_archive_replaces_the_installers_driver_updates_hook_with_one_that_only_waits_for_udev(tmp_path):
    remote, _ = prepared()
    mode, data = newc(remote.stdin)[HOOK]
    assert mode == 0o100755
    hook = tmp_path / "hook.sh"
    hook.write_bytes(data)
    for folder in ("settled", "finished"):
        (tmp_path / "hooks" / "initqueue" / folder).mkdir(parents=True)
    path = tmp_path / "bin"
    path.mkdir()
    for tool in ("driver-updates", "initqueue", "udevadm"):
        (path / tool).write_text(f"#!/bin/sh\necho {tool} >>{tmp_path}/ran\n")
        (path / tool).chmod(0o755)
    env = {"PATH": f"{path}:{os.environ['PATH']}", "hookdir": str(tmp_path / "hooks")}
    subprocess.run(["bash", str(hook)], env=env, check=True)
    written = sorted(str(f.relative_to(tmp_path / "hooks")) for f in (tmp_path / "hooks").rglob("*.sh"))
    assert written == ["initqueue/finished/wait_for_settle.sh", "initqueue/settled/settle_done.sh"]
    assert not (tmp_path / "ran").exists()


@pytest.mark.skipif(shutil.which("cpio") is None, reason="cpio is not installed")
def test_cpio_reads_the_archive(tmp_path):
    remote, _ = prepared()
    listing = subprocess.run(["cpio", "-t", "--quiet"], input=remote.stdin, capture_output=True, check=True)
    assert listing.stdout.split() == [b"ks.cfg", HOOK.encode()]
    subprocess.run(["cpio", "-id", "--quiet"], input=remote.stdin, cwd=tmp_path, check=True)
    assert PLACEHOLDER not in (tmp_path / "ks.cfg").read_text()
    assert (tmp_path / "ks.cfg").stat().st_mode & 0o777 == 0o600


def test_a_kickstart_of_any_length_gives_an_archive_the_kernel_can_read():
    for filler in range(8):
        remote, _ = prepared(kickstart=PLACEHOLDER + "\n" + "x" * filler)
        assert len(remote.stdin) % 4 == 0
        assert newc(remote.stdin)["ks.cfg"][1].endswith(b"x" * filler)


def test_one_ssh_call_with_sharing_off_the_archive_on_stdin_and_the_script_quoted():
    remote, _ = prepared()
    assert remote.calls == 1
    assert remote.argv[: 1 + len(NOSHARE)] == ["ssh", *NOSHARE]
    assert remote.argv[1 + len(NOSHARE) : -1] == SSH[1:]
    command = remote.argv[-1]
    assert command.startswith(
        "umask 077; rm -rf /run/autark8s-install; mkdir /run/autark8s-install && cd /run/autark8s-install && cat >ks.cpio && sh -c "
    )
    assert command.endswith(
        f" prepare-jump {shlex.quote(ARGS['tree'])} {SUMS['vmlinuz']} {SUMS['initrd']} {shlex.quote(ARGS['cmdline'])}"
    )
    words = shlex.split(command.split("&& sh -c ", 1)[1])
    assert words == [SCRIPT, "prepare-jump", ARGS["tree"], SUMS["vmlinuz"], SUMS["initrd"], ARGS["cmdline"]]


def test_a_value_with_shell_characters_stays_one_word():
    remote, _ = prepared(cmdline="a b; touch /pwned $(id) 'q'", tree="https://t/x y")
    words = shlex.split(remote.argv[-1].split("&& sh -c ", 1)[1])
    assert words[2] == "https://t/x y"
    assert words[-1] == "a b; touch /pwned $(id) 'q'"
    assert len(words) == 6


def test_a_failed_call_fails_with_the_last_lines_of_ssh_error_and_nothing_secret():
    remote = Remote((1, "out", "line1\nline2\nline3\nline4\ninstall: images/pxeboot/vmlinuz does not match"))
    with pytest.raises(RuntimeError) as failed:
        prepare(SSH, KICKSTART, SCRIPT, ARGS["tree"], SUMS, ARGS["cmdline"], remote.run)
    message = str(failed.value)
    assert "does not match" in message
    assert "line1" not in message
    pem_body = newc(remote.stdin)["ks.cfg"][1].decode().split("\n")[5]
    for secret in ("made-up-passphrase", "PRIVATE KEY", pem_body, KICKSTART):
        assert secret not in message


def test_a_failure_that_echoes_the_private_key_in_stderr_is_scrubbed():
    holder = {}

    def run(argv, stdin):
        holder["ks"] = newc(stdin)["ks.cfg"][1].decode()
        lines = holder["ks"].split("\n")
        return 1, "", "failed near\n" + "\n".join(lines[3:9])

    with pytest.raises(RuntimeError) as failed:
        prepare(SSH, KICKSTART, SCRIPT, ARGS["tree"], SUMS, ARGS["cmdline"], run)
    for line in holder["ks"].split("\n")[3:9]:
        assert line not in str(failed.value)


def test_a_failure_line_that_holds_a_kickstart_line_is_dropped():
    secret = "autopart --passphrase=made-up-passphrase"

    def run(argv, stdin):
        return 1, "", f"sh: 1: {secret}: not found\nsh: 2: other error"

    with pytest.raises(RuntimeError) as failed:
        prepare(SSH, KICKSTART, SCRIPT, ARGS["tree"], SUMS, ARGS["cmdline"], run)
    assert "made-up-passphrase" not in str(failed.value)
    assert "other error" in str(failed.value)


def test_nothing_secret_is_in_the_result():
    _, result = prepared()
    assert set(result) == {"changed", "key"}
    assert "made-up-passphrase" not in repr(result)
    assert "PRIVATE" not in repr(result)


@pytest.mark.parametrize(
    "change, text",
    [
        ({"kickstart": "no placeholder here\n"}, "kickstart"),
        ({"kickstart": PLACEHOLDER + "\n" + PLACEHOLDER + "\n"}, "kickstart"),
    ],
    ids=["no placeholder", "two placeholders"],
)
def test_a_kickstart_without_exactly_one_placeholder_line_is_refused_before_ssh(change, text):
    remote = Remote()
    args = {**ARGS, "kickstart": KICKSTART, **change}
    with pytest.raises(ValueError, match=text):
        prepare(args["ssh"], args["kickstart"], args["script"], args["tree"], SUMS, args["cmdline"], remote.run)
    assert remote.calls == 0


def test_arguments_are_checked():
    assert check_arguments(ARGS) == (SSH, "kickstart.cfg.j2", SCRIPT, ARGS["tree"], SUMS, ARGS["cmdline"])
    assert check_arguments({k: v for k, v in ARGS.items() if k != "template"})[1] == "kickstart.cfg.j2"
    with pytest.raises(ValueError, match="unknown arguments: kickstart"):
        check_arguments({**ARGS, "kickstart": KICKSTART})
    with pytest.raises(ValueError, match="unknown arguments: extra"):
        check_arguments({**ARGS, "extra": 1})
    with pytest.raises(ValueError, match="missing arguments: tree"):
        check_arguments({k: v for k, v in ARGS.items() if k != "tree"})
    with pytest.raises(ValueError, match="ssh must be a list"):
        check_arguments({**ARGS, "ssh": "ssh host"})
    with pytest.raises(ValueError, match="checksums"):
        check_arguments({**ARGS, "checksums": {"vmlinuz": "a" * 64}})
    with pytest.raises(ValueError, match="checksums"):
        check_arguments({**ARGS, "checksums": {"vmlinuz": "a" * 64, "initrd": "not a sum"}})
