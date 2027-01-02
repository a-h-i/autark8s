# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the network role's filters."""

import json

import pytest

from ansible_collections.autark8s.host.plugins.filter.network import (
    network_bridges,
    network_checkpoint,
    network_observe,
    network_plan,
    network_preflight,
    network_saved_cards,
    network_switch_verify,
    network_unlock_line,
    network_unlock_problems,
    network_uplink_switch,
    network_verify,
)

UPLINK_MAC = "aa:bb:cc:dd:ee:01"
HOST = "198.51.100.10"
CONN_DIR = "/etc/NetworkManager/system-connections"


def dev(name, **kw):
    """An observed device: a bare link unless kw says otherwise."""
    d = {
        "name": name,
        "kind": None,
        "mac": "",
        "perm_mac": "",
        "mtu": 1500,
        "master": None,
        "link": None,
        "vlan_id": None,
        "stp": None,
        "inet": [],
        "nm_type": None,
        "con_uuid": None,
        "physical": False,
    }
    d.update(kw)
    return d


def uplink_dev(**kw):
    card = {"nm_type": "ethernet", "physical": True, "mac": UPLINK_MAC, "perm_mac": UPLINK_MAC, "inet": [f"{HOST}/24"]}
    return dev("eno1", **{**card, **kw})


def con(name, device=None, type_="ethernet", uuid=None, filename=None):
    """A NetworkManager profile, active on device when one is given."""
    return {"name": name, "uuid": uuid or f"uuid-{name}", "type": type_, "device": device, "filename": filename or ""}


def own(name, device=None, type_="bridge"):
    """One of the role's profiles, loaded from the file the role writes."""
    return con(name, device, type_, filename=f"{CONN_DIR}/{name}.nmconnection")


def observed(*devices, connections=(), checkpoints=(), default_dev="eno1", files=()):
    return {
        "devices": {d["name"]: d for d in devices},
        "connections": list(connections),
        "checkpoints": list(checkpoints),
        "default_dev": default_dev,
        "files": list(files),
    }


def healthy(*devices, connections=(), **kw):
    """Observed state with a correct uplink beside the given devices and profiles."""
    return observed(uplink_dev(), *devices, connections=[con("Wired", "eno1"), *connections], **kw)


def bridge(name="br-ci", vlan=4001, mtu=1400):
    return {"name": name, "vlan": vlan, "mtu": mtu, "port": f"vlan{vlan}" if vlan is not None else None}


def declared(*bridges, uplink_mac=UPLINK_MAC):
    return {"bridges": list(bridges), "uplink_mac": uplink_mac, "ansible_host": HOST, "connections_dir": CONN_DIR}


def built(b, uplink="eno1"):
    """The devices and profiles of a bridge and its VLAN port as the role leaves them."""
    devices = [dev(b["name"], kind="bridge", mtu=b["mtu"], stp=0)]
    connections = [own("autark8s-" + b["name"], b["name"])]
    if b["port"]:
        devices.append(dev(b["port"], kind="vlan", vlan_id=b["vlan"], link=uplink, master=b["name"], mtu=b["mtu"]))
        connections.append(own("autark8s-" + b["port"], b["port"], "vlan"))
    return devices, connections


def preflight_ok(kept=()):
    return {"uplink": "eno1", "uplink_uuid": "uuid-Wired", "kept": list(kept), "problems": []}


# network_bridges


def test_bridges_of_no_clusters_are_none():
    assert network_bridges(None) == []


def test_bridges_are_one_per_name_sorted_with_their_vlan_port():
    clusters = [
        {"bridge": "br-b", "vlan": 4002, "mtu": 1400},
        {"bridge": "br-a", "mtu": 1500},
        {"bridge": "br-b", "vlan": 4002, "mtu": 1400},
    ]
    assert network_bridges(clusters) == [
        {"name": "br-a", "vlan": None, "mtu": 1500, "port": None},
        {"name": "br-b", "vlan": 4002, "mtu": 1400, "port": "vlan4002"},
    ]


# network_observe


def test_observe_of_an_empty_probe_is_empty():
    assert network_observe({}) == {
        "devices": {},
        "connections": [],
        "checkpoints": [],
        "default_dev": None,
        "files": [],
    }


def test_observe_reads_a_link():
    link = {
        "ifname": "vlan4001",
        "address": "AA:BB:CC:00:00:01",
        "permaddr": "AA:BB:CC:00:00:02",
        "mtu": 1400,
        "master": "br-ci",
        "link": "eno1",
        "linkinfo": {"info_kind": "vlan", "info_data": {"id": 4001, "stp_state": 0}},
        "addr_info": [
            {"family": "inet", "local": "10.0.0.2", "prefixlen": 24},
            {"family": "inet6", "local": "fe80::1", "prefixlen": 64},
            {"family": "inet", "local": "10.0.0.1", "prefixlen": 24},
        ],
    }
    d = network_observe({"links": json.dumps([link])})["devices"]["vlan4001"]
    assert d == dev(
        "vlan4001",
        kind="vlan",
        mac="aa:bb:cc:00:00:01",
        perm_mac="aa:bb:cc:00:00:02",
        mtu=1400,
        master="br-ci",
        link="eno1",
        vlan_id=4001,
        stp=0,
        inet=["10.0.0.1/24", "10.0.0.2/24"],
    )


@pytest.mark.parametrize(
    "link, perm_mac",
    [
        ({"address": "AA:00:00:00:00:01"}, "aa:00:00:00:00:01"),
        ({}, ""),
    ],
    ids=["no permaddr: the address", "no address"],
)
def test_observe_takes_the_permanent_mac_from_the_address_when_ip_prints_none(link, perm_mac):
    d = network_observe({"links": json.dumps([{"ifname": "eno1", **link}])})["devices"]["eno1"]
    assert d["perm_mac"] == perm_mac


