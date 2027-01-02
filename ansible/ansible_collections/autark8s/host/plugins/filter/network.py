# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""The network role's filters: the declared bridges, the probe's parse, the preflight refusals and the activation steps."""

import json
import os
import re

from ansible_collections.autark8s.host.plugins.plugin_utils.host_report import (
    report_change,
    report_field,
    report_part,
)


def _with_report(result, changes=(), warnings=None, errors=None):
    """Attaches a normalized report part to a finished network filter result."""
    result["report"] = report_part(
        changes=changes,
        warnings=result.get("warnings") or result.get("notes") or () if warnings is None else warnings,
        errors=result.get("problems") or () if errors is None else errors,
    )
    return result


PREFIX = "autark8s-"
OWN_TYPES = ("bridge", "vlan")
MAX_IFNAME = 15
# Where NetworkManager keeps the profiles that are gone after a reboot, the initramfs's among them.
RUNTIME_DIR = "/run/NetworkManager/system-connections/"
# What a person boots a host with whose uplink's card was replaced.
REPLACED_CARD_ARG = "rd.bootif=0"


def network_bridges(clusters):
    """The bridges to build from the inventory's clusters: name, VLAN, VLAN port name and MTU."""
    bridges = {}
    for c in clusters or []:
        bridges.setdefault(c["bridge"], {"name": c["bridge"], "vlan": c.get("vlan"), "mtu": c["mtu"]})
    out = []
    for name in sorted(bridges):
        b = bridges[name]
        b["port"] = f"vlan{b['vlan']}" if b["vlan"] is not None else None
        out.append(b)
    return out


def _terse_split(line):
    """Splits one line of `nmcli -t` output on its unescaped colons."""
    fields, cur, i = [], "", 0
    while i < len(line):
        ch = line[i]
        if ch == "\\" and i + 1 < len(line):
            cur += line[i + 1]
            i += 2
            continue
        if ch == ":":
            fields.append(cur)
            cur = ""
        else:
            cur += ch
        i += 1
    fields.append(cur)
    return fields


def network_observe(probe):
    """Parses the probe's raw outputs into devices, profiles, checkpoints, the default route and the role's files."""
    devices = {}
    for link in json.loads(probe.get("links") or "[]"):
        info = link.get("linkinfo") or {}
        data = info.get("info_data") or {}
        devices[link["ifname"]] = {
            "name": link["ifname"],
            "kind": info.get("info_kind"),
            "mac": (link.get("address") or "").lower(),
            # iproute2 prints permaddr only when it differs from the current address.
            "perm_mac": (link.get("permaddr") or link.get("address") or "").lower(),
            "mtu": link.get("mtu"),
            "master": link.get("master"),
            "link": link.get("link"),
            "vlan_id": data.get("id"),
            "stp": data.get("stp_state"),
            "inet": sorted(
                f"{a['local']}/{a['prefixlen']}" for a in link.get("addr_info") or [] if a.get("family") == "inet"
            ),
            "nm_type": None,
            "con_uuid": None,
            "physical": False,
        }
    block = {}
    for line in (probe.get("devices") or "").splitlines() + [""]:
        if not line.strip():
            name = block.get("GENERAL.DEVICE")
            if name in devices:
                devices[name]["nm_type"] = block.get("GENERAL.TYPE")
                devices[name]["con_uuid"] = block.get("GENERAL.CON-UUID") or None
            block = {}
            continue
        key, _, value = line.partition(":")
        block[key] = value
    for line in (probe.get("physical") or "").split():
        name = os.path.basename(line)
        if name in devices:
            devices[name]["physical"] = True
    connections = []
    for line in (probe.get("connections") or "").splitlines():
        if not line.strip():
            continue
        f = _terse_split(line) + [""] * 5
        connections.append({"name": f[0], "uuid": f[1], "type": f[2], "device": f[3] or None, "filename": f[4]})
    checkpoints = re.findall(r'"([^"]+)"', probe.get("checkpoints") or "")
    routes = json.loads(probe.get("routes") or "[]")
    return {
        "devices": devices,
        "connections": connections,
        "checkpoints": checkpoints,
        "default_dev": routes[0].get("dev") if routes else None,
        "files": sorted(probe.get("files") or []),
    }


