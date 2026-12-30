# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Decides whether a drive may be erased and filled from the good one. The plan asks it, and each write asks it again under the lock."""

import uuid

BY_HAND = "https://autark8s.org/docs/latest/procedures/replace-a-mirrored-drive-by-hand/"
NAMESPACE = uuid.UUID("0f0dfd35-3d0c-5a53-9d6b-5f0f0c1f7a11")


def why_not(reading, declared, good, new):
    """Returns each reason why the drive new must not be written, in words for the person who named it. No reason means it may be erased.

    good and new are ids of drives. declared is {drives: the system's two, others: {id: what the host file uses it for}, groups}.
    """
    if reading["problems"]:
        return [f"can't read {problem}" for problem in reading["problems"]]
    good_disk, disk = disk_of(reading, good), disk_of(reading, new)
    if good_disk is None:
        return [f"{good} is gone from the server: nothing can be copied"]
    if disk is None:
        return [f"{new} is not a drive of the server"]
    if disk["name"] == good_disk["name"]:
        return [f"{new} holds the system. Name the new drive"]
    for drive, use in declared["others"].items():
        if (disk_of(reading, drive) or {}).get("name") == disk["name"]:
            return [f"{new} is in use: the host file has it for {use}"]
    return (
        _elsewhere(reading, declared, good_disk, disk)
        or _still_a_member(reading, good_disk, disk, new)
        or _too_small(good_disk, disk, new)
        or _in_use(reading, disk, new, set_aside(reading, good_disk, disk, new))
        or _not_only_here(reading, declared, good_disk, disk, new)
    )


def table(good_disk, new):
    """Returns the table the new drive gets: the good drive's, with GUIDs worked out from its own and the new drive's id."""
    return {
        "guid": _guid(new, good_disk["guid"]),
        "partitions": [
            {key: part[key] for key in ("number", "start", "size", "type")} | {"guid": _guid(new, part["guid"])}
            for part in good_disk["partitions"]
        ],
    }


def has_table(good_disk, disk, new):
    """Says whether the drive has exactly the table this command gives it."""
    parts = [{key: part[key] for key in ("number", "start", "size", "type", "guid")} for part in disk["partitions"]]
    return {"guid": disk["guid"], "partitions": parts} == table(good_disk, new)


def set_aside(reading, good_disk, disk, new):
    """Returns the partitions that an earlier run put into the good drive's arrays, each beside its partner."""
    if not has_table(good_disk, disk, new):
        return []
    partner = {part["number"]: part["name"] for part in good_disk["partitions"]}
    return [
        part["name"]
        for part in disk["partitions"]
        if any({part["name"], partner[part["number"]]} <= set(array["members"]) for array in reading["arrays"].values())
    ]


def _elsewhere(reading, declared, good_disk, disk):
    """Refuses while one of the good drive's arrays has a member on a drive that isn't the named one."""
    names = _names(reading)
    for name, array in _arrays_of(reading, good_disk).items():
        for member in array["members"]:
            drive = _drive_of(reading, member)
            if drive in (good_disk["name"], disk["name"]):
                continue
            ids = names.get(drive, [])
            old = next((known for known in declared["drives"] if known in ids), None)
            if drive is None or old:
                return [f"{old or member} still has a part of {name}. Take it out first, with --old"]
            return [f"{' or '.join(ids) or drive} is being filled already: go on with that drive"]
    return []


def _still_a_member(reading, good_disk, disk, new):
    """Refuses a drive with a part in the good drive's arrays that this command did not put there."""
    aside = set_aside(reading, good_disk, disk, new)
    members = [member for array in _arrays_of(reading, good_disk).values() for member in array["members"]]
    if any(member in members for member in [disk["name"], *_parts(disk)] if member not in aside):
        return [f"{new} still has a part in the system's arrays. Run --old {new} first"]
    return []


def _too_small(good_disk, disk, new):
    if disk["sector"] != good_disk["sector"]:
        return [
            f"{new} has sectors of {disk['sector']} bytes, and the good drive of {good_disk['sector']}: ask for one with the same"
        ]
    if disk["size"] < good_disk["size"]:
        return [f"{new} has {disk['size']} bytes, and the good drive {good_disk['size']}: ask for one at least as big"]
    return []


def _in_use(reading, disk, new, aside):
    """Refuses a drive of which anything is mounted, swapped to, held open, or held by something this command doesn't know."""
    for name in stack_of(reading, disk, aside):
        targets = [target for source, target in reading["mounted"] if source == name]
        if targets:
            return [f"{new} is in use: {name} is mounted at {' and '.join(targets)}"]
        if name in reading["swaps"]:
            return [f"{new} is in use: the server swaps to {name}"]
        mapping = reading["mappings"].get(name)
        if mapping is None:
            if name not in reading["arrays"] and name != disk["name"] and name not in _parts(disk):
                return [f"{new} is in use: {name} is on it, and this command does not know what that is"]
        elif not mapping["uuid"].startswith("LVM-"):
            return [f"{new} is in use: {mapping['name']} is opened on it"]
        elif mapping["open"] > len(mapping["holders"]):
            return [f"{new} is in use: {mapping['name']} is held open"]
    return []