def test_observe_reads_each_devices_block_of_nmcli():
    probe = {
        "links": json.dumps([{"ifname": "eno1"}, {"ifname": "br-ci"}]),
        "devices": "GENERAL.DEVICE:eno1\nGENERAL.TYPE:ethernet\nGENERAL.CON-UUID:u1\n\n"
        "GENERAL.DEVICE:ghost\nGENERAL.TYPE:ethernet\n\n"
        "GENERAL.DEVICE:br-ci\nGENERAL.TYPE:bridge\nGENERAL.CON-UUID:",
    }
    devices = network_observe(probe)["devices"]
    assert (devices["eno1"]["nm_type"], devices["eno1"]["con_uuid"]) == ("ethernet", "u1")
    assert (devices["br-ci"]["nm_type"], devices["br-ci"]["con_uuid"]) == ("bridge", None)
    assert "ghost" not in devices


def test_observe_marks_a_device_physical_by_its_sysfs_path():
    probe = {
        "links": json.dumps([{"ifname": "eno1"}, {"ifname": "br-ci"}]),
        "physical": "/sys/class/net/eno1\n/sys/class/net/gone\n",
    }
    devices = network_observe(probe)["devices"]
    assert devices["eno1"]["physical"] is True
    assert devices["br-ci"]["physical"] is False


def test_observe_splits_terse_profiles_on_unescaped_colons():
    probe = {
        "connections": "Wired\\: one:u1:802-3-ethernet:eno1:/etc/a\\\\b.nmconnection\n\n"
        "autark8s-br-ci:u2:bridge::\nshort:u3"
    }
    assert network_observe(probe)["connections"] == [
        {
            "name": "Wired: one",
            "uuid": "u1",
            "type": "802-3-ethernet",
            "device": "eno1",
            "filename": "/etc/a\\b.nmconnection",
        },
        {"name": "autark8s-br-ci", "uuid": "u2", "type": "bridge", "device": None, "filename": ""},
        {"name": "short", "uuid": "u3", "type": "", "device": None, "filename": ""},
    ]


def test_observe_reads_checkpoints_the_default_route_and_the_files():
    probe = {
        "checkpoints": 'ao 2 "/org/freedesktop/NetworkManager/Checkpoint/1" "/org/freedesktop/NetworkManager/Checkpoint/2"',
        "routes": json.dumps([{"dev": "eno1"}, {"dev": "eno2"}]),
        "files": ["/b.nmconnection", "/a.nmconnection"],
    }
    o = network_observe(probe)
    assert o["checkpoints"] == [
        "/org/freedesktop/NetworkManager/Checkpoint/1",
        "/org/freedesktop/NetworkManager/Checkpoint/2",
    ]
    assert o["default_dev"] == "eno1"
    assert o["files"] == ["/a.nmconnection", "/b.nmconnection"]


# network_preflight: the uplink


def test_preflight_finds_the_uplink_by_its_permanent_mac():
    result = network_preflight(healthy(), declared(bridge()))
    assert result == {
        "uplink": "eno1",
        "uplink_uuid": "uuid-Wired",
        "kept": [],
        "problems": [],
        "report": {"changes": [], "incomplete": [], "warnings": [], "errors": []},
    }


def test_preflight_matches_the_mac_in_any_case():
    assert network_preflight(healthy(), declared(uplink_mac=UPLINK_MAC.upper()))["uplink"] == "eno1"


@pytest.mark.parametrize(
    "other",
    [
        dev("eno2", nm_type="ethernet", physical=False, perm_mac=UPLINK_MAC),
        dev("eno2", nm_type="bridge", physical=True, perm_mac=UPLINK_MAC),
    ],
    ids=["not physical", "not ethernet"],
)
def test_preflight_ignores_a_mac_that_is_not_on_a_physical_ethernet_nic(other):
    result = network_preflight(observed(other, connections=[con("Wired", "eno2")], default_dev="eno2"), declared())
    assert result["uplink"] is None
    assert result["problems"] == [f"no physical ethernet NIC has the permanent MAC {UPLINK_MAC} (hardware.uplink.mac)"]


def test_preflight_refuses_two_nics_with_the_uplink_mac():
    twin = dev("eno2", nm_type="ethernet", physical=True, perm_mac=UPLINK_MAC)
    result = network_preflight(observed(uplink_dev(), twin), declared())
    assert result["uplink"] is None
    assert result["problems"] == [f"2 physical NICs have the permanent MAC {UPLINK_MAC}: eno1, eno2"]


def test_preflight_refuses_clusters_without_an_uplink_mac():
    result = network_preflight(healthy(), declared(bridge(), uplink_mac=None))
    assert result["uplink"] is None
    assert result["problems"] == ["the host has clusters but no uplink_mac"]


def test_preflight_without_clusters_or_a_mac_takes_the_default_route():
    result = network_preflight(healthy(), declared(uplink_mac=None))
    assert (result["uplink"], result["problems"]) == ("eno1", [])


def test_preflight_without_a_mac_or_a_default_route_finds_no_uplink():
    result = network_preflight(healthy(default_dev=None), declared(uplink_mac=None))
    assert result["uplink"] is None
    assert result["problems"] == ["the host has no default route, so its uplink is unknown"]


def test_preflight_refuses_an_uplink_off_the_default_route():
    result = network_preflight(healthy(default_dev="eno2"), declared())
    assert result["problems"] == ["the uplink eno1 is not the default route's interface (eno2)"]


def test_preflight_refuses_an_uplink_that_is_not_a_physical_card():
    bond = dev("bond0", kind="bond", mac=UPLINK_MAC, perm_mac=UPLINK_MAC, inet=[f"{HOST}/24"])
    got = network_preflight(
        observed(bond, connections=[con("Wired", "bond0")], default_dev="bond0"), declared(uplink_mac=None)
    )
    assert len(got["problems"]) == 1
    assert got["problems"][0].startswith("the uplink bond0 is not a physical card, so ")


def test_preflight_refuses_an_uplink_that_uses_another_address_than_its_permanent_mac():
    card = uplink_dev(mac="aa:bb:cc:dd:ee:99")
    got = network_preflight(observed(card, connections=[con("Wired", "eno1")]), declared())
    assert len(got["problems"]) == 1
    assert got["problems"][0].startswith(
        f"the uplink eno1 uses the address aa:bb:cc:dd:ee:99 and not its permanent MAC {UPLINK_MAC}, so "
    )


