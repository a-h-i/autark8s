# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""The replace_drive module, against a host made of files: what it reads, and when it takes a member out."""

import errno
import fcntl
import os
import shutil
import subprocess

import pytest
from ansible_collections.autark8s.host.plugins.filter.replace_drive_plan import replace_drive_plan
from ansible_collections.autark8s.host.plugins.modules import replace_drive
from ansible_collections.autark8s.host.tests.unit.plugins.replace_drive_host import GOOD, NEW, OLD, FakeHost

DECLARED = {
    "host": "vm-1",
    "storage": {
        "system": {"on": "system"},
        "arrays": {"system": {"raid": 1, "drives": [GOOD, OLD]}},
        "volume_groups": {"vms": {"on": "system"}},
    },
    "hardware_drives": [GOOD, OLD],
}
PASSED = {"passed": True, "boot": False, "said": "PASS"}


@pytest.fixture(name="fake")
def fake_host(tmp_path, monkeypatch):
    fake = FakeHost(tmp_path)
    monkeypatch.setenv("PATH", f"{tmp_path}/bin", prepend=os.pathsep)
    return fake


def host(fake):
    def run(argv, data=None):
        # A tool of this machine must never be reached: these commands erase drives.
        assert shutil.which(argv[0]) == f"{fake.root}/bin/{argv[0]}"
        done = subprocess.run(argv, input=data, capture_output=True, text=True, check=False)
        return done.returncode, done.stdout, done.stderr

    return replace_drive.Host(fake.root, run)


def plan(fake):
    decided = replace_drive_plan(host(fake).read(), DECLARED, OLD, PASSED)
    assert decided["refusals"] == []
    return decided["take_out"]


def take_out(fake, shown, wait=5):
    return replace_drive.take_drive_out(host(fake), shown, wait)


def stopped(fake, shown, wait=5):
    with pytest.raises(replace_drive.Stop) as stop:
        take_out(fake, shown, wait)
    return str(stop.value)


def test_a_drive_that_is_there_leaves_every_array_and_no_other_drive_is_written(fake):
    done = take_out(fake, plan(fake))
    assert done == ["vdb4 is out of md125", "vdb2 is out of md126", "vdb3 is out of md127"]
    assert fake.calls() == [
        "mdadm /dev/md125 --fail /dev/vdb4 --remove /dev/vdb4 -> vdb",
        "mdadm /dev/md126 --fail /dev/vdb2 --remove /dev/vdb2 -> vdb",
        "mdadm /dev/md127 --fail /dev/vdb3 --remove /dev/vdb3 -> vdb",
    ]
    assert plan(fake)["steps"] == []


def test_scenario_8_looking_and_taking_out_never_wait_for_udev(fake):
    # It could wait for the drive that no longer answers.
    server, asked = host(fake), []
    run = server.run
    server.run = lambda argv, **more: asked.append(argv) or run(argv, **more)
    replace_drive.look(server, None)
    replace_drive.take_drive_out(server, plan(fake), 5)
    assert asked and not [argv for argv in asked if argv[:2] == ["udevadm", "settle"]]


def test_the_members_of_a_drive_that_is_gone_are_forgotten(fake):
    fake.pull("vdb")
    assert take_out(fake, plan(fake)) == ["vdb4 is out of md125", "vdb2 is out of md126", "vdb3 is out of md127"]
    assert fake.calls()[0] == "mdadm /dev/md125 --fail detached --remove detached -> gone"


def test_a_run_that_was_cut_off_goes_on_with_what_is_left(fake):
    shown = plan(fake)
    fake.without_member("md125", "vdb4")
    assert take_out(fake, shown) == ["vdb2 is out of md126", "vdb3 is out of md127"]


def _moves_the_link(fake):
    fake.drive("vdc", NEW, 11)
    link = f"{fake.root}/dev/disk/by-id/{OLD}"
    os.unlink(link)
    os.symlink("../../vdc", link)


def _swaps_the_drive(fake):
    fake.set("sys/block/vdb/diskseq", "12")


