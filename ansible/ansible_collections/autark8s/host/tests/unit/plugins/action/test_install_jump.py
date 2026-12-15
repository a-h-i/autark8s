# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the install jump: the verdict reached from which system answers, with ssh and the clock given as functions."""

from collections import defaultdict

import pytest

from ansible_collections.autark8s.host.plugins.plugin_utils.install_jump import (
    ALIVE,
    BOOT_ID,
    CLEANUP,
    KEXEC,
    NOSHARE,
    STATE,
    check_arguments,
    jump,
)

SSH = ["ssh", "-o", "BatchMode=yes", "-p", "22", "-l", "root", "192.0.2.10"]
OLD, INSTALLER = "/run/old_known_hosts", "/run/installer_known_hosts"
DENIED = (255, "", "root@192.0.2.10: Permission denied (publickey,password).")
REFUSED = (255, "", "ssh: connect to host 192.0.2.10 port 22: Connection refused")
MISMATCH = (255, "", "Offending key for 192.0.2.10\nHost key verification failed.")
FINGERPRINT = (
    255,
    "",
    "No ED25519 host key is known for 192.0.2.10 and you have requested strict checking.\n"
    "The fingerprint for the ED25519 key sent by the remote host is\n"
    "SHA256:abcdefghijkl.\n"
    "Host key verification failed.",
)
BASTION_DENIED = (255, "", "user@bastion: Permission denied (publickey).")
GONE = (255, "", "Connection to 192.0.2.10 closed by remote host.")


def ok(out=""):
    return (0, out, "")


class World:
    """Scripted answers per (known_hosts file, command); the last answer of a queue repeats, an unscripted one is a refusal."""

    def __init__(self):
        self.queues = defaultdict(list)
        self.calls = []
        self.clock = 0.0

    def on(self, hosts, command, *answers):
        self.queues[(hosts, command)] = list(answers)

    def run(self, argv):
        hosts = next(a.split("=", 1)[1] for a in argv if a.startswith("UserKnownHostsFile="))
        self.calls.append((hosts, argv[-1], argv))
        queue = self.queues.get((hosts, argv[-1]))
        if not queue:
            return REFUSED
        return queue.pop(0) if len(queue) > 1 else queue[0]

    def now(self):
        return self.clock

    def sleep(self, seconds):
        self.clock += seconds

    def commands(self):
        return [(hosts, command) for hosts, command, _ in self.calls]

    def sent(self, command):
        return [c for c in self.calls if c[1] == command]

    def jump(self, wait=60, tries=3, poll=5):
        return jump(SSH, OLD, INSTALLER, wait, tries, poll, self.run, self.now, self.sleep)


def old_system(world, boot="B1", ready="1", kexec=GONE):
    """The old system answers with boot ID `boot` and the folder holding the jump `ready`; the jump ends as `kexec`."""
    world.on(OLD, BOOT_ID, ok(boot + "\n"))
    world.on(OLD, STATE, ok(f"{boot}\n{ready}\n"))
    world.on(OLD, KEXEC, kexec)
    world.on(OLD, CLEANUP, ok())


def test_the_installers_key_answering_is_a_jump():
    world = World()
    old_system(world)
    world.on(INSTALLER, "true", ok())
    result = world.jump()
    assert result["verdict"] == "jumped"
    assert result["fires"] == 1
    assert result["changed"] is True
    assert result["detail"] == ""


def test_a_refused_jump_is_fired_again_after_the_old_system_shows_the_same_boot_and_a_folder_that_holds_the_jump():
    world = World()
    old_system(world)
    world.on(INSTALLER, "true", REFUSED, REFUSED, REFUSED, REFUSED, ok())
    result = world.jump(tries=3)
    assert result["verdict"] == "jumped"
    assert result["fires"] == 3
    assert len(world.sent(KEXEC)) == 3


def test_a_jump_refused_more_often_than_the_tries_allow_is_cleaned_up():
    world = World()
    old_system(world)
    result = world.jump(tries=3)
    assert result["verdict"] == "stayed"
    assert result["fires"] == 3
    assert world.sent(CLEANUP)
    assert "each time the connection ended and the old system kept answering" in result["detail"]
    assert "refused" not in result["detail"]


def test_kexecs_own_failure_is_cleaned_up_and_its_error_kept():
    world = World()
    old_system(world, ready="0", kexec=(1, "", "kexec: Nothing has been loaded"))
    result = world.jump()
    assert result["verdict"] == "stayed"
    assert result["fires"] == 1
    assert "Nothing has been loaded" in result["detail"]
    assert "exit 1" not in result["detail"]
    assert world.sent(CLEANUP)


