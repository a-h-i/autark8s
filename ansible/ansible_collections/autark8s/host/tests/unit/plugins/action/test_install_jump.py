# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the install jump: the verdict reached from which system answers, with ssh and the clock given as functions."""

from collections import defaultdict

from ansible_collections.autark8s.host.plugins.module_utils.install_jump import (
    BOOT_ID,
    CLEANUP,
    KEXEC,
    STATE,
    jump,
)

SSH = ["ssh", "-o", "BatchMode=yes", "-p", "22", "-l", "root", "192.0.2.10"]
OLD, INSTALLER = "/run/old_known_hosts", "/run/installer_known_hosts"
REFUSED = (255, "", "ssh: connect to host 192.0.2.10 port 22: Connection refused")
MISMATCH = (255, "", "Offending key for 192.0.2.10\nHost key verification failed.")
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


def old_system(world, boot="B1", loaded="1", kexec=GONE):
    """The old system answers with boot ID `boot` and the installer `loaded`; `kexec -e` ends as `kexec`."""
    world.on(OLD, BOOT_ID, ok(boot + "\n"))
    world.on(OLD, STATE, ok(f"{boot}\n{loaded}\n"))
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


def test_a_refused_jump_is_fired_again_after_the_old_system_shows_the_same_boot_and_a_loaded_installer():
    world = World()
    old_system(world)
    world.on(INSTALLER, "true", REFUSED, REFUSED, ok())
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
    assert "refused" in result["detail"]


def test_kexecs_own_failure_is_cleaned_up_and_its_error_kept():
    world = World()
    old_system(world, loaded="0", kexec=(1, "", "kexec: Nothing has been loaded"))
    result = world.jump()
    assert result["verdict"] == "stayed"
    assert result["fires"] == 1
    assert "Nothing has been loaded" in result["detail"]
    assert world.sent(CLEANUP)


def test_a_cleanup_that_never_gets_through_says_so():
    world = World()
    old_system(world, loaded="0")
    world.on(OLD, CLEANUP, (1, "", "Read-only file system"))
    result = world.jump(wait=30, poll=5)
    assert result["verdict"] == "stayed_uncleaned"
    assert len(world.sent(CLEANUP)) > 1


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
    world.on(INSTALLER, "true", REFUSED, REFUSED, ok())
    world.jump(tries=3)
    commands = [c[1] for c in world.commands()]
    fires = [i for i, c in enumerate(commands) if c == KEXEC]
    assert len(fires) == 3
    for before, after in zip(fires, fires[1:]):
        assert STATE in commands[before:after]


def test_every_connection_names_its_known_hosts_file_first():
    world = World()
    old_system(world, loaded="0")
    world.jump()
    assert world.calls
    for hosts, command, argv in world.calls:
        assert argv[0] == "ssh"
        assert argv[1:5] == ["-o", f"UserKnownHostsFile={hosts}", "-o", "StrictHostKeyChecking=yes"]
        assert argv[-8:-1] == SSH[1:]
        assert hosts == (INSTALLER if command == "true" else OLD)
    fired = world.sent(KEXEC)[0][2]
    assert fired[5:9] == ["-o", "ServerAliveInterval=2", "-o", "ServerAliveCountMax=3"]