@pytest.mark.parametrize("change", [_moves_the_link, _swaps_the_drive, lambda fake: fake.pull("vdb")])
def test_another_drive_behind_the_name_stops_the_run_before_any_write(fake, change):
    shown = plan(fake)
    change(fake)
    assert stopped(fake, shown) == f"{OLD} is no longer the drive that was shown. Nothing was taken out"
    assert fake.calls() == []


def test_a_drive_that_came_back_stops_the_run(fake):
    fake.pull("vdb")
    shown = plan(fake)
    fake.drive("vdb", OLD, 12)
    assert stopped(fake, shown) == f"{OLD} was gone when this was shown, and is there now. Nothing was taken out"
    assert fake.calls() == []


@pytest.mark.parametrize("state", ["faulty", "spare", "in_sync,faulty"])
def test_the_good_drive_losing_its_copy_stops_the_run(fake, state):
    shown = plan(fake)
    fake.set("sys/block/md125/md/dev-vda4/state", state)
    assert stopped(fake, shown) == f"{GOOD} has no whole copy of md125 any more. Nothing was taken out"
    assert fake.calls() == []


def test_another_array_that_went_inactive_stops_the_run(fake):
    shown = plan(fake)
    fake.not_started("md127")
    assert stopped(fake, shown) == "md127 is not running: it is inactive. Nothing was taken out"
    assert fake.calls() == []


def test_a_whole_member_that_is_not_the_good_drives_stops_the_run(fake):
    shown = plan(fake)
    shown["steps"][0].update(good_member="vdb4", member="vda4")
    assert stopped(fake, shown) == f"{GOOD} has no whole copy of md125 any more. Nothing was taken out"
    assert fake.calls() == []


def test_two_ids_of_one_drive_take_nothing_out(fake):
    shown = plan(fake)
    shown["old"] = dict(shown["good"], id=OLD)
    for step in shown["steps"]:
        step["member"] = step["good_member"]
    link = f"{fake.root}/dev/disk/by-id/{OLD}"
    os.unlink(link)
    os.symlink("../../vda", link)
    assert stopped(fake, shown) == "vda4 is the copy of md125 that has to stay. Nothing was taken out"
    assert fake.calls() == []


@pytest.mark.parametrize("file, text", [("sync_action", "resync"), ("resync_start", "4096")])
def test_a_comparison_that_has_started_since_stops_the_run(fake, file, text):
    shown = plan(fake)
    fake.set(f"sys/block/md125/md/{file}", text)
    assert stopped(fake, shown) == "md125 compares its two drives after a crash. Nothing was taken out"
    assert fake.calls() == []


def test_a_read_that_fails_stops_the_run(fake):
    shown = plan(fake)
    os.unlink(f"{fake.root}/sys/block/md126/md/level")
    assert "can't read" in stopped(fake, shown)
    assert fake.calls() == []


def test_a_member_that_is_no_partition_of_the_old_drive_is_not_touched(fake):
    shown = plan(fake)
    fake.drive("vdc", NEW, 11)
    fake.member("md125", "vdc4")
    shown["steps"][0]["member"] = "vdc4"
    assert stopped(fake, shown) == f"vdc4 in md125 is not a partition of {OLD}. Nothing was taken out"
    assert fake.calls() == []


def test_a_member_whose_drive_went_since_stops_the_run(fake):
    shown = plan(fake)
    os.unlink(f"{fake.root}/sys/block/md125/md/dev-vdb4/block")
    assert stopped(fake, shown) == "vdb4 in md125 is no longer what was shown. Nothing was taken out"


def test_a_second_run_at_the_same_time_stops(fake):
    shown = plan(fake)
    with open(f"{fake.root}/run/autark8s-replace-drive.lock", "a", encoding="utf-8") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        assert "another run works on this server's drives" in stopped(fake, shown)
    assert fake.calls() == []


def test_a_member_that_is_busy_for_a_moment_is_asked_again(fake):
    fake.set("mdadm-mode", "busy once")
    assert len(take_out(fake, plan(fake))) == 3
    assert fake.calls()[1] == "mdadm /dev/md125 --remove /dev/vdb4 -> vdb"


