# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Says what is next on a drive that why_not lets be written: first the erase, and once it has its table, the boot loaders and the arrays."""

from ansible_collections.autark8s.host.plugins.module_utils import boot_loader, new_drive
from ansible_collections.autark8s.host.plugins.module_utils.boot_loader import BIOS_BOOT

BOOT = ("/boot/efi", "/boot")


def next_erase(reading, good, new):
    """Returns the next thing to stop or erase as {does, device, ...}, or None when nothing of before is left on the drive."""
    good_disk, disk = new_drive.disk_of(reading, good), new_drive.disk_of(reading, new)
    aside = new_drive.set_aside(reading, good_disk, disk, new)
    stack = new_drive.stack_of(reading, disk, aside)
    for volume in reading["lvm"]["volumes"]:
        group = volume["group_uuid"]
        if volume["device"] in stack and group and _runs(reading, stack, group):
            devices = [v["device"] for v in reading["lvm"]["volumes"] if v["group_uuid"] == group and v["device"]]
            return {"does": "stop the group", "device": volume["group"], "uuid": group, "on": devices}
    for name in stack:
        if name in reading["arrays"]:
            return {"does": "stop the array", "device": name}
    ours = new_drive.has_table(good_disk, disk, new)
    for part in disk["partitions"]:
        # The BIOS boot partition of the new table is GRUB's to fill.
        if part["name"] in aside or (ours and part["type"] == BIOS_BOOT):
            continue
        if disk["signatures"][part["name"]]:
            return {"does": "erase", "device": part["name"]}
    if not ours and (disk["partitions"] or disk["signatures"][disk["name"]]):
        return {"does": "erase", "device": disk["name"]}
    return None


def contents(reading, good, new):
    """Returns a line for each thing on the drive that will be erased."""
    good_disk, disk = new_drive.disk_of(reading, good), new_drive.disk_of(reading, new)
    aside = new_drive.set_aside(reading, good_disk, disk, new)
    stack = new_drive.stack_of(reading, disk, aside)
    ours = new_drive.has_table(good_disk, disk, new)
    lines = []
    for part in disk["partitions"]:
        if part["name"] not in aside and not (
            ours and (part["type"] == BIOS_BOOT or not disk["signatures"][part["name"]])
        ):
            what = ", ".join(disk["signatures"][part["name"]]) or "nothing that can be recognised"
            lines.append(f"partition {part['name']}, {part['size'] / 2**30:.1f} GiB: {what}")
    if not disk["partitions"] and disk["signatures"][disk["name"]]:
        lines.append(f"the whole drive: {', '.join(disk['signatures'][disk['name']])}")
    for name in stack:
        array = reading["arrays"].get(name)
        if array:
            missing = (array["slots"] or len(array["members"])) - len(array["members"])
            lines.append(
                f"array {name} ({array['uuid']})" + (f", without {missing} of its drives" if missing > 0 else "")
            )
    groups = {
        v["group_uuid"]: v["group"] for v in reading["lvm"]["volumes"] if v["device"] in stack and v["group_uuid"]
    }
    for group, name in groups.items():
        missing = sum(v["group_uuid"] == group and not v["device"] for v in reading["lvm"]["volumes"])
        lines.append(f"volume group {name} ({group})" + (f", without {missing} of its volumes" if missing else ""))
    return lines


def good_drive(reading, drives, new):
    """Returns the drive of the host file, other than the new one, that has a whole copy of every array of the two, or None."""
    disks = {drive: new_drive.disk_of(reading, drive) for drive in drives}
    filled = new_drive.disk_of(reading, new)
    parts = {
        drive: [part["name"] for part in disk["partitions"]] for drive, disk in disks.items() if disk and disk != filled
    }
    mine = [part for names in parts.values() for part in names]
    arrays = [array for array in reading["arrays"].values() if any(member in mine for member in array["members"])]
    return next((d for d, names in parts.items() if arrays and all(_whole(array, names) for array in arrays)), None)


def failed(reading, new):
    """Says that the new drive failed while it was filled, and the way out, or nothing. It asks nothing that was read from the drive."""
    disk = new_drive.disk_of(reading, new)
    parts = [part["name"] for part in disk["partitions"]] if disk else []
    for name, array in reading["arrays"].items():
        others = [member for member in array["members"] if member not in parts]
        mine = [array["members"][part] for part in parts if part in array["members"]]
        if _whole(array, others) and any(m["gone"] or "faulty" in m["state"].split(",") for m in mine):
            return f"{new} failed while {name} was copied to it. {way_out(new)}"
    return ""


def way_out(new):
    return f"Put its id in the host file, take it out with --old {new}, and fill another"


