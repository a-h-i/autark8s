# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Judges whether a server may be wiped, and says what its drives hold, from the install's observation of it."""

from ansible_collections.autark8s.host.plugins.filter.install_guard import Guard, _mounts, _walk
from ansible_collections.autark8s.host.plugins.plugin_utils.wipe_follow import drive_name

GUARDS = {"G2", "G3", "G5"}
CONTAINERS = ("linux_raid_member", "LVM2_member")


class WipeGuard(Guard):
    """The install's guard for a run that erases every disk: it asks for no system drive, no passphrase and no drive of the host file."""

    run_name = "wipe"
    optional = ("wipefs", "pvs")

    def run(self):
        self.g2()
        self.g3()
        self.g5()
        drives = self._drives()
        return {
            "ok": not self.errors and self.held == GUARDS,
            "errors": self.errors,
            "running": self.warnings,
            "warnings": [],
            "notes": self.notes,
            "targets": drives,
            "disks": self._disk_names(drives),
            "unencrypted": self._unencrypted(drives),
            "packages": self.packages,
            "package_manager": self.package_manager,
            "facts": self.facts(),
        }

    def _drive_problems(self):
        """Returns nothing: every disk goes; one without a size, only on the server or only in the host file is a note."""
        named = {did: (self.links or {}).get(did) for did in self.d.get("hardware_drives") or []}
        for disk, observed in (self.disks or {}).items():
            if not observed.get("size"):
                # One the host file names fails the wipe when it is missing too.
                advice = "; detach it first if it is an empty card reader or virtual medium"
                self.notes.append(
                    f"the disk {disk} shows a size of 0: the others are erased, and the wipe then fails"
                    + ("" if disk in named.values() else advice)
                )
            elif disk not in named.values():
                self.notes.append(f"the disk {disk} isn't in the host file: it is erased too")
        for did, device in named.items():
            if self.links is not None and not device:
                self.notes.append(
                    f"the host file names the drive {did}, and the server doesn't show it: it can't be erased. "
                    "If it is still in the server, it may hold data"
                )
        return []

    def _drives(self):
        """Returns every disk of the server, as [{id, device, gib, holds}]."""
        drives = []
        for device, disk in (self.disks or {}).items():
            ids = [did for did, target in (self.links or {}).items() if target == device]
            name = drive_name(device, ids, self.d.get("hardware_drives") or [])
            gib = (disk.get("size") or 0) // 2**30
            drives.append({"id": name, "device": device, "gib": gib, "holds": self._holds(disk)})
        return drives

    def _holds(self, disk):
        """Returns what lsblk and pvs name on a drive: its partition table, file systems, containers and volumes."""
        groups = self._volume_groups()
        holds = [disk["pttype"]] if disk.get("pttype") else []
        for node in _walk(disk):
            name, kind = node.get("name"), node.get("fstype")
            if kind or node.get("type") == "lvm":
                holds.append(f"{kind or 'a volume'} on {name}")
            if name in groups:
                holds.append(f"volume group {groups[name]}")
        return holds

    def _volume_groups(self):
        report = (self.pvs or {}).get("report") if isinstance(self.pvs, dict) else None
        volumes = [pv for r in report or [] for pv in r.get("pv") or []]
        return {pv.get("pv_name"): pv["vg_name"] for pv in volumes if pv.get("vg_name")}

    def _disk_names(self, drives):
        """Returns what the installer's disks are compared with, as [{id, ids, size}]: each target's by-id names and bytes."""
        return [
            {
                "id": drive["id"],
                "ids": [did for did, device in (self.links or {}).items() if device == drive["device"]],
                "size": self.disks[drive["device"]].get("size") or 0,
            }
            for drive in drives
        ]

    def _unencrypted(self, drives):
        """Returns what lies on the drives outside LUKS, each as "<kind> on <device>"."""
        found = [text for drive in drives for text in _outside_luks(self.disks[drive["device"]])]
        return list(dict.fromkeys(found))


def _outside_luks(node):
    """Returns the data at or below a device that no LUKS volume holds; a closed container counts as data."""
    kind, children = node.get("fstype"), node.get("children") or []
    if kind == "crypto_LUKS":
        return []
    below = [text for child in children for text in _outside_luks(child)]
    if children and (not kind or kind in CONTAINERS):
        return below
    if not kind and node.get("type") != "lvm":
        return below
    mounted = f" ({', '.join(_mounts(node))})" if _mounts(node) else ""
    return [f"{kind or 'a volume'} on {node.get('name')}{mounted}"] + below


def wipe_guard(observed, declared):
    """Returns {ok, errors, running, warnings, notes, targets, disks, unencrypted, packages, package_manager, facts} for one server."""
    return WipeGuard(observed, declared).run()


class FilterModule:
    """The wipe playbook's filter."""

    def filters(self):
        return {"wipe_guard": wipe_guard}