def _active_on(observed, device):
    return [c for c in observed["connections"] if c["device"] == device]


def _external_ports(observed, bridge):
    """The bridge's ports that no autark8s- profile holds: VM taps and anything else added from outside."""
    own = {c["device"] for c in observed["connections"] if c["name"].startswith(PREFIX) and c["device"]}
    return sorted(d["name"] for d in observed["devices"].values() if d["master"] == bridge and d["name"] not in own)


def _profile_file(declared, name):
    return os.path.join(declared["connections_dir"], name + ".nmconnection")


def _desired_profiles(declared):
    """The profile names this run renders for the declared bridges."""
    names = []
    for b in declared["bridges"]:
        names.append(PREFIX + b["name"])
        if b["port"]:
            names.append(PREFIX + b["port"])
    return names


def _leftovers(observed, declared):
    """The role's own profiles the topology no longer declares: kept bridges (VM ports attached), and the rest."""
    desired = set(_desired_profiles(declared))
    devices = observed["devices"]
    kept, delete = [], []
    for c in observed["connections"]:
        if not c["name"].startswith(PREFIX) or c["name"] in desired:
            continue
        if c["filename"] != _profile_file(declared, c["name"]) or c["type"] not in OWN_TYPES:
            continue
        # The role writes no profile for a physical NIC, so one active there is never its leftover.
        if c["device"] and devices.get(c["device"], {}).get("physical"):
            continue
        ports = _external_ports(observed, c["device"]) if c["type"] == "bridge" and c["device"] else []
        if ports:
            kept.append(
                {
                    "name": c["device"],
                    "profile": c["name"],
                    "uuid": c["uuid"],
                    "ports": ports,
                    "mtu": devices.get(c["device"], {}).get("mtu"),
                    "addresses": [],
                }
            )
        else:
            delete.append({"name": c["name"], "uuid": c["uuid"], "device": c["device"]})
    loaded = {c["filename"] for c in observed["connections"]}
    files = [
        f for f in observed["files"] if f not in loaded and os.path.basename(f)[: -len(".nmconnection")] not in desired
    ]
    return kept, delete, files


def _find_uplink(observed, declared):
    """The uplink's card, the UUID of the profile it runs on, and what rules the card out."""
    problems = []
    devices = observed["devices"]
    uplink, uplink_uuid = None, None
    mac = (declared.get("uplink_mac") or "").lower()
    if mac:
        found = sorted(
            d["name"] for d in devices.values() if d["physical"] and d["nm_type"] == "ethernet" and d["perm_mac"] == mac
        )
        if not found:
            problems.append(f"no physical ethernet NIC has the permanent MAC {mac} (hardware.uplink.mac)")
        elif len(found) > 1:
            problems.append(f"{len(found)} physical NICs have the permanent MAC {mac}: {', '.join(found)}")
        else:
            uplink = found[0]
    elif declared["bridges"]:
        problems.append("the host has clusters but no uplink_mac")
    elif observed["default_dev"]:
        uplink = observed["default_dev"]
    else:
        problems.append("the host has no default route, so its uplink is unknown")
    if uplink:
        if uplink != observed["default_dev"]:
            problems.append(f"the uplink {uplink} is not the default route's interface ({observed['default_dev']})")
        if not any(a.split("/")[0] == declared["ansible_host"] for a in devices.get(uplink, {}).get("inet", [])):
            problems.append(f"the uplink {uplink} does not hold ansible_host {declared['ansible_host']}")
        card = devices.get(uplink)
        if card and not card["physical"]:
            problems.append(
                f"the uplink {uplink} is not a physical card, so neither the firewall nor the remote unlock can find it "
                "at a boot: put the host's address and default route on a physical card, then run this again"
            )
        elif card and card["mac"] != card["perm_mac"]:
            problems.append(
                f"the uplink {uplink} uses the address {card['mac']} and not its permanent MAC {card['perm_mac']}, so "
                "neither the firewall nor the remote unlock can find it at a boot: take the other address off, for example "
                "cloned-mac-address in the card's NetworkManager profile, reboot, then run this again"
            )
        active = _active_on(observed, uplink)
        if len(active) != 1:
            problems.append(f"the uplink {uplink} has {len(active)} active profiles; it needs exactly one")
        elif active[0]["name"].startswith(PREFIX):
            problems.append(f"the uplink's active profile {active[0]['name']} has the role's prefix {PREFIX}")
        else:
            uplink_uuid = active[0]["uuid"]
    return uplink, uplink_uuid, problems