def test_a_member_that_stays_busy_ends_with_what_mdadm_said(fake):
    fake.set("mdadm-mode", "busy")
    said = stopped(fake, plan(fake), wait=1)
    assert "mdadm says: mdadm: hot remove failed for /dev/vdb4: Device or resource busy" in said
    assert "Switch the server off, have that drive taken out, and give the same command again" in said


def test_a_drive_that_never_answers_ends_the_wait_and_keeps_the_lock(fake):
    fake.set("mdadm-mode", "hangs")
    shown = plan(fake)
    said = stopped(fake, shown, wait=1)
    assert said.startswith("md125 did not let go of vdb4, the drive does not answer. Switch the server off")
    assert "an earlier one still waits for a drive that does not answer" in stopped(fake, shown, wait=1)


def test_a_healthy_host_reads_without_a_problem(fake):
    reading = host(fake).read()
    assert reading["problems"] == []
    assert reading["links"] == {GOOD: "vda", OLD: "vdb"}
    assert reading["mounts"] == {"/": "dm-1", "/boot": "md126"}
    assert reading["disks"]["vdb"]["serial"] == "VMSYS0002"


@pytest.mark.parametrize(
    "path, problem",
    [
        ("proc/self/mountinfo", "it is empty"),
        ("udev-db", "it names no block device"),
        ("sys/block/md126/md/array_state", "it is empty"),
        ("sys/block/md126/md/dev-vda2/state", "it is empty"),
        ("sys/block/vda/diskseq", "it is empty"),
    ],
)
def test_an_empty_answer_is_a_problem(fake, path, problem):
    fake.set(path, "")
    problems = host(fake).read()["problems"]
    assert problems and problem in problems[0]


@pytest.mark.parametrize(
    "path, text, problem",
    [
        ("proc/self/mountinfo", "21 1 0:21 / /", "is not a mount"),
        ("sys/block/md126/md/raid_disks", "two", "is not a number"),
        ("sys/block/md126/md/sync_action", "resyn", "'resyn' is no answer of the kernel's"),
        ("sys/block/md126/md/resync_start", "non", "'non' is no answer of the kernel's"),
        ("sys/block/md126/md/dev-vda2/bad_blocks", "60000", "it is not a list of places"),
    ],
)
def test_an_answer_that_makes_no_sense_is_a_problem(fake, path, text, problem):
    fake.set(path, text)
    assert problem in host(fake).read()["problems"][0]


def test_a_mount_named_by_its_volume_is_known_by_its_kernel_name(fake):
    os.makedirs(f"{fake.root}/dev/mapper")
    os.symlink("../dm-1", f"{fake.root}/dev/mapper/system-root")
    fake.mounts("/ /dev/mapper/system-root", "/boot /dev/md126")
    assert host(fake).read()["mounts"] == {"/": "dm-1", "/boot": "md126"}


def test_a_mount_table_without_the_root_is_a_problem(fake):
    fake.mounts("/boot /dev/md126")
    assert "it names no root" in host(fake).read()["problems"][0]


def test_folders_that_are_gone_or_empty_are_problems(fake):
    for link in os.listdir(f"{fake.root}/dev/disk/by-id"):
        os.unlink(f"{fake.root}/dev/disk/by-id/{link}")
    assert "it names no drive" in host(fake).read()["problems"][0]
    os.rename(f"{fake.root}/sys/block", f"{fake.root}/sys/gone")
    problems = host(fake).read()["problems"]
    assert any("sys/block: No such file or directory" in problem for problem in problems)


@pytest.mark.parametrize("word", ["idle", "resync", "recover", "check", "repair", "reshape", "frozen"])
def test_each_word_of_the_kernel_for_what_an_array_does_is_read(fake, word):
    fake.set("sys/block/md126/md/sync_action", word)
    reading = host(fake).read()
    assert (reading["problems"], reading["arrays"]["md126"]["action"]) == ([], word)


