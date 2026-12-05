#!/usr/bin/env python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Prints what the storage planner's Observation reads from an observation, as sorted JSON, so two observations of one
host (a capture and a rendered scenario) can be compared with diff. Member lists are sets: tools list them in
any order. Usage: view.py <storage_plan.py> <observed.json> <declared.json>"""

import importlib.util
import json
import sys

spec = importlib.util.spec_from_file_location("sp", sys.argv[1])
sp = importlib.util.module_from_spec(spec)
spec.loader.exec_module(sp)
obs, decl = json.load(open(sys.argv[2])), json.load(open(sys.argv[3]))
o = sp.Observation(obs, decl)
cmds = obs["commands"]
devs = {n: {k: v for k, v in d.items() if k != "pkname"} for n, d in o.devs.items()}
for n in devs:
    devs[n]["parents"], devs[n]["children"] = sorted(o.parents[n]), sorted(o.children[n])
print(
    json.dumps(
        {
            "keys": sorted(cmds),
            "errors": o.errors,
            "devs": devs,
            "drives": o.drives,
            "mounts": sorted([m for m in o.mounts if m["source"] in o.devs], key=lambda m: m["target"]),
            "fstab": o.fstab,
            "crypttab": o.crypttab,
            "pvs": o.pvs,
            "pvs_listed": sorted(o.pvs_listed),
            "vgs": o.vgs,
            "lvs": o.lvs,
            "segments": o.segments,
            "luks": o.luks,
            "crypt": o.crypt,
            "domains": o.domains,
            "libvirt": o.libvirt,
            "arrays": sorted([dict(e, devices=sorted(e["devices"])) for e in o.arrays], key=lambda e: e["uuid"]),
            "md": {n: dict(m, members=sorted(m["members"])) for n, m in o.md.items()},
            "member_sb": o.member_sb,
            "wipefs": {
                k: sorted(set(sp.wipefs_signatures(c["stdout"]) or []))
                for k, c in cmds.items()
                if k.startswith("wipefs:")
            },
            "md_detail": {
                k: sorted(l for l in c["stdout"].splitlines() if not l.startswith("MD_RESHAPE"))
                for k, c in cmds.items()
                if k.startswith("mdadm-detail:")
            },
        },
        indent=1,
        sort_keys=True,
    )
)
