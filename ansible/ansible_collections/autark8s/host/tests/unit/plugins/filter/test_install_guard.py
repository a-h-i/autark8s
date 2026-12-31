# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the install playbook's filters: the guards that decide whether a server may be erased and installed."""

import copy
import json

import pytest

from ansible_collections.autark8s.host.plugins.filter.install_guard import (
    install_collect,
    install_commands,
    install_guard,
    install_host_key,
    install_passphrase_errors,
)

MAC = "aa:bb:cc:dd:ee:01"
HOST = "198.51.100.10"
GIB = 2**30
A, B = "nvme-A", "nvme-B"
DEV_A, DEV_B = "/dev/nvme0n1", "/dev/nvme1n1"
KEY = "AAAAC3NzaC1lZDI1NTE5AAAAI" + "A" * 43


def disk(name, size=512 * GIB, children=(), **kw):
    return {"name": name, "type": "disk", "size": size, "children": list(children), **kw}


def part(name, **kw):
    return {"name": name, "type": "part", "mountpoint": None, **kw}


def outputs():
    """What a server ready to install prints: running from memory, two drives, one uplink."""
    return {
        "root": "rootfs rootfs",
        "tools": "checked",
        "kexec": "kexec_load_disabled 0\nkexec_load_limit_reboot -1\nchecked",
        "firmware": "uefi",
        "bootorder": " 07 00 00 00 01 00 02 00\n",
        "lsblk": {
            "blockdevices": [
                disk(DEV_A, children=[part(DEV_A + "p1", fstype="ext4"), part(DEV_A + "p2")]),
                disk(DEV_B),
            ]
        },
        "by-id": f"{A} {DEV_A}\n\n{B} {DEV_B}\n",
        "nics": "/sys/class/net/eno1\n",
        "addr": [{"ifname": "eno1", "address": MAC, "addr_info": [{"family": "inet", "local": HOST, "prefixlen": 26}]}],
        "route": [{"dev": "eno1", "gateway": "198.51.100.1"}],
        "resolv": "nameserver 185.12.64.1\n",
        "pvs": {"report": [{"pv": []}]},
        "processes": {"rc": 1, "stdout": ""},
    }


def observed(**changes):
    """An observation of outputs() with changes; a value is the stdout of a command that exits 0, or its whole result."""
    out = outputs()
    out.update(changes)
    commands = {}
    for key, value in out.items():
        if isinstance(value, dict) and "rc" in value:
            commands[key] = value
        elif value is not None:
            commands[key] = {"rc": 0, "stdout": value if isinstance(value, str) else json.dumps(value)}
    return {"commands": commands}


def declared(**changes):
    """A host file with two drives, the system on the first."""
    d = {
        "hardware_drives": [A, B],
        "uplink_mac": MAC,
        "ansible_host": HOST,
        "storage": {"system": {"on": A, "boot_gib": 1, "root_gib": 30}},
        "clusters": [],
    }
    d.update(changes)
    return d


def mirror(**system):
    return {
        "arrays": {"md-sys": {"drives": [A, B]}},
        "system": {"on": "md-sys", "boot_gib": 1, "root_gib": 30, **system},
    }


def guard(observation=None, host=None):
    """The guard's result, checked against the invariant on what it may destroy and erase."""
    observation, host = observation or observed(), host or declared()
    result = install_guard(observation, host)
    assert_destroys_only_the_system(observation, host, result)
    return result


def assert_destroys_only_the_system(observation, host, result):
    """The targets are the system drives in order, the destroys only they and what is under them, and no erase is one."""
    cmds = observation["commands"]
    try:
        disks = {d["name"]: d for d in json.loads(cmds["lsblk"]["stdout"])["blockdevices"]}
        links = dict(line.split(" ", 1) for line in cmds["by-id"]["stdout"].splitlines() if " " in line)
    except (KeyError, TypeError, ValueError):
        disks, links = {}, {}
    storage = host.get("storage") or {}
    on = (storage.get("system") or {}).get("on")
    array = (storage.get("arrays") or {}).get(on)
    devices = [links.get(i, "").strip() for i in (array["drives"] if isinstance(array, dict) else [on] if on else [])]

    def tree(node):
        return [node["name"]] + [n for c in node.get("children") or [] for n in tree(c)]

    system = {n for d in devices if d in disks for n in tree(disks[d])}
    targets = [t["device"] for t in result["targets"]]
    assert not targets or targets == devices
    assert set(result["destroys"]) <= system
    assert not {e["device"] for e in result["erases"]} & system
    if result["ok"]:
        assert set(result["destroys"]) == system and all(d in system for d in devices)


def errors(observation=None, host=None):
    return guard(observation, host)["errors"]


def notes(observation=None, host=None):
    return guard(observation, host)["notes"]


# A server ready to install


def test_a_server_ready_to_install_passes_every_guard():
    result = guard()
    assert (result["ok"], result["errors"]) == (True, [])
    assert result["targets"] == [{"id": A, "device": DEV_A}]
    assert result["destroys"] == [DEV_A, DEV_A + "p1", DEV_A + "p2"]
    assert result["erases"] == [{"id": B, "device": DEV_B}]