def network_preflight(observed, declared):
    """Finds the uplink and the refusals before any change. Returns uplink, uplink_uuid, kept, problems."""
    devices = observed["devices"]
    uplink, uplink_uuid, problems = _find_uplink(observed, declared)
    if observed["checkpoints"]:
        problems.append(
            f"a NetworkManager checkpoint exists ({', '.join(observed['checkpoints'])}): a failed run's rollback may be pending; "
            "wait for it to finish, then run again"
        )
    loaded = {c["filename"] for c in observed["connections"]}
    targets = []
    for b in declared["bridges"]:
        targets += [n for n in (b["name"], b["port"]) if n]
    for name in targets:
        if len(name) > MAX_IFNAME:
            problems.append(f"the interface name {name} is longer than {MAX_IFNAME} characters")
        if name == uplink:
            problems.append(f"the interface name {name} is the uplink's")
        if name in devices:
            holders = [c["name"] for c in _active_on(observed, name)]
            # NetworkManager makes the device of a loaded profile also when it can't bring the profile up.
            made_for_own = not holders and _profile_file(declared, PREFIX + name) in loaded
            if holders != [PREFIX + name] and not made_for_own:
                problems.append(
                    f"{name} exists and is held by {', '.join(holders) or 'no profile'}, not by the profile {PREFIX}{name}"
                )
    for c in observed["connections"]:
        if c["device"] and c["device"] not in devices:
            problems.append(f"the profile {c['name']} is active on {c['device']}, which ip doesn't list")
    kept = _leftovers(observed, declared)[0]
    return _with_report({"uplink": uplink, "uplink_uuid": uplink_uuid, "kept": kept, "problems": problems})


def network_saved_cards(observed):
    """The UUIDs of the network cards' profiles that stay after a reboot."""
    return [
        c["uuid"]
        for c in observed["connections"]
        if c["type"].endswith("ethernet") and not c["filename"].startswith(RUNTIME_DIR)
    ]


def _saved_profile(printed):
    """A profile from `nmcli -t -e no -f <properties> connection show`, by property."""
    return dict(line.split(":", 1) for line in printed.splitlines() if ":" in line)


def _has_address(profile, address):
    return any(a.strip().split("/")[0] == address for a in profile.get("ipv4.addresses", "").split(","))


