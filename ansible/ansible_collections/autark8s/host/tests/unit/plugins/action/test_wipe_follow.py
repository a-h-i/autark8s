# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the wipe in the installer and of the workstation that follows it, run together: the drives are files, and the kernel's requests on them are fakes."""

import importlib.util
import json
import pathlib
import subprocess
import types

import pytest

from ansible_collections.autark8s.host.plugins.plugin_utils.wipe_follow import check_arguments, follow

SCRIPT = pathlib.Path(__file__).parents[4] / "roles/install/files/wipe_drives.py"
MIB = 1 << 20
SIZE = 40 * MIB


class Server:
    """Drives as files in a folder, each with how it answers a discard and an overwrite, and the tools the wipe calls."""

    def __init__(self, folder, monkeypatch):
        self.folder = folder
        self.answers = {}
        self.calls = []
        self.fails = {}
        self.luks = []
        self.others = []
        spec = importlib.util.spec_from_file_location("wipe_drives", SCRIPT)
        self.wipe = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(self.wipe)
        monkeypatch.setattr(self.wipe, "BY_ID", f"{folder}/")
        monkeypatch.setattr(self.wipe, "STATUS", f"{folder}/status.json")
        monkeypatch.setattr(self.wipe, "PIECE", 16 * MIB)
        monkeypatch.setattr(self.wipe, "call", self.call)
        monkeypatch.setattr(self.wipe, "fcntl", types.SimpleNamespace(ioctl=self.ioctl))

    def drive(self, did, discard="works", overwrite="works", at=(0, 20 * MIB, SIZE - 100)):
        """A drive that holds marks at these places."""
        path = self.folder / did
        with open(path, "wb") as f:
            f.truncate(SIZE)
            for place in at:
                f.seek(place)
                f.write(b"PATTERN")
        self.answers[str(path)] = {self.wipe.BLKDISCARD: discard, self.wipe.BLKZEROOUT: overwrite}
        return path

    def ioctl(self, fd, request, span):
        start, length = self.wipe.struct.unpack("QQ", span)
        answer = self.answers[self.wipe.os.readlink(f"/proc/self/fd/{fd}")][request]
        if answer == "refuses":
            raise OSError(95, "Operation not supported")
        if answer == "breaks" and start:
            raise OSError(5, "Input/output error")
        if answer != "lies":
            self.wipe.os.pwrite(fd, bytes(length), start)

    def call(self, *argv):
        self.calls.append(" ".join(argv))
        out = ""
        if argv[:2] == ("lsblk", "-dno"):
            out = "disk\n"
        elif argv[:2] == ("lsblk", "-dnpo"):
            out = "".join(f"{line}\n" for line in [*(f"{path} disk" for path in self.answers), *self.others])
        elif argv[0] == "lsblk":
            out = "/dev/sda \n" + "".join(f"{v} crypto_LUKS\n" for v in self.luks)
        rc, err = self.fails.get(" ".join(argv), (0, ""))
        return subprocess.CompletedProcess(argv, rc, out, err)

    def followed(self, drives):
        """Wipes the drives, of the size the preview saw or the one given, and returns what the workstation makes of the status."""
        sizes = drives if isinstance(drives, dict) else dict.fromkeys(drives, SIZE)
        self.wipe.main(sizes)
        text = (self.folder / "status.json").read_text()
        self.shown = []
        return follow(
            ["ssh", "host"], list(sizes), 1, 1, lambda argv: (0, text, ""), lambda: 0, None, self.shown.append
        )


@pytest.fixture
def server(tmp_path, monkeypatch):
    return Server(tmp_path, monkeypatch)


def test_a_drive_that_discards_ends_empty(server):
    path = server.drive("a")
    assert server.followed(["a"]) == {"erased": {"a": "discarded"}, "luks": [], "problems": []}
    assert not any(path.read_bytes())
    assert server.shown == ["a discarded"]


