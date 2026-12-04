#!/usr/bin/env python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Judges whether a server may be installed, from raw observations and the host's declared variables."""

import json
import re
import shlex
import sys

INSTALLIMAGE_DIR = "/root/.oldroot/nfs/install"
IMAGES_DIR = "/root/.oldroot/nfs/images"
BY_ID = "/dev/disk/by-id/"
GUARDS = {"G2", "G3", "G4", "G5", "G6"}
DEVICE = re.compile(r"^/dev/[A-Za-z0-9_][A-Za-z0-9_./:-]*$")
HOST = re.compile(r"^[a-z][a-z0-9-]*$")
MARKER = re.compile(r"^AUTARK8S-HOSTKEY (ssh-ed25519 [A-Za-z0-9+/]+={0,2})(?: .*)?$")
KEYS = {
    "hostname": "hostname",
    "cmdline": "cat /proc/cmdline",
    "root": "findmnt -n -o SOURCE,FSTYPE /",
    "installimage": "export PATH=$PATH:%s; command -v installimage" % INSTALLIMAGE_DIR,
    "python3": "python3 --version",
    "images": "for f in %s/*; do [ -f \"$f\" ] && printf '%%s\\n' \"$f\"; done; true" % IMAGES_DIR,
    "lsblk": "lsblk --json --bytes --paths -o NAME,TYPE,SIZE,FSTYPE,PTTYPE,MOUNTPOINTS",
    "by-id": "for l in %s*; do printf '%%s %%s\\n' \"${l##*/}\" \"$(readlink -e \"$l\")\"; done" % BY_ID,
    "nics": "find /sys/class/net -mindepth 1 -maxdepth 1 -exec test -e {}/device \\; -print",
    "addr": "ip -j -d addr show",
    "wipefs": "wipefs --json %s<drive>" % BY_ID,
    "pvs": "pvs --reportformat json -o pv_name,vg_name",
    "processes": "pgrep -a '^(qemu|libvirtd|virtqemud|installimage)'",
    "robot": "scripts/robot host status <name> --no-ssh",
    "config": "scripts/robot host installimage <name> --device <device>",
}
SERVER_KEYS = [k for k in KEYS if k not in ("robot", "config")]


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
    for key in SERVER_KEYS:
        cmd = KEYS[key]
        if key == "wipefs":
            cmd = "wipefs --json " + " ".join(shlex.quote(BY_ID + d) for d in _drives(declared))
        out.append({"key": key, "cmd": cmd})
    return out


def _command(key, declared, devices=None):
    name = str(declared.get("name") or "<name>")
    return (KEYS[key].replace("<name>", name).replace("<drive>", (" " + BY_ID).join(_drives(declared)))
            .replace("<device>", " --device ".join(devices) if devices else "<device>"))


def install_names(install_host, erase_confirmed, play_hosts, limit, check_mode):
    """Returns why the names on the command line don't name one host twice (G1); empty when they do."""
    if install_host is None:
        return ["install_host isn't set: name the host with -e install_host=<name>"]
    if not isinstance(install_host, str) or not HOST.match(install_host):
        return ["install_host '%s' isn't a host name" % install_host]
    problems = []
    if install_host not in (play_hosts or []):
        problems.append("install_host %s isn't a host in this play (the inventory, after --limit)" % install_host)
    if (limit or "all") not in ("all", install_host):
        problems.append("--limit %s isn't the host's name: give --limit %s, or none" % (limit, install_host))
    if erase_confirmed is not None and erase_confirmed != install_host:
        problems.append("erase_confirmed %s isn't install_host %s" % (erase_confirmed, install_host))
    if erase_confirmed is None and not check_mode:
        problems.append("a real run erases the system drive: add -e erase_confirmed=%s, or --check for the dry run" % install_host)
    return problems


def install_collect(results, robot=None, config=None):
    """Returns an observation from the registered raw results, each carrying its key, and the two local commands."""
    commands = {}
    for r in results or []:
        if r.get("unreachable"):
            commands[r["item"]["key"]] = {"rc": 255, "stdout": ""}
        elif "rc" in r:
            commands[r["item"]["key"]] = {"rc": r["rc"], "stdout": r.get("stdout", ""), "stderr": r.get("stderr", "")}
    for key, r in (("robot", robot), ("config", config)):
        if r and "rc" in r:
            commands[key] = {"rc": r["rc"], "stdout": r.get("stdout", ""), "stderr": r.get("stderr", "")}
    return {"commands": commands}