def test_preflight_refuses_an_uplink_without_ansible_host():
    o = observed(
        uplink_dev(inet=["198.51.100.11/24"]),
        connections=[con("Wired", "eno1")],
    )
    assert network_preflight(o, declared())["problems"] == [f"the uplink eno1 does not hold ansible_host {HOST}"]


@pytest.mark.parametrize("profiles", [[], [con("A", "eno1"), con("B", "eno1")]], ids=["none", "two"])
def test_preflight_needs_exactly_one_profile_on_the_uplink(profiles):
    result = network_preflight(observed(uplink_dev(), connections=profiles), declared())
    assert result["uplink_uuid"] is None
    assert result["problems"] == [f"the uplink eno1 has {len(profiles)} active profiles; it needs exactly one"]


def test_preflight_refuses_an_uplink_profile_with_the_roles_prefix():
    result = network_preflight(observed(uplink_dev(), connections=[con("autark8s-eno1", "eno1")]), declared())
    assert result["uplink_uuid"] is None
    assert result["problems"] == ["the uplink's active profile autark8s-eno1 has the role's prefix autark8s-"]


# network_preflight: everything else


def test_preflight_refuses_a_pending_checkpoint():
    result = network_preflight(healthy(checkpoints=["/cp/1", "/cp/2"]), declared())
    assert result["problems"] == [
        "a NetworkManager checkpoint exists (/cp/1, /cp/2): a failed run's rollback may be pending; "
        "wait for it to finish, then run again"
    ]


def test_preflight_refuses_an_interface_name_over_15_characters():
    result = network_preflight(healthy(), declared(bridge(name="br-sixteen-chars", vlan=None)))
    assert result["problems"] == ["the interface name br-sixteen-chars is longer than 15 characters"]


def test_preflight_accepts_an_interface_name_of_15_characters():
    assert network_preflight(healthy(), declared(bridge(name="br-fifteen-char", vlan=None)))["problems"] == []


def test_preflight_refuses_a_bridge_named_as_the_uplink():
    result = network_preflight(healthy(), declared(bridge(name="eno1", vlan=None)))
    assert result["problems"] == [
        "the interface name eno1 is the uplink's",
        "eno1 exists and is held by Wired, not by the profile autark8s-eno1",
    ]


@pytest.mark.parametrize(
    "profiles, holders",
    [([], "no profile"), ([con("Other", "br-ci", "bridge")], "Other")],
    ids=["unheld", "held by another"],
)
def test_preflight_refuses_a_bridge_name_that_another_holds(profiles, holders):
    o = healthy(dev("br-ci", kind="bridge"), connections=profiles)
    result = network_preflight(o, declared(bridge(vlan=None)))
    assert result["problems"] == [f"br-ci exists and is held by {holders}, not by the profile autark8s-br-ci"]


def test_preflight_refuses_a_vlan_port_name_that_another_holds():
    o = healthy(dev("vlan4001", kind="vlan"), connections=[con("vlan4001-by-hand", "vlan4001", "vlan")])
    assert network_preflight(o, declared(bridge()))["problems"] == [
        "vlan4001 exists and is held by vlan4001-by-hand, not by the profile autark8s-vlan4001"
    ]


def test_preflight_accepts_the_roles_own_bridge_and_port():
    devices, connections = built(bridge())
    assert network_preflight(healthy(*devices, connections=connections), declared(bridge()))["problems"] == []


def test_preflight_accepts_a_device_that_networkmanager_made_for_the_roles_profile_and_left_down():
    # As at a boot on the initramfs's profile with a saved profile that fits the card too.
    o = healthy(dev("vlan4001", kind="vlan"), connections=[own("autark8s-vlan4001", type_="vlan")])
    assert network_preflight(o, declared(bridge()))["problems"] == []


def test_preflight_refuses_a_profile_on_a_device_ip_does_not_list():
    result = network_preflight(healthy(connections=[con("Stale", "eth9")]), declared())
    assert result["problems"] == ["the profile Stale is active on eth9, which ip doesn't list"]


# Leftovers: the role's profiles the topology no longer declares


def test_a_leftover_bridge_with_a_vm_port_is_kept():
    o = healthy(
        dev("br-old", kind="bridge", mtu=9000),
        dev("vnet0", master="br-old"),
        dev("vlan4009", master="br-old"),
        connections=[own("autark8s-br-old", "br-old"), own("autark8s-vlan4009", "vlan4009", "vlan")],
    )
    assert network_preflight(o, declared())["kept"] == [
        {
            "name": "br-old",
            "profile": "autark8s-br-old",
            "uuid": "uuid-autark8s-br-old",
            "ports": ["vnet0"],
            "mtu": 9000,
            "addresses": [],
        }
    ]


@pytest.mark.parametrize(
    "connection, devices",
    [
        (own("autark8s-br-old", "br-old"), [dev("br-old", kind="bridge")]),
        (own("autark8s-br-old"), []),
        (own("autark8s-vlan4009", "vlan4009", "vlan"), [dev("vlan4009", kind="vlan")]),
    ],
    ids=["bridge without ports", "inactive bridge", "vlan"],
)
def test_a_leftover_without_vm_ports_is_deleted(connection, devices):
    o = healthy(*devices, connections=[connection])
    plan = network_plan(o, declared(), network_preflight(o, declared()))
    assert plan["steps"] == [{"action": "delete", "target": connection["name"], "uuid": connection["uuid"]}]
    assert plan["differences"] == [f"leftover profile {connection['name']}"]


@pytest.mark.parametrize(
    "connection, devices",
    [
        (con("br-old", "br-old", "bridge", filename=f"{CONN_DIR}/br-old.nmconnection"), [dev("br-old")]),
        (con("autark8s-br-old", "br-old", "bridge", filename="/run/autark8s-br-old.nmconnection"), [dev("br-old")]),
        (own("autark8s-eno2", "eno2", "ethernet"), [dev("eno2")]),
        (own("autark8s-eno2", "eno2"), [dev("eno2", physical=True)]),
        (own("autark8s-br-ci", "br-ci"), [dev("br-ci", kind="bridge", mtu=1400, stp=0)]),
    ],
    ids=["no prefix", "not the role's file", "not a bridge or vlan", "on a physical NIC", "declared"],
)
def test_a_profile_the_role_does_not_own_or_still_declares_is_no_leftover(connection, devices):
    o = healthy(*devices, dev("vnet0", master=connection["device"]), connections=[connection])
    d = declared(bridge(vlan=None))
    preflight = network_preflight(o, d)
    assert preflight["kept"] == []
    assert [s for s in network_plan(o, d, preflight)["steps"] if s["action"] == "delete"] == []