def test_a_partition_that_left_its_array_still_names_it(fake):
    take_out(fake, plan(fake))
    reading = host(fake).read()
    named = {part["number"]: part["array_uuid"] for part in reading["disks"]["vdb"]["partitions"]}
    assert named == {
        1: "",
        2: reading["arrays"]["md126"]["uuid"],
        3: reading["arrays"]["md127"]["uuid"],
        4: reading["arrays"]["md125"]["uuid"],
    }


def test_places_that_cannot_be_read_are_added_up(fake):
    fake.set("sys/block/md125/md/dev-vda4/bad_blocks", "60000 8\n60064 16")
    member = host(fake).read()["arrays"]["md125"]["members"]["vda4"]
    assert (member["unreadable"], member["unreadable_cut"]) == (24 * 512, False)


def test_a_list_as_long_as_the_kernel_shows_counts_its_whole_lines_only(fake):
    lines = "\n".join(f"{n} 8" for n in range(1000000, 1000600))[:4094]
    fake.set("sys/block/md125/md/dev-vda4/bad_blocks", lines)
    member = host(fake).read()["arrays"]["md125"]["members"]["vda4"]
    assert member["unreadable_cut"]
    assert member["unreadable"] == 8 * 512 * (len(lines.splitlines()) - 1)


def _leaves_while_it_is_read(monkeypatch, member, error, folder_goes=False):
    """Makes each file of a member fail with the error, from the first one that is opened."""
    opened = open

    def leaving(path, *args, **kwargs):
        folder = os.path.dirname(str(path))
        if folder.endswith(f"/{member}"):
            if folder_goes:
                shutil.rmtree(folder, ignore_errors=True)
            raise OSError(error, os.strerror(error), str(path))
        return opened(path, *args, **kwargs)

    monkeypatch.setattr("builtins.open", leaving)


@pytest.mark.parametrize(("error", "folder_goes"), [(errno.ENODEV, False), (errno.ENOENT, True)])
def test_a_member_that_leaves_its_array_while_it_is_read_is_no_member(fake, monkeypatch, error, folder_goes):
    _leaves_while_it_is_read(monkeypatch, "md125/md/dev-vdb4", error, folder_goes)
    reading = host(fake).read()
    assert (reading["problems"], list(reading["arrays"]["md125"]["members"])) == ([], ["vda4"])


def test_a_pulled_drive_whose_member_leaves_by_itself_is_taken_out_of_the_other_arrays(fake, monkeypatch):
    fake.pull("vdb")
    shown = plan(fake)
    _leaves_while_it_is_read(monkeypatch, "md125/md/dev-vdb4", errno.ENODEV)
    assert take_out(fake, shown) == ["vdb2 is out of md126", "vdb3 is out of md127"]


@pytest.mark.parametrize("error", [errno.EIO, errno.EACCES, errno.ENOENT])
def test_a_member_that_cannot_be_read_and_is_still_there_is_a_problem(fake, monkeypatch, error):
    _leaves_while_it_is_read(monkeypatch, "md125/md/dev-vdb4", error)
    problems = host(fake).read()["problems"]
    assert [problem for problem in problems if "dev-vdb4/state" in problem and os.strerror(error) in problem]


def test_a_member_whose_folder_cannot_be_looked_at_stops_the_run(fake, monkeypatch):
    fake.pull("vdb")
    shown = plan(fake)
    _leaves_while_it_is_read(monkeypatch, "md125/md/dev-vdb4", errno.ENOENT)
    looked = os.stat

    def denied(path, *args, **kwargs):
        if str(path).endswith("md125/md/dev-vdb4"):
            raise PermissionError(errno.EACCES, os.strerror(errno.EACCES), str(path))
        return looked(path, *args, **kwargs)

    monkeypatch.setattr(os, "stat", denied)
    assert "can't read" in stopped(fake, shown)
    assert fake.calls() == []


def test_a_name_that_goes_while_the_names_are_read_is_a_drive_that_was_pulled(fake, monkeypatch):
    read = os.readlink

    def pulled(path):
        if os.path.basename(path).startswith(OLD):
            os.unlink(path)
        return read(path)

    monkeypatch.setattr(os, "readlink", pulled)
    reading = host(fake).read()
    assert (reading["problems"], reading["links"]) == ([], {GOOD: "vda"})