@pytest.mark.parametrize("discard", ["refuses", "breaks", "lies"])
def test_a_drive_a_discard_does_not_empty_is_overwritten(server, discard):
    path = server.drive("a", discard=discard)
    assert server.followed(["a"]) == {"erased": {"a": "overwritten"}, "luks": [], "problems": []}
    assert not any(path.read_bytes())


@pytest.mark.parametrize("place", [0, 100, 20 * MIB, SIZE - 7])
def test_data_a_discard_left_is_found_wherever_it_is(server, place):
    path = server.drive("a", discard="lies", at=[place])
    assert server.followed(["a"])["erased"] == {"a": "overwritten"}
    assert not any(path.read_bytes())


def test_a_drive_of_another_size_than_in_the_preview_is_named_and_not_touched(server):
    empty, smaller = server.drive("empty"), server.drive("smaller")
    empty.write_bytes(b"")
    server.drive("a")
    verdict = server.followed({"empty": SIZE, "none": SIZE, "smaller": 2 * SIZE, "a": SIZE})
    assert verdict["erased"] == {"a": "discarded"}
    assert verdict["problems"] == [
        f"empty was not erased: it has 0 bytes here, and had {SIZE} in the preview",
        "none was not erased: it isn't on the server",
        f"smaller was not erased: it has {SIZE} bytes here, and had {2 * SIZE} in the preview",
    ]
    assert b"PATTERN" in smaller.read_bytes()


def test_a_drive_that_never_showed_a_size_is_not_erased(server):
    server.drive("a").write_bytes(b"")
    verdict = server.followed({"a": 0})
    assert verdict["erased"] == {}
    assert verdict["problems"] == ["a was not erased: it has 0 bytes here, and had 0 in the preview"]


def test_a_drive_that_cannot_be_read_to_its_end_is_not_erased(server, monkeypatch):
    server.drive("a")
    real = server.wipe.os
    short = lambda fd, length, at: real.pread(fd, length, at)[:-1] if at else real.pread(fd, length, at)
    monkeypatch.setattr(server.wipe, "os", types.SimpleNamespace(**{**vars(real), "pread": short}))
    verdict = server.followed(["a"])
    assert verdict["erased"] == {}
    assert verdict["problems"] == [
        f"a was not erased: only {16 * MIB - 1} of {16 * MIB} bytes could be read at {16 * MIB}"
    ]


def test_a_disk_that_is_no_target_ends_the_wipe_before_anything_is_touched(server):
    path = server.drive("a")
    server.luks = ["/dev/sdz1"]
    server.others = ["/dev/sdz disk", "/dev/zram0 disk", "/dev/loop0 loop", "/dev/sr0 rom"]
    verdict = server.followed(["a"])
    assert verdict["erased"] == {} and verdict["luks"] == []
    assert (
        verdict["problems"][0]
        == "the wipe stopped: the disk /dev/sdz is on the server and was not in the preview; nothing was erased"
    )
    assert [c for c in server.calls if c.split()[0] in ("cryptsetup", "vgchange", "mdadm")] == []
    assert b"PATTERN" in path.read_bytes()


def test_a_disk_that_shows_up_once_the_arrays_run_ends_the_wipe_before_anything_is_erased(server, monkeypatch):
    path = server.drive("a")
    server.luks = ["/dev/sdz1"]

    def call(*argv):
        if argv[0] == "vgchange":
            server.others = ["/dev/sdz disk"]
        return server.call(*argv)

    monkeypatch.setattr(server.wipe, "call", call)
    verdict = server.followed(["a"])
    assert verdict["erased"] == {} and verdict["luks"] == []
    assert verdict["problems"] == [
        "the wipe stopped: the disk /dev/sdz is on the server and was not in the preview; nothing was erased",
        "a is not known to be erased: waiting",
    ]
    assert [c for c in server.calls if c.startswith("cryptsetup")] == []
    assert b"PATTERN" in path.read_bytes()