def _uplink_switch(observed, declared, preflight, saved, cmdline):
    result = {"needed": False, "modify": False, "uuid": preflight["uplink_uuid"], "changes": [], "problems": []}
    report_changes = []
    uplink, address = preflight["uplink"], declared["ansible_host"]
    mac = observed["devices"][uplink]["perm_mac"]
    profiles = [_saved_profile(printed) for printed in saved]
    active = _active_on(observed, uplink)[0]
    on_runtime_profile = active["filename"].startswith(RUNTIME_DIR)
    if on_runtime_profile and REPLACED_CARD_ARG not in cmdline.split():
        return result, report_changes
    if on_runtime_profile:
        found = [p for p in profiles if _has_address(p, address)]
    else:
        found = [p for p in profiles if p["connection.uuid"] == active["uuid"]]
        if not found:
            return result, report_changes
    if len(found) != 1:
        names = ", ".join(f"{p['connection.id']} ({p['connection.uuid']})" for p in found or profiles) or "none"
        if found:
            what = f"{len(found)} saved profiles have the address {address}: {names}"
            todo = "remove each that isn't the uplink's with `nmcli connection delete uuid <uuid>`"
        else:
            what = f"no saved profile has the address {address}. The network cards' saved profiles: {names}"
            todo = (
                "add one with `nmcli connection add type ethernet con-name uplink ifname '*' ipv4.method manual "
                f"ipv4.addresses {address}/<prefix length> ipv4.gateway <gateway>`"
            )
        result["problems"].append(
            f"the uplink {uplink} runs on {active['name']}, a profile that is gone after a reboot, and {what}. "
            f"What to do: on the host, {todo}, then run this again"
        )
        return result, report_changes
    profile = found[0]
    named = profile.get("802-3-ethernet.mac-address", "").lower()
    if not on_runtime_profile and named in ("", mac):
        return result, report_changes
    if profile["connection.autoconnect"] != "yes":
        result["problems"].append(
            f"the uplink's saved profile {profile['connection.id']} doesn't come up by itself at a boot. What to do: on the host, "
            f"`nmcli connection modify uuid {profile['connection.uuid']} connection.autoconnect yes`, then run this again"
        )
        return result, report_changes
    result["needed"] = True
    result["uuid"] = profile["connection.uuid"]
    iface = profile.get("connection.interface-name", "")
    result["modify"] = named != mac or iface not in ("", uplink)
    if result["modify"]:
        result["changes"].append(
            f"puts the uplink's MAC {mac} in the profile {profile['connection.id']}, which names {named or 'no MAC'}"
        )
        fields = []
        if named != mac:
            fields.append(report_field("mac", named or "none", mac))
        if iface:
            fields.append(report_field("interface", iface, "none"))
        report_changes.append(
            report_change(
                "update",
                "network_profile",
                profile["connection.id"],
                fields,
            )
        )
    result["changes"].append(
        f"switches the uplink {uplink} from the profile {active['name']} to {profile['connection.id']}"
    )
    report_changes.append(
        report_change(
            "switch",
            "uplink",
            uplink,
            [report_field("profile", active["name"], profile["connection.id"])],
        )
    )
    return result, report_changes


def network_uplink_switch(observed, declared, preflight, saved, cmdline):
    """Whether the uplink has to change to its saved profile, which one that is, and whether it needs the card's MAC first."""
    result, report_changes = _uplink_switch(observed, declared, preflight, saved, cmdline)
    return _with_report(result, report_changes)


def network_switch_verify(observed, declared, uuid):
    """What is wrong with the uplink after the switch to the profile uuid."""
    uplink, active, problems = _find_uplink(observed, declared)
    if uplink and active and active != uuid:
        problems.append(f"the uplink {uplink} runs on the profile {active}, not on {uuid}")
    return problems


def _differences(observed, declared, uplink, kept):
    """Every way the observed devices differ from the declared bridges, VLAN ports and kept bridges."""
    devices = observed["devices"]
    out = []

    def profile_active(name):
        return any(c["name"] == PREFIX + name for c in _active_on(observed, name))

    for b in declared["bridges"]:
        d = devices.get(b["name"])
        if not d:
            out.append(("up", b["name"], f"{b['name']} is missing"))
        elif not profile_active(b["name"]):
            out.append(("up", b["name"], f"{b['name']} is not active"))
        else:
            if d["kind"] != "bridge":
                out.append(("up", b["name"], f"{b['name']} is a {d['kind']}, not a bridge"))
            if d["inet"]:
                out.append(("reapply", b["name"], f"{b['name']} has {', '.join(d['inet'])}, not no address"))
            if d["mtu"] != b["mtu"]:
                out.append(("reapply", b["name"], f"{b['name']} has MTU {d['mtu']}, not {b['mtu']}"))
            if d["stp"] != 0:
                out.append(("reapply", b["name"], f"{b['name']} has STP on"))
        if b["port"]:
            v = devices.get(b["port"])
            if not v:
                out.append(("up", b["port"], f"{b['port']} is missing"))
            elif not profile_active(b["port"]):
                out.append(("up", b["port"], f"{b['port']} is not active"))
            else:
                for ok, why in (
                    (v["vlan_id"] == b["vlan"], f"VLAN id {v['vlan_id']}, not {b['vlan']}"),
                    (v["link"] == uplink, f"lower device {v['link']}, not the uplink {uplink}"),
                    (v["master"] == b["name"], f"master {v['master']}, not {b['name']}"),
                    (v["mtu"] == b["mtu"], f"MTU {v['mtu']}, not {b['mtu']}"),
                ):
                    if not ok:
                        out.append(("up", b["port"], f"{b['port']} has {why}"))
    for k in kept:
        d = devices.get(k["name"])
        if d and d["inet"]:
            out.append(
                (
                    "strip",
                    k["name"],
                    f"{k['name']}, kept for its ports {', '.join(k['ports'])}, still has {', '.join(d['inet'])}",
                )
            )
    return out