def test_the_facts_are_what_the_kickstart_needs():
    assert guard()["facts"] == {
        "firmware": "uefi",
        "uplink": {
            "name": "eno1",
            "mac": MAC,
            "address": HOST,
            "prefix": 26,
            "netmask": "255.255.255.192",
            "gateway": "198.51.100.1",
            "dns": ["185.12.64.1"],
        },
        "boot_order": ["0001", "0002"],
    }


# Reading the observation


def test_a_missing_observation_fails_naming_its_command():
    commands = observed()
    del commands["commands"]["resolv"]
    result = guard(commands)
    assert result["ok"] is False
    assert result["errors"] == ["observation resolv is missing: cat /etc/resolv.conf"]


def test_a_failed_command_fails_with_its_exit_code_and_first_stderr_line():
    result = errors(observed(resolv={"rc": 1, "stdout": "", "stderr": "cat: /etc/resolv.conf: No such file\nmore"}))
    assert result == [
        "observation resolv failed with exit code 1: cat /etc/resolv.conf (stderr: cat: /etc/resolv.conf: No such file)"
    ]


@pytest.mark.parametrize("key", [k for k in outputs() if k not in ("root", "pvs")])
def test_a_command_that_failed_never_lets_the_install_through(key):
    result = guard(observed(**{key: {"rc": 2, "stdout": ""}}))
    assert result["ok"] is False
    assert any(e.startswith(f"observation {key} failed with exit code 2: ") for e in result["errors"])


@pytest.mark.parametrize(
    "result, why",
    [
        ({"rc": 0, "stdout": "  \n"}, "printed nothing"),
        ({"rc": "0", "stdout": "nameserver 192.0.2.1"}, "isn't in its format"),
        ({"rc": 0}, "isn't in its format"),
    ],
    ids=["blank", "rc not a number", "no stdout"],
)
def test_an_unreadable_output_fails(result, why):
    assert errors(observed(resolv=result)) == [f"observation resolv {why}: cat /etc/resolv.conf"]


@pytest.mark.parametrize("stdout", ["not json", '"a string"'], ids=["not json", "a scalar"])
def test_a_json_output_that_is_not_an_object_or_list_fails(stdout):
    assert errors(observed(route=stdout)) == ["observation route isn't in its format: ip -j route show default"]


@pytest.mark.parametrize(
    "key, value, command",
    [
        ("lsblk", {"devices": []}, "lsblk --json --bytes --paths -o NAME,TYPE,SIZE,FSTYPE,MOUNTPOINT"),
        ("addr", {"ifname": "eno1"}, "ip -j -d addr show"),
        ("route", {"dev": "eno1"}, "ip -j route show default"),
    ],
)
def test_json_of_the_wrong_shape_fails(key, value, command):
    assert f"observation {key} isn't in its format: {command}" in errors(observed(**{key: value}))


# G2: the running system


@pytest.mark.parametrize("source", ["/dev/sda2", "/dev/nvme0n1p2", "/dev/mapper/root"])
def test_a_server_running_from_a_drive_is_information(source):
    result = guard(observed(root=f"{source} ext4"))
    assert result["ok"] is True
    assert f"/ is {source}, a block device: the server runs an installed system" in result["notes"]


@pytest.mark.parametrize(
    "kexec, problem",
    [
        (
            "kexec_load_disabled 1\nkexec_load_limit_reboot -1\nchecked",
            "has kexec switched off: kernel.kexec_load_disabled is 1",
        ),
        (
            "kexec_load_disabled 0\nkexec_load_limit_reboot 0\nchecked",
            "loads no other kernel: kernel.kexec_load_limit_reboot is 0",
        ),
        ("checked", "has no kexec: /proc/sys/kernel/kexec_load_disabled isn't there"),
    ],
    ids=["switched off", "no load left", "not built in"],
)
def test_a_kernel_that_will_not_load_the_installer_is_refused(kexec, problem):
    result = guard(observed(kexec=kexec))
    assert result["ok"] is False
    assert result["errors"] == [f"G2 running system: the kernel {problem}"]


@pytest.mark.parametrize(
    "kexec", ["kexec_load_disabled 0\nchecked", "kexec_load_disabled 0\nkexec_load_limit_reboot 3\nchecked"]
)
def test_a_kernel_with_kexec_on_passes(kexec):
    assert guard(observed(kexec=kexec))["ok"] is True


@pytest.mark.parametrize("kexec", ["kexec_load_disabled 0", "kexec_load_disabled\nchecked"])
def test_a_kexec_check_that_is_not_in_its_format_fails(kexec):
    result = guard(observed(kexec=kexec))
    assert result["ok"] is False
    assert result["errors"][0].startswith("observation kexec isn't in its format: for f in kexec_load_disabled")


