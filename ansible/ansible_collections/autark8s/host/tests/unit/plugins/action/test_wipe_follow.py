# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the wipe in the installer and of the workstation that follows it, run together: the disks are files."""

import importlib.util
import json
import pathlib
import subprocess
import types

import pytest

from ansible_collections.autark8s.host.plugins.plugin_utils.wipe_follow import check_arguments, follow

SCRIPT = pathlib.Path(__file__).parents[4] / "roles/install/files/wipe_drives.py"
MIB = 1 << 20
SIZE = 40 * MIB + 512


class Server:
    """Disks as files in a folder, each with its by-id links, and the tools the wipe calls."""

    def __init__(self, folder, monkeypatch):
        self.dev, self.by_id = folder / "dev", folder / "by-id"
        self.dev.mkdir()
        self.by_id.mkdir()
        self.calls = []
        self.breaks = {}
        self.loses = set()
        self.listed = None
        self.status = folder / "status.json"
        spec = importlib.util.spec_from_file_location("wipe_drives", SCRIPT)
        self.wipe = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(self.wipe)
        monkeypatch.setattr(self.wipe, "BY_ID", f"{self.by_id}/")
        monkeypatch.setattr(self.wipe, "STATUS", str(self.status))
        monkeypatch.setattr(self.wipe, "PIECE", 16 * MIB)
        monkeypatch.setattr(self.wipe, "call", self.call)
        self.os = self.wipe.os
        monkeypatch.setattr(
            self.wipe, "os", types.SimpleNamespace(**{**vars(self.os), "write": self.write, "fsync": self.fsync})
        )

    def disk(self, name, *ids, size=SIZE):
        """A disk full of data, with these by-id names."""
        path = self.dev / name
        path.write_bytes(b"PATTERN!" * (size // 8))
        for did in ids:
            (self.by_id / did).symlink_to(path)
        return path

    def name(self, fd):
        return pathlib.Path(self.os.readlink(f"/proc/self/fd/{fd}")).name

    def fsync(self, fd):
        """Fails for a disk that took the writes and could not keep them."""
        if self.name(fd) in self.loses:
            raise OSError(5, "Input/output error")
        self.os.fsync(fd)

    def write(self, fd, data):
        """Writes less than it is given, as a kernel may, and fails where a disk breaks."""
        left = self.breaks.get(self.name(fd), SIZE) - self.os.lseek(fd, 0, self.os.SEEK_CUR)
        if left <= 0:
            raise OSError(5, "Input/output error")
        return self.os.write(fd, data[: min(left, 5 * MIB)])

    def call(self, *argv):
        self.calls.append(" ".join(argv))
        if argv[0] != "lsblk":
            return subprocess.CompletedProcess(argv, 0, "", "")
        listed = "".join(f"{path} disk\n" for path in sorted(self.dev.iterdir()))
        rc, out, err = self.listed or (0, listed + "/dev/zram0 disk\n/dev/loop0 loop\n/dev/sr0 rom\n", "")
        return subprocess.CompletedProcess(argv, rc, out, err)

    def old_disks(self):
        """What the old system showed of the disks there are now."""
        links = [(link.name, link.resolve()) for link in sorted(self.by_id.iterdir())]
        disks = [(path, [did for did, target in links if target == path]) for path in sorted(self.dev.iterdir())]
        return [{"id": ids[0] if ids else str(path), "ids": ids, "size": path.stat().st_size} for path, ids in disks]

    def followed(self, declared, disks=None):
        """Wipes the server, whose old system showed these disks, and returns {erased, problems} or more, where not empty."""
        disks = disks or self.old_disks()
        self.wipe.main()
        text = self.status.read_text()
        self.shown = []
        run = [lambda argv: (0, text, ""), lambda: 0, None, self.shown.append]
        return brief(follow(["ssh", "host"], declared, disks, 1, 1, *run))


def brief(verdict):
    """The verdict without the lists that are only there when a disk is missing."""
    return {key: value for key, value in verdict.items() if value or key in ("erased", "problems")}


def old(did, *ids, size=SIZE):
    """A disk as the old system showed it."""
    return {"id": did, "ids": list(ids), "size": size}


@pytest.fixture
def server(tmp_path, monkeypatch):
    return Server(tmp_path, monkeypatch)


def test_every_disk_is_overwritten_from_start_to_end_the_host_files_or_not(server):
    paths = [server.disk("sda", "wwn-1", "ata-A"), server.disk("sdb", "wwn-2", "ata-B"), server.disk("sdc")]
    assert server.followed(["ata-A"]) == {"erased": ["ata-A", "ata-B", str(paths[2])], "problems": []}
    assert [path.read_bytes() == bytes(SIZE) for path in paths] == [True, True, True]
    assert server.shown == [f"ata-A overwritten; ata-B overwritten; {paths[2]} overwritten"]


def test_a_disk_is_not_named_after_the_lvm_volume_on_it(server):
    server.disk("vda", "lvm-pv-uuid-Yz1su7", "virtio-A")
    path = server.disk("vdb", "lvm-pv-uuid-Ab2cd3")
    assert server.followed([])["erased"] == ["virtio-A", str(path)]


def test_what_holds_the_disks_is_taken_down_before_they_are_listed(server):
    server.disk("sda", "ata-A")
    server.followed(["ata-A"])
    assert [c for c in server.calls if not c.startswith("udevadm")] == [
        "vgchange -an",
        "mdadm --stop --scan",
        "lsblk -dnpo NAME,TYPE",
    ]


def test_a_drive_only_the_host_file_names_is_told_and_is_no_problem(server):
    server.disk("sda", "ata-A")
    assert server.followed(["ata-A", "ata-GONE"]) == {"erased": ["ata-A"], "problems": [], "absent": ["ata-GONE"]}


@pytest.mark.parametrize("declared", [["ata-A"], ["ata-A", "ata-B"]])
@pytest.mark.parametrize(
    "gone", [old("ata-B", "ata-B", "wwn-2"), old("/dev/sdb", size=SIZE + 512), old("/dev/sdb", size=0)]
)
def test_a_disk_of_the_old_system_that_the_installer_lacks_is_a_problem(server, declared, gone):
    path = server.disk("sda", "ata-A")
    verdict = server.followed(declared, [old("ata-A", "ata-A"), gone])
    assert verdict["erased"] == ["ata-A"]
    assert verdict["problems"] == [
        f"{gone['id']} was not erased: the server showed it before the wipe, and the installer doesn't"
    ]
    assert path.read_bytes() == bytes(SIZE)


def test_a_disk_is_the_same_one_under_another_device_or_with_only_one_name_in_common(server):
    server.disk("sda", "ata-B", "wwn-2")
    server.disk("sdb", "ata-A")
    disks = [old("ata-A", "ata-A", "scsi-A"), old("nvme-B", "nvme-B", "wwn-2")]
    assert server.followed([], disks) == {"erased": ["ata-B", "ata-A"], "problems": []}


def test_disks_without_a_name_are_told_apart_by_size_and_each_counts_once(server):
    paths = [server.disk("sda"), server.disk("sdb", size=20 * MIB), server.disk("sdc", "ata-C")]
    same = [old("/dev/sdx", size=20 * MIB), old("/dev/sdy"), old("ata-C", "ata-C")]
    assert server.followed([], same) == {"erased": [*map(str, paths[:2]), "ata-C"], "problems": []}
    verdict = server.followed([], [*same, old("/dev/sdz")])
    assert [problem.split(" ")[0] for problem in verdict["problems"]] == ["/dev/sdz"]


def test_a_disk_of_another_size_does_not_stand_in_for_one_without_a_name(server):
    path = server.disk("sda", size=20 * MIB)
    assert server.followed([], [old("/dev/sda")]) == {
        "erased": [str(path)],
        "problems": ["/dev/sda was not erased: the server showed it before the wipe, and the installer doesn't"],
    }


def test_another_disk_of_the_same_size_does_not_stand_in_for_one_without_a_name(server):
    server.disk("sda", "ata-OTHER")
    assert server.followed([], [old("/dev/sda")]) == {
        "erased": ["ata-OTHER"],
        "problems": ["/dev/sda was not erased: the server showed it before the wipe, and the installer doesn't"],
    }


def test_a_disk_only_the_installer_shows_is_erased_and_no_problem(server):
    server.disk("sda", "ata-A")
    server.disk("sdb", "ata-NEW")
    assert server.followed(["ata-A"], [old("ata-A", "ata-A")]) == {"erased": ["ata-A", "ata-NEW"], "problems": []}


@pytest.mark.parametrize("at", [0, 20 * MIB, SIZE - 512])
def test_a_disk_that_breaks_is_named_and_the_others_are_erased(server, at):
    server.disk("sda", "ata-A")
    server.breaks = {"sda": at}
    other = server.disk("sdb", "ata-B")
    assert server.followed(["ata-A", "ata-B"]) == {
        "erased": ["ata-B"],
        "problems": ["ata-A was not erased: [Errno 5] Input/output error"],
    }
    assert other.read_bytes() == bytes(SIZE)


def test_a_disk_that_takes_the_writes_and_loses_them_is_named_and_the_others_are_erased(server):
    server.disk("sda", "ata-A")
    server.loses = {"sda"}
    other = server.disk("sdb", "ata-B")
    assert server.followed(["ata-A", "ata-B"]) == {
        "erased": ["ata-B"],
        "problems": ["ata-A was not erased: [Errno 5] Input/output error"],
    }
    assert other.read_bytes() == bytes(SIZE)


def test_a_disk_without_a_size_is_not_erased(server):
    server.disk("sda", "ata-A", size=0)
    assert server.followed(["ata-A"]) == {
        "erased": [],
        "problems": ["ata-A was not erased: it shows a size of 0"],
    }


@pytest.mark.parametrize(
    ("listed", "said"),
    [
        ((0, "", ""), "lsblk names none"),
        ((0, "/dev/zram0 disk\n/dev/loop0 loop\n", ""), "lsblk names none"),
        ((1, "", "lsblk: failed to access sysfs directory\n"), "lsblk: failed to access sysfs directory"),
    ],
)
def test_a_list_without_a_disk_is_never_a_success(server, listed, said):
    path = server.disk("sda", "ata-A")
    server.listed = listed
    assert server.followed(["ata-A"]) == {
        "erased": [],
        "problems": [f"the wipe stopped: the installer lists no disk: {said}", "no disk is known to be erased"],
    }
    assert b"PATTERN" in path.read_bytes()


def test_a_tool_the_installer_lacks_is_a_problem_and_ends_the_wipe(server, monkeypatch):
    def missing(*argv):
        raise FileNotFoundError(2, "No such file or directory", argv[0])

    server.disk("sda", "ata-A")
    monkeypatch.setattr(server.wipe, "call", missing)
    verdict = server.followed(["ata-A"])
    assert verdict["erased"] == []
    assert verdict["problems"][0].startswith("the wipe stopped: ")


def status(ended=True, problems=(), **drives):
    held = {f"/dev/{did}": {"ids": [did], **(d if isinstance(d, dict) else {"state": d})} for did, d in drives.items()}
    return json.dumps({"ended": ended, "problems": list(problems), "drives": held})


def watch(answers, drives=("a",), wait=100, poll=10):
    """Follows a wipe over these answers, the last one repeated; returns (verdict, what was shown)."""
    clock, shown, left = [0], [], list(answers)

    def run(argv):
        assert argv == ["ssh", "host", "cat /run/autark8s-wipe.json"]
        answer = left.pop(0) if len(left) > 1 else left[0]
        return answer if isinstance(answer, tuple) else (0, answer, "")

    def sleep(seconds):
        clock[0] += seconds

    disks = [old(did, did) for did in drives]
    verdict = follow(["ssh", "host"], list(drives), disks, wait, poll, run, lambda: clock[0], sleep, shown.append)
    return brief(verdict), shown


@pytest.mark.parametrize(
    "answer",
    [
        "",
        "null",
        "[]",
        "{}",
        '{"ended": true}',
        '{"ended": true, "problems": [], "drives": {"/dev/a": "overwritten"}}',
        '{"ended": true, "problems": [], "drives": {"/dev/a": {"state": "overwritten"}}}',
        '{"ended": "yes", "problems": [], "drives": {"/dev/a": {"state": "overwritten", "ids": ["a"]}}}',
        (255, status(a="overwritten"), "Connection refused"),
    ],
)
def test_an_answer_that_is_no_status_never_ends_as_erased(answer):
    verdict, _ = watch([answer])
    assert verdict["erased"] == []
    assert verdict["problems"][0].startswith("the wipe did not end, and nothing changed for 100 seconds")
    assert verdict["problems"][1] == "no disk is known to be erased"


def test_a_slow_overwrite_is_followed_as_long_as_it_moves_and_shown_every_ten_minutes():
    steps = [status(ended=False, a={"state": "overwriting", "done": n, "size": 400}) for n in range(400)]
    verdict, shown = watch([*steps, status(a="overwritten")])
    assert verdict == {"erased": ["a"], "problems": []}
    assert shown[:3] == ["a overwriting, 0%", "a overwriting, 15%", "a overwriting, 30%"]
    assert shown[-1] == "a overwritten"
    assert len(shown) == 8


def test_a_wipe_that_stops_moving_is_given_up_and_a_lost_connection_is_not():
    moving = status(ended=False, a={"state": "overwriting", "done": 1, "size": 2})
    lost = (255, "", "Connection timed out")
    verdict, _ = watch([moving, lost, lost, status(a="overwritten")])
    assert verdict["problems"] == []
    verdict, _ = watch([moving, lost])
    assert verdict["erased"] == []
    assert verdict["problems"] == [
        "the wipe did not end, and nothing changed for 100 seconds; the last error: Connection timed out",
        "a is not known to be erased: overwriting",
    ]


@pytest.mark.parametrize(
    "change",
    [{"drives": "a"}, {"ssh": ["ssh"]}, {"extra": 1}, {"disks": []}, {"disks": ["a"]}, {"disks": [{"id": "a"}]}],
)
def test_wrong_arguments_are_refused(change):
    with pytest.raises(ValueError):
        check_arguments(
            {"ssh": ["ssh", "host"], "drives": ["a"], "disks": [old("a", "a")], "wait": 1, "poll": 1, **change}
        )
