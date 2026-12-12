#!/usr/bin/env python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Judges whether a server may be installed, from raw observations and the host's declared variables."""

import json
import re
import shlex
import sys

BY_ID = "/dev/disk/by-id/"
BOOT_ORDER = "/sys/firmware/efi/efivars/BootOrder-8be4df61-93ca-11d2-aa0d-00e098032b8c"
GUARDS = {"G2", "G3", "G4", "G5"}
KEY = re.compile(r"^[A-Za-z0-9+/]+={0,2}$")
MARKER = re.compile(r"^AUTARK8S-INSTALLER-HOSTKEY (ssh-ed25519 [A-Za-z0-9+/]+={0,2})$")
# The package that provides each tool the jump needs, by package manager; the first manager the server has is used.
PACKAGES = {
    "kexec": {"apt-get": "kexec-tools", "dnf": "kexec-tools"},
    "curl": {"apt-get": "curl", "dnf": "curl"},
    "cpio": {"apt-get": "cpio", "dnf": "cpio"},
    "sha256sum": {"apt-get": "coreutils", "dnf": "coreutils"},
    "ssh-keygen": {"apt-get": "openssh-client", "dnf": "openssh"},
}
MANAGERS = ("apt-get", "dnf")
KEYS = {
    "root": "findmnt -n -o SOURCE,FSTYPE /",
    "tools": f"for t in {' '.join(PACKAGES)}; do command -v $t >/dev/null 2>&1 || echo $t; done; "
    f"for m in {' '.join(MANAGERS)}; do if command -v $m >/dev/null 2>&1; then echo +$m; fi; done; echo checked",
    "kexec": "for f in kexec_load_disabled kexec_load_limit_reboot; do "
    'if [ -r /proc/sys/kernel/$f ]; then echo "$f $(cat /proc/sys/kernel/$f)"; fi; done; echo checked',
    "firmware": "if [ -d /sys/firmware/efi ]; then echo uefi; else echo bios; fi",
    "bootorder": f"if [ -r {BOOT_ORDER} ]; then od -An -v -tx1 {BOOT_ORDER}; else echo none; fi",
    "lsblk": "lsblk --json --bytes --paths -o NAME,TYPE,SIZE,FSTYPE,PTTYPE,MOUNTPOINTS",
    "by-id": f'for l in {BY_ID}*; do printf \'%s %s\\n\' "${{l##*/}}" "$(readlink -e "$l")"; done',
    "nics": 'for n in /sys/class/net/*; do [ -e "$n/device" ] && echo "$n"; done; true',
    "addr": "ip -j -d addr show",
    "route": "ip -j route show default",
    "resolv": "cat /etc/resolv.conf",
    "wipefs": f"wipefs --json {BY_ID}<drive>",
    "pvs": "if command -v pvs >/dev/null 2>&1; then pvs --reportformat json -o pv_name,vg_name; "
    """else echo '{"absent": true}'; fi""",
    "processes": "cat /proc/[0-9]*/comm 2>/dev/null | grep -E '^(qemu-system-|(qemu-)?kvm$)'",
}


def _drives(declared):
    """Returns the ids of the system drives, in the host file's order: every drive of the array storage.system.on names, or the one drive."""
    storage = declared.get("storage") or {}
    on = (storage.get("system") or {}).get("on") or ""
    array = (storage.get("arrays") or {}).get(on)
    if isinstance(array, dict):
        return [d for d in array.get("drives") or []]
    return [on] if on else []


def install_commands(declared):
    """Returns the commands the play runs on the server, as [{key, cmd}]."""
    out = []
    for key in KEYS:
        cmd = KEYS[key]
        if key == "wipefs":
            cmd = "wipefs --json " + " ".join(shlex.quote(BY_ID + d) for d in _drives(declared))
        out.append({"key": key, "cmd": cmd})
    return out


def _command(key, declared):
    return KEYS[key].replace("<drive>", (" " + BY_ID).join(_drives(declared)))