@pytest.mark.parametrize("root", ["rootfs rootfs", "tmpfs tmpfs", "overlay overlay"])
def test_a_server_running_from_memory_passes(root):
    assert errors(observed(root=root)) == []


def test_missing_tools_are_refused():
    assert errors(observed(tools="curl\nsha256sum\nchecked")) == [
        "G2 running system: curl isn't on the server",
        "G2 running system: sha256sum isn't on the server",
    ]


def test_a_server_with_every_tool_gets_no_package():
    result = guard(observed(tools="+apt-get\nchecked"))
    assert result["errors"] == []
    assert (result["packages"], result["package_manager"]) == ([], None)
    assert not [n for n in result["notes"] if "the install adds" in n]


def test_a_missing_tool_is_a_note_where_apt_get_can_add_its_package():
    result = guard(observed(tools="kexec\n+apt-get\nchecked"))
    assert result["ok"] is True
    assert "kexec isn't on the server: the install adds kexec-tools with apt-get" in result["notes"]
    assert (result["packages"], result["package_manager"]) == (["kexec-tools"], "apt-get")


@pytest.mark.parametrize(
    "manager, packages",
    [
        ("apt-get", ["kexec-tools", "curl", "coreutils"]),
        ("dnf", ["kexec-tools", "curl", "coreutils"]),
    ],
)
def test_every_missing_tool_is_added_with_the_servers_package_manager(manager, packages):
    result = guard(observed(tools=f"kexec\ncurl\nsha256sum\n+{manager}\nchecked"))
    assert result["ok"] is True
    assert (result["packages"], result["package_manager"]) == (packages, manager)
    assert (
        f"kexec, curl, sha256sum aren't on the server: the install adds {', '.join(packages)} with {manager}"
    ) in result["notes"]


def test_a_server_with_both_package_managers_uses_apt_get():
    result = guard(observed(tools="sha256sum\n+apt-get\n+dnf\nchecked"))
    assert (result["packages"], result["package_manager"]) == (["coreutils"], "apt-get")


def test_missing_tools_without_a_package_manager_are_refused():
    result = guard(observed(tools="kexec\ncurl\nchecked"))
    assert result["errors"] == [
        "G2 running system: kexec isn't on the server",
        "G2 running system: curl isn't on the server",
    ]
    assert (result["packages"], result["package_manager"]) == ([], None)


def test_a_tools_check_that_did_not_finish_fails():
    result = guard(observed(tools="curl"))
    assert result["ok"] is False
    assert result["errors"][0].startswith("observation tools isn't in its format: for t in kexec")


def test_a_firmware_other_than_uefi_or_bios_fails():
    assert errors(observed(firmware="coreboot")) == [
        "observation firmware isn't in its format: if [ -d /sys/firmware/efi ]; then echo uefi; else echo bios; fi"
    ]


@pytest.mark.parametrize(
    "stdout, order",
    [("none", []), (" 07 00 00 00 03 00 01 00 10 00\n", ["0003", "0001", "0010"]), (" 07 00 00 00\n", [])],
    ids=["no variable", "three entries", "empty"],
)
def test_the_boot_order_is_read_from_the_variables_bytes_after_its_attributes(stdout, order):
    assert guard(observed(bootorder=stdout))["facts"]["boot_order"] == order


@pytest.mark.parametrize("stdout", [" 07 00 00 00 01\n", " 07 00 00 00 zz 00\n"], ids=["odd bytes", "not hex"])
def test_a_boot_order_that_is_not_whole_entries_fails(stdout):
    result = guard(observed(bootorder=stdout))
    assert result["ok"] is False
    assert result["errors"][0].startswith("observation bootorder isn't in its format")


# G3: the hardware matches the host file


def test_a_host_file_without_drives_is_refused():
    result = errors(host=declared(hardware_drives=[]))
    assert "G3 hardware: the host file lists no drives" in result


def test_a_drive_the_server_lacks_is_refused():
    assert errors(observed(**{"by-id": f"{A} {DEV_A}\n"})) == [
        f"G3 hardware: the drive {B} isn't on the server",
    ]


def test_two_ids_for_one_disk_are_refused():
    result = errors(observed(**{"by-id": f"{A} {DEV_A}\n{B} {DEV_A}\n"}), declared())
    assert f"G3 hardware: the drives {A} and {B} are both {DEV_A}" in result


def test_a_drive_that_is_not_a_disk_is_refused_and_never_erased():
    result = guard(observed(**{"by-id": f"{A} {DEV_A}\n{B} {DEV_A}p1\n"}))
    assert f"G3 hardware: the drive {B} is {DEV_A}p1, not a disk lsblk lists" in result["errors"]
    assert (result["ok"], result["erases"]) == (False, [])


def test_a_dangling_drive_link_is_refused_and_never_erased():
    result = guard(observed(**{"by-id": f"{A} {DEV_A}\n{B} \n"}))
    assert f"G3 hardware: the drive {B} isn't on the server" in result["errors"]
    assert (result["ok"], result["erases"]) == (False, [])