def network_plan(observed, declared, preflight, changed=None):
    """The activation decision and its ordered steps, from observed state and the profiles whose files this run changed.

    Steps, in order: strip kept bridges, delete leftovers, reapply changed bridges, then bring profiles up, bridges
    before ports.
    """
    uplink, kept = preflight["uplink"], preflight["kept"]
    _, delete, files = _leftovers(observed, declared)
    diffs = _differences(observed, declared, uplink, kept)
    changed_names = set(changed or [])
    differences = [why for _, _, why in diffs]
    differences += [f"leftover profile {d['name']}" for d in delete]
    differences += [f"leftover file {f}, not loaded" for f in files]
    differences += [f"the profile {n} changed" for n in sorted(changed_names)]
    loaded = {c["name"] for c in observed["connections"]}
    up = {t for a, t, _ in diffs if a == "up"}
    reapply = {t for a, t, _ in diffs if a == "reapply"} - up
    strip = {t for a, t, _ in diffs if a == "strip"}
    for k in kept:
        if k["profile"] in changed_names:
            strip.add(k["name"])
    for b in declared["bridges"]:
        if b["name"] not in up and PREFIX + b["name"] in changed_names and PREFIX + b["name"] in loaded:
            reapply.add(b["name"])
        # Activating a bridge again detaches its ports, so its VLAN port comes up after it.
        if b["port"] and (PREFIX + b["port"] in changed_names or b["name"] in up):
            up.add(b["port"])
    steps = [{"action": "strip", "target": k["name"], "ports": k["ports"]} for k in kept if k["name"] in strip]
    steps += [{"action": "delete", "target": d["name"], "uuid": d["uuid"]} for d in delete]
    ports_of = {b["name"]: b["port"] for b in declared["bridges"]}
    steps += [
        {"action": "reapply", "target": n, "port": ports_of[n], "ports": _external_ports(observed, n)}
        for n in sorted(reapply)
    ]
    steps += [
        {"action": "up", "target": b["name"], "profile": PREFIX + b["name"]}
        for b in declared["bridges"]
        if b["name"] in up
    ]
    steps += [
        {"action": "up", "target": b["port"], "profile": PREFIX + b["port"]}
        for b in declared["bridges"]
        if b["port"] and b["port"] in up
    ]
    warnings = [
        f"{k['name']} is kept, stripped of its addresses, because ports are still attached: {', '.join(k['ports'])}"
        for k in kept
    ]
    vlan_ports = {b["port"] for b in declared["bridges"] if b["port"]}
    return _with_report(
        {
            "needed": bool(steps),
            "steps": steps,
            "files": files,
            "differences": differences,
            "warnings": warnings,
            "timeout": 60 + 20 * len(steps),
        },
        network_plan_changes(steps, vlan_ports),
    )


def network_plan_changes(steps, vlan_ports=()):
    """Returns normalized report changes for network_plan steps."""
    ports_set = set(vlan_ports)
    out = []
    for step in steps or []:
        action = step["action"]
        target = step["target"]
        if action == "strip":
            fields = [report_field("ports", is_=", ".join(step["ports"]))] if step.get("ports") else None
            out.append(report_change("strip", "bridge", target, fields))
        elif action == "delete":
            out.append(report_change("remove", "network_profile", target))
        elif action == "reapply":
            fields = []
            if step.get("port"):
                fields.append(report_field("port", is_=step["port"]))
            if step.get("ports"):
                fields.append(report_field("ports", is_=", ".join(step["ports"])))
            out.append(report_change("reapply", "bridge", target, fields))
        elif action == "up":
            kind = "vlan" if target in ports_set else "bridge"
            fields = [report_field("profile", is_=step["profile"])] if step.get("profile") else None
            out.append(report_change("activate", kind, target, fields))
        else:
            raise ValueError(f"unknown network step action: {action!r}")
    return out