def install_collect(results):
    """Returns an observation from the registered raw results, each carrying its key."""
    commands = {}
    for r in results or []:
        if r.get("unreachable"):
            commands[r["item"]["key"]] = {"rc": 255, "stdout": ""}
        elif "rc" in r:
            commands[r["item"]["key"]] = {"rc": r["rc"], "stdout": r.get("stdout", ""), "stderr": r.get("stderr", "")}
    return {"commands": commands}


def install_installer_key(output):
    """Returns {key, errors}: the ed25519 host key the jump's preparation made for the installer, printed once, or why not."""
    keys = []
    for line in (output or "").splitlines():
        m = MARKER.match(line.strip())
        if m:
            keys.append(m.group(1))
    if not keys:
        return {"key": None, "errors": ["no AUTARK8S-INSTALLER-HOSTKEY line"]}
    if len(keys) > 1:
        return {"key": None, "errors": [f"AUTARK8S-INSTALLER-HOSTKEY was printed {len(keys)} times"]}
    return {"key": keys[0], "errors": []}


def install_host_key(text):
    """Returns the ed25519 key in a public key file's text, as "ssh-ed25519 <key>", or an empty string."""
    lines = [l.split() for l in (text or "").splitlines() if l.strip()]
    if len(lines) == 1 and len(lines[0]) >= 2 and lines[0][0] == "ssh-ed25519" and KEY.match(lines[0][1]):
        return "ssh-ed25519 " + lines[0][1]
    return ""


def install_passphrase_errors(value):
    """Returns the names of the rules a passphrase breaks; never the value."""
    if value is None:
        return []
    if not isinstance(value, str):
        return ["isn't a string"]
    errors = []
    if "\n" in value:
        errors.append("has a line break")
    if "\r" in value:
        errors.append("has a carriage return")
    if "\0" in value:
        errors.append("has a NUL")
    if len(value) < 20:
        errors.append("is shorter than 20 characters")

    return errors


def _links(text):
    links = {}
    for line in (text or "").splitlines():
        name, _, target = line.partition(" ")
        if name:
            links[name] = target.strip()
    return links


class Observation:
    """The raw outputs, read with every failure, blank and missing key recorded as an error naming its command."""

    def __init__(self, observed, declared, errors):
        self.cmds = (observed or {}).get("commands") or {}
        self.declared = declared
        self.errors = errors

    def _fail(self, key, why):
        err = (
            ((self.cmds.get(key) or {}).get("stderr") or "").strip().splitlines()
            if isinstance(self.cmds.get(key), dict)
            else []
        )
        self.errors.append(
            f"observation {key} {why}: {_command(key, self.declared)}{f' (stderr: {err[0]})' if err else ''}"
        )

    def text(self, key, none_rcs=()):
        c = self.cmds.get(key)
        if not isinstance(c, dict):
            self._fail(key, "is missing")
            return None
        rc, out = c.get("rc"), c.get("stdout")
        if not isinstance(rc, int) or not isinstance(out, str):
            self._fail(key, "isn't in its format")
            return None
        if rc in none_rcs and not out.strip():
            return ""
        if rc != 0:
            self._fail(key, f"failed with exit code {rc}")
            return None
        if not out.strip():
            self._fail(key, "printed nothing")
            return None
        return out

    def json(self, key):
        text = self.text(key)
        if text is None:
            return None
        try:
            value = json.loads(text)
        except ValueError:
            value = None
        if not isinstance(value, (dict, list)):
            self._fail(key, "isn't in its format")
            return None
        return value


def _walk(node):
    yield node
    for c in node.get("children") or []:
        yield from _walk(c)


def _mounts(node):
    return [m for m in node.get("mountpoints") or [] if m]