def test_a_disk_the_host_file_does_not_list_is_a_note_and_never_erased():
    lsblk = outputs()["lsblk"]
    lsblk["blockdevices"].append(disk("/dev/sda", children=[part("/dev/sda1", fstype="xfs")]))
    result = guard(observed(lsblk=lsblk))
    assert (result["ok"], result["errors"]) == (True, [])
    assert [n for n in result["notes"] if "sda" in n] == [
        "the disk /dev/sda isn't in the host file: it is left as it is"
    ]
    assert result["erases"] == [{"id": B, "device": DEV_B}]


def test_a_size_that_lsblk_prints_as_text_is_a_size():
    lsblk = outputs()["lsblk"]
    lsblk["blockdevices"][0]["size"] = str(GIB)
    assert [e for e in errors(observed(lsblk=lsblk)) if "holds 1024 MiB" in e]


def test_zram_is_memory_not_a_disk():
    lsblk = outputs()["lsblk"]
    lsblk["blockdevices"].append(disk("/dev/zram0"))
    assert errors(observed(lsblk=lsblk)) == []


def test_a_host_file_without_an_uplink_mac_is_refused():
    assert errors(host=declared(uplink_mac=None)) == ["G3 hardware: the host file has no hardware.uplink.mac"]


@pytest.mark.parametrize(
    "nics, addr",
    [
        ("/sys/class/net/eno2\n", None),
        (None, [{"ifname": "eno1", "address": "aa:bb:cc:dd:ee:99", "permaddr": "aa:bb:cc:dd:ee:02"}]),
        (None, [{"ifname": "eno1", "address": MAC, "permaddr": "aa:bb:cc:dd:ee:02"}]),
    ],
    ids=["not physical", "another permanent MAC", "only the current MAC"],
)
def test_no_physical_nic_with_the_mac_is_refused(nics, addr):
    changes = {k: v for k, v in (("nics", nics), ("addr", addr)) if v is not None}
    assert errors(observed(**changes)) == [f"G3 hardware: no physical NIC has the permanent MAC {MAC}"]


def test_the_permanent_mac_finds_the_uplink_when_the_current_one_differs():
    addr = outputs()["addr"]
    addr[0].update(address="02:00:00:00:00:01", permaddr=MAC.upper())
    assert guard(observed(addr=addr))["facts"]["uplink"]["name"] == "eno1"


def test_two_physical_nics_with_the_mac_are_refused():
    addr = outputs()["addr"] + [{"ifname": "eno2", "address": MAC}]
    assert errors(observed(nics="/sys/class/net/eno1\n/sys/class/net/eno2\n", addr=addr)) == [
        f"G3 hardware: 2 physical NICs have the permanent MAC {MAC}: eno1, eno2"
    ]


def test_an_uplink_without_the_hosts_address_is_refused():
    assert errors(host=declared(ansible_host="198.51.100.11")) == [
        "G3 hardware: eno1 doesn't hold the host's address 198.51.100.11"
    ]


def test_the_hosts_address_on_another_nic_is_refused():
    addr = outputs()["addr"]
    addr[0]["addr_info"][0]["local"] = "198.51.100.11"
    addr.append({"ifname": "eno2", "address": "aa:bb:cc:dd:ee:02", "addr_info": [{"local": HOST, "prefixlen": 26}]})
    assert errors(observed(nics="/sys/class/net/eno1\n/sys/class/net/eno2\n", addr=addr)) == [
        f"G3 hardware: eno1 doesn't hold the host's address {HOST}; eno2 does, which isn't a bridge with eno1 in it"
    ]


def device(name, kind=None, master=None, address="02:00:00:00:00:07", holds=None):
    d = {"ifname": name, "address": address, "addr_info": [{"local": holds, "prefixlen": 26}] if holds else []}
    return {**d, **({"linkinfo": {"info_kind": kind}} if kind else {}), **({"master": master} if master else {})}


def on(holder, *others):
    """An observation of a server whose address and default route are on the device `holder`."""
    route = [{"dev": holder["ifname"], "gateway": "198.51.100.1"}]
    return observed(addr=[holder, *others], route=route)


def test_the_hosts_address_on_a_bridge_with_the_card_in_it_is_the_cards():
    vm = device("tap0", "tun", "vmbr0", "02:00:00:00:00:01")
    result = guard(on(device("vmbr0", "bridge", holds=HOST), device("eno1", master="vmbr0", address=MAC), vm))
    assert result["errors"] == []
    assert result["facts"]["uplink"] == guard()["facts"]["uplink"]


