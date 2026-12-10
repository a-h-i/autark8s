#!/usr/bin/env python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Renders a server description (a scenario) as the raw outputs the install playbook observes."""

import json
import sys


def lsblk_node(node):
    out = {
        "name": node["name"],
        "type": node.get("type", "part"),
        "size": node.get("size", 0),
        "fstype": node.get("fstype"),
        "pttype": node.get("pttype"),
        "mountpoints": node.get("mounts") or [None],
    }
    kids = [lsblk_node(c) for c in node.get("children") or []]
    if kids:
        out["children"] = kids
    return out


def render(sc):
    drives = sc.get("drives", {})
    system_ids = sc.get("system_drives") or [sc["system_drive"]]
    disks = []
    for did, d in drives.items():
        disks.append(
            lsblk_node(
                {
                    "name": d["dev"],
                    "type": "disk",
                    "size": d["size"],
                    "pttype": d.get("pttype"),
                    "children": d.get("children"),
                }
            )
        )
    for d in sc.get("other_disks", []):
        disks.append(lsblk_node(dict({"type": "disk"}, **d)))
    by_id = []
    for did, d in drives.items():
        by_id.append(f"{did} {d['dev']}")
        for c in d.get("children") or []:
            if c.get("type", "part") == "part":
                by_id.append(f"{did}-part{c['name'].rsplit('p', 1)[-1]} {c['name']}")
    by_id += sc.get("extra_by_id", [])
    nics, addrs = [], []
    for i, n in enumerate(sc.get("nics", []), 1):
        if n.get("physical", True):
            nics.append("/sys/class/net/" + n["name"])
        link = {
            "ifindex": i + 1,
            "ifname": n["name"],
            "link_type": "ether",
            "address": n["mac"],
            "addr_info": [
                {"family": "inet", "local": a.split("/")[0], "prefixlen": int(a.split("/")[1])}
                for a in n.get("addrs", [])
            ],
        }
        if n.get("perm_mac"):
            link["permaddr"] = n["perm_mac"]
        addrs.append(link)
    addrs.insert(
        0,
        {
            "ifindex": 1,
            "ifname": "lo",
            "link_type": "loopback",
            "address": "00:00:00:00:00:00",
            "addr_info": [{"family": "inet", "local": "127.0.0.1", "prefixlen": 8}],
        },
    )
    sigs = []
    for sid in system_ids:
        sysd = drives.get(sid)
        for s in (sysd or {}).get("signatures", []):
            sigs.append(
                {
                    "device": sysd["dev"].rsplit("/", 1)[-1],
                    "offset": s.get("offset", "0x0"),
                    "type": s["type"],
                    "uuid": None,
                    "label": None,
                }
            )
    procs = sc.get("processes", [])
    uplink = next((n["name"] for n in sc.get("nics", []) if n.get("addrs")), None)
    routes = (
        [{"dst": "default", "gateway": sc["gateway"], "dev": uplink, "flags": []}]
        if sc.get("gateway") and uplink
        else []
    )
    order = sc.get("boot_order")
    # The BootOrder variable: four bytes of attributes, then each number as 16 bits, low byte first.
    order_out = (
        "none\n"
        if order is None
        else " " + " ".join(["07", "00", "00", "00"] + [f"{n & 255:02x} {n >> 8:02x}" for n in order]) + "\n"
    )
    out = {
        "root": {"rc": 0, "stdout": f"{sc['root']['source']} {sc['root']['fstype']}\n"},
        "tools": {
            "rc": 0,
            "stdout": "".join(t + "\n" for t in sc.get("tools_missing", []))
            + "".join(f"+{m}\n" for m in sc.get("package_managers", []))
            + "checked\n",
        },
        "kexec": {
            "rc": 0,
            "stdout": f"kexec_load_disabled {1 if sc.get('kexec_disabled') else 0}\nkexec_load_limit_reboot -1\nchecked\n",
        },
        "firmware": {"rc": 0, "stdout": sc.get("firmware", "uefi") + "\n"},
        "bootorder": {"rc": 0, "stdout": order_out},
        "lsblk": {"rc": 0, "stdout": json.dumps({"blockdevices": disks}, indent=1) + "\n"},
        "by-id": {"rc": 0, "stdout": "".join(l + "\n" for l in by_id)},
        "nics": {"rc": 0, "stdout": "".join(n + "\n" for n in nics)},
        "addr": {"rc": 0, "stdout": json.dumps(addrs) + "\n"},
        "route": {"rc": 0, "stdout": json.dumps(routes) + "\n"},
        "resolv": {"rc": 0, "stdout": "".join(f"nameserver {n}\n" for n in sc.get("resolvers", []))},
        "wipefs": {"rc": 0, "stdout": json.dumps({"signatures": sigs}, indent=3) + "\n"},
        "pvs": {
            "rc": 0,
            "stdout": json.dumps(
                {"report": [{"pv": [{"pv_name": p["pv"], "vg_name": p["vg"]} for p in sc.get("pvs", [])]}]}, indent=2
            )
            + "\n",
        },
        "processes": {"rc": 0, "stdout": "".join(p + "\n" for p in procs)} if procs else {"rc": 1, "stdout": ""},
    }
    for key, rc in (sc.get("rc") or {}).items():
        out[key]["rc"] = rc
    for key, err in (sc.get("stderr") or {}).items():
        out[key]["stderr"] = err
    return {"commands": out}


if __name__ == "__main__":
    with open(sys.argv[1]) as f:
        print(json.dumps(render(json.load(f)), indent=1))
