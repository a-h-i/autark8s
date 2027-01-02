# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Fires the install's jump and tells from which system answers afterwards whether it happened."""

import re

from ansible_collections.autark8s.host.plugins.plugin_utils.ssh import SSH_ENDED

BOOT_ID = "cat /proc/sys/kernel/random/boot_id"
STATE = "cat /proc/sys/kernel/random/boot_id; test -e /run/autark8s-install/jump && echo 1 || echo 0"
KEXEC = "cd /run/autark8s-install && sh ./jump || exit 1"
CLEANUP = "rm -rf /run/autark8s-install; test ! -e /run/autark8s-install || exit 1"
NOSHARE = ["-o", "ControlMaster=no", "-o", "ControlPath=none"]
ALIVE = ["-o", "ServerAliveInterval=2", "-o", "ServerAliveCountMax=3"]
MISMATCH = "Host key verification failed"
DENIED = "Permission denied"
FINGERPRINT = "The fingerprint for the"
SAME_ANSWERS = 2
DETAIL_LINES = 3
DETAIL_CHARS = 500
ARGUMENTS = ("ssh", "old_known_hosts", "installer_known_hosts", "wait", "tries", "poll")
REQUIRED = ARGUMENTS[:5]


def check_arguments(args):
    """Returns (ssh, old_known_hosts, installer_known_hosts, wait, tries, poll) from the task's arguments, or raises ValueError."""
    unknown = sorted(set(args) - set(ARGUMENTS))
    if unknown:
        raise ValueError(f"unknown arguments: {', '.join(unknown)}")
    missing = [name for name in REQUIRED if name not in args]
    if missing:
        raise ValueError(f"missing arguments: {', '.join(missing)}")
    ssh = args["ssh"]
    if not isinstance(ssh, list) or len(ssh) < 2:
        raise ValueError("ssh must be a list: the ssh command, its options and the host")
    try:
        wait, tries, poll = int(args["wait"]), int(args["tries"]), float(args.get("poll", 5))
    except (TypeError, ValueError) as error:
        raise ValueError(f"wait and tries must be whole numbers and poll a number: {error}") from error
    if tries < 1 or poll <= 0 or wait < poll:
        raise ValueError("tries must be 1 or more, poll above 0, and wait at least poll")
    return [str(a) for a in ssh], str(args["old_known_hosts"]), str(args["installer_known_hosts"]), wait, tries, poll


def _ssh(ssh, hosts, command):
    """Returns the ssh argv that runs `command` on its own connection, checked against the known_hosts file `hosts` (ssh keeps the first value of an option)."""
    pinned = ["-o", f"UserKnownHostsFile={hosts}", "-o", "StrictHostKeyChecking=yes"]
    return ssh[:1] + NOSHARE + pinned + ALIVE + ssh[1:] + [command]


def _lines(text):
    return [line.strip() for line in text.splitlines() if line.strip()]


def _cap(lines, first=None):
    """Returns the last three lines, at most 500 characters; with `first`, that line stays on top of the last two."""
    if first is None:
        return "\n".join(lines[-DETAIL_LINES:])[-DETAIL_CHARS:]
    body = "\n".join(lines[-(DETAIL_LINES - 1) :])[-(DETAIL_CHARS - len(first) - 1) :]
    return first + "\n" + body if body else first


def _key_lines(lines):
    """Returns the lines that say which key answered: the fingerprint ssh printed and the last line."""
    for i, line in enumerate(lines):
        if line.startswith(FINGERPRINT):
            picked = lines[i : i + 2]
            return picked + [lines[-1]] if lines[-1] not in picked else picked
    return lines


def _token(line):
    return line if line and len(line.split()) == 1 else None


def _boot_id(out):
    """Returns the boot ID: the last line of the output, since a shell may print a banner first."""
    lines = _lines(out)
    return _token(lines[-1]) if lines else None


def _state(out):
    """Returns (boot ID, ready) from the last two lines of the output, or None."""
    lines = _lines(out)
    if len(lines) < 2 or lines[-1] not in ("0", "1"):
        return None
    boot = _token(lines[-2])
    return (boot, lines[-1]) if boot else None


