# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Checks a plan against the protected set, computed from the raw observation alone; prints each breach, exits 1 on any.

The protected set: the chain under /, /boot, every BIOS boot and EFI partition on every disk under / and what sits on
them, every PV of the root's volume group, and for each md array among them, the partitions its superblock names. The
disks under / are one system drive, or every drive of a mirrored system; no action may name one, re-create its table
or name one of its protected partitions by number."""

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
    # A partition's number is its kernel name's, and its UUID the one its drive's table gives that number.
    for k, c in cmds.items():
        disk = (
            (cmds.get("resolve:" + k.split(":", 1)[1], {}).get("stdout") or "").strip()
            if k.startswith("sfdisk:")
            else ""
        )
        if not disk or c.get("rc", 0) != 0:
            continue
        by_n = {
            int(re.search(r"(\d+)$", p["node"]).group(1)): p["uuid"]
            for p in json.loads(c["stdout"])["partitiontable"].get("partitions", [])
        }
        for n in [n for n in nodes if nodes[n]["type"] == "part" and disk in parents[n]]:
            nodes[n]["partn"] = int(re.search(r"(\d+)$", n).group(1))
            nodes[n]["partuuid"] = (by_n.get(nodes[n]["partn"]) or "").lower()
    # A device's UUIDs are those of the signatures wipefs reads on it.
    for n in nodes:
        c = cmds.get("wipefs:" + n.rsplit("/", 1)[-1], {})
        if c.get("rc", 0) == 0 and (c.get("stdout") or "").strip():
            nodes[n]["uuids"] = {(x.get("uuid") or "").lower() for x in json.loads(c["stdout"])["signatures"]} - {""}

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

    def resolve(s):
        m = re.match(r"/dev/disk/by-(id|partuuid|uuid)/(.+)$", s)
        if not m:
            return s
        if m.group(1) == "id":
            c = cmds.get("resolve:" + m.group(2), {})
            return (c.get("stdout") or "").strip() or s
        want = m.group(2).lower()
        if m.group(1) == "partuuid":
            found = [n for n in nodes if nodes[n].get("partuuid") == want]
        else:
            found = [n for n in nodes if want in nodes[n].get("uuids", ())]
        return found[0] if len(found) == 1 else s

    mounts = {
        f["target"]: re.sub(r"\[.*\]$", "", f["source"])
        for f in flat(json.loads(cmds["findmnt"]["stdout"])["filesystems"])
    }
    if "/" not in mounts:
        return 0
    root = mounts["/"]
    chain = up(root)
    disks = {n for n in chain if nodes[n]["type"] == "disk"}
    root_lv = [lv for lv in report(cmds, "lvs") if root in (lv.get("lv_dm_path"), lv.get("lv_path"))]
    vg_uuid = root_lv[0]["vg_uuid"] if root_lv else None
    vg_name = root_lv[0]["vg_name"] if root_lv else None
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

    names = set(chain) - disks
    if "/boot" in mounts:
        names |= up(mounts["/boot"]) - disks
    for pv in report(cmds, "pvs-all"):
        if vg_uuid and pv.get("vg_uuid") == vg_uuid:
            names |= up(pv["pv_name"]) - disks
    sys_ids = [
        k.split(":", 1)[1]
        for k, c in cmds.items()
        if k.startswith("resolve:") and (c.get("stdout") or "").strip() in disks
    ]
    boot_parts = set()
    for sid in sys_ids:
        for p in json.loads(cmds["sfdisk:" + sid]["stdout"])["partitiontable"].get("partitions", []):
            if (p.get("type") or "").lower() in (BIOS_BOOT, ESP):
                boot_parts.add(p["uuid"].lower())
    for n in [n for n in nodes if (nodes[n].get("partuuid") or "").lower() in boot_parts]:
        names |= down(n)
    md_uuids = set()
    for n in [n for n in names if n in nodes and nodes[n]["type"].startswith("raid")]:
        detail = cmds.get("mdadm-detail:" + n.rsplit("/", 1)[-1], {}).get("stdout") or ""
        md_uuids |= {m.group(1).lower() for m in re.finditer(r"(?m)^MD_UUID=(\S+)$", detail)}
    for block in re.split(r"(?m)^(?=ARRAY)", cmds["mdadm-examine"].get("stdout") or ""):
        u = re.search(r"UUID=(\S+)", block)
        d = re.search(r"devices=(\S+)", block)
        if u and d and u.group(1).lower() in md_uuids:
            names |= {resolve(x) for x in d.group(1).split(",") if resolve(x) in nodes}
    partuuids = {(nodes[n].get("partuuid") or "").lower() for n in names if n in nodes} - {""}
    numbers = {
        d: {nodes[n].get("partn") for n in names if n in nodes and nodes[n]["type"] == "part" and d in up(n)}
        for d in disks
    }
    forbidden = {s.lower() for s in names | partuuids | disks | md_uuids | {vg_uuid, vg_name} - {None}}
    forbidden |= {"/dev/disk/by-id/md-uuid-" + u for u in md_uuids}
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

    protected = {n.lower() for n in names}
    bad = []
    for a in plan.get("actions", []):
        rest = {k: v for k, v in a.items() if k not in ("drive", "drive_dev")}
        if a.get("mapper"):
            rest["_mapper"] = "/dev/mapper/" + a["mapper"]
        hits = sorted({s for s in strings(rest) if s.lower() in forbidden})
        hits += sorted(
            {
                s
                for s in strings(rest)
                if s not in hits
                and resolve(s) in nodes
                and {n.lower() for n in down(resolve(s))} & (protected | {d.lower() for d in disks})
            }
        )
        if hits:
            bad.append(f"{a['action']} {a.get('target')} names {', '.join(hits)}")
        on = {resolve("/dev/disk/by-id/" + a["drive"]) if a.get("drive") else None, a.get("drive_dev")} & disks
        if on and (a.get("new_table") or a["action"] == "wipe_drive"):
            bad.append(f"{a['action']} {a.get('target')} re-creates or wipes the system drive's table")
        if any(a.get("number") in numbers[d] for d in on):
            bad.append(
                f"{a['action']} {a.get('target')} names the protected partition {a['number']} of the system drive"
            )
    for b in bad:
        print("the plan breaks the protected set: " + b)
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1], sys.argv[2]))