@pytest.mark.parametrize(
    "holder, others",
    [
        (("vmbr0", "bridge"), [device("eno1", master="vmbr1", address=MAC)]),
        (("vmbr0", "bridge"), [device("eno1", address=MAC)]),
        (("vmbr0", "bridge"), [device("eno1", master="bond0", address=MAC), device("bond0", "bond", "vmbr0")]),
        (("vmbr0", "bridge"), [device("eno1", address=MAC), device("eno1.5", "vlan", "vmbr0", MAC)]),
        (("bond0", "bond"), [device("eno1", master="bond0", address=MAC)]),
        (("eno1.5", "vlan"), [device("eno1", address=MAC)]),
    ],
    ids=["another bridge", "no bridge", "a bond in the bridge", "a VLAN in the bridge", "a bond", "a VLAN"],
)
def test_the_hosts_address_on_a_device_the_installer_would_not_make_is_refused(holder, others):
    name, kind = holder
    assert errors(on(device(name, kind, holds=HOST), *others)) == [
        f"G3 hardware: eno1 doesn't hold the host's address {HOST}; {name} does, which isn't a bridge with eno1 in it"
    ]


def test_a_default_route_beside_the_bridge_is_refused():
    observation = observed(addr=[device("vmbr0", "bridge", holds=HOST), device("eno1", master="vmbr0", address=MAC)])
    assert errors(observation) == ["G3 hardware: no default route goes through vmbr0"]


def test_the_bridge_of_a_cluster_on_the_card_is_not_taken_for_the_hosts():
    cluster = [device("vlan4000", "vlan", "br-vlan4000", MAC), device("br-vlan4000", "bridge", holds="203.0.113.9")]
    result = guard(observed(addr=[device("eno1", address=MAC, holds=HOST), *cluster]))
    assert (result["errors"], result["facts"]) == ([], guard()["facts"])


def test_a_gateway_other_than_the_host_files_is_a_note_and_the_servers_is_used():
    result = guard(host=declared(uplink_gateway="198.51.100.62"))
    assert result["ok"] is True
    assert result["facts"]["uplink"]["gateway"] == "198.51.100.1"
    assert (
        "the host file's gateway is 198.51.100.62, and the server's is 198.51.100.1: "
        "this can be the wrong server, or one that moved. The installer uses the server's"
    ) in result["notes"]


@pytest.mark.parametrize("gateway", ["198.51.100.1", None])
def test_the_same_gateway_or_none_in_the_host_file_is_no_note(gateway):
    assert guard(host=declared(uplink_gateway=gateway))["notes"] == guard()["notes"]


def test_the_host_files_mac_matches_in_any_case():
    uplink = guard(host=declared(uplink_mac=MAC.upper()))["facts"]["uplink"]
    assert (uplink["name"], uplink["mac"]) == ("eno1", MAC)


def test_an_uplink_without_a_default_route_is_refused():
    result = guard(observed(route=[{"dev": "eno2", "gateway": "198.51.100.1"}, {"dev": "eno1"}]))
    assert result["errors"] == ["G3 hardware: no default route goes through eno1"]
    assert result["facts"]["uplink"] is None


def test_an_address_without_an_ipv4_prefix_is_refused():
    addr = outputs()["addr"]
    del addr[0]["addr_info"][0]["prefixlen"]
    assert errors(observed(addr=addr)) == [f"G3 hardware: eno1 holds {HOST} without an IPv4 prefix"]


# G3: the resolvers the installer gets


def test_the_host_files_nameservers_win_over_the_running_systems():
    host = declared(nameservers=["9.9.9.9"])
    assert guard(host=host)["facts"]["uplink"]["dns"] == ["9.9.9.9"]


def test_loopback_resolvers_are_left_out():
    resolv = "nameserver 127.0.0.53\nnameserver ::1\nnameserver 185.12.64.2\nnameserver\n"
    assert guard(observed(resolv=resolv))["facts"]["uplink"]["dns"] == ["185.12.64.2"]


def test_only_loopback_resolvers_fall_back_to_the_projects_with_a_note():
    result = guard(observed(resolv="nameserver 127.0.0.53\n"), declared(project_nameservers=["9.9.9.9", "1.1.1.1"]))
    assert result["facts"]["uplink"]["dns"] == ["9.9.9.9", "1.1.1.1"]
    assert (
        "the running system names no resolver the installer could reach: it gets the host's own, 9.9.9.9 and 1.1.1.1"
        in result["notes"]
    )


def test_no_reachable_resolver_at_all_is_refused():
    assert errors(observed(resolv="nameserver 127.0.0.53\n")) == [
        "G3 hardware: /etc/resolv.conf names no resolver the installer could reach: set install_nameservers"
    ]


# G4: the system drive


def test_a_host_file_without_a_system_drive_is_refused():
    assert errors(host=declared(storage={})) == ["G4 target: the host file has no storage.system.on"]


def test_a_system_drive_outside_hardware_drives_is_refused():
    host = declared(storage={"system": {"on": "nvme-C", "boot_gib": 1, "root_gib": 30}})
    assert errors(host=host) == ["G4 target: the system drive nvme-C isn't in hardware.drives"]


def test_a_system_drive_the_server_lacks_is_refused():
    result = errors(observed(**{"by-id": f"{B} {DEV_B}\n"}), declared())
    assert f"G4 target: the system drive {A} isn't on the server" in result


