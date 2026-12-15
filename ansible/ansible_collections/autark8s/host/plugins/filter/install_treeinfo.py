# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Reads the installer kernel's and initrd's sha256 sums from the text of a tree's .treeinfo."""

import re

FILES = {"vmlinuz": "images/pxeboot/vmlinuz", "initrd": "images/pxeboot/initrd.img"}
SUM = re.compile(r"^(?P<path>\S+)\s*=\s*sha256:(?P<sum>[0-9a-f]{64})\s*$")


def install_treeinfo(text):
    """Returns {vmlinuz, initrd, errors}: each sum, or None with its path in errors when absent or listed twice."""
    found = {}
    for line in (text or "").splitlines():
        m = SUM.match(line.strip())
        if m:
            found.setdefault(m["path"], []).append(m["sum"])
    out, errors = {}, []
    for key, path in FILES.items():
        sums = found.get(path, [])
        out[key] = sums[0] if len(sums) == 1 else None
        if out[key] is None:
            errors.append(path)
    return {**out, "errors": errors}


class FilterModule:
    """The install role's treeinfo filter."""

    def filters(self):
        return {"install_treeinfo": install_treeinfo}
