# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Says what is next on a drive that why_not lets be written: from the top of what is on it down to its table, then the new table."""

from ansible_collections.autark8s.host.plugins.module_utils import new_drive

BIOS_BOOT = "21686148-6449-6e6f-744e-656564454649"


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


def _runs(reading, stack, group):
    ident = "LVM-" + group.replace("-", "")
    return any(name in stack and mapping["uuid"].startswith(ident) for name, mapping in reading["mappings"].items())