def test_a_system_drive_that_is_a_partition_is_refused():
    result = errors(observed(**{"by-id": f"{A} {DEV_A}p1\n{B} {DEV_B}\n"}))
    assert f"G4 target: the system drive {A} is {DEV_A}p1, not a whole disk" in result


@pytest.mark.parametrize("firmware", ["uefi", "bios"])
def test_a_system_drive_must_hold_its_partitions(firmware):
    need = 1 + 256 + 31 * 1024 + 1

    def with_size(mib):
        lsblk = outputs()["lsblk"]
        lsblk["blockdevices"][0]["size"] = mib * 2**20
        return guard(observed(firmware=firmware, lsblk=lsblk))["errors"]

    assert with_size(need) == []
    assert with_size(need - 1) == [
        f"G4 target: the system drive {A} holds {need - 1} MiB, and its partitions need {need} MiB (boot_gib 1, root_gib 30)"
    ]


def test_the_size_check_leaves_missing_sizes_to_the_host_schema():
    host = declared(storage={"system": {"on": A}})
    lsblk = outputs()["lsblk"]
    lsblk["blockdevices"][0]["size"] = 2**20
    assert errors(observed(lsblk=lsblk), host) == []


def test_a_mirror_targets_and_destroys_every_drive_of_its_array():
    result = guard(host=declared(storage=mirror()))
    assert (result["ok"], result["errors"]) == (True, [])
    assert result["targets"] == [{"id": A, "device": DEV_A}, {"id": B, "device": DEV_B}]
    assert result["destroys"] == [DEV_A, DEV_A + "p1", DEV_A + "p2", DEV_B]
    assert result["erases"] == []


def test_a_mirror_whose_drives_are_one_device_is_refused():
    result = guard(observed(**{"by-id": f"{A} {DEV_A}\n{B} {DEV_A}\n"}), declared(storage=mirror()))
    assert result["ok"] is False
    assert f"G3 hardware: the drives {A} and {B} are both {DEV_A}" in result["errors"]


@pytest.mark.parametrize(
    "drives, problems",
    [
        ([A], ["the system array md-sys has 1 drive; a mirror needs two or more"]),
        ([], ["the system array md-sys has 0 drives; a mirror needs two or more"]),
        (
            [A, A],
            ["the system array md-sys lists the drive nvme-A twice"],
        ),
    ],
    ids=["one drive", "no drive", "a drive twice"],
)
def test_a_system_array_that_is_not_a_mirror_is_refused(drives, problems):
    storage = mirror()
    storage["arrays"]["md-sys"]["drives"] = drives
    result = guard(host=declared(storage=storage))
    assert [e for e in result["errors"] if e.startswith("G4")] == [f"G4 target: {p}" for p in problems]
    assert result["targets"] == []


def test_a_mirror_with_one_drive_missing_targets_neither():
    result = guard(observed(**{"by-id": f"{A} {DEV_A}\n"}), declared(hardware_drives=[A, B], storage=mirror()))
    assert result["targets"] == []
    assert f"G4 target: the system drive {B} isn't on the server" in result["errors"]


def test_a_system_drive_outside_hardware_drives_is_refused_even_when_the_drives_were_not_read():
    host = declared(storage={"system": {"on": "nvme-C", "boot_gib": 1, "root_gib": 30}})
    result = errors(observed(**{"by-id": {"rc": 1, "stdout": ""}}), host)
    assert "G4 target: the system drive nvme-C isn't in hardware.drives" in result


# G4: the passphrase of an encrypted root


def encrypted(**kw):
    return declared(storage={"system": {"on": A, "boot_gib": 1, "root_gib": 30, "encrypted": True}}, **kw)


def test_an_encrypted_root_without_a_passphrase_is_refused():
    assert errors(host=encrypted()) == ["G4 target: the root is encrypted and luks_passphrase isn't set"]


def test_an_encrypted_root_with_a_weak_passphrase_is_refused_naming_the_rules():
    host = encrypted(has_passphrase=True, passphrase_errors=["is shorter than 20 characters", "has a NUL"])
    assert errors(host=host) == [
        "G4 target: luks_passphrase is shorter than 20 characters",
        "G4 target: luks_passphrase has a NUL",
    ]


def test_an_encrypted_root_with_a_good_passphrase_passes():
    assert errors(host=encrypted(has_passphrase=True)) == []


def test_a_passphrase_for_an_unencrypted_root_is_a_note():
    result = guard(host=declared(has_passphrase=True))
    assert result["ok"] is True
    assert "luks_passphrase is set and not used: the root isn't encrypted" in result["notes"]


# G5: what of the host is in use


def test_a_mounted_partition_on_a_host_drive_is_information():
    lsblk = outputs()["lsblk"]
    lsblk["blockdevices"][1]["children"] = [part(DEV_B + "p1", mountpoint="/srv")]
    result = guard(observed(lsblk=lsblk))
    assert result["ok"] is True
    assert f"{DEV_B}p1 is mounted at /srv" in result["notes"]