def test_a_cleanup_that_never_gets_through_says_so():
    world = World()
    old_system(world, ready="0")
    world.on(OLD, CLEANUP, (1, "", "Read-only file system"))
    result = world.jump(wait=30, poll=5)
    assert result["verdict"] == "stayed_uncleaned"
    assert len(world.sent(CLEANUP)) > 1


def test_a_cleanup_that_fails_is_stayed_uncleaned_and_not_silence():
    world = World()
    old_system(world, ready="0")
    world.on(OLD, CLEANUP, (1, "", "rm: cannot remove '/run/autark8s-install': Read-only file system"))
    result = world.jump(wait=30, poll=5)
    assert result["verdict"] == "stayed_uncleaned"
    assert "exit 1" not in result["detail"]


def test_no_remote_command_can_end_with_the_code_ssh_uses_for_its_own_failure():
    assert KEXEC.endswith("|| exit 1")
    assert CLEANUP.endswith("|| exit 1")


def test_the_old_key_with_another_boot_id_is_a_restart_and_nothing_is_sent():
    world = World()
    old_system(world)
    world.on(OLD, STATE, ok("B2\n0\n"))
    result = world.jump()
    assert result["verdict"] == "restarted"
    assert not world.sent(CLEANUP)
    assert len(world.sent(KEXEC)) == 1


def test_another_key_for_a_few_rounds_then_the_installers_is_a_jump():
    world = World()
    old_system(world)
    world.on(OLD, STATE, MISMATCH)
    world.on(INSTALLER, "true", MISMATCH, MISMATCH, MISMATCH, ok())
    result = world.jump()
    assert result["verdict"] == "jumped"
    assert not world.sent(CLEANUP)
    assert len(world.sent(KEXEC)) == 1


def test_only_another_key_until_the_wait_runs_out_is_reported_with_sshs_error():
    world = World()
    old_system(world)
    world.on(OLD, STATE, MISMATCH)
    world.on(INSTALLER, "true", MISMATCH)
    result = world.jump(wait=30)
    assert result["verdict"] == "other_key"
    assert "Host key" in result["detail"]
    assert not world.sent(CLEANUP)


def test_nothing_answering_until_the_wait_runs_out_cannot_be_told():
    world = World()
    old_system(world)
    world.on(OLD, STATE, REFUSED)
    result = world.jump(wait=30)
    assert result["verdict"] == "silent"
    assert "Connection refused" in result["detail"]
    assert not world.sent(CLEANUP)


def test_no_jump_is_fired_before_the_boot_id_is_read():
    world = World()
    old_system(world)
    world.on(OLD, BOOT_ID, REFUSED, REFUSED, ok("B1\n"))
    world.on(INSTALLER, "true", ok())
    world.jump()
    assert world.commands()[0] == (OLD, BOOT_ID)
    assert [c for c in world.commands() if c[1] == KEXEC][0] == world.commands()[3]


def test_a_boot_id_that_is_never_read_fires_nothing_and_cleans_up():
    world = World()
    old_system(world)
    world.on(OLD, BOOT_ID, REFUSED)
    result = world.jump(wait=20)
    assert result["verdict"] == "stayed"
    assert result["fires"] == 0
    assert result["changed"] is False
    assert not world.sent(KEXEC)
    assert world.sent(CLEANUP)


def test_a_second_jump_is_never_fired_without_a_fresh_answer_from_the_old_system():
    world = World()
    old_system(world)
    world.on(INSTALLER, "true", REFUSED, REFUSED, REFUSED, REFUSED, ok())
    world.jump(tries=3)
    commands = [c[1] for c in world.commands()]
    fires = [i for i, c in enumerate(commands) if c == KEXEC]
    assert len(fires) == 3
    for before, after in zip(fires, fires[1:]):
        assert commands[before:after].count(STATE) >= 2


def test_every_connection_names_its_known_hosts_file_first():
    world = World()
    old_system(world, ready="0")
    world.jump()
    assert world.calls
    for hosts, command, argv in world.calls:
        assert argv[0] == "ssh"
        assert argv[1:5] == ["-o", "ControlMaster=no", "-o", "ControlPath=none"]
        assert argv[5:9] == ["-o", f"UserKnownHostsFile={hosts}", "-o", "StrictHostKeyChecking=yes"]
        assert argv[-8:-1] == SSH[1:]
        assert hosts == (INSTALLER if command == "true" else OLD)


def test_no_call_shares_a_connection_whatever_the_operators_ssh_config_says():
    world = World()
    old_system(world, ready="0")
    world.jump()
    assert NOSHARE == ["-o", "ControlMaster=no", "-o", "ControlPath=none"]
    for _, _, argv in world.calls:
        assert argv[1:5] == NOSHARE