@pytest.mark.parametrize("listed", ["", "/dev/zram0 disk\n/dev/loop0 loop\n"])
def test_a_list_without_a_disk_ends_the_wipe_before_anything_is_touched(server, monkeypatch, listed):
    path = server.drive("a")
    server.luks = ["/dev/sdz1"]

    def call(*argv):
        done = server.call(*argv)
        return subprocess.CompletedProcess(argv, 0, listed, "") if "-dnpo" in argv else done

    monkeypatch.setattr(server.wipe, "call", call)
    verdict = server.followed(["a"])
    assert verdict["erased"] == {} and verdict["luks"] == []
    assert verdict["problems"][0] == "the wipe stopped: the server lists no disk; nothing was erased"
    assert [c for c in server.calls if c.split()[0] in ("cryptsetup", "vgchange", "mdadm")] == []
    assert b"PATTERN" in path.read_bytes()


def test_disks_that_cannot_be_listed_end_the_wipe_before_anything_is_touched(server):
    path = server.drive("a")
    server.fails = {"lsblk -dnpo NAME,TYPE": (1, "lsblk: failed to access sysfs directory\n")}
    verdict = server.followed(["a"])
    assert verdict["problems"][0].startswith("the wipe stopped: the disks could not be listed: lsblk: failed")
    assert b"PATTERN" in path.read_bytes()


@pytest.mark.parametrize(
    ("overwrite", "said"),
    [("breaks", "Input/output error"), ("lies", "it still holds data after it was overwritten")],
)
def test_a_drive_that_fails_is_named_and_the_others_are_erased(server, overwrite, said):
    server.drive("a", discard="refuses", overwrite=overwrite)
    other = server.drive("b")
    verdict = server.followed(["a", "b"])
    assert verdict["erased"] == {"b": "discarded"}
    assert len(verdict["problems"]) == 1
    assert verdict["problems"][0].startswith("a was not erased: ") and said in verdict["problems"][0]
    assert not any(other.read_bytes())


def test_a_drive_that_is_gone_or_not_a_whole_disk_is_named_and_the_others_are_erased(server, monkeypatch):
    path = server.drive("part")
    del server.answers[str(path)]
    server.drive("a")

    def call(*argv):
        done = server.call(*argv)
        return subprocess.CompletedProcess(argv, 0, "part\n", "") if argv[-1] == str(path) else done

    monkeypatch.setattr(server.wipe, "call", call)
    verdict = server.followed(["gone", "part", "a"])
    assert verdict["erased"] == {"a": "discarded"}
    assert verdict["problems"] == [
        "gone was not erased: it isn't on the server",
        f"part was not erased: it is {path}, not a whole disk",
    ]
    assert b"PATTERN" in path.read_bytes()


def test_the_keys_go_first_and_then_what_holds_the_drives(server):
    server.drive("a")
    server.luks = ["/dev/md127", "/dev/md127", "/dev/sdb1"]
    assert server.followed(["a"])["luks"] == ["/dev/md127", "/dev/sdb1"]
    order = [c for c in server.calls if c.split()[0] in ("cryptsetup", "vgchange", "mdadm")]
    assert order == [
        "mdadm --incremental --run --scan",
        "vgchange -ay",
        "cryptsetup erase --batch-mode /dev/md127",
        "cryptsetup erase --batch-mode /dev/sdb1",
        "vgchange -an",
        "mdadm --stop --scan",
    ]


def test_a_key_that_is_not_erased_is_a_problem_and_the_drives_are_still_erased(server):
    server.drive("a")
    server.luks = ["/dev/sda1"]
    server.fails = {"cryptsetup erase --batch-mode /dev/sda1": (1, "Device is busy.\n")}
    assert server.followed(["a"]) == {
        "erased": {"a": "discarded"},
        "luks": [],
        "problems": ["the LUKS key on /dev/sda1 was not erased: Device is busy."],
    }