def test_a_role_file_nothing_loaded_and_no_bridge_declares_is_a_leftover():
    files = [
        f"{CONN_DIR}/autark8s-br-old.nmconnection",
        f"{CONN_DIR}/autark8s-vlan4001.nmconnection",
        "/loaded.nmconnection",
    ]
    devices, connections = built(bridge())
    connections = [c for c in connections if c["name"] != "autark8s-vlan4001"]
    devices = devices[:1]
    o = healthy(*devices, connections=[*connections, con("Loaded", filename="/loaded.nmconnection")], files=files)
    plan = network_plan(o, declared(bridge()), preflight_ok())
    assert plan["files"] == [f"{CONN_DIR}/autark8s-br-old.nmconnection"]


# network_plan: differences and steps


INITRAMFS = "/run/NetworkManager/system-connections/default_connection.nmconnection"
OLD_MAC = "AA:BB:CC:DD:EE:99"


def saved(name="uplink", mac="", interface="", addresses=f"{HOST}/24", autoconnect="yes"):
    """What nmcli prints of a saved profile."""
    return (
        f"connection.id:{name}\nconnection.uuid:uuid-{name}\nconnection.interface-name:{interface}\n"
        f"connection.autoconnect:{autoconnect}\n"
        f"802-3-ethernet.mac-address:{mac}\nipv4.addresses:{addresses}\n"
    )


def switch(active, *profiles, cmdline="ro rd.bootif=0 quiet\n"):
    seen = observed(uplink_dev(), connections=[active])
    return network_uplink_switch(seen, declared(), network_preflight(seen, declared()), list(profiles), cmdline)


def on_initramfs():
    return con("Wired Connection", "eno1", filename=INITRAMFS)


def on_saved():
    return con("uplink", "eno1", filename=f"{CONN_DIR}/uplink.nmconnection")


def test_saved_cards_are_the_ethernet_profiles_that_outlive_a_reboot():
    nmcli_type = con("uplink", type_="802-3-ethernet", filename=f"{CONN_DIR}/uplink.nmconnection")
    assert network_saved_cards(observed(connections=[on_initramfs(), nmcli_type, own("autark8s-br-ci")])) == [
        "uuid-uplink"
    ]


@pytest.mark.parametrize("mac", ["", UPLINK_MAC.upper()])
def test_switch_leaves_an_uplink_on_a_saved_profile_that_fits_its_card(mac):
    # A second saved profile with the address is no reason to stop a host that runs as it should.
    got = switch(on_saved(), saved(mac=mac), saved("second"))
    assert (got["needed"], got["problems"]) == (False, [])


@pytest.mark.parametrize(
    "active, profile, modify",
    [
        (on_initramfs(), saved(mac=OLD_MAC), True),
        (on_initramfs(), saved(interface="eno1"), True),
        (on_initramfs(), saved(mac=UPLINK_MAC.upper(), interface="enp9s0"), True),
        (on_initramfs(), saved(mac=UPLINK_MAC.upper()), False),
        (on_saved(), saved(mac=OLD_MAC), True),
    ],
)
def test_switch_to_the_saved_profile_with_the_hosts_address(active, profile, modify):
    got = switch(active, saved("other", addresses="192.0.2.7/24"), profile)
    assert (got["needed"], got["modify"], got["uuid"], got["problems"]) == (True, modify, "uuid-uplink", [])


@pytest.mark.parametrize(
    "profile, expected_fields",
    [
        (
            saved(mac=UPLINK_MAC.upper(), interface="enp9s0"),
            [{"name": "interface", "was": "enp9s0", "is": "none"}],
        ),
        (
            saved(interface="eno1"),
            [
                {"name": "mac", "was": "none", "is": UPLINK_MAC},
                {"name": "interface", "was": "eno1", "is": "none"},
            ],
        ),
        (
            saved(mac=OLD_MAC),
            [{"name": "mac", "was": OLD_MAC.lower(), "is": UPLINK_MAC}],
        ),
    ],
    ids=["clears interface only", "sets mac and clears interface", "updates mac only"],
)
def test_switch_report_lists_only_changed_profile_fields(profile, expected_fields):
    got = switch(on_initramfs(), profile)
    assert got["report"]["changes"] == [
        {
            "action": "update",
            "kind": "network_profile",
            "name": "uplink",
            "fields": expected_fields,
        },
        {
            "action": "switch",
            "kind": "uplink",
            "name": "eno1",
            "fields": [{"name": "profile", "was": "Wired Connection", "is": "uplink"}],
        },
    ]


@pytest.mark.parametrize("profiles", [[], [saved(mac=UPLINK_MAC)], [saved(mac=OLD_MAC)]])
@pytest.mark.parametrize("cmdline", ["ro quiet\n", "ro rd.bootif=01 xrd.bootif=0\n"])
def test_switch_leaves_a_runtime_profile_alone_on_a_boot_without_rd_bootif_0(profiles, cmdline):
    got = switch(on_initramfs(), *profiles, cmdline=cmdline)
    assert (got["needed"], got["uuid"], got["problems"]) == (False, "uuid-Wired Connection", [])


@pytest.mark.parametrize("active", [on_initramfs(), on_saved()])
def test_switch_refuses_a_profile_that_would_not_come_up_at_the_next_boot(active):
    got = switch(active, saved(mac=OLD_MAC, autoconnect="no"))
    assert got["needed"] is False
    assert len(got["problems"]) == 1
    assert "nmcli connection modify uuid uuid-uplink connection.autoconnect yes" in got["problems"][0]


def test_switch_leaves_a_fitting_profile_without_autoconnect_alone():
    got = switch(on_saved(), saved(mac=UPLINK_MAC, autoconnect="no"))
    assert (got["needed"], got["problems"]) == (False, [])