def test_every_call_carries_the_server_alive_options():
    world = World()
    old_system(world, ready="0")
    world.jump()
    assert {c[1] for c in world.calls} >= {BOOT_ID, KEXEC, "true", STATE, CLEANUP}
    for _, _, argv in world.calls:
        assert argv[9:13] == ALIVE


def test_a_fire_in_what_would_have_been_the_last_round_is_followed_by_another_round_and_ends_in_the_cleanup():
    world = World()
    old_system(world)
    result = world.jump(wait=10, poll=5, tries=2)
    assert result["verdict"] == "stayed"
    assert result["fires"] == 2
    assert world.sent(CLEANUP)


def test_an_old_system_answer_with_a_banner_line_before_the_boot_id_is_still_the_old_system():
    world = World()
    old_system(world, ready="0")
    world.on(OLD, BOOT_ID, ok("Welcome to the server\nB1\n"))
    world.on(OLD, STATE, ok("Welcome to the server\nB1\n0\n"))
    result = world.jump()
    assert result["verdict"] == "stayed"
    assert result["fires"] == 1


def test_an_old_system_answer_that_cannot_be_read_does_not_fire_and_is_not_another_key():
    world = World()
    old_system(world)
    world.on(OLD, STATE, ok("no boot id here"))
    result = world.jump(wait=30)
    assert result["verdict"] == "stayed"
    assert result["fires"] == 1
    assert len(world.sent(KEXEC)) == 1


def test_another_key_needs_both_files_to_mismatch_in_the_last_round():
    for old, installer in ((MISMATCH, REFUSED), (REFUSED, MISMATCH)):
        world = World()
        old_system(world)
        world.on(OLD, STATE, old)
        world.on(INSTALLER, "true", installer)
        assert world.jump(wait=30)["verdict"] == "silent"


def test_the_installer_refusing_the_login_until_the_wait_runs_out_is_reported_and_nothing_is_sent_to_it():
    world = World()
    old_system(world)
    world.on(INSTALLER, "true", DENIED)
    world.on(OLD, STATE, REFUSED)
    result = world.jump(wait=30)
    assert result["verdict"] == "jumped_refused"
    assert "Permission denied" in result["detail"]
    assert result["fires"] == 1
    assert not world.sent(CLEANUP)
    assert len(world.sent(KEXEC)) == 1


def test_a_jump_hosts_denial_is_not_the_installer_answering():
    world = World()
    old_system(world)
    world.on(INSTALLER, "true", BASTION_DENIED)
    world.on(OLD, STATE, REFUSED)
    result = world.jump(wait=30)
    assert result["verdict"] == "silent"


def test_a_denial_next_to_the_mismatch_text_is_not_the_installer_answering():
    world = World()
    old_system(world)
    world.on(OLD, STATE, REFUSED)
    world.on(
        INSTALLER, "true", (255, "", "root@192.0.2.10: Permission denied (publickey).\nHost key verification failed.")
    )
    assert world.jump(wait=30)["verdict"] == "silent"


def test_the_old_system_answering_again_clears_the_installers_denial_and_the_run_ends_in_the_cleanup():
    world = World()
    old_system(world, ready="0")
    world.on(INSTALLER, "true", DENIED, REFUSED)
    world.on(OLD, STATE, REFUSED, REFUSED, ok("B1\n0\n"))
    result = world.jump(wait=60)
    assert result["verdict"] == "stayed"
    assert world.sent(CLEANUP)
    assert len(world.sent(KEXEC)) == 1


def test_nothing_is_fired_or_cleaned_up_while_the_installer_is_thought_to_be_up():
    world = World()
    old_system(world, ready="1")
    world.on(INSTALLER, "true", DENIED)
    world.on(OLD, STATE, REFUSED)
    world.jump(wait=60)
    assert len(world.sent(KEXEC)) == 1
    assert not world.sent(CLEANUP)


def test_the_installer_refusing_the_login_for_a_few_rounds_and_then_letting_us_in_is_a_jump():
    world = World()
    old_system(world)
    world.on(INSTALLER, "true", DENIED, DENIED, ok())
    assert world.jump(wait=60)["verdict"] == "jumped"


def test_a_remote_command_that_fails_is_an_old_system_that_answered_and_is_neither_silence_nor_another_key():
    world = World()
    old_system(world)
    world.on(OLD, STATE, (1, "", "cat: /proc/sys/kernel/random/boot_id: No such file"))
    result = world.jump(wait=30)
    assert result["verdict"] == "stayed"
    assert result["fires"] == 1
    assert len(world.sent(KEXEC)) == 1