def network_verify(observed, declared, preflight):
    """What still differs after activation, and a default route off the uplink. Unloaded leftover files are conform's."""
    plan = network_plan(observed, declared, preflight)
    files = {f"leftover file {f}, not loaded" for f in plan["files"]}
    problems = [d for d in plan["differences"] if d not in files]
    if observed["default_dev"] != preflight["uplink"]:
        problems.append(f"the default route is on {observed['default_dev']}, not on the uplink {preflight['uplink']}")
    return problems


def network_checkpoint(busctl_output):
    """The checkpoint path from `busctl call ... CheckpointCreate`: 'o "/org/.../Checkpoint/1"'."""
    m = re.search(r'"(/org/freedesktop/NetworkManager/Checkpoint/[0-9]+)"', busctl_output or "")
    if not m:
        raise ValueError(f"no checkpoint path in: {busctl_output!r}")
    return m.group(1)


# ip=<address>:<peer>:<gateway>:<netmask>:<hostname>:<interface>:<method>[:...], the static form of dracut.cmdline(7).
_STATIC_IP = re.compile(r"ip=([0-9.]+):([^:]*):([0-9.]+):([^:]*):([^:]*):([^:]*):(none|off)(:.*)?")


_OPENS_A_VOLUME = re.compile(r"(rd\.)?luks\.(uuid|name)=\S+")
_NETWORK = re.compile(r"ip=.*|(?i:bootif)=.*|rd\.bootif=.*")
_NEEDNET = re.compile(r"rd\.neednet(=[01])?")


def _is_network(arg):
    return _NETWORK.fullmatch(arg) is not None


def _default_args(text):
    """The value of GRUB_CMDLINE_LINUX in each line that sets one; an empty one is left out, as grubby leaves it empty."""
    values = [v.strip() for v in re.findall(r"^GRUB_CMDLINE_LINUX=(.*)$", text, re.MULTILINE)]
    bare = [v[1:-1] if len(v) > 1 and v[0] == v[-1] and v[0] in "\"'" else v for v in values]
    return [v for v in bare if v.strip()]