def test_switch_reads_each_address_of_a_profile():
    assert switch(on_initramfs(), saved(addresses=f"192.0.2.7/24, {HOST}/24"))["uuid"] == "uuid-uplink"


@pytest.mark.parametrize(
    "profiles, found",
    [
        ([], "no saved profile has the address 198.51.100.10. The network cards' saved profiles: none"),
        (
            [saved(addresses=f"{HOST}0/24")],
            "no saved profile has the address 198.51.100.10. The network cards' saved profiles: uplink (uuid-uplink)",
        ),
        (
            [saved(), saved("second")],
            "2 saved profiles have the address 198.51.100.10: uplink (uuid-uplink), second (uuid-second)",
        ),
    ],
)
def test_switch_refuses_when_the_saved_profile_is_not_clear(profiles, found):
    got = switch(on_initramfs(), *profiles)
    assert got["needed"] is False
    assert len(got["problems"]) == 1
    assert found in got["problems"][0]


def test_switch_verify_wants_the_uplink_on_that_profile():
    seen = observed(
        uplink_dev(), connections=[on_saved()], checkpoints=["/org/freedesktop/NetworkManager/Checkpoint/1"]
    )
    assert network_switch_verify(seen, declared(), "uuid-uplink") == []
    assert network_switch_verify(seen, declared(), "uuid-other") == [
        "the uplink eno1 runs on the profile uuid-uplink, not on uuid-other"
    ]


def test_plan_for_a_host_as_declared_needs_nothing():
    devices, connections = built(bridge())
    plan = network_plan(healthy(*devices, connections=connections), declared(bridge()), preflight_ok())
    assert (plan["needed"], plan["steps"], plan["files"], plan["differences"], plan["warnings"]) == (
        False,
        [],
        [],
        [],
        [],
    )


@pytest.mark.parametrize(
    "devices, connections, why",
    [
        ([], [], "br-ci is missing"),
        ([dev("br-ci", kind="bridge", mtu=1400, stp=0)], [], "br-ci is not active"),
        (
            [dev("br-ci", kind="dummy", mtu=1400, stp=0)],
            [own("autark8s-br-ci", "br-ci")],
            "br-ci is a dummy, not a bridge",
        ),
    ],
    ids=["missing", "inactive", "not a bridge"],
)
def test_plan_brings_up_a_bridge_that_is_not_built(devices, connections, why):
    plan = network_plan(healthy(*devices, connections=connections), declared(bridge(vlan=None)), preflight_ok())
    assert plan["differences"] == [why]
    assert plan["steps"] == [{"action": "up", "target": "br-ci", "profile": "autark8s-br-ci"}]


@pytest.mark.parametrize(
    "fields, why",
    [
        ({"inet": ["10.0.0.1/24"]}, "br-ci has 10.0.0.1/24, not no address"),
        ({"mtu": 1500}, "br-ci has MTU 1500, not 1400"),
        ({"stp": 1}, "br-ci has STP on"),
    ],
    ids=["address", "mtu", "stp"],
)
def test_plan_reapplies_a_bridge_whose_settings_drifted(fields, why):
    b = dev("br-ci", kind="bridge", mtu=1400, stp=0)
    b.update(fields)
    o = healthy(b, dev("vnet0", master="br-ci"), connections=[own("autark8s-br-ci", "br-ci")])
    plan = network_plan(o, declared(bridge(vlan=None)), preflight_ok())
    assert plan["differences"] == [why]
    assert plan["steps"] == [{"action": "reapply", "target": "br-ci", "port": None, "ports": ["vnet0"]}]


def test_plan_reapplies_a_bridge_listing_only_the_ports_the_role_does_not_own():
    devices, connections = built(bridge())
    devices[0]["mtu"] = 9000
    o = healthy(*devices, dev("vnet0", master="br-ci"), connections=connections)
    assert network_plan(o, declared(bridge()), preflight_ok())["steps"] == [
        {"action": "reapply", "target": "br-ci", "port": "vlan4001", "ports": ["vnet0"]}
    ]


def test_plan_does_not_reapply_a_bridge_it_brings_up():
    o = healthy(dev("br-ci", kind="dummy", mtu=1500, stp=1), connections=[own("autark8s-br-ci", "br-ci")])
    steps = network_plan(o, declared(bridge(vlan=None)), preflight_ok())["steps"]
    assert steps == [{"action": "up", "target": "br-ci", "profile": "autark8s-br-ci"}]


@pytest.mark.parametrize(
    "fields, why",
    [
        ({"vlan_id": 4002}, "vlan4001 has VLAN id 4002, not 4001"),
        ({"link": "eno2"}, "vlan4001 has lower device eno2, not the uplink eno1"),
        ({"master": None}, "vlan4001 has master None, not br-ci"),
        ({"mtu": 1500}, "vlan4001 has MTU 1500, not 1400"),
    ],
    ids=["vlan id", "lower device", "master", "mtu"],
)
def test_plan_brings_up_a_vlan_port_that_differs(fields, why):
    devices, connections = built(bridge())
    devices[1].update(fields)
    plan = network_plan(healthy(*devices, connections=connections), declared(bridge()), preflight_ok())
    assert plan["differences"] == [why]
    assert plan["steps"] == [{"action": "up", "target": "vlan4001", "profile": "autark8s-vlan4001"}]


@pytest.mark.parametrize("active", [False, True], ids=["missing", "inactive"])
def test_plan_brings_up_a_vlan_port_that_is_not_built(active):
    devices, connections = built(bridge())
    if active:
        connections = connections[:1]
    else:
        devices, connections = devices[:1], connections[:1]
    plan = network_plan(healthy(*devices, connections=connections), declared(bridge()), preflight_ok())
    assert plan["differences"] == [f"vlan4001 is {'not active' if active else 'missing'}"]
    assert plan["steps"] == [{"action": "up", "target": "vlan4001", "profile": "autark8s-vlan4001"}]