def _not_only_here(reading, declared, good_disk, disk, new):
    """Refuses a drive with a part of an array or a volume group that is, or may be, this host's."""
    aside = set_aside(reading, good_disk, disk, new)
    stack = stack_of(reading, disk, aside)
    good_arrays = _arrays_of(reading, good_disk)
    whole = [
        array
        for array in good_arrays.values()
        if any(array["members"].get(part, {}).get("state") == "in_sync" for part in _parts(good_disk))
    ]
    here = {name: list(disk["member_of"].get(name, [])) for name in stack}
    for name in stack:
        if name in reading["arrays"]:
            here[name].append(reading["arrays"][name]["uuid"])
        if "" in here[name]:
            return [_untold("array", name, new)]
    running = {array["uuid"] for array in whole}
    for array in sorted({uuid for uuids in here.values() for uuid in uuids} - running):
        others = [
            device["name"]
            for other in reading["disks"].values()
            if other["name"] != disk["name"]
            for device in (other, *other["partitions"])
            if device["array_uuid"] == array
        ]
        if others:
            return [f"the array {array} is on {new} and also on {', '.join(others)}. Look at both drives"]
        if array in reading["mdadm_conf"]:
            return [f"the array {array} on {new} is named in /etc/mdadm.conf, so it is this server's"]
    for name in stack:
        array = reading["arrays"].get(name)
        others = [member for member in array["members"] if member not in stack] if array else []
        if others:
            return [f"{name} is on {new} and also on {', '.join(others)}. Look at both drives"]

    ours = stack_of(reading, good_disk, [])
    for drive in declared["others"]:
        ours += stack_of(reading, disk_of(reading, drive), []) if disk_of(reading, drive) else []
    return _groups(reading, declared, disk, stack, ours, new)


def _untold(kind, device, new):
    return (
        f"can't read which {kind} {device} on {new} belongs to, so it may be this server's. "
        f"If you know that it isn't, erase this drive by hand: {BY_HAND}#4-find-the-new-drive"
    )


def _groups(reading, declared, disk, stack, ours, new):
    """Refuses a volume group that is, or may be, this host's. Only one on a drive of the host file shows that the host's own is elsewhere."""
    volumes = reading["lvm"]["volumes"]
    here = [volume for volume in volumes if volume["device"] in stack]
    listed = [volume["device"] for volume in here]
    for name in stack:
        kinds = disk["signatures"].get(name, [])
        # LVM passes over a member of an array, and leaves out a copy of a volume that it has seen already.
        if "LVM2_member" in kinds and "linux_raid_member" not in kinds and name not in listed:
            return [_untold("volume group", name, new)]
    for volume in here:
        # A volume in no group has no name of one either.
        if volume["group"] and not volume["group_uuid"]:
            return [_untold("volume group", volume["device"], new)]
        if volume["uuid"] in (reading["lvm"]["devices_file"] or []):
            return [f"{volume['device']} on {new} is in this server's list of LVM devices, so it is this server's"]
    for group in sorted({volume["group_uuid"] for volume in here if volume["group"]}):
        name = next(volume["group"] for volume in here if volume["group_uuid"] == group)
        others = [v["device"] for v in volumes if v["group_uuid"] == group and v["device"] not in stack and v["device"]]
        if others:
            return [f"the volume group {name} is on {new} and also on {', '.join(others)}. Look at both drives"]
        own = [v for v in volumes if v["group"] == name and v["device"] in ours]
        if name in declared["groups"] and not own:
            return [
                f"{new} has a volume group {name} ({group}), and this server's own {name} is seen on no drive of the host file: this one may be it. "
                f"Start the server's own first, or erase this drive by hand: {BY_HAND}#4-find-the-new-drive"
            ]
    return []


def _guid(new, guid):
    return str(uuid.uuid5(NAMESPACE, f"{new}:{guid.lower()}"))


def disk_of(reading, drive):
    return reading["disks"].get(reading["links"].get(drive))


def _names(reading):
    names = {}
    for link, name in reading["links"].items():
        names.setdefault(name, []).append(link)
    return names


def _parts(disk):
    return [part["name"] for part in disk["partitions"]]


def _drive_of(reading, device):
    return next((name for name, disk in reading["disks"].items() if device == name or device in _parts(disk)), None)


def _arrays_of(reading, disk):
    parts = _parts(disk)
    return {name: array for name, array in reading["arrays"].items() if any(part in array["members"] for part in parts)}


def stack_of(reading, disk, aside):
    """Returns the drive, its partitions and everything on top of them, without what was set aside."""
    found = [disk["name"], *(part for part in _parts(disk) if part not in aside)]
    holders = {part["name"]: part["holders"] for part in disk["partitions"]} | {disk["name"]: disk["holders"]}
    for device in found:
        node = reading["arrays"].get(device) or reading["mappings"].get(device) or {}
        above = holders.get(device, node.get("holders", []))
        above = [*above, *(name for name, array in reading["arrays"].items() if device in array["members"])]
        found += [name for name in dict.fromkeys(above) if name not in found]
    return found