def test_an_old_system_that_answered_once_and_then_went_quiet_is_silent_and_says_when_it_last_answered():
    world = World()
    old_system(world)
    world.on(OLD, STATE, ok("B1\n1\n"), REFUSED)
    result = world.jump(wait=30)
    assert result["verdict"] == "silent"
    first = result["detail"].splitlines()[0]
    assert first.startswith("the old system last answered ")
    assert first.endswith(" seconds before the wait ran out")
    assert not world.sent(CLEANUP)


def test_an_old_system_that_answered_in_the_last_round_is_stayed():
    world = World()
    old_system(world, ready="1")
    result = world.jump(wait=30, tries=1)
    assert result["verdict"] == "stayed"


def test_another_keys_fingerprint_is_in_the_detail():
    world = World()
    old_system(world)
    world.on(OLD, STATE, MISMATCH)
    world.on(INSTALLER, "true", FINGERPRINT)
    result = world.jump(wait=30)
    assert result["verdict"] == "other_key"
    lines = result["detail"].splitlines()
    assert lines[0].startswith("The fingerprint for the")
    assert "SHA256:abcdefghijkl" in lines[1]
    assert "Host key verification failed" in lines[-1]
    assert len(lines) <= 3


def test_one_same_boot_answer_alone_neither_fires_again_nor_cleans_up_and_two_in_a_row_do():
    world = World()
    old_system(world, ready="1")
    world.on(INSTALLER, "true", REFUSED, ok())
    assert world.jump()["verdict"] == "jumped"
    assert len(world.sent(KEXEC)) == 1
    assert not world.sent(CLEANUP)
    world = World()
    old_system(world, ready="1")
    world.on(INSTALLER, "true", REFUSED, REFUSED, ok())
    assert world.jump()["fires"] == 2


def test_a_same_boot_answer_followed_by_a_failed_one_does_not_count_as_two_in_a_row():
    world = World()
    old_system(world, ready="0")
    world.on(OLD, STATE, ok("B1\n0\n"), REFUSED, ok("B1\n0\n"), REFUSED)
    world.on(INSTALLER, "true", REFUSED, REFUSED, REFUSED, ok())
    assert world.jump()["verdict"] == "jumped"
    assert not world.sent(CLEANUP)


def test_a_cleanup_that_fails_once_and_then_succeeds_is_stayed():
    world = World()
    old_system(world, ready="0")
    world.on(OLD, CLEANUP, (1, "", "busy"), ok())
    assert world.jump()["verdict"] == "stayed"
    assert len(world.sent(CLEANUP)) == 2


def test_the_boot_id_never_read_and_the_cleanup_never_through_is_stayed_uncleaned():
    world = World()
    old_system(world)
    world.on(OLD, BOOT_ID, REFUSED)
    world.on(OLD, CLEANUP, REFUSED)
    result = world.jump(wait=20)
    assert result["verdict"] == "stayed_uncleaned"
    assert result["fires"] == 0


def test_the_fires_own_error_text_is_kept_and_the_count_and_a_dropped_load_are_said():
    world = World()
    old_system(world, ready="0", kexec=(255, "", "kexec: the load was lost"))
    result = world.jump()
    assert result["verdict"] == "stayed"
    assert "the load was lost" in result["detail"]
    assert "fired once" in result["detail"]
    assert "the folder is gone" in result["detail"]


def test_the_detail_is_capped_to_three_lines_and_five_hundred_characters():
    world = World()
    text = "\n".join(f"line {i} " + "x" * 300 for i in range(10))
    old_system(world, ready="0", kexec=(1, "", text))
    detail = world.jump()["detail"]
    assert len(detail) <= 500
    assert len(detail.splitlines()) <= 3


GOOD = {
    "ssh": SSH,
    "old_known_hosts": OLD,
    "installer_known_hosts": INSTALLER,
    "wait": 60,
    "tries": 3,
    "poll": 5,
}


def test_valid_arguments_are_read_as_they_are_given():
    assert check_arguments(GOOD) == (SSH, OLD, INSTALLER, 60, 3, 5.0)
    assert check_arguments({k: v for k, v in GOOD.items() if k != "poll"})[5] == 5.0


@pytest.mark.parametrize(
    "change",
    [
        {"wat": 1},
        {"wait": 3, "poll": 5},
        {"tries": 0},
        {"ssh": "ssh host"},
        {"ssh": ["ssh"]},
        {"poll": 0},
        {"wait": "soon"},
    ],
)
def test_wrong_arguments_are_refused(change):
    with pytest.raises(ValueError):
        check_arguments({**GOOD, **change})


@pytest.mark.parametrize("missing", ["ssh", "old_known_hosts", "installer_known_hosts", "wait", "tries"])
def test_a_missing_argument_is_refused(missing):
    with pytest.raises(ValueError):
        check_arguments({k: v for k, v in GOOD.items() if k != missing})