def test_plan_brings_a_port_up_after_its_bridge_comes_up():
    devices, connections = built(bridge())
    devices[0]["kind"] = "dummy"
    steps = network_plan(healthy(*devices, connections=connections), declared(bridge()), preflight_ok())["steps"]
    assert steps == [
        {"action": "up", "target": "br-ci", "profile": "autark8s-br-ci"},
        {"action": "up", "target": "vlan4001", "profile": "autark8s-vlan4001"},
    ]


def test_plan_reapplies_an_active_bridge_whose_profile_changed():
    devices, connections = built(bridge(vlan=None))
    plan = network_plan(
        healthy(*devices, connections=connections),
        declared(bridge(vlan=None)),
        preflight_ok(),
        changed=["autark8s-br-ci"],
    )
    assert plan["differences"] == ["the profile autark8s-br-ci changed"]
    assert plan["steps"] == [{"action": "reapply", "target": "br-ci", "port": None, "ports": []}]


def test_plan_brings_up_a_port_whose_profile_changed():
    devices, connections = built(bridge())
    plan = network_plan(
        healthy(*devices, connections=connections), declared(bridge()), preflight_ok(), changed=["autark8s-vlan4001"]
    )
    assert plan["steps"] == [{"action": "up", "target": "vlan4001", "profile": "autark8s-vlan4001"}]


def kept_bridge(inet=()):
    k = {"name": "br-old", "profile": "autark8s-br-old", "uuid": "u", "ports": ["vnet0"], "mtu": 1500, "addresses": []}
    return k, dev("br-old", kind="bridge", inet=list(inet))


def test_plan_strips_a_kept_bridge_that_still_has_addresses():
    k, d = kept_bridge(inet=["10.0.0.1/24"])
    plan = network_plan(healthy(d), declared(), preflight_ok([k]))
    assert plan["steps"] == [{"action": "strip", "target": "br-old", "ports": ["vnet0"]}]
    assert plan["differences"] == ["br-old, kept for its ports vnet0, still has 10.0.0.1/24"]
    assert plan["warnings"] == ["br-old is kept, stripped of its addresses, because ports are still attached: vnet0"]


def test_plan_strips_a_kept_bridge_whose_profile_changed():
    k, d = kept_bridge()
    assert network_plan(healthy(d), declared(), preflight_ok([k]), changed=["autark8s-br-old"])["steps"] == [
        {"action": "strip", "target": "br-old", "ports": ["vnet0"]}
    ]


def test_plan_leaves_a_clean_kept_bridge_alone_but_warns():
    k, d = kept_bridge()
    plan = network_plan(healthy(d), declared(), preflight_ok([k]))
    assert plan["steps"] == []
    assert plan["warnings"] == ["br-old is kept, stripped of its addresses, because ports are still attached: vnet0"]


def test_plan_orders_strip_delete_reapply_then_up_bridges_before_ports():
    k, kept_dev = kept_bridge(inet=["10.0.0.1/24"])
    a, b = bridge("br-a", 4001), bridge("br-b", 4002)
    a_devices, a_connections = built(a)
    a_devices[0]["mtu"] = 9000
    o = healthy(
        kept_dev,
        *a_devices,
        dev("vlan4009", kind="vlan"),
        connections=[*a_connections, own("autark8s-vlan4009", "vlan4009", "vlan")],
    )
    plan = network_plan(o, declared(a, b), preflight_ok([k]))
    assert [(s["action"], s["target"]) for s in plan["steps"]] == [
        ("strip", "br-old"),
        ("delete", "autark8s-vlan4009"),
        ("reapply", "br-a"),
        ("up", "br-b"),
        ("up", "vlan4002"),
    ]


def test_plan_allows_more_time_for_each_step():
    devices, connections = built(bridge())
    o = healthy(*devices, connections=connections)
    timeouts = [
        network_plan(o, declared(bridge()), preflight_ok(), changed=changed)["timeout"]
        for changed in ([], ["autark8s-vlan4001"], ["autark8s-br-ci", "autark8s-vlan4001"])
    ]
    assert timeouts[0] < timeouts[1] < timeouts[2]


# network_verify


def test_verify_leaves_unloaded_files_to_conform_but_reports_the_rest():
    o = healthy(files=[f"{CONN_DIR}/autark8s-br-old.nmconnection"])
    assert network_verify(o, declared(bridge(vlan=None)), preflight_ok()) == ["br-ci is missing"]


def test_verify_reports_a_default_route_off_the_uplink():
    assert network_verify(healthy(default_dev="eno2"), declared(), preflight_ok()) == [
        "the default route is on eno2, not on the uplink eno1"
    ]


# network_checkpoint


def test_checkpoint_is_the_path_busctl_prints():
    assert (
        network_checkpoint('o "/org/freedesktop/NetworkManager/Checkpoint/12"')
        == "/org/freedesktop/NetworkManager/Checkpoint/12"
    )


@pytest.mark.parametrize("output", [None, "", 'o "/org/freedesktop/NetworkManager/Device/1"'])
def test_checkpoint_without_a_path_fails(output):
    with pytest.raises(ValueError, match="no checkpoint path"):
        network_checkpoint(output)


# network_unlock_line

OLD = f"ip={HOST}::198.51.100.1:255.255.255.0::enp0s4:none"
NEW = f"ip={HOST}::198.51.100.1:255.255.255.0:::none BOOTIF=01-aa-bb-cc-dd-ee-01"
LUKS = "rd.luks.uuid=0a1b"
UNTOUCHED = {
    "args": None,
    "remove": [],
    "change": False,
    "rebuild_cmdline": False,
    "lines": [],
    "notes": [],
    "problems": [],
    "report": {"changes": [], "incomplete": [], "warnings": [], "errors": []},
}


def boot(*entries, default=None, cmdline=None, luks=LUKS, quote='"'):
    """What the role reads: grubby's list of the entries, /etc/default/grub and /etc/kernel/cmdline."""
    info = "".join(
        f'index={n}\nkernel="/boot/vmlinuz-{n}"\nargs="{luks} {args}"\nroot="/dev/mapper/system-root"\n'
        for n, args in enumerate(entries)
    )
    grub = "" if default is None else f"GRUB_TIMEOUT=1\nGRUB_CMDLINE_LINUX={quote}{default}{quote}\n"
    return {"entries": info, "default_grub": grub, "cmdline": cmdline}