class Guard:
    """Runs the guards G2 to G5 over one observation; ok only when each ran on every input and refused nothing."""

    def __init__(self, observed, declared):
        self.d = declared or {}
        self.errors = []
        self.warnings = []
        self.notes = []
        self.held = set()
        self.targets = []
        self.destroys = []
        self.erases = []
        self.packages = []
        self.package_manager = None
        o = Observation(observed, self.d, self.errors)
        self.uplink = None
        self.root = o.text("root")
        self.tools = o.text("tools")
        self.kexec = o.text("kexec")
        firmware = o.text("firmware")
        self.firmware = firmware.strip() if firmware is not None else None
        self.boot_order = self._boot_order(o)
        lsblk = o.json("lsblk")
        self.byid = o.text("by-id")
        self.nics = o.text("nics")
        self.addr = o.json("addr")
        self.route = o.json("route")
        self.resolv = o.text("resolv")
        self.wipefs = o.json("wipefs")
        self.pvs = o.json("pvs")
        self.processes = o.text("processes", none_rcs=(1,))
        self.disks = None
        if isinstance(lsblk, dict) and isinstance(lsblk.get("blockdevices"), list):
            # A zram device is memory that lsblk lists as a disk.
            self.disks = {
                n.get("name"): n
                for n in lsblk["blockdevices"]
                if n.get("type") == "disk" and not str(n.get("name")).startswith("/dev/zram")
            }
        elif lsblk is not None:
            o._fail("lsblk", "isn't in its format")
        self.links = _links(self.byid) if self.byid is not None else None
        if self.addr is not None and not isinstance(self.addr, list):
            o._fail("addr", "isn't in its format")
            self.addr = None
        if self.route is not None and not isinstance(self.route, list):
            o._fail("route", "isn't in its format")
            self.route = None

    def _boot_order(self, o):
        """Returns the firmware's boot order as Boot#### numbers, from the BootOrder variable's bytes; none without one."""
        text = o.text("bootorder")
        if text is None:
            return None
        if text.strip() == "none":
            return []
        try:
            raw = bytes(int(b, 16) for b in text.split())[4:]
        except ValueError:
            raw = b"x"
        if len(raw) % 2:
            o._fail("bootorder", "isn't in its format")
            return None
        return [f"{raw[i] | raw[i + 1] << 8:04X}" for i in range(0, len(raw), 2)]

    def check(self, guard, inputs, problems):
        """Records a guard's problems; it holds only when every input was read and it found none."""
        for p in problems:
            self.errors.append(f"{guard}: {p}")
        if all(i is not None for i in inputs) and not problems:
            self.held.add(guard.split(" ")[0])

    def g2(self):
        p = []
        if self.root is not None:
            source = self.root.split()[0]
            if source.startswith("/dev/"):
                self.notes.append(f"/ is {source}, a block device: the server runs an installed system")
        missing = None
        if self.tools is not None:
            lines = [l.strip() for l in self.tools.splitlines() if l.strip()]
            if lines[-1:] != ["checked"]:
                self.errors.append("observation tools isn't in its format: " + _command("tools", self.d))
            else:
                missing = [l for l in lines[:-1] if not l.startswith("+")]
                p += [f"{t} isn't on the server" for t in self._installable(missing, lines)]
        kexec = self._kexec(p)
        if self.firmware is not None and self.firmware not in ("uefi", "bios"):
            self.errors.append("observation firmware isn't in its format: " + _command("firmware", self.d))
            self.firmware = None
        self.check("G2 running system", [self.root, missing, kexec, self.firmware, self.boot_order], p)

    def _kexec(self, problems):
        """Adds why the kernel will refuse to load another kernel; returns none when the observation can't be read."""
        if self.kexec is None:
            return None
        lines = [l.split() for l in self.kexec.splitlines() if l.strip()]
        if lines[-1:] != [["checked"]] or any(len(l) != 2 for l in lines[:-1]):
            self.errors.append("observation kexec isn't in its format: " + _command("kexec", self.d))
            return None
        limits = dict(lines[:-1])
        if "kexec_load_disabled" not in limits:
            problems.append("the kernel has no kexec: /proc/sys/kernel/kexec_load_disabled isn't there")
        elif limits["kexec_load_disabled"] != "0":
            problems.append("the kernel has kexec switched off: kernel.kexec_load_disabled is 1")
        elif limits.get("kexec_load_limit_reboot") == "0":
            problems.append("the kernel loads no other kernel: kernel.kexec_load_limit_reboot is 0")
        return limits

    def _installable(self, missing, lines):
        """Plans the packages of the missing tools the server's package manager provides; returns the tools left."""
        manager = next((m for m in MANAGERS if "+" + m in lines), None)
        tools = [t for t in missing if manager in PACKAGES.get(t, {})]
        if tools:
            self.package_manager = manager
            self.packages = list(dict.fromkeys(PACKAGES[t][manager] for t in tools))
            self.notes.append(
                f"{', '.join(tools)} {'are' if len(tools) > 1 else 'is'}n't on the server: "
                f"the install adds {', '.join(self.packages)} with {manager}"
            )
        return [t for t in missing if t not in tools]

    def g3(self):
        p = []
        drives = self.d.get("hardware_drives") or []
        if not drives:
            p.append("the host file lists no drives")
        if self.links is not None and self.disks is not None:
            seen = {}
            for did in drives:
                dev = self.links.get(did, "")
                if not dev:
                    p.append(f"the drive {did} isn't on the server")
                elif dev in seen:
                    p.append(f"the drives {seen[dev]} and {did} are both {dev}")
                else:
                    seen[dev] = did
                    if dev not in self.disks:
                        p.append(f"the drive {did} is {dev}, not a disk lsblk lists")
            for disk in self.disks:
                if disk not in seen:
                    p.append(f"the disk {disk} isn't in the host file's hardware.drives")
        mac = (self.d.get("uplink_mac") or "").lower()
        if not mac:
            p.append("the host file has no hardware.uplink.mac")
        elif self.nics is not None and self.addr is not None:
            physical = {l.strip().rsplit("/", 1)[-1] for l in self.nics.splitlines() if l.strip()}
            found = [
                l
                for l in self.addr
                if isinstance(l, dict)
                and l.get("ifname") in physical
                and (l.get("permaddr") or l.get("address") or "").lower() == mac
            ]
            held = [
                a for l in found[:1] for a in l.get("addr_info") or [] if a.get("local") == self.d.get("ansible_host")
            ]
            if not found:
                p.append(f"no physical NIC has the permanent MAC {mac}")
            elif len(found) > 1:
                p.append(
                    f"{len(found)} physical NICs have the permanent MAC {mac}: {', '.join(l['ifname'] for l in found)}"
                )
            elif not held:
                p.append(f"{found[0]['ifname']} doesn't hold the host's address {self.d.get('ansible_host')}")
            elif self.route is not None and self.resolv is not None:
                p += self._uplink(found[0]["ifname"], mac, held[0])
        self.check("G3 hardware", [self.links, self.disks, self.nics, self.addr, self.route, self.resolv], p)

    def _uplink(self, name, mac, held):
        """Records the uplink's network for the kickstart; returns why it can't be read."""
        p = []
        gateways = [
            r.get("gateway") for r in self.route if isinstance(r, dict) and r.get("dev") == name and r.get("gateway")
        ]
        if not gateways:
            p.append(f"no default route goes through {name}")
        observed = [
            l.split()[1] for l in self.resolv.splitlines() if l.startswith("nameserver ") and len(l.split()) > 1
        ]
        dns = self.d.get("nameservers") or [n for n in observed if not n.startswith("127.") and n != "::1"]
        if not dns and self.d.get("project_nameservers"):
            dns = self.d["project_nameservers"]
            self.notes.append(
                "the running system names no resolver the installer could reach: it gets the host's own, "
                + " and ".join(dns)
            )
        if not dns:
            p.append("/etc/resolv.conf names no resolver the installer could reach: set install_nameservers")
        if not p:
            prefix = held.get("prefixlen")
            mask = 0xFFFFFFFF << (32 - prefix) & 0xFFFFFFFF if isinstance(prefix, int) and 0 <= prefix <= 32 else None
            if mask is None:
                return [f"{name} holds {held['local']} without an IPv4 prefix"]
            self.uplink = {
                "name": name,
                "mac": mac,
                "address": held["local"],
                "prefix": prefix,
                "netmask": ".".join(str(mask >> s & 255) for s in (24, 16, 8, 0)),
                "gateway": gateways[0],
                "dns": dns,
            }
        return p

    def g4(self):
        p = []
        drives = _drives(self.d)
        system = (self.d.get("storage") or {}).get("system") or {}
        targets = []
        on = system.get("on") or ""
        shape = []
        if isinstance((self.d.get("storage") or {}).get("arrays", {}).get(on), dict):
            for did in dict.fromkeys(d for d in drives if drives.count(d) > 1):
                shape.append(f"the system array {on} lists the drive {did} twice")
            if len(drives) < 2:
                shape.append(
                    f"the system array {on} has {len(drives)} drive{'' if len(drives) == 1 else 's'}; a mirror needs two or more"
                )
        p += shape
        if shape:
            pass
        elif not drives:
            p.append("the host file has no storage.system.on")
        elif self.links is not None and self.disks is not None:
            for drive in drives:
                if drive not in (self.d.get("hardware_drives") or []):
                    p.append(f"the system drive {drive} isn't in hardware.drives")
                    continue
                dev = self.links.get(drive, "")
                if not dev:
                    p.append(f"the system drive {drive} isn't on the server")
                elif dev not in self.disks:
                    p.append(f"the system drive {drive} is {dev}, not a whole disk")
                else:
                    targets.append({"id": drive, "device": dev})
                    p += self._too_small(drive, dev, system)
            if len(targets) == len(drives):
                self.targets = targets
        else:
            for drive in drives:
                if drive not in (self.d.get("hardware_drives") or []):
                    p.append(f"the system drive {drive} isn't in hardware.drives")
        if system.get("encrypted") is True:
            if not self.d.get("has_passphrase"):
                p.append("the root is encrypted and luks_passphrase isn't set")
            for e in self.d.get("passphrase_errors") or []:
                p.append("luks_passphrase " + e)
        elif self.d.get("has_passphrase"):
            self.notes.append("luks_passphrase is set and not used: the root isn't encrypted")
        self.check("G4 target", [self.targets or None], p)

    def _too_small(self, drive, dev, system):
        """Returns a problem when a system drive can't hold the first megabyte, its boot partition, /boot, the root and the table's copy."""
        boot, root, size = system.get("boot_gib"), system.get("root_gib"), self.disks[dev].get("size")
        if not all(isinstance(v, int) and not isinstance(v, bool) for v in (boot, root, size)):
            return []
        need = 1 + (1 if self.firmware == "bios" else 256) + (boot + root) * 1024 + 1
        if size // 2**20 >= need:
            return []
        return [
            f"the system drive {drive} holds {size // 2**20} MiB, and its partitions need {need} MiB (boot_gib {boot}, root_gib {root})"
        ]

    def g5(self):
        """Says what of the host is in use: a mounted drive is information, a running VM a warning."""
        if self.links is not None and self.disks is not None:
            for did in self.d.get("hardware_drives") or []:
                disk = self.disks.get(self.links.get(did, ""))
                for n in _walk(disk) if disk else []:
                    if _mounts(n):
                        self.notes.append(f"{n.get('name')} is mounted at {', '.join(_mounts(n))}")
        vms = [l.strip() for l in (self.processes or "").splitlines() if l.strip()]
        if vms:
            many = len(vms) > 1
            self.warnings.append(
                f"{len(vms)} VM{'s run' if many else ' runs'} on the server ({', '.join(sorted(set(vms)))}): "
                f"the install ends {'them' if many else 'it'}"
            )
        self.check("G5 running", [self.links, self.disks, self.processes], [])

    def information(self):
        clusters = self.d.get("clusters") or []
        self.notes.append("listed by the clusters: " + ", ".join(clusters) if clusters else "listed by no cluster")
        if not self.targets:
            return
        many = len(self.targets) > 1
        for t in self.targets:
            self.destroys += [n.get("name") for n in _walk(self.disks[t["device"]])]
        sigs = (self.wipefs or {}).get("signatures") if isinstance(self.wipefs, dict) else None
        if sigs is None:
            if self.wipefs is not None:
                self.errors.append("observation wipefs isn't in its format: " + _command("wipefs", self.d))
        else:
            for s in sigs:
                self.notes.append(
                    f"signature on the system drive: {s.get('type')} on {self._signed(s, many)} at {s.get('offset')}"
                )
        for t in self.targets:
            for n in list(_walk(self.disks[t["device"]]))[1:]:
                if n.get("fstype"):
                    self.notes.append(f"signature on the system drive: {n['fstype']} on {n.get('name')}")
        report = (self.pvs or {}).get("report") if isinstance(self.pvs, dict) else None
        if isinstance(self.pvs, dict) and self.pvs.get("absent") is True:
            self.notes.append("the server has no pvs: the volume groups on the drives it erases go unnamed")
        elif not isinstance(report, list):
            if self.pvs is not None:
                self.errors.append("observation pvs isn't in its format: " + _command("pvs", self.d))
        else:
            for pv in [pv for r in report for pv in (r.get("pv") or [])]:
                if pv.get("pv_name") in self.destroys and pv.get("vg_name"):
                    self.notes.append(f"volume group {pv['vg_name']} on {pv['pv_name']}: destroyed")
        # A volume group the host file declares on a system drive, or on the system array when the system does. The note
        # speaks of the declaration, not of anything found: what the drives hold is listed above.
        on_system = {t["id"] for t in self.targets} | {((self.d.get("storage") or {}).get("system") or {}).get("on")}
        for vg, spec in sorted(((self.d.get("storage") or {}).get("volume_groups") or {}).items()):
            if (spec or {}).get("on") in on_system:
                self.notes.append(
                    f"{vg} is declared on {'these drives' if many else 'this drive'}: what {'they hold' if many else 'it holds'} now is erased, and the storage role makes {vg} after the install"
                )
        system_ids = {t["id"] for t in self.targets}
        system_devices = {t["device"] for t in self.targets}
        for did in self.d.get("hardware_drives") or []:
            other = self.links.get(did, "")
            # Never a system drive, by its id or by the device it shares with one (G3 refuses that case).
            if did in system_ids or other in system_devices or other not in self.disks:
                continue
            node = self.disks[other]
            held = ([node["pttype"]] if node.get("pttype") else []) + [
                f"{n['fstype']} on {n.get('name')}" for n in list(_walk(node))[1:] if n.get("fstype")
            ]
            self.erases.append({"id": did, "device": other})
            self.notes.append(f"erased: {did} ({other}): {', '.join(held) or 'blank'}")

    def _signed(self, sig, many):
        """Returns the system drive's device a wipefs signature is on; wipefs names a disk by the name it was given."""
        if not many:
            return self.targets[0]["device"]
        for t in self.targets:
            if sig.get("device") in (t["device"], t["device"].rsplit("/", 1)[-1], BY_ID + t["id"]):
                return t["device"]
        return sig.get("device")

    def facts(self):
        """Returns what the kickstart needs from the server: its firmware, the uplink's network, the firmware's boot order."""
        return {"firmware": self.firmware, "uplink": self.uplink, "boot_order": self.boot_order or []}

    def run(self):
        self.g2()
        self.g3()
        self.g4()
        self.g5()
        self.information()
        ok = not self.errors and self.held == GUARDS
        return {
            "ok": ok,
            "errors": self.errors,
            "warnings": self.warnings,
            "notes": self.notes,
            "targets": self.targets,
            "destroys": self.destroys,
            "erases": self.erases,
            "packages": self.packages,
            "package_manager": self.package_manager,
            "facts": self.facts(),
        }


def install_guard(observed, declared):
    """Returns {ok, errors, warnings, notes, targets, destroys, erases, packages, package_manager, facts} for one server."""
    return Guard(observed, declared).run()


class FilterModule:
    """The install playbook's filters."""

    def filters(self):
        return {
            "install_guard": install_guard,
            "install_commands": install_commands,
            "install_collect": install_collect,
            "install_installer_key": install_installer_key,
            "install_host_key": install_host_key,
            "install_passphrase_errors": install_passphrase_errors,
        }


def main(argv):
    if argv[1:2] == ["--commands"] and len(argv) == 3:
        with open(argv[2]) as f:
            print(json.dumps(install_commands(json.load(f)), indent=1))
        return 0
    print("usage: install_guard.py --commands declared.json", file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))