class _Jump:
    def __init__(self, ssh, old_hosts, installer_hosts, wait, tries, poll, run, now, sleep):
        self.ssh, self.old_hosts, self.installer_hosts = ssh, old_hosts, installer_hosts
        self.wait, self.tries, self.poll = wait, tries, poll
        self.run_ssh, self.now, self.sleep = run, now, sleep
        self.boot = None
        self.fires = 0
        self.fire_rc, self.fire_err = None, ""
        self.failure = ""
        self.ready = None
        self.cleaning = False
        self.answered = False
        self.answered_round = False
        self.last_answer = None
        self.cleanup_err = ""
        self.installer_up = False
        self.refusal = ""
        self.same, self.streak = None, 0
        self.deadline = 0
        self.fired_now = False

    def old(self, command):
        return self.run_ssh(_ssh(self.ssh, self.old_hosts, command))

    def result(self, verdict, detail=""):
        return {"verdict": verdict, "detail": detail, "fires": self.fires, "changed": self.fires > 0}

    def target(self):
        return self.ssh[-1]

    def denied(self, err):
        """Returns whether ssh's error is the target's own login refusal: a jump host's refusal and a key mismatch are not."""
        pattern = rf"@{re.escape(self.target())}: Permission denied \("
        return bool(re.search(pattern, err)) and MISMATCH not in err

    def answer_seen(self):
        self.answered = self.answered_round = True
        self.last_answer = self.now()

    def cleaned(self):
        rc, _, err = self.old(CLEANUP)
        self.cleanup_err = err
        if rc != SSH_ENDED:
            self.answer_seen()
        return rc == 0

    def stayed(self):
        """Cleans up once and returns the verdict of a server that did not jump."""
        return self.result("stayed" if self.cleaned() else "stayed_uncleaned", self.stayed_detail())

    def stayed_detail(self):
        if self.failure:
            return self.failure
        times = "once" if self.fires == 1 else f"{self.fires} times"
        said = "each time the connection ended and " if self.fire_rc == SSH_ENDED else ""
        summary = f"the jump was fired {times}; {said}the old system kept answering"
        if self.ready == "0":
            summary += ", the folder is gone"
        return _cap(_lines(self.fire_err) + [summary])

    def read_boot_id(self):
        """Reads the old system's boot ID; returns a verdict when the wait ran out first."""
        deadline = self.now() + self.wait
        errors = []
        while True:
            rc, out, err = self.old(BOOT_ID)
            if rc == 0:
                self.boot = _boot_id(out)
                if self.boot:
                    return None
            else:
                errors.append(err)
            if self.now() >= deadline:
                verdict = "stayed" if self.cleaned() else "stayed_uncleaned"
                return self.result(
                    verdict, _cap(_lines("\n".join(errors))) or "the old system's boot ID could not be read"
                )
            self.sleep(self.poll)

    def fire(self):
        self.fires += 1
        self.fired_now = True
        rc, out, err = self.old(KEXEC)
        self.fire_rc, self.fire_err = rc, err.strip()
        self.deadline = self.now() + self.wait
        self.same, self.streak, self.answered, self.last_answer = None, 0, False, None
        if rc not in (0, SSH_ENDED):
            self.cleaning = True
            self.failure = _cap(_lines(out + "\n" + err)) or f"kexec exited with code {rc}"

    def judge_old(self):
        """Reads the old system once; returns a verdict, or None. May fire again or clean up."""
        rc, out, err = self.old(STATE)
        if rc == SSH_ENDED:
            self.same, self.streak = None, 0
            return None, err
        self.answer_seen()
        self.installer_up, self.refusal = False, ""
        if rc != 0 or self.cleaning:
            self.same, self.streak = None, 0
            return None, ""
        state = _state(out)
        if state is None:
            self.same, self.streak = None, 0
            return None, ""
        boot, ready = state
        if boot != self.boot:
            return self.result("restarted"), ""
        self.ready = ready
        self.streak = self.streak + 1 if self.same == ready else 1
        self.same = ready
        if self.streak >= SAME_ANSWERS:
            if ready == "1" and self.fires < self.tries:
                self.fire()
                return None, ""
            self.cleaning = True
        return None, ""

    def timeout(self, installer_err, old_err):
        if self.installer_up:
            return self.result("jumped_refused", _cap(_lines(self.refusal)))
        if self.answered_round:
            return self.stayed()
        text = _lines(installer_err + "\n" + (old_err or ""))
        if MISMATCH in installer_err and old_err is not None and MISMATCH in old_err:
            verdict, lines = "other_key", _key_lines(text)
        else:
            verdict, lines = "silent", text
        first = None
        if self.last_answer is not None:
            late = max(0, round(self.now() - self.last_answer))
            first = f"the old system last answered {late} seconds before the wait ran out"
        return self.result(verdict, _cap(lines, first))

    def go(self):
        verdict = self.read_boot_id()
        if verdict:
            return verdict
        self.fire()
        while True:
            self.fired_now = False
            self.answered_round = False
            rc, _, installer_err = self.run_ssh(_ssh(self.ssh, self.installer_hosts, "true"))
            if rc == 0:
                return self.result("jumped")
            if self.denied(installer_err):
                self.installer_up, self.refusal = True, installer_err
            old_err = None
            if self.cleaning and not self.installer_up:
                if self.cleaned():
                    return self.result("stayed", self.stayed_detail())
                old_err = self.cleanup_err
            else:
                verdict, old_err = self.judge_old()
                if verdict:
                    return verdict
                if self.cleaning and not self.installer_up:
                    if self.cleaned():
                        return self.result("stayed", self.stayed_detail())
                    old_err = self.cleanup_err
            if not self.fired_now and self.now() >= self.deadline:
                return self.timeout(installer_err, old_err)
            self.sleep(self.poll)


def jump(ssh, old_hosts, installer_hosts, wait, tries, poll, run, now, sleep):
    """Fires the jump and returns {verdict, detail, fires, changed}; `run(argv)` gives (rc, stdout, stderr)."""
    return _Jump(ssh, old_hosts, installer_hosts, wait, tries, poll, run, now, sleep).go()
