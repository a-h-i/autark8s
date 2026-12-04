#!/usr/bin/env python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Renders a server description (a scenario) as the raw outputs the install playbook observes."""
import json
import sys


def lsblk_node(node):
    out = {"name": node["name"], "type": node.get("type", "part"), "size": node.get("size", 0),
           "fstype": node.get("fstype"), "pttype": node.get("pttype"),
           "mountpoints": node.get("mounts") or [None]}
    kids = [lsblk_node(c) for c in node.get("children") or []]
    if kids:
        out["children"] = kids
    return out




def render(sc):
    drives = sc.get("drives", {})
    system_ids = sc.get("system_drives") or [sc["system_drive"]]
    disks = []
    for did, d in drives.items():
        disks.append(lsblk_node({"name": d["dev"], "type": "disk", "size": d["size"], "pttype": d.get("pttype"),
                                 "children": d.get("children")}))
    for d in sc.get("other_disks", []):
        disks.append(lsblk_node(dict({"type": "disk"}, **d)))
    by_id = []
    for did, d in drives.items():
        by_id.append("%s %s" % (did, d["dev"]))
        for c in d.get("children") or []:
            if c.get("type", "part") == "part":
                by_id.append("%s-part%s %s" % (did, c["name"].rsplit("p", 1)[-1], c["name"]))
    by_id += sc.get("extra_by_id", [])
    nics, addrs = [], []
    for i, n in enumerate(sc.get("nics", []), 1):
        if n.get("physical", True):
            nics.append("/sys/class/net/" + n["name"])
        link = {"ifindex": i + 1, "ifname": n["name"], "link_type": "ether", "address": n["mac"],
                "addr_info": [{"family": "inet", "local": a.split("/")[0], "prefixlen": int(a.split("/")[1])}
                              for a in n.get("addrs", [])]}
        if n.get("perm_mac"):
            link["permaddr"] = n["perm_mac"]
        addrs.append(link)
    addrs.insert(0, {"ifindex": 1, "ifname": "lo", "link_type": "loopback", "address": "00:00:00:00:00:00",
                     "addr_info": [{"family": "inet", "local": "127.0.0.1", "prefixlen": 8}]})
    sigs = []
    for sid in system_ids:
        sysd = drives.get(sid)
        for s in (sysd or {}).get("signatures", []):
            sigs.append({"device": sysd["dev"].rsplit("/", 1)[-1], "offset": s.get("offset", "0x0"), "type": s["type"],
                         "uuid": None, "label": None})
    procs = sc.get("processes", [])
    robot = sc["robot"]
    robot_out = "\n".join([
        "HOST          " + sc["name"],
        "SERVER        %s (Server Auction, FSN1-DC5)" % robot["server"],
        "ROBOT NAME    -",
        "ADDRESS       " + robot["address"],
        "STATUS        ready",
        "CANCELLED     " + ("true" if robot.get("cancelled") else "false"),
        "LAST PAYMENT  -",
        "RESCUE        " + robot.get("rescue", "not armed"),
        "SYSTEM        not checked",
    ]) + "\n"
    # The config has one DRIVE line per entry of config.drives, or the one DRIVE1 of config.drive1.
    cfg = sc["config"]
    cfg_drives = cfg.get("drives") or [{"id": cfg.get("drive_id", system_ids[0]), "dev": cfg["drive1"]}]
    drive_lines = []
    for n, d in enumerate(cfg_drives, 1):
        drive_lines += ["# DRIVE%d is /dev/disk/by-id/%s" % (n, d["id"]), "DRIVE%d %s" % (n, d["dev"])]
    swraid = cfg.get("swraid", 1 if len(cfg_drives) > 1 else 0)
    config = "\n".join([
        "# installimage config for %s, from topology/hosts/%s.yaml (scripts/robot host installimage)." % (sc["name"], sc["name"]),
    ] + drive_lines + ["SWRAID %d" % swraid] + (["SWRAIDLEVEL 1"] if swraid == 1 else []) + [
        "HOSTNAME " + sc["name"],
        "PART /boot ext4 1G",
        "PART lvm system 40G" + (" crypt" if cfg.get("crypt") else ""),
        "LV system root / xfs all",
        "IMAGE " + cfg["image"],
    ]) + "\n"
    out = {
        "hostname": {"rc": 0, "stdout": sc["hostname"] + "\n"},
        "cmdline": {"rc": 0, "stdout": sc["cmdline"] + "\n"},
        "root": {"rc": 0, "stdout": "%s %s\n" % (sc["root"]["source"], sc["root"]["fstype"])},
        "installimage": {"rc": 0, "stdout": sc["installimage"] + "\n"} if sc.get("installimage") else {"rc": 1, "stdout": ""},
        "python3": {"rc": 0, "stdout": sc["python3"] + "\n"} if sc.get("python3") else {"rc": 127, "stdout": ""},
        "images": {"rc": 0, "stdout": "".join(i + "\n" for i in sc.get("images", []))},
        "lsblk": {"rc": 0, "stdout": json.dumps({"blockdevices": disks}, indent=1) + "\n"},
        "by-id": {"rc": 0, "stdout": "".join(l + "\n" for l in by_id)},
        "nics": {"rc": 0, "stdout": "".join(n + "\n" for n in nics)},
        "addr": {"rc": 0, "stdout": json.dumps(addrs) + "\n"},
        "wipefs": {"rc": 0, "stdout": json.dumps({"signatures": sigs}, indent=3) + "\n"},
        "pvs": {"rc": 0, "stdout": json.dumps({"report": [{"pv": [{"pv_name": p["pv"], "vg_name": p["vg"]}
                                                                 for p in sc.get("pvs", [])]}]}, indent=2) + "\n"},
        "processes": {"rc": 0, "stdout": "".join(p + "\n" for p in procs)} if procs else {"rc": 1, "stdout": ""},
        "robot": {"rc": robot.get("rc", 0), "stdout": robot_out if robot.get("rc", 0) == 0 else ""},
        "config": {"rc": 0, "stdout": config},
    }
    for key, rc in (sc.get("rc") or {}).items():
        out[key]["rc"] = rc
    for key, err in (sc.get("stderr") or {}).items():
        out[key]["stderr"] = err
    return {"commands": out}


if __name__ == "__main__":
    with open(sys.argv[1]) as f:
        print(json.dumps(render(json.load(f)), indent=1))