def _unlock_line(read, mac, address):
    result = {
        "args": None,
        "remove": [],
        "change": False,
        "rebuild_cmdline": False,
        "lines": [],
        "notes": [],
        "problems": [],
    }
    report_notes = []
    report_problems = []
    entries = re.findall(r'^args="(.*)"$', read["entries"], re.MULTILINE)
    entry_args = [arg for line in entries for arg in line.split()]
    unlocks = any(_OPENS_A_VOLUME.fullmatch(arg) for arg in entry_args)
    if not unlocks or not any(arg.startswith("ip=") for arg in entry_args):
        return result, report_notes, report_problems
    cmdline = read["cmdline"]
    places = entries + _default_args(read["default_grub"]) + ([cmdline] if cmdline is not None else [])
    network = [[arg for arg in line.split() if _is_network(arg)] for line in places]
    old = sorted({arg for args in network for arg in args if arg.startswith("ip=")})
    static = [_STATIC_IP.fullmatch(arg) for arg in old]
    if not all(static):
        result["notes"].append(
            f"The kernels' command lines hold {' '.join(old)}, which this role doesn't change. "
            "If that names a network card, a change of hardware can end the remote unlock."
        )
        report_notes.append(
            "The kernels' command lines hold non-static ip= arguments, which this role doesn't change. "
            "If that names a network card, a change of hardware can end the remote unlock."
        )
        return result, report_notes, report_problems

    bootif = f"BOOTIF=01-{mac.lower().replace(':', '-')}"
    # The host's own address, and no card.
    new = sorted({f"ip={address}:{':'.join(m.groups()[1:5])}::{m[7]}{m[8] or ''}" for m in static})
    commands = " or ".join(f"grubby --update-kernel=ALL --args='{arg} {bootif}'" for arg in new)
    others = sorted({m[1] for m in static} - {address})
    if len(new) > 1:
        result["problems"].append(
            f"the kernels' command lines hold different networks: run the right one of {commands} on the host, "
            "then run this again"
        )
        report_problems.append(
            "the kernels' command lines hold different networks: update them with grubby --update-kernel=ALL "
            "on the host, then run this again"
        )
    elif others:
        result["problems"].append(
            f"the kernels' command lines give the initramfs {', '.join(others)}, and the host has {address}: "
            f"if the gateway and the netmask are right, run {commands} on the host, then run this again"
        )
        report_problems.append(
            f"the kernels' command lines give the initramfs {', '.join(others)}, and the host has {address}: "
            "update them with grubby --update-kernel=ALL on the host, then run this again"
        )
    if result["problems"]:
        return result, report_notes, report_problems

    wanted = [new[0], bootif]
    result["args"] = " ".join(wanted)
    # grubby replaces an argument of the same name only, and either of these overrides the MAC.
    result["remove"] = sorted({arg.split("=")[0] for args in network for arg in args} - {"ip", "BOOTIF"})
    if cmdline is not None and not re.search(r"(^|\s)root=\S", cmdline):
        own = [arg for arg in cmdline.split() if not _is_network(arg) and not _NEEDNET.fullmatch(arg)]
        result["rebuild_cmdline"] = not own
        if own:
            result["notes"].append(
                "/etc/kernel/cmdline names no root=, so a kernel installed later may not boot. It has options of its own "
                f"({' '.join(own)}), so this role leaves it: add the root= and the args that grubby --info=DEFAULT prints."
            )
            report_notes.append(
                "/etc/kernel/cmdline names no root= and has options of its own, so this role leaves it: "
                "add the root= and the args that grubby --info=DEFAULT prints."
            )
    result["change"] = result["rebuild_cmdline"] or any(sorted(args) != sorted(wanted) for args in network)
    result["lines"] = sorted(
        {" ".join([arg for arg in line.split() if not _is_network(arg)] + wanted) for line in entries}
    )
    return result, report_notes, report_problems


def network_unlock_line(read, mac, address):
    """The arguments by which the initramfs finds the uplink by its MAC, and whether a place that holds arguments lacks them."""
    result, report_notes, report_problems = _unlock_line(read, mac, address)
    changes = []
    if result["change"]:
        fields = [
            report_field("address", is_=address),
            report_field("mac", is_=mac.lower()),
        ]
        if result["remove"]:
            fields.append(report_field("remove", was=" ".join(result["remove"])))
        changes.append(report_change("update", "kernel_args", "unlock", fields))
    return _with_report(result, changes, warnings=report_notes, errors=report_problems)


def network_unlock_problems(printed, mac, address):
    """What is wrong with the profiles nm-initrd-generator prints for a line: it must give that MAC that address."""
    profiles = printed.split("*** Connection ")[1:]
    if len(profiles) != 1:
        return [f"the host's nm-initrd-generator makes {len(profiles)} profiles of the new command line, not one"]
    settings = dict(line.split("=", 1) for line in profiles[0].splitlines() if "=" in line)
    found = settings.get("mac-address", "no MAC").lower()
    given = settings.get("address1", "no address").split("/")[0]
    if found != mac.lower() or given != address or "interface-name" in settings:
        return [
            f"the host's nm-initrd-generator gives {given} to {found} "
            f"(interface {settings.get('interface-name', 'any')}) with the new command line, not {address} to {mac}"
        ]
    return []


class FilterModule:
    """The network role's filters."""

    def filters(self):
        return {
            "network_bridges": network_bridges,
            "network_observe": network_observe,
            "network_preflight": network_preflight,
            "network_saved_cards": network_saved_cards,
            "network_uplink_switch": network_uplink_switch,
            "network_switch_verify": network_switch_verify,
            "network_plan": network_plan,
            "network_verify": network_verify,
            "network_checkpoint": network_checkpoint,
            "network_unlock_line": network_unlock_line,
            "network_unlock_problems": network_unlock_problems,
        }