def unlock(read):
    return network_unlock_line(read, UPLINK_MAC.upper(), HOST)


def everywhere(line):
    return boot(f"ro {line}", f"ro {line}", default=line, cmdline=f"root=/dev/mapper/system-root ro {line}\n")


def test_unlock_takes_the_cards_name_out_and_adds_its_mac():
    got = unlock(everywhere(f"rd.neednet=1 {OLD} psi=1"))
    assert got == {
        **UNTOUCHED,
        "args": NEW,
        "change": True,
        "lines": [f"{LUKS} ro rd.neednet=1 psi=1 {NEW}"],
        "report": {
            "changes": [
                {
                    "action": "update",
                    "kind": "kernel_args",
                    "name": "unlock",
                    "fields": [{"name": "address", "is": HOST}, {"name": "mac", "is": UPLINK_MAC}],
                }
            ],
            "incomplete": [],
            "warnings": [],
            "errors": [],
        },
    }


def test_unlock_changes_nothing_when_every_place_holds_the_line():
    got = unlock(everywhere(f"rd.neednet=1 {NEW}"))
    assert (got["args"], got["change"], got["problems"]) == (NEW, False, [])


@pytest.mark.parametrize(
    "read",
    [
        boot(f"ro {OLD}", f"ro {NEW}", default=NEW, cmdline=f"root=/dev/a {NEW}"),
        boot(f"ro {NEW}", default=OLD, cmdline=f"root=/dev/a {NEW}"),
        boot(f"ro {NEW}", default=NEW, cmdline=f"root=/dev/a {OLD}"),
        boot(f"ro {NEW}", "ro quiet", default=NEW, cmdline=f"root=/dev/a {NEW}"),
        boot(f"ro {NEW} BOOTIF=01-aa-bb-cc-dd-ee-02", default=NEW, cmdline=f"root=/dev/a {NEW}"),
        boot(f"ro {NEW.split()[0]}", default=NEW, cmdline=f"root=/dev/a {NEW}"),
        boot(f"ro {NEW} {OLD}", default=NEW, cmdline=f"root=/dev/a {NEW}"),
    ],
    ids=["one entry old", "default old", "cmdline old", "an entry without it", "two MACs", "no MAC", "both lines"],
)
def test_unlock_changes_the_line_when_one_place_differs(read):
    got = unlock(read)
    assert (got["args"], got["change"], got["rebuild_cmdline"], got["problems"]) == (NEW, True, False, [])


@pytest.mark.parametrize(
    "cmdline",
    ["", "\n", NEW, f"rd.neednet=1 {OLD}", f"rd.neednet rd.bootif=0 bootif=01-aa-bb-cc-dd-ee-02 {NEW}"],
    ids=["empty", "a newline", "the new line", "the old line", "each argument it may hold"],
)
def test_unlock_has_a_kernel_cmdline_that_holds_only_the_network_rebuilt(cmdline):
    got = unlock(boot(f"ro {NEW}", default=NEW, cmdline=cmdline))
    assert (got["change"], got["rebuild_cmdline"], got["notes"]) == (True, True, [])


@pytest.mark.parametrize(
    "own", ["quiet", "rd.neednet.extra=1", "rd.neednet=2", "ip", "BOOTIF", "root=", "quiet root=", "xroot=/dev/a"]
)
def test_unlock_keeps_a_kernel_cmdline_with_options_of_its_own_and_says_that_it_names_no_root(own):
    got = unlock(boot(f"ro {NEW}", default=NEW, cmdline=f"{own} {NEW}\n"))
    assert (got["change"], got["rebuild_cmdline"]) == (False, False)
    assert len(got["notes"]) == 1
    assert got["notes"][0].startswith("/etc/kernel/cmdline names no root=, so a kernel installed later may not boot")


@pytest.mark.parametrize("quote", ['"', "'", ""], ids=["double quotes", "single quotes", "no quotes"])
@pytest.mark.parametrize("default", ["", " "], ids=["empty", "a space"])
def test_unlock_does_not_count_an_empty_default_which_grubby_leaves(quote, default):
    assert unlock(boot(f"ro {NEW}", default=default, quote=quote))["change"] is False


def test_unlock_reads_a_default_in_single_quotes():
    assert unlock(boot(f"ro {NEW}", default=NEW, quote="'"))["change"] is False
    assert unlock(boot(f"ro {NEW}", default=OLD, quote="'"))["change"] is True


@pytest.mark.parametrize(
    ("more", "key"),
    [("bootif=01-aa-bb-cc-dd-ee-02", "bootif"), ("rd.bootif=0", "rd.bootif")],
    ids=["a lowercase bootif", "BOOTIF switched off"],
)
def test_unlock_takes_out_what_overrides_the_mac(more, key):
    got = unlock(boot(f"ro {NEW} {more}", f"ro {NEW}", default=NEW))
    assert (got["args"], got["remove"], got["change"]) == (NEW, [key], True)
    assert got["lines"] == [f"{LUKS} ro {NEW}"]


def test_unlock_needs_neither_file():
    assert unlock(boot(f"ro {NEW}"))["change"] is False


def test_unlock_keeps_a_hostname_and_a_setting_after_the_method():
    got = unlock(boot(f"ip={HOST}::198.51.100.1:255.255.255.0:host-1:eno1:none:9000"))
    assert got["args"].split()[0] == f"ip={HOST}::198.51.100.1:255.255.255.0:host-1::none:9000"


@pytest.mark.parametrize("name", ["rd.luks.uuid", "rd.luks.name", "luks.uuid", "luks.name"])
def test_unlock_changes_a_host_by_each_argument_that_opens_a_volume(name):
    assert unlock(boot(f"ro {OLD}", luks=f"{name}=0a1b"))["change"] is True


def test_unlock_leaves_a_host_without_remote_unlock_alone():
    assert unlock(boot("ro quiet", default="quiet", cmdline="")) == UNTOUCHED


def test_unlock_leaves_an_unencrypted_host_with_a_static_address_alone():
    assert unlock(boot(f"ro {OLD}", default=OLD, cmdline="", luks="")) == UNTOUCHED


