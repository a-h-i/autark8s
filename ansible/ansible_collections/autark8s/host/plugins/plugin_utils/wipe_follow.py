# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Follows the wipe of a server's drives from the workstation, and judges how it ended."""

import json

READ = "cat /run/autark8s-wipe.json"
ARGUMENTS = ("ssh", "drives", "wait", "poll")
ERASED = ("discarded", "overwritten")
# Seconds between two reports of a drive's progress; a change of its state is reported at once.
REPORT_EVERY = 600


def check_arguments(args):
    """Returns (ssh, drives, wait, poll) from the task's arguments, or raises ValueError."""
    if set(args) != set(ARGUMENTS):
        raise ValueError(f"the arguments are {', '.join(ARGUMENTS)}")
    ssh, drives = args["ssh"], args["drives"]
    if not isinstance(ssh, list) or len(ssh) < 2:
        raise ValueError("ssh must be a list: the ssh command, its options and the host")
    if not isinstance(drives, list) or not drives:
        raise ValueError("drives must be a list of at least one drive")
    return [str(a) for a in ssh], [str(d) for d in drives], float(args["wait"]), float(args["poll"])


def read_status(text):
    """Returns the status in the text, or none when it isn't one."""
    try:
        status = json.loads(text)
        states = {did: drive["state"] for did, drive in status["drives"].items()}
    except (ValueError, TypeError, KeyError, AttributeError):
        return None
    lists = all(isinstance(status.get(name), list) for name in ("problems", "keys"))
    complete = lists and isinstance(status.get("ended"), bool)
    return status if complete and all(isinstance(s, str) for s in states.values()) else None


def judge(drives, status):
    """Returns {erased, keys, problems}: how each drive was erased, the LUKS volumes whose key was, and what went wrong."""
    held = status["drives"] if status else {}
    problems = [str(p) for p in status["problems"]] if status else []
    erased = {}
    for did in drives:
        drive = held.get(did) or {"state": "not reported"}
        if drive["state"] in ERASED:
            erased[did] = drive["state"]
        elif drive["state"] == "failed":
            problems.append(f"{did} was not erased: {drive.get('error') or 'no reason given'}")
        else:
            problems.append(f"{did} is not known to be erased: {drive['state']}")
    return {"erased": erased, "keys": status["keys"] if status else [], "problems": problems}


def _progress(did, drive):
    done, size = drive.get("done"), drive.get("size")
    return f"{did} {drive['state']}" + (f", {100 * done // size}%" if done and size else "")


def follow(ssh, drives, wait, poll, run, now, sleep, show):
    """Reads the status until the wipe ends, or nothing changed for `wait` seconds; returns the judgement."""
    status, error = None, ""
    changed = shown_at = now()
    shown = None
    while True:
        rc, out, err = run(ssh + [READ])
        latest = read_status(out) if rc == 0 else None
        if latest is None:
            error = err.strip()
        elif latest != status:
            status, changed = latest, now()
        if latest:
            states = {did: drive["state"] for did, drive in latest["drives"].items()}
            if states != shown or now() - shown_at >= REPORT_EVERY:
                shown, shown_at = states, now()
                show("; ".join(_progress(did, drive) for did, drive in latest["drives"].items()))
            if latest["ended"]:
                return judge(drives, latest)
        if now() - changed >= wait:
            verdict = judge(drives, status)
            stalled = f"the wipe did not end, and nothing changed for {round(now() - changed)} seconds"
            verdict["problems"].insert(0, stalled + (f"; the last error: {error}" if error else ""))
            return verdict
        sleep(poll)
