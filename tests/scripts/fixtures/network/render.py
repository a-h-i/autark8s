#!/usr/bin/env python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Renders a compact host network description into the raw outputs the network role's probe reads.

Usage: render.py <scenario.json> <connections dir>  prints the role's network_probe as JSON.
"""

import json
import sys

KIND_TYPE = {None: "ethernet", "bridge": "bridge", "vlan": "vlan", "tun": "tun", "veth": "veth"}


def escape(value):
    return (value or "").replace("\\", "\\\\").replace(":", "\\:")


def render(sc, conn_dir):
    profiles = {p["name"]: p for p in sc.get("profiles", [])}

    def path(p):
        return p["file"].replace("@DIR@", conn_dir)

    def uuid(name):
        return profiles[name]["uuid"] if name else ""

    links, blocks, physical = [], [], []
    for d in sc["devices"]:
        link = {
            "ifindex": len(links) + 1,
            "ifname": d["name"],
            "mtu": d.get("mtu", 1500),
            "address": d.get("mac", "00:00:00:00:00:00"),
            "addr_info": [
                {"family": "inet", "local": a.split("/")[0], "prefixlen": int(a.split("/")[1])}
                for a in d.get("inet", [])
            ],
        }
        if d.get("perm_mac"):
            link["permaddr"] = d["perm_mac"]
        if d.get("master"):
            link["master"] = d["master"]
        if d.get("link"):
            link["link"] = d["link"]
        if d.get("kind"):
            data = {}
            if d["kind"] == "vlan":
                data = {"protocol": "802.1Q", "id": d["vlan_id"]}
            if d["kind"] == "bridge":
                data = {"stp_state": d.get("stp", 0)}
            link["linkinfo"] = {"info_kind": d["kind"], "info_data": data}
        links.append(link)
        nm_type = d.get("nm_type") or KIND_TYPE.get(d.get("kind"), d.get("kind"))
        blocks.append(
            f"GENERAL.DEVICE:{d['name']}\nGENERAL.TYPE:{nm_type}\nGENERAL.CON-UUID:{uuid(d.get('profile'))}\n"
        )
        if d.get("physical"):
            physical.append(f"/sys/class/net/{d['name']}")
    active = {d["profile"]: d["name"] for d in sc["devices"] if d.get("profile")}
    # A profile may name a device the links don't list, as when the two tools disagree.
    active.update({p["name"]: p["device"] for p in sc.get("profiles", []) if p.get("device")})
    connections = [
        f"{escape(p['name'])}:{p['uuid']}:{p.get('type', '')}:{escape(active.get(p['name'], ''))}:{escape(path(p))}"
        for p in sc.get("profiles", [])
    ]
    checkpoints = sc.get("checkpoints", [])
    routes = (
        [{"dst": "default", "gateway": "203.0.113.1", "dev": sc["default_dev"], "flags": ["onlink"]}]
        if sc.get("default_dev")
        else []
    )
    return {
        "devices": "\n".join(blocks),
        "connections": "\n".join(connections),
        "checkpoints": f"ao {len(checkpoints)}{''.join(f' "{c}"' for c in checkpoints)}",
        "links": json.dumps(links),
        "routes": json.dumps(routes),
        "physical": "\n".join(physical),
        "files": [path({"file": f}) for f in sc.get("files", [])],
    }


if __name__ == "__main__":
    with open(sys.argv[1]) as f:
        print(json.dumps(render(json.load(f), sys.argv[2]), indent=1))