def install_marker(log):
    """Returns {key, errors}: the ed25519 host key post-install printed as its last line, once, or why not."""
    keys = []
    for line in (log or "").splitlines():
        m = MARKER.match(line.strip())
        if m:
            keys.append(m.group(1))
    if not keys:
        return {"key": None, "errors": ["no AUTARK8S-HOSTKEY line"]}
    if len(keys) > 1:
        return {"key": None, "errors": ["post-install printed AUTARK8S-HOSTKEY %d times" % len(keys)]}
    return {"key": keys[0], "errors": []}


def install_scanned_key(text, address):
    """Returns the ed25519 key ssh-keyscan printed for the address, as "ssh-ed25519 <key>", or an empty string."""
    for line in (text or "").splitlines():
        parts = line.split()
        if len(parts) >= 3 and parts[0] == address and parts[1] == "ssh-ed25519":
            return "ssh-ed25519 " + parts[2]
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
    if "PASSWD" in value:
        errors.append("contains PASSWD")
    return errors


def _links(text):
    links = {}
    for line in (text or "").splitlines():
        name, _, target = line.partition(" ")
        if name:
            links[name] = target.strip()
    return links


def install_system_devices(observed, declared):
    """Returns the device each system drive's by-id link resolves to, in the host file's order; none unless every one does."""
    c = ((observed or {}).get("commands") or {}).get("by-id") or {}
    if c.get("rc") != 0 or not _drives(declared):
        return []
    links = _links(c.get("stdout"))
    devices = [links.get(d, "") for d in _drives(declared)]
    return devices if all(DEVICE.match(d) and ".." not in d for d in devices) else []


def install_device_args(devices):
    """Returns the arguments that give scripts/robot host installimage each device: --device once per drive."""
    return [a for d in devices or [] for a in ("--device", d)]