def next_join(reading, good, new, grub_tried):
    """Returns the next step that makes a drive with the new table a part of the system, or None when only copies are left.

    {does: "wait", array}: until a comparison or a copy ends. {does: "stop", why}: it can't go on. Any other is one change.
    """
    good_disk, disk = new_drive.disk_of(reading, good), new_drive.disk_of(reading, new)
    arrays = members(reading, good_disk, disk)
    for name, row in arrays.items():
        why = _broken(reading["arrays"][name], name, row, good, new) or failed(reading, new)
        if why:
            return {"does": "stop", "why": why}
    compared = comparing(reading, good_disk)
    if compared:
        return {"does": "wait", "array": compared[0]}
    boot = reading["boot"]
    if boot["grub"] and not grub_tried and not boot_loader.same_grub(boot["grub"]):
        return {"does": "write the boot loader"}
    step = _fill([(name, row) for name, row in arrays.items() if row["on"] in BOOT])
    if step is None and boot["entries"]:
        step = _entry(reading, arrays, good_disk, disk)
    step = step or _fill([(name, row) for name, row in arrays.items() if row["on"] == "/"])
    if step:
        return step
    return next((_add(name, row) for name, row in arrays.items() if row["state"] is None), None)


def comparing(reading, good_disk):
    """Returns the good drive's arrays whose two members are compared after a crash. One that nobody writes to starts no comparison."""
    parts = [part["name"] for part in good_disk["partitions"]]
    return [
        name
        for name, array in reading["arrays"].items()
        if any(part in array["members"] for part in parts)
        and array["state"] != "read-auto"
        and (array["action"] == "resync" or array["resync_start"] != "none")
    ]


def members(reading, good_disk, disk):
    """Returns the good drive's arrays by name: where each is mounted, the two partitions and the new one's state, None when it isn't in."""
    partner = {part["number"]: part["name"] for part in disk["partitions"]}
    rows = {}
    for part in good_disk["partitions"]:
        for name, array in reading["arrays"].items():
            if part["name"] in array["members"]:
                new = partner.get(part["number"])
                state = array["members"][new]["state"] if new in array["members"] else None
                rows[name] = {"on": _mounted_on(reading, name), "good": part["name"], "new": new, "state": state}
    return rows


def _mounted_on(reading, array):
    """Returns the first of /, /boot and /boot/efi that is on the array, or nothing."""
    stack = [array]
    for device in stack:
        node = reading["arrays"].get(device) or reading["mappings"].get(device) or {}
        stack += [holder for holder in node.get("holders", []) if holder not in stack]
    targets = [target for source, target in reading["mounted"] if source in stack]
    return next((target for target in ("/", *BOOT[::-1]) if target in targets), "")


def _broken(array, name, row, good, new):
    """Says why this array can't be filled: no whole copy, or no free place."""
    if not _whole(array, [row["good"]]):
        return f"{good} has no whole copy of {name} any more: the copy can't be finished. Install the host again, and the apps restore"
    if row["new"] is None:
        return f"{new} has no partition for {name}"
    if row["new"] not in array["members"] and (array["slots"] != 2 or len(array["members"]) != 1):
        return f"{name} has no free place for {new}"
    return ""


def _fill(rows):
    """Adds what is missing in these arrays, then waits for each copy."""
    for name, row in rows:
        if row["state"] is None:
            return _add(name, row)
    return next(({"does": "wait", "array": name} for name, row in rows if not _in_sync(row["state"])), None)


def _add(name, row):
    return {"does": "add", "array": name, "member": row["new"]}


def _entry(reading, arrays, good_disk, disk):
    efi = next((row for row in arrays.values() if row["on"] == "/boot/efi"), None)
    if efi is None:
        return {"does": "stop", "why": "nothing of the system's arrays is mounted at /boot/efi"}
    guids = {part["name"]: part["guid"] for part in good_disk["partitions"] + disk["partitions"]}
    step = boot_loader.next_entry(
        reading["boot"]["entries"], partition_ids(reading), guids[efi["good"]], guids[efi["new"]]
    )
    if step and step["does"] == "make the boot entry":
        step["number"] = next(part["number"] for part in disk["partitions"] if part["name"] == efi["new"])
    return step


def partition_ids(reading):
    """Returns the id of every partition of the host, empty where it is not known."""
    return [part["guid"] for disk in reading["disks"].values() for part in disk["partitions"]]


def _whole(array, parts):
    states = [array["members"][part]["state"].split(",") for part in parts if part in array["members"]]
    return any("in_sync" in state and "faulty" not in state for state in states)


def _in_sync(state):
    return "in_sync" in state.split(",")


def _runs(reading, stack, group):
    ident = "LVM-" + group.replace("-", "")
    return any(name in stack and mapping["uuid"].startswith(ident) for name, mapping in reading["mappings"].items())
