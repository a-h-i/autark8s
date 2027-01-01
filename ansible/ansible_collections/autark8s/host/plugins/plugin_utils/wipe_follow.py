# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Follows the wipe of a server's drives from the workstation, and judges how it ended."""

import json

READ = "cat /run/autark8s-wipe.json"
ARGUMENTS = ("ssh", "drives", "disks", "wait", "poll")
# Seconds between two reports of a drive's progress; a change of its state is reported at once.
REPORT_EVERY = 600


def check_arguments(args):
    """Returns (ssh, drives, disks, wait, poll) from the task's arguments, or raises ValueError."""
    if set(args) != set(ARGUMENTS):
        raise ValueError(f"the arguments are {', '.join(ARGUMENTS)}")
    ssh, drives, disks = args["ssh"], args["drives"], args["disks"]
    if not isinstance(ssh, list) or len(ssh) < 2:
        raise ValueError("ssh must be a list: the ssh command, its options and the host")
    if not isinstance(drives, list):
        raise ValueError("drives must be a list")
    if not isinstance(disks, list) or not disks or not all(_is_disk(disk) for disk in disks):
        raise ValueError("disks must be a list of at least one {id, ids, size}")
    return [str(a) for a in ssh], [str(d) for d in drives], disks, float(args["wait"]), float(args["poll"])


def _is_disk(disk):
    return (
        isinstance(disk, dict)
        and isinstance(disk.get("id"), str)
        and isinstance(disk.get("ids"), list)
        and isinstance(disk.get("size"), int)
    )


def read_status(text):
    """Returns the status in the text, or none when it isn't one."""
    try:
        status = json.loads(text)
        drives = [(drive["state"], drive["ids"]) for drive in status["drives"].values()]
    except (ValueError, TypeError, KeyError, AttributeError):
        return None
    complete = isinstance(status.get("ended"), bool) and isinstance(status.get("problems"), list)
    return status if complete and all(isinstance(s, str) and isinstance(i, list) for s, i in drives) else None


def drive_name(device, ids, declared):
    """Returns what a disk is called: its id in the host file, or else its first by-id name, or else its device."""
    # udev also names a disk after the LVM volume it holds.
    own = [did for did in ids if not did.startswith("lvm-pv-uuid-")]
    return next((did for did in declared if did in ids), min(own, default=device))


def unseen(disks, drives):
    """Returns the disks of the old system that are none of the installer's: one without a by-id name is known by its size."""
    left, nameless, missing = dict(drives), [], []
    for disk in disks:
        if not disk["ids"]:
            nameless.append(disk)
            continue
        found = next((device for device, drive in left.items() if set(disk["ids"]) & set(drive["ids"])), None)
        if found is None:
            missing.append(disk)
        else:
            del left[found]
    for disk in nameless:
        found = next((device for device, drive in left.items() if drive.get("size", 0) == disk["size"]), None)
        if found is None:
            missing.append(disk)
        else:
            del left[found]
    return missing


def judge(declared, disks, status):
    """Returns {erased, problems, unseen, absent}: the disks that were overwritten, everything that keeps the wipe from being
    one, the old system's disks the installer lacks, and the host file's drives that neither of them showed."""
    known = {did for disk in disks for did in disk["ids"]}
    if not status or not status["drives"]:
        problems = [*(status or {}).get("problems", []), "no disk is known to be erased"]
        return {"erased": [], "problems": problems, "unseen": [], "absent": [d for d in declared if d not in known]}
    erased, problems, seen = [], [str(p) for p in status["problems"]], set()
    for device, drive in status["drives"].items():
        name = drive_name(device, drive["ids"], declared)
        seen.update(drive["ids"])
        if drive["state"] == "overwritten":
            erased.append(name)
        elif drive["state"] == "failed":
            problems.append(f"{name} was not erased: {drive.get('error') or 'no reason given'}")
        else:
            problems.append(f"{name} is not known to be erased: {drive['state']}")
    missing = [disk["id"] for disk in unseen(disks, status["drives"])]
    problems += [
        f"{name} was not erased: the server showed it before the wipe, and the installer doesn't" for name in missing
    ]
    absent = [did for did in declared if did not in seen | known]
    return {"erased": erased, "problems": problems, "unseen": missing, "absent": absent}


def _progress(name, drive):
    done, size = drive.get("done"), drive.get("size")
    return f"{name} {drive['state']}" + (f", {100 * done // size}%" if drive["state"] == "overwriting" and size else "")


def follow(ssh, drives, disks, wait, poll, run, now, sleep, show):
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
            states = {device: drive["state"] for device, drive in latest["drives"].items()}
            if states and (states != shown or now() - shown_at >= REPORT_EVERY):
                shown, shown_at = states, now()
                named = [(drive_name(dev, drive["ids"], drives), drive) for dev, drive in latest["drives"].items()]
                show("; ".join(_progress(name, drive) for name, drive in named))
            if latest["ended"]:
                return judge(drives, disks, latest)
        if now() - changed >= wait:
            verdict = judge(drives, disks, status)
            stalled = f"the wipe did not end, and nothing changed for {round(now() - changed)} seconds"
            verdict["problems"].insert(0, stalled + (f"; the last error: {error}" if error else ""))
            return verdict
        sleep(poll)