def test_a_mounted_whole_disk_is_information():
    lsblk = outputs()["lsblk"]
    lsblk["blockdevices"][1]["mountpoint"] = "/srv"
    result = guard(observed(lsblk=lsblk))
    assert result["ok"] is True
    assert f"{DEV_B} is mounted at /srv" in result["notes"]


def test_a_mount_nested_below_a_partition_of_the_system_drive_is_information_and_destroyed():
    lsblk = outputs()["lsblk"]
    lv = {"name": "/dev/mapper/vg-root", "type": "lvm", "mountpoint": "/"}
    lsblk["blockdevices"][0]["children"][1]["children"] = [lv]
    result = guard(observed(root="/dev/mapper/vg-root xfs", lsblk=lsblk))
    assert result["ok"] is True
    assert "/dev/mapper/vg-root is mounted at /" in result["notes"]
    assert "/dev/mapper/vg-root" in result["destroys"]


@pytest.mark.parametrize(
    "names, said",
    [
        ("qemu-kvm\n", "1 VM runs on the server (qemu-kvm): the install ends it"),
        ("kvm\nkvm\n", "2 VMs run on the server (kvm): the install ends them"),
        (
            "qemu-kvm\nqemu-system-x86\nqemu-kvm\n",
            "3 VMs run on the server (qemu-kvm, qemu-system-x86): the install ends them",
        ),
    ],
    ids=["one", "as Proxmox names it", "of two names"],
)
def test_running_vms_are_information(names, said):
    result = guard(observed(processes=names))
    assert (result["ok"], result["errors"]) == (True, [])
    assert said in result["notes"]


def test_a_server_with_no_vm_has_no_note_on_vms():
    assert not any("on the server (" in n for n in notes())


def test_a_failed_process_listing_is_not_read_as_none_running():
    result = guard(observed(processes={"rc": 2, "stdout": ""}))
    assert result["ok"] is False
    assert result["errors"][0].startswith("observation processes failed with exit code 2")


# What the install destroys and erases


def test_the_notes_name_the_clusters_that_list_the_host():
    assert "listed by the clusters: ci, observability" in notes(host=declared(clusters=["ci", "observability"]))
    assert "listed by no cluster" in notes()


def test_a_system_drive_is_erased_with_what_it_holds_in_one_note():
    pvs = {"report": [{"pv": [{"pv_name": DEV_A + "p2", "vg_name": "vg0"}, {"pv_name": "/dev/sdz", "vg_name": "x"}]}]}
    assert [n for n in notes(observed(pvs=pvs)) if A in n or DEV_A in n] == [
        f"erased: {A} ({DEV_A}): ext4 on {DEV_A}p1, volume group vg0"
    ]


def test_each_drive_of_a_mirror_is_erased_with_what_it_holds():
    pvs = {"report": [{"pv": [{"pv_name": DEV_B, "vg_name": "data"}]}]}
    result = notes(observed(pvs=pvs), declared(storage=mirror()))
    assert [n for n in result if n.startswith("erased: ")] == [
        f"erased: {A} ({DEV_A}): ext4 on {DEV_A}p1",
        f"erased: {B} ({DEV_B}): volume group data",
    ]


@pytest.mark.parametrize(
    "storage, text",
    [
        (
            {
                "system": {"on": A, "boot_gib": 1, "root_gib": 30},
                "volume_groups": {"vms": {"on": A}, "data": {"on": B}},
            },
            "vms is declared on this drive: what it holds now is erased, and the storage role makes vms after the install",
        ),
        (
            {**mirror(), "volume_groups": {"vms": {"on": "md-sys"}}},
            "vms is declared on these drives: what they hold now is erased, and the storage role makes vms after the install",
        ),
    ],
    ids=["one drive", "the system array"],
)
def test_a_volume_group_the_host_file_puts_on_the_system_is_noted(storage, text):
    result = notes(host=declared(storage=storage))
    assert text in result
    assert not any(n.startswith("data is declared") for n in result)


def test_every_other_host_drive_is_erased_with_what_it_holds():
    lsblk = outputs()["lsblk"]
    lsblk["blockdevices"][1].update(children=[part(DEV_B + "p1", fstype="xfs")])
    result = guard(observed(lsblk=lsblk))
    assert result["erases"] == [{"id": B, "device": DEV_B}]
    assert f"erased: {B} ({DEV_B}): xfs on {DEV_B}p1" in result["notes"]


def test_every_drive_but_the_system_is_erased_in_the_host_files_order():
    lsblk = outputs()["lsblk"]
    lsblk["blockdevices"].append(disk("/dev/nvme2n1"))
    by_id = f"{A} {DEV_A}\n{B} {DEV_B}\nnvme-C /dev/nvme2n1\n"
    result = guard(observed(lsblk=lsblk, **{"by-id": by_id}), declared(hardware_drives=[A, "nvme-C", B]))
    assert result["ok"] is True
    assert result["erases"] == [{"id": "nvme-C", "device": "/dev/nvme2n1"}, {"id": B, "device": DEV_B}]
    assert "erased: nvme-C (/dev/nvme2n1): nothing lsblk names" in result["notes"]


