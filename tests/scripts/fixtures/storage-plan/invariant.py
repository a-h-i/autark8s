# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Checks a plan against the protected set, computed from the raw observation alone; prints each breach, exits 1 on any."""
import json
import re
import sys

BIOS_BOOT = "21686148-6449-6e6f-744e-656564454649"
ESP = "c12a7328-f81f-11d2-ba4b-00a0c93ec93b"


def report(cmds, key):
    return json.loads(cmds[key]["stdout"])["report"][0].popitem()[1]


def main(obs_path, plan_path):
    cmds = json.load(open(obs_path))["commands"]
    plan = json.load(open(plan_path))
    if not plan.get("actions"):
        return 0
    nodes, parents = {}, {}

    def walk(n, parent):
        nodes[n["name"]] = n
        parents.setdefault(n["name"], set())
        if parent:
            parents[n["name"]].add(parent)
        for c in n.get("children") or []:
            walk(c, n["name"])

    for n in json.loads(cmds["lsblk"]["stdout"])["blockdevices"]:
        walk(n, None)

    def up(name):
        seen, todo = {name}, [name]
        while todo:
            for p in parents.get(todo.pop(), ()):
                if p not in seen:
                    seen.add(p)
                    todo.append(p)
        return seen

    def flat(fs):
        for f in fs:
            yield f
            yield from flat(f.get("children") or [])

    mounts = {f["target"]: re.sub(r"\[.*\]$", "", f["source"])
              for f in flat(json.loads(cmds["findmnt"]["stdout"])["filesystems"])}
    if "/" not in mounts:
        return 0
    root = mounts["/"]
    chain = up(root)
    disk = [n for n in chain if nodes[n]["type"] == "disk"][0]
    root_lv = [lv for lv in report(cmds, "lvs") if root in (lv.get("lv_dm_path"), lv.get("lv_path"))]
    vg_uuid = root_lv[0]["vg_uuid"] if root_lv else None
    vg_name = root_lv[0]["vg_name"] if root_lv else None
    names = set(chain) - {disk}
    if "/boot" in mounts:
        names |= up(mounts["/boot"]) - {disk}
    for pv in report(cmds, "pvs-all"):
        if vg_uuid and pv.get("vg_uuid") == vg_uuid:
            names |= up(pv["pv_name"]) - {disk}
    partuuids = {(nodes[n].get("partuuid") or "").lower() for n in names if n in nodes} - {""}
    sys_ids = [k.split(":", 1)[1] for k, c in cmds.items()
               if k.startswith("resolve:") and (c.get("stdout") or "").strip() == disk]
    for sid in sys_ids:
        for p in json.loads(cmds["sfdisk:" + sid]["stdout"])["partitiontable"].get("partitions", []):
            if (p.get("type") or "").lower() in (BIOS_BOOT, ESP):
                partuuids.add(p["uuid"].lower())
    names |= {n for n in nodes if (nodes[n].get("partuuid") or "").lower() in partuuids}
    numbers = {nodes[n].get("partn") for n in nodes if (nodes[n].get("partuuid") or "").lower() in partuuids
               and disk in up(n)}
    forbidden = {s.lower() for s in names | partuuids | {disk} | {vg_uuid, vg_name} - {None}}
    forbidden |= {s.lower() for sid in sys_ids for s in (sid, "/dev/disk/by-id/" + sid)}

    def strings(v):
        if isinstance(v, str):
            yield v
        elif isinstance(v, dict):
            for x in v.values():
                yield from strings(x)
        elif isinstance(v, list):
            for x in v:
                yield from strings(x)

    kids = {}
    for n, ps in parents.items():
        for p in ps:
            kids.setdefault(p, set()).add(n)

    def down(name):
        seen, todo = {name}, [name]
        while todo:
            for c in kids.get(todo.pop(), ()):
                if c not in seen:
                    seen.add(c)
                    todo.append(c)
        return seen

    def resolve(s):
        m = re.match(r"/dev/disk/by-(id|partuuid|uuid)/(.+)$", s)
        if not m:
            return s
        if m.group(1) == "id":
            c = cmds.get("resolve:" + m.group(2), {})
            return (c.get("stdout") or "").strip() or s
        key = "partuuid" if m.group(1) == "partuuid" else "uuid"
        found = [n for n in nodes if (nodes[n].get(key) or "").lower() == m.group(2).lower()]
        return found[0] if len(found) == 1 else s

    protected = {n.lower() for n in names}
    bad = []
    for a in plan.get("actions", []):
        rest = {k: v for k, v in a.items() if k not in ("drive", "drive_dev")}
        if a.get("mapper"):
            rest["_mapper"] = "/dev/mapper/" + a["mapper"]
        hits = sorted({s for s in strings(rest) if s.lower() in forbidden})
        hits += sorted({s for s in strings(rest) if s not in hits and resolve(s) in nodes
                        and {n.lower() for n in down(resolve(s))} & (protected | {disk.lower()})})
        if hits:
            bad.append("%s %s names %s" % (a["action"], a.get("target"), ", ".join(hits)))
        on_sys = a.get("drive") in sys_ids or a.get("drive_dev") == disk
        if on_sys and (a.get("new_table") or a["action"] == "wipe_drive"):
            bad.append("%s %s re-creates or wipes the system drive's table" % (a["action"], a.get("target")))
        if on_sys and a.get("number") in numbers:
            bad.append("%s %s names the protected partition %s of the system drive" % (a["action"], a.get("target"), a["number"]))
    for b in bad:
        print("the plan breaks the protected set: " + b)
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1], sys.argv[2]))