def test_a_tool_the_installer_lacks_is_a_problem_and_ends_the_wipe(server, monkeypatch):
    def missing(*argv):
        raise FileNotFoundError(2, "No such file or directory", argv[0])

    path = server.drive("a")
    monkeypatch.setattr(server.wipe, "call", missing)
    verdict = server.followed(["a"])
    assert verdict["erased"] == {}
    assert verdict["problems"][0].startswith("the wipe stopped: ")
    assert verdict["problems"][1] == "a is not known to be erased: waiting"
    assert b"PATTERN" in path.read_bytes()


def status(ended=True, problems=(), **drives):
    held = {did: d if isinstance(d, dict) else {"state": d} for did, d in drives.items()}
    return json.dumps({"ended": ended, "problems": list(problems), "luks": [], "drives": held})


def watch(answers, drives=("a",), wait=100, poll=10):
    """Follows a wipe over these answers, the last one repeated; returns (verdict, what was shown)."""
    clock, shown, left = [0], [], list(answers)

    def run(argv):
        assert argv == ["ssh", "host", "cat /run/autark8s-wipe.json"]
        answer = left.pop(0) if len(left) > 1 else left[0]
        return answer if isinstance(answer, tuple) else (0, answer, "")

    def sleep(seconds):
        clock[0] += seconds

    return follow(["ssh", "host"], list(drives), wait, poll, run, lambda: clock[0], sleep, shown.append), shown


def test_a_drive_the_status_leaves_out_is_a_problem():
    verdict, _ = watch([status(a="discarded")], drives=["a", "b"])
    assert verdict == {
        "erased": {"a": "discarded"},
        "luks": [],
        "problems": ["b is not known to be erased: not reported"],
    }


@pytest.mark.parametrize(
    "answer",
    [
        "",
        "null",
        "[]",
        "{}",
        '{"ended": true}',
        '{"ended": true, "problems": [], "drives": {"a": {"state": "discarded"}}}',
        '{"ended": true, "problems": [], "luks": [], "drives": {"a": "discarded"}}',
        '{"ended": "yes", "problems": [], "luks": [], "drives": {"a": {"state": "discarded"}}}',
        (255, status(a="discarded"), "Connection refused"),
    ],
)
def test_an_answer_that_is_no_status_never_ends_as_erased(answer):
    verdict, _ = watch([answer])
    assert verdict["erased"] == {}
    assert verdict["problems"][0].startswith("the wipe did not end, and nothing changed for 100 seconds")
    assert verdict["problems"][1] == "a is not known to be erased: not reported"


def test_a_slow_overwrite_is_followed_as_long_as_it_moves_and_shown_every_ten_minutes():
    steps = [status(ended=False, a={"state": "overwriting", "done": n, "size": 400}) for n in range(400)]
    verdict, shown = watch([*steps, status(a="overwritten")])
    assert verdict == {"erased": {"a": "overwritten"}, "luks": [], "problems": []}
    assert shown[:3] == ["a overwriting", "a overwriting, 15%", "a overwriting, 30%"]
    assert shown[-1] == "a overwritten"
    assert len(shown) == 8


def test_a_wipe_that_stops_moving_is_given_up_and_a_lost_connection_is_not():
    moving = status(ended=False, a={"state": "overwriting", "done": 1, "size": 2})
    lost = (255, "", "Connection timed out")
    verdict, _ = watch([moving, lost, lost, status(a="overwritten")])
    assert verdict["problems"] == []
    verdict, _ = watch([moving, lost])
    assert verdict["erased"] == {}
    assert verdict["problems"] == [
        "the wipe did not end, and nothing changed for 100 seconds; the last error: Connection timed out",
        "a is not known to be erased: overwriting",
    ]


@pytest.mark.parametrize("change", [{"drives": []}, {"ssh": ["ssh"]}, {"extra": 1}])
def test_wrong_arguments_are_refused(change):
    with pytest.raises(ValueError):
        check_arguments({"ssh": ["ssh", "host"], "drives": ["a"], "wait": 1, "poll": 1, **change})
