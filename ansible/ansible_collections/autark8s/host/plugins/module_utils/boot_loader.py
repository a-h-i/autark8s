# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.
"""Judges the boot loaders of the good and the new drive: GRUB in a BIOS boot partition, and the firmware's boot entries."""

import re

BIOS_BOOT = "21686148-6449-6e6f-744e-656564454649"


def loaders(firmware, good_disk):
    """Returns which boot loaders the new drive gets: grub, as the good drive has a place for it, and entry, as the firmware keeps a list."""
    found = ["grub"] if any(part["type"] == BIOS_BOOT for part in good_disk["partitions"]) else []
    return [*found, "entry"] if firmware == "uefi" else found


def same_grub(grub):
    """Says whether the new drive's boot code finds its own core image, and that image is the good drive's."""
    good, new = grub["good"], grub["new"]
    return bool(
        new["code"]
        and new["points_to"] == new["start"]
        and new["whole"]
        and new["sectors"]
        and (new["sectors"], new["sum"]) == (good["sectors"], good["sum"])
    )


def parse_entries(text):
    """Returns efibootmgr's boot order and each entry that names a GPT partition, or None when it has no order."""
    order = re.search(r"(?m)^BootOrder: ([0-9A-Fa-f]{4}(?:,[0-9A-Fa-f]{4})*)$", text)
    if not order:
        return None
    entries = []
    for line in text.splitlines():
        found = re.match(r"Boot([0-9A-Fa-f]{4})(\*?) (.*)\t(?:.*/)?HD\(\d+,GPT,([0-9A-Fa-f-]+),[^)]*\)(.*)$", line)
        if found:
            number, active, label, part, rest = found.groups()
            loader = re.search(r"(?i)\\efi\\[^)]*\.efi", rest)
            entries.append(
                {
                    "number": number.upper(),
                    "active": bool(active),
                    "label": label.strip(),
                    "part": part.lower(),
                    "loader": loader[0] if loader else "",
                }
            )
    return {"order": order[1].upper().split(","), "entries": entries}


def installed(entries, part):
    """Returns the active entry in the boot order that loads the installed system from that partition, or None and why."""
    found = [
        entry
        for number in entries["order"]
        for entry in entries["entries"]
        if entry["number"] == number and entry["part"] == part and entry["active"] and _of_system(entry)
    ]
    if not found:
        return None, "no boot entry of the good drive names a loader of the installed system"
    if len({entry["loader"].lower() for entry in found}) > 1:
        return None, f"the boot entries of the good drive name two loaders: {' and '.join(e['loader'] for e in found)}"
    return found[0], ""


def next_entry(entries, partitions, good_part, new_part):
    """Returns the next change to the firmware's list as {does, ...}, or None when the new drive's entry is there and no dead one can go."""
    good, why = installed(entries, good_part)
    if good is None:
        return {"does": "stop", "why": why}
    mine = [e for e in entries["entries"] if e["part"] == new_part and _same_loader(e, good)]
    ready = [e for e in mine if e["active"] and e["number"] in entries["order"]]
    if not mine:
        return {"does": "make the boot entry", "label": good["label"], "loader": good["loader"]}
    if not ready:
        entry = next((e for e in mine if e["active"]), mine[0])
        if not entry["active"]:
            return {"does": "activate the boot entry", "number": entry["number"]}
        place = entries["order"].index(good["number"]) + 1
        order = [*entries["order"][:place], entry["number"], *entries["order"][place:]]
        return {"does": "put the boot entry in the boot order", "order": order}
    dead = dead_entries(entries, partitions, good_part)
    if len(dead) == 1 and partitions is not None:
        return {"does": "delete the dead boot entry", "number": dead[0]["number"]}
    return None


def dead_entries(entries, partitions, good_part):
    """Returns the entries that load this system from a partition that is gone. partitions is None when not every id is known."""
    good, _why = installed(entries, good_part)
    known = partitions or []
    return [e for e in entries["entries"] if good and _same_loader(e, good) and e["part"] not in known]


def _of_system(entry):
    """The firmware writes entries for the generic \\EFI\\BOOT itself."""
    return bool(entry["loader"]) and not entry["loader"].lower().startswith("\\efi\\boot\\")


def _same_loader(entry, good):
    return entry["loader"].lower() == good["loader"].lower()