@pytest.mark.parametrize("line", ["ip=dhcp", "ip=eno1:dhcp", "ip=[2001:db8::2]::[2001:db8::1]:64::eno1:none"])
def test_unlock_leaves_a_line_of_another_form_alone_and_says_so(line):
    got = unlock(everywhere(line))
    assert {**got, "notes": [], "report": {**got["report"], "warnings": []}} == UNTOUCHED
    assert len(got["notes"]) == 1
    assert line in got["notes"][0]


def test_unlock_refuses_an_address_that_is_not_the_hosts_and_gives_the_command():
    got = unlock(everywhere(OLD.replace(HOST, "198.51.100.99")))
    assert (got["args"], got["change"]) == (None, False)
    assert got["problems"] == [
        f"the kernels' command lines give the initramfs 198.51.100.99, and the host has {HOST}: if the gateway and the "
        f"netmask are right, run grubby --update-kernel=ALL --args='{NEW}' on the host, then run this again"
    ]


def test_unlock_refuses_boot_entries_that_disagree_and_gives_a_command_for_each():
    got = unlock(boot(f"ro {OLD}", f"ro {OLD.replace('100.1:', '100.2:')}"))
    assert (got["args"], got["change"]) == (None, False)
    assert len(got["problems"]) == 1
    assert got["problems"][0].startswith("the kernels' command lines hold different networks: ")
    for line in (NEW, NEW.replace("100.1:", "100.2:")):
        assert f"grubby --update-kernel=ALL --args='{line}'" in got["problems"][0]


# network_unlock_problems


def profile(name="default_connection", ethernet=f"mac-address={UPLINK_MAC.upper()}", address=f"{HOST}/24", more=""):
    """A profile as nm-initrd-generator prints it."""
    return (
        f"\n*** Connection '{name}' ***\n\n[connection]\nid=x\ntype=ethernet\n{more}\n[ethernet]\n{ethernet}\n\n"
        f"[ipv4]\naddress1={address}\ngateway=198.51.100.1\nmethod=manual\n"
    )


CONFIGURATION = "\n*** Configuration '15-carrier-timeout.conf' ***\n\n[device-15-carrier-timeout]\nmatch-device=*\n"


def test_a_line_that_gives_the_uplinks_mac_the_hosts_address_has_no_problem():
    assert network_unlock_problems(CONFIGURATION + profile(), UPLINK_MAC, HOST) == []


@pytest.mark.parametrize(
    "printed",
    [
        "",
        CONFIGURATION,
        profile() + profile("second"),
        profile(ethernet=""),
        profile(ethernet="mac-address=aa:bb:cc:dd:ee:02"),
        profile(address="198.51.100.99/24"),
        profile(more="interface-name=eno1\n"),
    ],
    ids=["nothing", "no profile", "two profiles", "no MAC", "another MAC", "another address", "a card's name"],
)
def test_a_line_the_generator_reads_otherwise_is_a_problem(printed):
    got = network_unlock_problems(printed, UPLINK_MAC, HOST)
    assert len(got) == 1
    assert got[0].startswith("the host's nm-initrd-generator")


def test_unlock_report_omits_cmdline_contents_while_keeping_file_and_remedy():
    from ansible_collections.autark8s.host.plugins.plugin_utils.host_report import MARKER_VAR, HostReportBuilder

    canary = "CANARY_SECRET_CMDLINE_42"
    got = unlock(boot(f"ro {NEW}", default=NEW, cmdline=f"{NEW} agent.token={canary}"))
    assert canary in got["notes"][0]

    builder = HostReportBuilder(required_parts=())
    builder.on_ok(
        host="host-1",
        task_id="unlock",
        module="ansible.builtin.set_fact",
        task_name="network : unlock",
        role="network",
        task_args={},
        task_vars={MARKER_VAR: {"part": "network_unlock", "fact": "network_unlock"}},
        task_no_log=False,
        changed=False,
        result={"ansible_facts": {"network_unlock": got}},
    )
    report = builder.build("host-1")
    serialized = json.dumps(report)
    assert report["ok"] is True
    assert canary not in serialized
    assert any("/etc/kernel/cmdline" in w and "grubby --info=DEFAULT" in w for w in report["warnings"])

    non_static = unlock(everywhere(f"ip=dhcp:{canary}"))
    assert canary in non_static["notes"][0]
    assert canary not in json.dumps(non_static["report"])
    assert any("non-static ip=" in w for w in non_static["report"]["warnings"])

    wrong_ip = unlock(everywhere(f"{OLD}:{canary}".replace(HOST, "198.51.100.99")))
    assert canary in wrong_ip["problems"][0]
    assert canary not in json.dumps(wrong_ip["report"])
    assert any("198.51.100.99" in e and "grubby --update-kernel=ALL" in e for e in wrong_ip["report"]["errors"])

    canary_tail = "CANARY_TAIL_TOKEN"
    canary_host = "CANARY_HOSTNAME"
    matching = unlock(everywhere(f"ip={HOST}::198.51.100.1:255.255.255.0:{canary_host}:eno1:none:{canary_tail}"))
    assert matching["change"] is True
    assert canary_tail in matching["args"]
    assert canary_host in matching["args"]

    ok_builder = HostReportBuilder(required_parts=())
    ok_builder.on_ok(
        host="host-1",
        task_id="unlock-ok",
        module="ansible.builtin.set_fact",
        task_name="network : unlock",
        role="network",
        task_args={},
        task_vars={MARKER_VAR: {"part": "network_unlock", "fact": "network_unlock"}},
        task_no_log=False,
        changed=False,
        result={"ansible_facts": {"network_unlock": matching}},
    )
    ok_report = ok_builder.build("host-1")
    ok_serialized = json.dumps(ok_report)
    assert ok_report["ok"] is True
    assert canary_tail not in ok_serialized
    assert canary_host not in ok_serialized
    assert ok_report["changes"] == [
        {
            "action": "update",
            "kind": "kernel_args",
            "name": "unlock",
            "fields": [
                {"name": "address", "is": HOST},
                {"name": "mac", "is": UPLINK_MAC},
            ],
        }
    ]