# What only a drive to be filled needs.


def test_the_reading_for_a_new_drive_says_who_uses_what(fake):
    fake.set("proc/swaps", "Filename Type Size Used Priority\n/dev/dm-3 partition 8 0 -2\n/swapfile file 8 0 -3")
    fake.mounts("/ /dev/dm-1", "/mnt /dev/vda1", "/mnt /dev/dm-3")
    reading = host(fake).read_for_new(OLD)
    assert reading["problems"] == []
    disk = reading["disks"]["vda"]
    assert (disk["sector"], disk["guid"], disk["holders"]) == (512, "vda-table", [])
    assert {key: disk["partitions"][1][key] for key in ("start", "guid", "holders")} == {
        "start": 8388608,
        "guid": "0a-2",
        "holders": [],
    }
    assert reading["mappings"]["dm-2"] == {
        "name": "luks-vms",
        "holders": ["dm-3"],
        "open": 1,
    }
    assert reading["mounted"] == [["dm-1", "/"], ["vda1", "/mnt"], ["dm-3", "/mnt"]]
    assert reading["swaps"] == ["dm-3"]


# Each question a new drive adds: what "none" looks like, and what is no answer.
SWAPS = "Filename Type Size Used Priority"


def test_scenario_8_none_is_an_answer(fake):
    # The kernel heads its list of swaps, and has a folder of holders for each drive and partition, also with nothing in them.
    fake.set("proc/swaps", SWAPS)
    reading = host(fake).read_for_new(OLD)
    assert (reading["problems"], reading["swaps"]) == ([], [])
    assert reading["disks"]["vda"]["partitions"][0]["holders"] == []
    # Without a mapping there is no open count to ask for.
    for name in ("dm-0", "dm-1", "dm-2", "dm-3"):
        shutil.rmtree(f"{fake.root}/sys/block/{name}")
    fake.set("dmsetup-out", "")
    reading = host(fake).read_for_new(OLD)
    assert reading["problems"] == []


@pytest.mark.parametrize(
    "file, text, words",
    [
        # dmsetup has a line for each mapping of the kernel's.
        ("dmsetup-out", "", "how often dm-0 is open"),
        ("dmsetup-out", "dm-0 1\ndm-1 1\ndm-2 1", "how often dm-3 is open"),
        ("dmsetup-out", "dm-0 many", "it is not a list of counts"),
        # The list of swaps has its heading.
        ("proc/swaps", "", "proc/swaps: it is empty"),
        ("proc/swaps", "/dev/dm-3 partition", "proc/swaps: it is not a list of swaps"),
        ("proc/swaps", SWAPS + "\n/dev/dm-3 partition 8", "proc/swaps: it has a row that is not a swap"),
        ("proc/swaps", SWAPS + "\ndm-3", "proc/swaps: it has a row that is not a swap"),
        ("sys/block/vda/queue/logical_block_size", "", "logical_block_size: it is empty"),
        ("sys/block/vda/vda2/start", "x", "'x' is not a number"),
    ],
)
def test_scenario_8_no_answer_about_a_new_drive_is_a_problem(fake, file, text, words):
    fake.set(file, text)
    assert any(words in problem for problem in host(fake).read_for_new(OLD)["problems"])


@pytest.mark.parametrize("folder", ["vda/holders", "vda/vda2/holders", "dm-0/holders", "md125/holders"])
def test_scenario_8_a_missing_folder_of_holders_is_no_answer(fake, folder):
    shutil.rmtree(f"{fake.root}/sys/block/{folder}")
    assert any(f"{folder}: No such file" in problem for problem in host(fake).read_for_new(OLD)["problems"])


def test_scenario_8_a_missing_list_of_swaps_is_no_answer(fake):
    os.unlink(f"{fake.root}/proc/swaps")
    assert any("proc/swaps: No such file" in problem for problem in host(fake).read_for_new(OLD)["problems"])
