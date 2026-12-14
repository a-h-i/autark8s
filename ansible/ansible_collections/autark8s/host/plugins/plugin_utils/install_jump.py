# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Fires the install's jump and tells from which system answers afterwards whether it happened."""

BOOT_ID = "cat /proc/sys/kernel/random/boot_id"
STATE = "cat /proc/sys/kernel/random/boot_id /sys/kernel/kexec_loaded"
KEXEC = "kexec -e"
CLEANUP = "kexec -u; rm -rf /run/autark8s-install"
ALIVE = ["-o", "ServerAliveInterval=2", "-o", "ServerAliveCountMax=3"]
MISMATCH = "Host key verification failed"
DENIED = "Permission denied"
SSH_ENDED = 255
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
    """Returns the ssh argv that runs `command`, checked against the known_hosts file `hosts` (ssh keeps the first value of an option)."""
    pinned = ["-o", f"UserKnownHostsFile={hosts}", "-o", "StrictHostKeyChecking=yes"]
    return ssh[:1] + pinned + ALIVE + ssh[1:] + [command]


def _lines(text):
    return [line.strip() for line in text.splitlines() if line.strip()]


def _cap(lines):
    """Returns the last three lines, at most 500 characters."""
    return "\n".join(lines[-DETAIL_LINES:])[-DETAIL_CHARS:]


def _token(line):
    return line if line and len(line.split()) == 1 else None


def _boot_id(out):
    """Returns the boot ID: the last line of the output, since a shell may print a banner first."""
    lines = _lines(out)
    return _token(lines[-1]) if lines else None


def _state(out):
    """Returns (boot ID, loaded) from the last two lines of the output, or None."""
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
        self.loaded = None
        self.cleaning = False
        self.answered = False
        self.installer_up = False
        self.refusal = ""
        self.same, self.streak = None, 0
        self.deadline = 0
        self.fired_now = False

    def old(self, command):
        return self.run_ssh(_ssh(self.ssh, self.old_hosts, command))

    def result(self, verdict, detail=""):
        return {"verdict": verdict, "detail": detail, "fires": self.fires, "changed": self.fires > 0}

    def cleaned(self):
        return self.old(CLEANUP)[0] == 0

    def stayed(self):
        """Cleans up once and returns the verdict of a server that did not jump."""
        return self.result("stayed" if self.cleaned() else "stayed_uncleaned", self.stayed_detail())

    def stayed_detail(self):
        if self.failure:
            return self.failure
        times = "once" if self.fires == 1 else f"{self.fires} times"
        said = "the jump was refused, " if self.fire_rc == SSH_ENDED else ""
        summary = f"kexec -e was fired {times}; {said}the old system kept answering"
        if self.loaded == "0":
            summary += ", the installer is no longer loaded"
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
        self.same, self.streak, self.answered = None, 0, False
        if rc not in (0, SSH_ENDED):
            self.cleaning = True
            self.failure = _cap(_lines(out + "\n" + err)) or f"kexec exited with code {rc}"

    def judge_old(self):
        """Reads the old system once; returns a verdict, or None. May fire again or clean up."""
        rc, out, err = self.old(STATE)
        if rc != 0:
            self.same, self.streak = None, 0
            return None, err
        self.answered = True
        state = _state(out)
        if state is None:
            self.same, self.streak = None, 0
            return None, ""
        boot, loaded = state
        if boot != self.boot:
            return self.result("restarted"), ""
        self.loaded = loaded
        self.streak = self.streak + 1 if self.same == loaded else 1
        self.same = loaded
        if self.streak >= SAME_ANSWERS:
            if loaded == "1" and self.fires < self.tries:
                self.fire()
                return None, ""
            self.cleaning = True
        return None, ""

    def timeout(self, installer_err, old_err):
        if self.installer_up:
            return self.result("jumped_refused", _cap(_lines(self.refusal)))
        if self.cleaning or self.answered:
            return self.stayed()
        if MISMATCH in installer_err and old_err is not None and MISMATCH in old_err:
            return self.result("other_key", _cap(_lines(installer_err + "\n" + old_err)))
        return self.result("silent", _cap(_lines(installer_err + "\n" + (old_err or ""))))

    def go(self):
        verdict = self.read_boot_id()
        if verdict:
            return verdict
        self.fire()
        while True:
            self.fired_now = False
            rc, _, installer_err = self.run_ssh(_ssh(self.ssh, self.installer_hosts, "true"))
            if rc == 0:
                return self.result("jumped")
            if DENIED in installer_err and MISMATCH not in installer_err:
                self.installer_up, self.refusal = True, installer_err
            old_err = None
            if self.installer_up:
                pass
            elif self.cleaning:
                if self.cleaned():
                    return self.result("stayed", self.stayed_detail())
            else:
                verdict, old_err = self.judge_old()
                if verdict:
                    return verdict
                if self.cleaning and self.cleaned():
                    return self.result("stayed", self.stayed_detail())
            if not self.fired_now and self.now() >= self.deadline:
                return self.timeout(installer_err, old_err)
            self.sleep(self.poll)


def jump(ssh, old_hosts, installer_hosts, wait, tries, poll, run, now, sleep):
    """Fires the jump and returns {verdict, detail, fires, changed}; `run(argv)` gives (rc, stdout, stderr)."""
    return _Jump(ssh, old_hosts, installer_hosts, wait, tries, poll, run, now, sleep).go()
