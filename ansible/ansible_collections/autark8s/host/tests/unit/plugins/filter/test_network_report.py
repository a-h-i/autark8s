# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests for the network role's normalized host report output."""

import pytest
from ansible_collections.autark8s.host.plugins.filter.network import (
    network_bridges,
    network_plan,
    network_plan_changes,
    network_preflight,
    network_unlock_line,
    network_uplink_switch,
)
from ansible_collections.autark8s.host.tests.unit.plugins.filter.test_network import (
    CONN_DIR,
    HOST,
    UPLINK_MAC,
    con,
    dev,
    healthy,
    observed,
    own,
    uplink_dev,
)


def _declared(*clusters):
    return {
        "bridges": network_bridges(list(clusters)),
        "uplink_mac": UPLINK_MAC,
        "ansible_host": HOST,
        "connections_dir": CONN_DIR,
    }


def test_network_plan_reports_bridge_vlan_reapply_delete_and_strip():
    decl = _declared({"bridge": "br-a", "vlan": 4000, "mtu": 1400}, {"bridge": "br-b", "vlan": None, "mtu": 1500})
    obs = healthy(
        dev("br-b", kind="bridge", mtu=1500, stp=0, inet=["10.0.0.1/24"]),
        dev("br-old", kind="bridge", mtu=1500, stp=0, inet=["10.0.9.1/24"]),
        dev("vnet0", master="br-old"),
        connections=[
            own("autark8s-br-b", "br-b", "bridge"),
            own("autark8s-br-old", "br-old", "bridge"),
            own("autark8s-br-unused", None, "bridge"),
        ],
    )
    pre = network_preflight(obs, decl)
    assert pre["report"]["errors"] == []
    result = network_plan(obs, decl, pre)
    rep = result["report"]
    assert rep["errors"] == []
    assert rep["incomplete"] == []
    assert len(rep["warnings"]) == 1
    assert "br-old" in rep["warnings"][0]
    assert rep["changes"] == [
        {"action": "strip", "kind": "bridge", "name": "br-old", "fields": [{"name": "ports", "is": "vnet0"}]},
        {"action": "remove", "kind": "network_profile", "name": "autark8s-br-unused"},
        {"action": "reapply", "kind": "bridge", "name": "br-b"},
        {
            "action": "activate",
            "kind": "bridge",
            "name": "br-a",
            "fields": [{"name": "profile", "is": "autark8s-br-a"}],
        },
        {
            "action": "activate",
            "kind": "vlan",
            "name": "vlan4000",
            "fields": [{"name": "profile", "is": "autark8s-vlan4000"}],
        },
    ]


def test_network_plan_changes_raises_on_unknown_step():
    with pytest.raises(ValueError, match="unknown network step action"):
        network_plan_changes([{"action": "bogus", "target": "br-a"}])


def test_network_preflight_problems_go_into_report_errors():
    decl = _declared({"bridge": "br-a", "vlan": None, "mtu": 1500})
    obs = observed(uplink_dev(perm_mac="00:00:00:00:00:01"), connections=[con("Wired", "eno1")])
    pre = network_preflight(obs, decl)
    assert pre["problems"]
    assert pre["report"]["errors"] == pre["problems"]
    assert pre["report"]["changes"] == []


def test_network_uplink_switch_reports_profile_update_and_switch():
    decl = _declared()
    obs = observed(
        uplink_dev(),
        connections=[
            con("initrd", "eno1", uuid="uuid-rt", filename="/run/NetworkManager/system-connections/initrd.nmconnection")
        ],
    )
    pre = network_preflight(obs, decl)
    saved = [
        "\n".join(
            [
                "connection.id:uplink",
                "connection.uuid:uuid-saved",
                "connection.interface-name:",
                "connection.autoconnect:yes",
                "802-3-ethernet.mac-address:11:22:33:44:55:66",
                f"ipv4.addresses:{HOST}/24",
            ]
        )
    ]
    res = network_uplink_switch(obs, decl, pre, saved, "root=/dev/mapper/root rd.bootif=0")
    assert res["needed"] is True
    assert res["report"] == {
        "changes": [
            {
                "action": "update",
                "kind": "network_profile",
                "name": "uplink",
                "fields": [{"name": "mac", "was": "11:22:33:44:55:66", "is": UPLINK_MAC}],
            },
            {
                "action": "switch",
                "kind": "uplink",
                "name": "eno1",
                "fields": [{"name": "profile", "was": "initrd", "is": "uplink"}],
            },
        ],
        "incomplete": [],
        "warnings": [],
        "errors": [],
    }


def test_network_unlock_line_reports_kernel_args_change_and_warnings():
    read = {
        "entries": f'args="ro rd.luks.uuid=abc ip={HOST}::198.51.100.1:255.255.255.0::eno1:none rd.bootif=0"\n',
        "default_grub": "",
        "cmdline": None,
    }
    res = network_unlock_line(read, UPLINK_MAC, HOST)
    assert res["change"] is True
    assert res["report"] == {
        "changes": [
            {
                "action": "update",
                "kind": "kernel_args",
                "name": "unlock",
                "fields": [
                    {
                        "name": "args",
                        "is": f"ip={HOST}::198.51.100.1:255.255.255.0:::none BOOTIF=01-aa-bb-cc-dd-ee-01",
                    },
                    {"name": "remove", "was": "rd.bootif"},
                ],
            }
        ],
        "incomplete": [],
        "warnings": [],
        "errors": [],
    }

    dhcp = {
        "entries": 'args="ro rd.luks.uuid=abc ip=dhcp"\n',
        "default_grub": "",
        "cmdline": None,
    }
    res_dhcp = network_unlock_line(dhcp, UPLINK_MAC, HOST)
    assert res_dhcp["report"]["changes"] == []
    assert res_dhcp["notes"] == [
        "The kernels' command lines hold ip=dhcp, which this role doesn't change. "
        "If that names a network card, a change of hardware can end the remote unlock."
    ]
    assert res_dhcp["report"]["warnings"] == [
        "The kernels' command lines hold non-static ip= arguments, which this role doesn't change. "
        "If that names a network card, a change of hardware can end the remote unlock."
    ]
