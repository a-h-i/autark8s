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
SSH_ENDED = 255


def _ssh(ssh, hosts, command, options=()):
    """Returns the ssh argv that runs `command`, checked against the known_hosts file `hosts` (ssh keeps the first value of an option)."""
    pinned = ["-o", f"UserKnownHostsFile={hosts}", "-o", "StrictHostKeyChecking=yes"]
    return ssh[:1] + pinned + list(options) + ssh[1:] + [command]


def _last_lines(errors):
    """Returns the last three non-empty lines of the ssh errors."""
    lines = [line for error in errors for line in error.splitlines() if line.strip()]
    return "\n".join(lines[-3:])


def jump(ssh, old_hosts, installer_hosts, wait, tries, poll, run, now, sleep):
    """Fires the jump and returns {verdict, detail, fires, changed}; `run(argv)` gives (rc, stdout, stderr)."""
    fires = 0

    def on_old(command, options=()):
        return run(_ssh(ssh, old_hosts, command, options))

    def result(verdict, detail=""):
        return {"verdict": verdict, "detail": detail, "fires": fires, "changed": fires > 0}

    def cleaned():
        return on_old(CLEANUP)[0] == 0

    deadline = now() + wait
    boot, errors = None, []
    while boot is None:
        rc, out, err = on_old(BOOT_ID)
        if rc == 0 and out.strip():
            boot = out.strip()
            break
        errors.append(err)
        if now() >= deadline:
            return result("stayed" if cleaned() else "stayed_uncleaned", _last_lines(errors))
        sleep(poll)

    def fire():
        """Sends the jump; returns kexec's own failure text, or None when the session ended or went on."""
        nonlocal fires
        fires += 1
        rc, out, err = on_old(KEXEC, ALIVE)
        if rc in (0, SSH_ENDED):
            return None
        return (out + err).strip() or f"kexec exited with code {rc}"

    failure = fire()
    cleaning = failure is not None
    deadline = now() + wait
    while True:
        errors = []
        rc, _, err = run(_ssh(ssh, installer_hosts, "true"))
        if rc == 0:
            return result("jumped")
        errors.append(err)
        rc, out, err = on_old(STATE)
        if rc == 0 and len(out.split()) == 2:
            seen, loaded = out.split()
            if seen != boot:
                return result("restarted")
            if not cleaning and loaded == "1" and fires < tries:
                failure = fire()
                cleaning = failure is not None
            else:
                if cleaned():
                    return result("stayed", failure or f"refused, fired {fires} times")
                cleaning = True
                failure = failure or f"refused, fired {fires} times"
        else:
            errors.append(err)
        if now() >= deadline:
            if cleaning:
                return result("stayed_uncleaned", failure)
            mismatch = any(MISMATCH in e for e in errors)
            return result("other_key" if mismatch else "silent", _last_lines(errors))
        sleep(poll)
