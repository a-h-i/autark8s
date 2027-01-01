# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the wipe playbook's guard: which server it accepts, and what it says the drives hold."""

import json

import pytest

from ansible_collections.autark8s.host.plugins.filter.install_guard import install_commands
from ansible_collections.autark8s.host.plugins.filter.wipe_guard import wipe_guard

MAC = "aa:bb:cc:dd:ee:01"
HOST = "198.51.100.10"
GIB = 2**30
A, B = "nvme-A", "ata-B"
DEV_A, DEV_B = "/dev/nvme0n1", "/dev/sda"


def node(name, kind, fstype=None, children=(), mounted=None, **more):
    return {
        "name": name,
        "type": kind,
        "size": 512 * GIB,
        "fstype": fstype,
        "mountpoint": mounted,
        "children": list(children),
        **more,
    }


ENCRYPTED = node(
    "/dev/nvme0n1p3",
    "part",
    "crypto_LUKS",
    [node("/dev/mapper/luks-1", "crypt", "LVM2_member", [node("/dev/mapper/system-root", "lvm", "xfs", mounted="/")])],
)
BOOT = node("/dev/nvme0n1p2", "part", "ext4", mounted="/boot")
PLAIN = node(
    "/dev/sda1",
    "part",
    "LVM2_member",
    [node("/dev/mapper/data-a", "lvm"), node("/dev/mapper/data-b", "lvm", "crypto_LUKS")],
)
DISK_A = node(DEV_A, "disk", children=[BOOT, ENCRYPTED])
DISK_B = node(DEV_B, "disk", children=[PLAIN])


def declared(**changes):
    d = {
        "hardware_drives": [A, B],
        "uplink_mac": MAC,
        "ansible_host": HOST,
        "storage": {"system": {"on": A, "boot_gib": 1, "root_gib": 30, "encrypted": True}},
        "clusters": ["one"],
    }
    return {**d, **changes}


def observed(**changes):
    """What a server that can be wiped prints; a change is a command's stdout, or its whole result."""
    out = {
        "root": "/dev/mapper/system-root xfs",
        "tools": "checked",
        "kexec": "kexec_load_disabled 0\nchecked",
        "firmware": "uefi",
        "bootorder": "none",
        "lsblk": {"blockdevices": [DISK_A, DISK_B]},
        "by-id": f"{A} {DEV_A}\n{B} {DEV_B}\n",
        "nics": "/sys/class/net/eno1\n",
        "addr": [{"ifname": "eno1", "address": MAC, "addr_info": [{"local": HOST, "prefixlen": 26}]}],
        "route": [{"dev": "eno1", "gateway": "198.51.100.1"}],
        "resolv": "nameserver 185.12.64.1\n",
        "pvs": {
            "report": [
                {
                    "pv": [
                        {"pv_name": "/dev/mapper/luks-1", "vg_name": "system"},
                        {"pv_name": "/dev/sda1", "vg_name": "data"},
                    ]
                }
            ]
        },
        "processes": {"rc": 1, "stdout": ""},
    }
    out.update(changes)
    commands = {}
    for key, value in out.items():
        if isinstance(value, dict) and "rc" in value:
            commands[key] = value
        else:
            commands[key] = {"rc": 0, "stdout": value if isinstance(value, str) else json.dumps(value)}
    return {"commands": commands}


def test_every_drive_is_a_target_with_what_it_holds():
    verdict = wipe_guard(observed(), declared())
    assert verdict["ok"], verdict["errors"]
    assert verdict["targets"] == [
        {
            "id": A,
            "device": DEV_A,
            "gib": 512,
            "holds": [
                "ext4 on /dev/nvme0n1p2",
                "crypto_LUKS on /dev/nvme0n1p3",
                "LVM2_member on /dev/mapper/luks-1",
                "volume group system",
                "xfs on /dev/mapper/system-root",
            ],
        },
        {
            "id": B,
            "device": DEV_B,
            "gib": 512,
            "holds": [
                "LVM2_member on /dev/sda1",
                "volume group data",
                "a volume on /dev/mapper/data-a",
                "crypto_LUKS on /dev/mapper/data-b",
            ],
        },
    ]


def test_a_disk_the_host_file_does_not_name_is_a_target_and_said():
    links = f"wwn-2 {DEV_B}\n{A} {DEV_A}\n{B} {DEV_B}\n{B}-part1 {DEV_B}1\n"
    verdict = wipe_guard(observed(**{"by-id": links}), declared(hardware_drives=[A]))
    assert verdict["ok"], verdict["errors"]
    assert [t["id"] for t in verdict["targets"]] == [A, B]
    assert f"the disk {DEV_B} isn't in the host file: it is erased too" in verdict["notes"]


def test_the_installers_disks_are_compared_with_every_name_and_the_size_of_each_disk():
    unnamed = node("/dev/sdc", "disk", size=7)
    links = f"wwn-2 {DEV_B}\n{A} {DEV_A}\n{B} {DEV_B}\n{B}-part1 {DEV_B}1\n"
    disks = {"blockdevices": [DISK_A, DISK_B, unnamed]}
    assert wipe_guard(observed(**{"by-id": links, "lsblk": disks}), declared())["disks"] == [
        {"id": A, "ids": [A], "size": 512 * GIB},
        {"id": B, "ids": ["wwn-2", B], "size": 512 * GIB},
        {"id": "/dev/sdc", "ids": [], "size": 7},
    ]