def test_a_drive_with_nothing_on_it_is_erased():
    assert f"erased: {B} ({DEV_B}): nothing lsblk names" in notes()


def test_a_drive_id_that_names_the_system_disk_is_never_erased():
    result = guard(observed(**{"by-id": f"{A} {DEV_A}\n{B} {DEV_A}\n"}))
    assert result["erases"] == []
    assert result["ok"] is False


@pytest.mark.parametrize(
    "answer, why",
    [
        ({"rc": 127, "stdout": "", "stderr": "sh: pvs: not found"}, "failed with exit code 127"),
        ("not json", "isn't in its format"),
        ("", "printed nothing"),
        ({}, "isn't in its format"),
        (["pv"], "isn't in its format"),
        ({"report": {"pv": []}}, "isn't in its format"),
        ({"report": [None]}, "isn't in its format"),
        ({"report": [{"pv": [{"pv_name": DEV_A}]}]}, "isn't in its format"),
    ],
    ids=["no pvs", "not json", "blank", "empty", "a list", "no list", "a blank report", "no group"],
)
def test_a_server_whose_volume_groups_cannot_be_read_is_installed_with_a_note(answer, why):
    result = guard(observed(pvs=answer))
    assert (result["ok"], result["errors"]) == (True, [])
    assert any(
        n.startswith(f"the volume groups on the drives go unnamed: observation pvs {why}") for n in result["notes"]
    )


def test_a_server_whose_root_cannot_be_read_is_installed_with_a_note():
    result = guard(observed(root={"rc": 1, "stdout": ""}))
    assert (result["ok"], result["errors"]) == (True, [])
    assert (
        "whether the server runs an installed system isn't known: "
        "observation root failed with exit code 1: findmnt -n -o SOURCE,FSTYPE /" in result["notes"]
    )


def test_nothing_is_destroyed_without_a_target():
    result = guard(host=declared(storage={}))
    assert (result["targets"], result["destroys"], result["erases"]) == ([], [], [])


# ok


def test_a_guard_whose_input_could_not_be_read_does_not_hold():
    result = guard(observed(processes={"rc": 0, "stdout": ""}))
    assert result["ok"] is False
    assert result["errors"] == [
        "observation processes printed nothing: cat /proc/[0-9]*/comm 2>/dev/null | grep -E '^(qemu-system-|(qemu-)?kvm$)'"
    ]


# install_commands


# install_collect


def test_collect_keeps_each_commands_result_by_its_key():
    results = [
        {"item": {"key": "root"}, "rc": 0, "stdout": "rootfs rootfs", "stderr": ""},
        {"item": {"key": "addr"}, "unreachable": True},
        {"item": {"key": "skipped"}, "skipped": True},
    ]
    assert install_collect(results) == {
        "commands": {"root": {"rc": 0, "stdout": "rootfs rootfs", "stderr": ""}, "addr": {"rc": 255, "stdout": ""}}
    }


def test_collect_of_nothing_is_empty():
    assert install_collect(None) == {"commands": {}}


# install_host_key


def test_a_public_key_file_gives_its_key_without_the_comment():
    assert install_host_key(f"\nssh-ed25519 {KEY} root@host\n") == f"ssh-ed25519 {KEY}"


@pytest.mark.parametrize(
    "text",
    [None, "", f"ssh-rsa {KEY}", "ssh-ed25519 not*base64", f"ssh-ed25519 {KEY}\nssh-ed25519 {KEY}", "ssh-ed25519"],
    ids=["none", "empty", "rsa", "not base64", "two keys", "no key"],
)
def test_anything_but_one_ed25519_key_gives_nothing(text):
    assert install_host_key(text) == ""


# install_passphrase_errors


def test_no_passphrase_breaks_no_rule():
    assert install_passphrase_errors(None) == []


def test_a_passphrase_of_20_characters_passes():
    assert install_passphrase_errors("x" * 20) == []


@pytest.mark.parametrize(
    "value, rules",
    [
        ("x" * 19, ["is shorter than 20 characters"]),
        ("x" * 20 + "\n", ["has a line break"]),
        ("x" * 20 + "\r", ["has a carriage return"]),
        ("x" * 20 + "\0", ["has a NUL"]),
        ("x\r\n", ["has a line break", "has a carriage return", "is shorter than 20 characters"]),
        (12345678901234567890, ["isn't a string"]),
    ],
    ids=["19 characters", "line break", "carriage return", "NUL", "several", "number"],
)
def test_a_passphrase_names_each_rule_it_breaks(value, rules):
    assert install_passphrase_errors(value) == rules


def test_a_passphrase_is_never_in_its_errors():
    assert all("correct-horse" not in e for e in install_passphrase_errors("correct-horse\n"))


def test_the_guard_never_changes_its_inputs():
    observation, host = observed(), declared(storage=mirror())
    before = copy.deepcopy((observation, host))
    install_guard(observation, host)
    assert (observation, host) == before