class Observation:
    """The raw outputs, read with every failure, blank and missing key recorded as an error naming its command."""

    def __init__(self, observed, declared, errors):
        self.cmds = (observed or {}).get("commands") or {}
        self.declared = declared
        self.errors = errors
        self.devices = install_system_devices(observed, declared)

    def _fail(self, key, why):
        err = ((self.cmds.get(key) or {}).get("stderr") or "").strip().splitlines() if isinstance(self.cmds.get(key), dict) else []
        self.errors.append("observation %s %s: %s%s" % (key, why, _command(key, self.declared, self.devices),
                                                       " (stderr: %s)" % err[0] if err else ""))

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
            self._fail(key, "failed with exit code %s" % rc)
            return None
        if not out.strip():
            self._fail(key, "printed nothing")
            return None
        return out.replace("\r\n", "\n")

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
    """Runs the guards G2 to G6 over one observation; ok only when each ran on every input and held."""

    def __init__(self, observed, declared):
        self.d = declared or {}
        self.errors = []
        self.notes = []
        self.held = set()
        self.targets = []
        self.destroys = []
        self.erases = []
        o = Observation(observed, self.d, self.errors)
        self.devices = o.devices
        self.hostname = o.text("hostname")
        self.cmdline = o.text("cmdline")
        self.root = o.text("root")
        self.installimage = self._installimage(o)
        self.python3 = o.text("python3")
        self.images = o.text("images")
        lsblk = o.json("lsblk")
        self.byid = o.text("by-id")
        self.nics = o.text("nics")
        self.addr = o.json("addr")
        self.wipefs = o.json("wipefs")
        self.pvs = o.json("pvs")
        self.processes = o.text("processes", none_rcs=(1,))
        self.robot = o.text("robot")
        self.config = o.text("config")
        self.disks = None
        if isinstance(lsblk, dict) and isinstance(lsblk.get("blockdevices"), list):
            self.disks = {n.get("name"): n for n in lsblk["blockdevices"] if n.get("type") == "disk"}
        elif lsblk is not None:
            o._fail("lsblk", "isn't in its format")
        self.links = _links(self.byid) if self.byid is not None else None
        if self.addr is not None and not isinstance(self.addr, list):
            o._fail("addr", "isn't in its format")
            self.addr = None

    def _installimage(self, o):
        c = o.cmds.get("installimage")
        if isinstance(c, dict) and c.get("rc") == 1 and not (c.get("stdout") or "").strip():
            self.errors.append("G2 rescue: installimage isn't on the server (%s)" % KEYS["installimage"])
            return None
        return o.text("installimage")

    def check(self, guard, inputs, problems):
        """Records a guard's problems; it holds only when every input was read and it found none."""
        for p in problems:
            self.errors.append("%s: %s" % (guard, p))
        if all(i is not None for i in inputs) and not problems:
            self.held.add(guard.split(" ")[0])

    def g2(self):
        p = []
        if self.hostname is not None and self.hostname.strip() != "rescue":
            p.append("the hostname is %s, not rescue" % self.hostname.strip())
        if self.cmdline is not None and not any(t.startswith("BOOTIF=") for t in self.cmdline.split()):
            p.append("/proc/cmdline has no BOOTIF=")
        if self.root is not None:
            source = self.root.split()[0]
            if source.startswith("/dev/"):
                p.append("/ is %s, a block device" % source)
        if self.python3 is not None and not self.python3.startswith("Python 3."):
            p.append("python3 --version printed %s, not Python 3" % self.python3.strip())
        self.check("G2 rescue", [self.hostname, self.cmdline, self.root, self.installimage, self.python3], p)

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
                    p.append("the drive %s isn't on the server" % did)
                elif dev in seen:
                    p.append("the drives %s and %s are both %s" % (seen[dev], did, dev))
                else:
                    seen[dev] = did
                    if dev not in self.disks:
                        p.append("the drive %s is %s, not a disk lsblk lists" % (did, dev))
            for disk in self.disks:
                if disk not in seen:
                    p.append("the disk %s isn't in the host file's hardware.drives" % disk)
        mac = (self.d.get("uplink_mac") or "").lower()
        if not mac:
            p.append("the host file has no hardware.uplink.mac")
        elif self.nics is not None and self.addr is not None:
            physical = {l.strip().rsplit("/", 1)[-1] for l in self.nics.splitlines() if l.strip()}
            found = [l for l in self.addr if isinstance(l, dict) and l.get("ifname") in physical
                     and (l.get("permaddr") or l.get("address") or "").lower() == mac]
            if not found:
                p.append("no physical NIC has the permanent MAC %s" % mac)
            elif len(found) > 1:
                p.append("%d physical NICs have the permanent MAC %s: %s" % (len(found), mac, ", ".join(l["ifname"] for l in found)))
            elif self.d.get("ansible_host") not in [a.get("local") for a in found[0].get("addr_info") or []]:
                p.append("%s doesn't hold the host's address %s" % (found[0]["ifname"], self.d.get("ansible_host")))
        self.check("G3 hardware", [self.links, self.disks, self.nics, self.addr], p)

    def g4(self):
        p = []
        fields = None
        if self.robot is not None:
            fields = {}
            for line in self.robot.splitlines():
                m = re.match(r"^([A-Z][A-Z ]*?)\s{2,}(\S.*)$", line)
                if m:
                    fields[m.group(1)] = m.group(2).strip()
            if not all(k in fields for k in ("SERVER", "ADDRESS", "CANCELLED")) or fields["CANCELLED"] not in ("true", "false"):
                self.errors.append("observation robot isn't in its format: " + _command("robot", self.d))
                fields = None
        pid = self.d.get("provider_id")
        if pid in (None, ""):
            p.append("the host file has no provider_id")
        if fields is not None:
            server = fields["SERVER"].split()[0]
            if pid not in (None, "") and server != str(pid):
                p.append("Robot answered for server %s, not the host file's provider_id %s" % (server, pid))
            if fields["ADDRESS"] != self.d.get("ansible_host"):
                p.append("Robot's address for server %s is %s, not %s" % (server, fields["ADDRESS"], self.d.get("ansible_host")))
            if fields["CANCELLED"] != "false":
                p.append("server %s is cancelled" % server)
        self.check("G4 Robot", [fields], p)

    def g5(self):
        p = []
        drives = _drives(self.d)
        system = (self.d.get("storage") or {}).get("system") or {}
        targets = []
        on = system.get("on") or ""
        shape = []
        if isinstance((self.d.get("storage") or {}).get("arrays", {}).get(on), dict):
            for did in dict.fromkeys(d for d in drives if drives.count(d) > 1):
                shape.append("the system array %s lists the drive %s twice" % (on, did))
            if len(drives) < 2:
                shape.append("the system array %s has %d drive%s; a mirror needs two or more" % (on, len(drives), "" if len(drives) == 1 else "s"))
        p += shape
        if shape:
            pass
        elif not drives:
            p.append("the host file has no storage.system.on")
        elif self.links is not None and self.disks is not None:
            for drive in drives:
                if drive not in (self.d.get("hardware_drives") or []):
                    p.append("the system drive %s isn't in hardware.drives" % drive)
                    continue
                dev = self.links.get(drive, "")
                if not dev:
                    p.append("the system drive %s isn't on the server" % drive)
                elif dev not in self.disks:
                    p.append("the system drive %s is %s, not a whole disk" % (drive, dev))
                else:
                    targets.append({"id": drive, "device": dev})
            if len(targets) == len(drives):
                self.targets = targets
        else:
            for drive in drives:
                if drive not in (self.d.get("hardware_drives") or []):
                    p.append("the system drive %s isn't in hardware.drives" % drive)
        images = None
        if self.images is not None:
            images = {l.strip() for l in self.images.splitlines() if l.strip()}
        config_read = None
        if self.config is not None:
            lines = self.config.splitlines()
            # DRIVE<n> lines by their number; one DRIVE1 and one IMAGE, and the numbers 1 to n, or the config isn't read.
            numbered = [(int(m.group(1)), m.group(2).strip()) for m in
                        (re.match(r"^DRIVE([0-9]+) (\S.*)$", l) for l in lines) if m]
            image = [l.split(None, 1)[1].strip() for l in lines if l.startswith("IMAGE ") and len(l.split(None, 1)) == 2]
            numbers = sorted(n for n, _ in numbered)
            if numbers != list(range(1, len(numbers) + 1)) or not numbers or len(image) != 1:
                self.errors.append("observation config isn't in its format: " + _command("config", self.d, self.devices))
            else:
                config_read = True
                config_drives = [dev for _, dev in sorted(numbered)]
                wanted = [t["device"] for t in self.targets]
                if self.targets and config_drives != wanted:
                    if len(config_drives) == 1 and len(wanted) == 1:
                        p.append("the config's DRIVE1 is %s, not the system drive %s" % (config_drives[0], wanted[0]))
                    else:
                        p.append("the config's drives are %s, not the system drives %s" % (", ".join(config_drives), ", ".join(wanted)))
                if len(config_drives) > 1 and "SWRAID 1" not in [l.strip() for l in lines]:
                    p.append("the config names %d drives without SWRAID 1" % len(config_drives))
                if images is not None and image[0] not in images:
                    p.append("the config's IMAGE %s isn't a file on the server" % image[0])
            if any(l.startswith("CRYPTPASSWORD") for l in lines):
                p.append("the config holds a CRYPTPASSWORD line")
        if system.get("encrypted") is True:
            if not self.d.get("has_passphrase"):
                p.append("the root is encrypted and luks_passphrase isn't set")
            for e in self.d.get("passphrase_errors") or []:
                p.append("luks_passphrase " + e)
        elif self.d.get("has_passphrase"):
            self.notes.append("luks_passphrase is set and not used: the root isn't encrypted")
        self.check("G5 target", [self.targets or None, images, config_read], p)

    def g6(self):
        p = []
        if self.links is not None and self.disks is not None:
            for did in self.d.get("hardware_drives") or []:
                disk = self.disks.get(self.links.get(did, ""))
                for n in _walk(disk) if disk else []:
                    if _mounts(n):
                        p.append("%s is mounted at %s" % (n.get("name"), ", ".join(_mounts(n))))
        if self.processes:
            names = [l.split(None, 1)[1].split()[0] if len(l.split()) > 1 else l.strip() for l in self.processes.splitlines() if l.strip()]
            p.append("%s run" % ", ".join(names))
        self.check("G6 running", [self.links, self.disks, self.processes], p)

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
                self.notes.append("signature on the system drive: %s on %s at %s" % (s.get("type"), self._signed(s, many), s.get("offset")))
        for t in self.targets:
            for n in list(_walk(self.disks[t["device"]]))[1:]:
                if n.get("fstype"):
                    self.notes.append("signature on the system drive: %s on %s" % (n["fstype"], n.get("name")))
        report = (self.pvs or {}).get("report") if isinstance(self.pvs, dict) else None
        if not isinstance(report, list):
            if self.pvs is not None:
                self.errors.append("observation pvs isn't in its format: " + _command("pvs", self.d))
        else:
            for pv in [pv for r in report for pv in (r.get("pv") or [])]:
                if pv.get("pv_name") in self.destroys and pv.get("vg_name"):
                    self.notes.append("volume group %s on %s: destroyed" % (pv["vg_name"], pv["pv_name"]))
        # A volume group the host file declares on a system drive, or on the system array when the system does. The note
        # speaks of the declaration, not of anything found: what the drives hold is listed above.
        on_system = {t["id"] for t in self.targets} | {((self.d.get("storage") or {}).get("system") or {}).get("on")}
        for vg, spec in sorted(((self.d.get("storage") or {}).get("volume_groups") or {}).items()):
            if (spec or {}).get("on") in on_system:
                self.notes.append("%s is declared on %s: what %s now is erased, and the storage role makes %s after the install"
                                  % (vg, "these drives" if many else "this drive", "they hold" if many else "it holds", vg))
        system_ids = {t["id"] for t in self.targets}
        system_devices = {t["device"] for t in self.targets}
        for did in self.d.get("hardware_drives") or []:
            other = self.links.get(did, "")
            # Never a system drive, by its id or by the device it shares with one (G3 refuses that case).
            if did in system_ids or other in system_devices or other not in self.disks:
                continue
            node = self.disks[other]
            held = ([node["pttype"]] if node.get("pttype") else []) + \
                ["%s on %s" % (n["fstype"], n.get("name")) for n in list(_walk(node))[1:] if n.get("fstype")]
            self.erases.append({"id": did, "device": other})
            self.notes.append("erased: %s (%s): %s" % (did, other, ", ".join(held) or "blank"))

    def _signed(self, sig, many):
        """Returns the system drive's device a wipefs signature is on; wipefs names a disk by the name it was given."""
        if not many:
            return self.targets[0]["device"]
        for t in self.targets:
            if sig.get("device") in (t["device"], t["device"].rsplit("/", 1)[-1], BY_ID + t["id"]):
                return t["device"]
        return sig.get("device")

    def run(self):
        self.g2()
        self.g3()
        self.g4()
        self.g5()
        self.g6()
        self.information()
        ok = not self.errors and self.held == GUARDS
        return {"ok": ok, "errors": self.errors, "notes": self.notes, "targets": self.targets,
                "destroys": self.destroys, "erases": self.erases}