def test_a_disk_that_shows_no_size_is_said_to_fail_the_wipe():
    empty, reader = node("/dev/sdc", "disk", size=0), node(DEV_B, "disk", size=0)
    verdict = wipe_guard(observed(lsblk={"blockdevices": [DISK_A, reader, empty]}), declared())
    assert verdict["ok"], verdict["errors"]
    fails = "shows a size of 0: the others are erased, and the wipe then fails"
    assert [note for note in verdict["notes"] if note.startswith("the disk ")] == [
        f"the disk {DEV_B} {fails}",
        f"the disk /dev/sdc {fails}; detach it first if it is an empty card reader or virtual medium",
    ]


def test_a_host_with_a_dead_system_drive_can_be_wiped():
    alive = {
        "lsblk": {"blockdevices": [DISK_B]},
        "by-id": f"{B} {DEV_B}\n",
        "pvs": {"rc": 5, "stdout": ""},
    }
    verdict = wipe_guard(observed(**alive), declared())
    assert verdict["ok"], verdict["errors"]
    assert [t["id"] for t in verdict["targets"]] == [B]
    assert any(
        f"the host file names the drive {A}, and the server doesn't show it" in note for note in verdict["notes"]
    )


def test_only_what_no_luks_volume_holds_is_named_as_unencrypted():
    assert wipe_guard(observed(), declared())["unencrypted"] == [
        "ext4 on /dev/nvme0n1p2 (/boot)",
        "a volume on /dev/mapper/data-a",
    ]


def test_a_container_the_server_did_not_open_counts_as_unencrypted():
    closed = node(DEV_B, "disk", children=[node("/dev/sda1", "part", "linux_raid_member")])
    blank = node(DEV_A, "disk")
    verdict = wipe_guard(observed(lsblk={"blockdevices": [blank, closed]}), declared())
    assert verdict["unencrypted"] == ["linux_raid_member on /dev/sda1"]


def test_an_encrypted_host_needs_no_passphrase_and_no_room_for_a_system():
    small = declared(storage={"system": {"on": A, "boot_gib": 1, "root_gib": 9000, "encrypted": True}})
    assert wipe_guard(observed(), small)["ok"]


def test_running_vms_are_named_and_refuse_nothing():
    verdict = wipe_guard(observed(processes="qemu-kvm\n"), declared())
    assert verdict["ok"]
    assert verdict["running"] == ["1 VM runs on the server (qemu-kvm): the wipe ends it"]
    assert not any("VM runs" in note for note in verdict["notes"])


@pytest.mark.parametrize(
    ("changes", "host", "said"),
    [
        ({}, {"uplink_mac": "aa:bb:cc:dd:ee:99"}, "no physical NIC has the permanent MAC aa:bb:cc:dd:ee:99"),
        ({}, {"ansible_host": "198.51.100.99"}, "doesn't hold the host's address 198.51.100.99"),
        ({"kexec": "kexec_load_disabled 1\nchecked"}, {}, "the kernel has kexec switched off"),
    ],
)
def test_a_server_that_is_not_the_hosts_or_cannot_jump_is_refused(changes, host, said):
    verdict = wipe_guard(observed(**changes), declared(**host))
    assert not verdict["ok"]
    assert any(said in e for e in verdict["errors"]), verdict["errors"]


COMMANDS = [c["key"] for c in install_commands(declared()) if c["key"] not in ("root", "pvs")]
# Any text is an answer to these, and a server with no VM prints no process.
FREE_TEXT = ("by-id", "nics", "resolv", "processes")
UNREADABLE = (
    [(key, {"rc": 127, "stdout": "", "stderr": "not found"}) for key in COMMANDS]
    + [(key, "") for key in COMMANDS if key != "processes"]
    + [(key, "not what it prints {") for key in COMMANDS if key not in FREE_TEXT]
)


@pytest.mark.parametrize(("key", "answer"), UNREADABLE)
def test_an_observation_that_cannot_be_read_is_a_refusal(key, answer):
    verdict = wipe_guard(observed(**{key: answer}), declared())
    assert not verdict["ok"]
    assert any(f"observation {key} " in e for e in verdict["errors"]), verdict["errors"]


def test_a_server_with_its_address_on_a_bridge_is_wiped():
    bridge = {"ifname": "vmbr0", "address": "02:00:00:00:00:07", "linkinfo": {"info_kind": "bridge"}}
    addr = [
        {"ifname": "eno1", "address": MAC, "master": "vmbr0", "addr_info": []},
        {**bridge, "addr_info": [{"local": HOST, "prefixlen": 26}]},
    ]
    result = wipe_guard(observed(addr=addr, route=[{"dev": "vmbr0", "gateway": "198.51.100.1"}]), declared())
    assert (result["ok"], result["errors"]) == (True, [])
