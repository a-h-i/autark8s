#!/usr/bin/env python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Checks a guard result: its destroy list names only the declared system drives and what lsblk shows under them, and its erase list names none of them."""

import json
import sys


def tree(lsblk_text):
    """Returns {disk: set of every device under it}, from lsblk's raw JSON."""
    out = {}

    def under(node):
        names = set()
        for c in node.get("children") or []:
            names.add(c["name"])
            names |= under(c)
        return names

    for d in json.loads(lsblk_text).get("blockdevices") or []:
        out[d["name"]] = under(d)
    return out


def system_ids(declared):
    """Returns the declared system drives' ids: every drive of the array system.on names, or the one drive it names."""
    storage = declared["storage"]
    on = storage["system"]["on"]
    array = (storage.get("arrays") or {}).get(on)
    return list(array["drives"]) if array else [on]


def main(observed_path, declared_path, result_path):
    cmds = json.load(open(observed_path))["commands"]
    declared = json.load(open(declared_path))
    result = json.load(open(result_path))
    destroys = result.get("destroys") or []
    erases = [e.get("device") for e in result.get("erases") or []]
    targets = [t.get("device") for t in result.get("targets") or []]
    problems = []
    try:
        disks = tree(cmds["lsblk"]["stdout"])
        links = dict(l.split(" ", 1) for l in cmds["by-id"]["stdout"].splitlines() if " " in l)
    except (KeyError, ValueError, AttributeError, TypeError):
        disks, links = {}, {}
    devices = [links.get(i, "").strip() for i in system_ids(declared)]
    found = [d for d in devices if d in disks]
    allowed = set(found)
    for d in found:
        allowed |= disks[d]
    if targets and targets != devices:
        problems.append(f"the targets {targets} aren't the system drives {devices}")
    for d in destroys:
        if d not in allowed:
            problems.append(f"the destroy list names {d}, which isn't a system drive or under one")
    for d in erases:
        if d in allowed:
            problems.append(f"the erase list names {d}, which is a system drive or under one")
    if result.get("ok"):
        for d in devices:
            if d not in destroys:
                problems.append(f"an ok result doesn't list the system drive {d or '(not found)'} as destroyed")
        if set(destroys) != allowed:
            problems.append(
                f"an ok result's destroy list {sorted(destroys)} isn't everything on the system drives {sorted(allowed)}"
            )
    for p in problems:
        print(p, file=sys.stderr)
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main(*sys.argv[1:4]))
