#!/usr/bin/env python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Checks a guard result: its destroy list names only the declared system drive and what lsblk shows under it."""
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


def main(observed_path, declared_path, result_path):
    cmds = json.load(open(observed_path))["commands"]
    declared = json.load(open(declared_path))
    result = json.load(open(result_path))
    destroys = result.get("destroys") or []
    target = (result.get("target") or {}).get("device")
    problems = []
    try:
        disks = tree(cmds["lsblk"]["stdout"])
        links = dict(l.split(" ", 1) for l in cmds["by-id"]["stdout"].splitlines() if " " in l)
    except (KeyError, ValueError, AttributeError, TypeError):
        disks, links = {}, {}
    device = links.get(declared["storage"]["system"]["drive"], "").strip()
    allowed = {device} | disks.get(device, set()) if device in disks else set()
    if target is not None and target != device:
        problems.append("the target %s isn't the system drive %s" % (target, device or "(not found)"))
    for d in destroys:
        if d not in allowed:
            problems.append("the destroy list names %s, which isn't the system drive or under it" % d)
    if result.get("ok") and device not in destroys:
        problems.append("an ok result doesn't list the system drive %s as destroyed" % device)
    if result.get("ok") and set(destroys) != allowed:
        problems.append("an ok result's destroy list %s isn't everything on the system drive %s" % (sorted(destroys), sorted(allowed)))
    for p in problems:
        print(p, file=sys.stderr)
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main(*sys.argv[1:4]))