def install_guard(observed, declared):
    """Returns {ok, errors, notes, targets, destroys, erases} for one server."""
    return Guard(observed, declared).run()


class FilterModule:
    """The install playbook's filters."""

    def filters(self):
        return {"install_guard": install_guard, "install_commands": install_commands, "install_names": install_names,
                "install_collect": install_collect, "install_marker": install_marker,
                "install_scanned_key": install_scanned_key,
                "install_passphrase_errors": install_passphrase_errors, "install_system_devices": install_system_devices,
                "install_device_args": install_device_args}


def main(argv):
    if argv[1:] == ["--keys"]:
        print("\n".join(KEYS))
        return 0
    if argv[1:2] == ["--commands"] and len(argv) == 3:
        with open(argv[2]) as f:
            print(json.dumps(install_commands(json.load(f)), indent=1))
        return 0
    if argv[1:2] == ["--marker"] and len(argv) == 3:
        with open(argv[2], "rb") as f:
            print(json.dumps(install_marker(f.read().decode("utf-8", "replace"))))
        return 0
    if argv[1:2] == ["--passphrase-errors"] and len(argv) == 3:
        with open(argv[2], "rb") as f:
            print(json.dumps(install_passphrase_errors(f.read().decode("utf-8", "surrogateescape"))))
        return 0
    if len(argv) != 3:
        print("usage: install_guard.py observed.json declared.json | --commands declared.json | --passphrase-errors <file> "
              "| --marker <log> | --keys",
              file=sys.stderr)
        return 2
    with open(argv[1]) as f, open(argv[2]) as g:
        print(json.dumps(install_guard(json.load(f), json.load(g)), indent=1))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
