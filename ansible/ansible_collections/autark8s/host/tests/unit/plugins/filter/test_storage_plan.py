# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Unit tests of the storage role's filters: the planner that decides what to create, wipe or refuse on a host."""

import copy
import json
import os
import re
import shlex
import subprocess
import uuid as uuidlib

import pytest

from ansible_collections.autark8s.host.plugins.filter.storage_plan import (
    Observation,
    Planner,
    main,
    storage_collect,
    storage_allocated,
    storage_describe,
    storage_drive_commands,
    storage_dump_safe,
    storage_erases,
    storage_moved,
    storage_overwriting,
    storage_plan,
    storage_preflight,
    storage_prepare,
    storage_probes,
    storage_reprobe,
    storage_resolve,
    storage_resolve_commands,
    storage_vm_probes,
    storage_unwritten,
    storage_wiring,
    systemd_escape_path,
)

GIB = 2**30
MIB = 2**20
EXTENT = 4 * MIB
BIOS = "21686148-6449-6E6F-744E-656564454649"
ESP = "C12A7328-F81F-11D2-BA4B-00A0C93EC93B"
LINUX = "0FC63DAF-8483-4772-8E79-3D69D8477DE4"
T_LUKS = "CA7D7CCB-63ED-4C53-861C-1742536059CC"
T_LVM = "E6D6D379-F507-44C2-A23C-238F2A3DF928"
T_RAID = "A19D880F-05FC-4D3B-A006-743F0F84911E"
A, B, C, D = "nvme-A", "nvme-B", "ata-C", "ata-D"
DEV_A, DEV_B, DEV_C, DEV_D = "/dev/nvme0n1", "/dev/nvme1n1", "/dev/sda", "/dev/sdb"
H1, H2 = "ata-H1", "ata-H2"
ROOT_LUKS = "c0000000-0000-4000-8000-000000000003"
VMS_LUKS = "c0000000-0000-4000-8000-000000000004"
DATA_LUKS = "c0000000-0000-4000-8000-00000000000b"
REINSTALL = "Changing it is a reinstall."
NS = uuidlib.UUID("00000000-0000-4000-8000-000000000000")


def uid(*parts):
    return str(uuidlib.uuid5(NS, ":".join(str(p) for p in parts)))


def lvm_uid(*parts):
    h = uuidlib.uuid5(NS, ":".join(str(p) for p in parts)).hex
    return "-".join([h[:6], h[6:10], h[10:14], h[14:18], h[18:22], h[22:26], h[26:32]])


def md_uid(*parts):
    h = uuidlib.uuid5(NS, ":".join(str(p) for p in parts)).hex
    return ":".join([h[0:8], h[8:16], h[16:24], h[24:32]])


def member_uid(array):
    """An array's UUID as wipefs prints it on a member; md_uid is the same one as mdadm prints it."""
    return str(uuidlib.UUID(array.replace(":", "")))


def pnode(dev, n):
    return f"{dev}{'p' if dev[-1].isdigit() else ''}{n}"


class Render:
    """Renders a host described compactly (drives, partitions, what sits on each, arrays, mounts, VMs) as raw outputs."""

    def __init__(self, sc):
        self.sc = sc
        self.blk, self.order, self.kids, self.mounts = {}, [], {}, []
        self.pvs, self.lvs, self.vgs, self.segs, self.alias = [], [], {}, [], {}
        self.luks, self.crypt, self.md_members, self.member_sb, self.member_fs = {}, {}, {}, {}, {}
        self.drive_devs, self.tables, self.out = {}, {}, {}

    def node(self, name, typ, size, parent=None, **kw):
        if name not in self.blk:
            sector = self.blk[parent]["log-sec"] if parent else kw.pop("sector", 512)
            self.blk[name] = dict(name=name, type=typ, size=size, pkname=parent, start=None, mountpoints=[None])
            self.blk[name].update({"log-sec": sector, "fstype": None, "uuid": None}, **kw)
            self.order.append(name)
        if parent:
            self.kids.setdefault(parent, [])
            if name not in self.kids[parent]:
                self.kids[parent].append(name)

    def content(self, dev, size, c, where):
        if not c:
            return
        b = self.blk[dev]
        if "fs" in c:
            b["fstype"], b["uuid"] = c["fs"], c.get("uuid", uid(where, "fs"))
            if c.get("mount"):
                b["mountpoints"] = [c["mount"]]
                self.mounts.append((c["mount"], dev, c["fs"]))
        elif "luks" in c:
            lk = c["luks"]
            u = lk.get("uuid", uid(where, "luks"))
            b["fstype"], b["uuid"] = "crypto_LUKS", u
            offset, sector = lk.get("offset", 16 * MIB), lk.get("sector", 4096)
            self.luks[dev] = dict(uuid=u, label=lk.get("label"), offset=offset, sector=sector)
            if lk.get("open", True):
                name = lk.get("mapper", "luks-" + u)
                msize = lk.get("size", size - offset)
                self.node("/dev/mapper/" + name, "crypt", msize, dev, **{"log-sec": sector})
                self.crypt[name] = dict(device=lk.get("status_device", dev), offset=offset // 512, size=msize // 512)
                self.crypt[name]["sector"] = sector
                self.content("/dev/mapper/" + name, msize, lk.get("content"), where + ":luks")
        elif "pv" in c:
            self.pv(dev, size, c["pv"], where)
        elif "md" in c:
            array = self.sc.get("arrays", {}).get(c["md"], {}).get("uuid", md_uid(c["md"], "md"))
            b["fstype"], b["uuid"] = "linux_raid_member", member_uid(array)
            self.md_members.setdefault(c["md"], []).append(dev)

    def pv(self, dev, size, p, where):
        vg = p.get("vg", "")
        vg_uuid = p.get("vg_uuid", lvm_uid(vg, "vg") if vg else "")
        pe_start, dev_size = p.get("pe_start", MIB), p.get("dev_size", size)
        count = p.get("pe_count", (dev_size - pe_start) // EXTENT)
        self.blk[dev]["fstype"], self.blk[dev]["uuid"] = "LVM2_member", p.get("pv_uuid", lvm_uid(where, "pv"))
        used, pos, segs = 0, 0, []
        for lv in p.get("lvs", []):
            ranges = lv.get("segments") or [[pos, lv["extents"]]]
            for start, n in ranges:
                segs.append((start, n, lv["name"]))
                used += n
                pos = max(pos, start + n)
            dm = f"/dev/mapper/{vg.replace('-', '--')}-{lv['name'].strip('[]').replace('-', '--')}"
            seen = any(x["lv_name"] == lv["name"] and x["vg_uuid"] == vg_uuid for x in self.lvs)
            if not lv["name"].startswith("["):
                self.alias[f"/dev/{vg}/{lv['name']}"] = dm
                self.node(dm, "lvm", sum(n for _, n in ranges) * EXTENT, dev, fstype=lv.get("fs"))
                if lv.get("mount") and not seen:
                    self.blk[dm]["mountpoints"] = [lv["mount"]]
                    self.mounts.append((lv["mount"], dm, lv.get("fs", "xfs")))
            if seen:
                continue
            attr = lv.get("attr") or f"-wi-a{'o' if lv.get('open') else '-'}----"
            path = "" if lv["name"].startswith("[") else f"/dev/{vg}/{lv['name']}"
            self.lvs.append(dict(lv_name=lv["name"], vg_name=vg, vg_uuid=vg_uuid, lv_path=path, lv_dm_path=dm))
            self.lvs[-1].update(
                lv_attr=attr, lv_size=str(sum(n for _, n in ranges) * EXTENT), lv_tags=lv.get("tags", "")
            )
        cur, free = 0, []
        for start, n, _ in sorted(segs):
            if start > cur:
                free.append((cur, start - cur, ""))
            cur = max(cur, start + n)
        if cur < count:
            free.append((cur, count - cur, ""))
        for start, n, name in sorted(segs + free):
            self.segs.append(
                dict(pv_name=dev, vg_uuid=vg_uuid, pvseg_start=str(start), pvseg_size=str(n), lv_name=name)
            )
        self.pvs.append(
            dict(
                pv_name=dev,
                vg_name=vg,
                pv_uuid=self.blk[dev]["uuid"],
                vg_uuid=vg_uuid,
                dev_size=str(dev_size),
                pv_size=str(count * EXTENT),
                pe_start=str(pe_start),
                pv_pe_count=str(count),
                pv_pe_alloc_count=str(used),
                _listed=p.get("in_devices_file", True),
            )
        )
        if vg:
            self.vgs.setdefault(vg_uuid, dict(vg_name=vg, vg_uuid=vg_uuid, vg_extent_size=str(EXTENT), pv_count=0))
            self.vgs[vg_uuid]["pv_count"] += 1
            self.vgs[vg_uuid]["vg_tags"] = ",".join(p.get("tags", []))

    def drives(self):
        for key in ("drives", "unlisted"):
            for did, d in self.sc.get(key, {}).items():
                dev, sector, size = d["dev"], d.get("sector", 512), d["size"]
                if key == "drives":
                    self.drive_devs[did] = dev
                self.node(dev, "disk", size, sector=sector)
                parts = d.get("partitions", [])
                for p in parts:
                    p.setdefault("uuid", uid(did, p["n"], "part"))
                    if p.get("kernel_missing"):
                        continue
                    start = p.get("kernel_start", p["start"]) * sector // 512
                    self.node(pnode(dev, p["n"]), "part", p.get("kernel_size", p["size"] * sector), dev, start=start)
                    self.content(pnode(dev, p["n"]), p["size"] * sector, p.get("content"), f"{did}:{p['n']}")
                self.content(dev, size, d.get("content"), did)
                if key == "drives":
                    self.out["resolve:" + did] = dict(rc=0, stdout=dev + "\n")
                table = self.tables[dev] = d.get("table", "gpt" if parts else None)
                reads = ["table:" + os.path.basename(dev)] + (["sfdisk:" + did] if key == "drives" else [])
                if not table:
                    self.out.update({k: dict(rc=1, stdout="") for k in reads})
                    continue
                pt = dict(label=table, device=dev, unit="sectors", sectorsize=sector, partitions=[])
                if table == "gpt":
                    pt.update(firstlba=d.get("firstlba", 2048), lastlba=size // sector - (34 if sector == 512 else 6))
                for p in parts:
                    if p.get("disk_missing"):
                        continue
                    e = dict(node=pnode(dev, p["n"]), start=p["start"], size=p.get("disk_size", p["size"]))
                    e.update(type=p.get("type", T_LVM), uuid=p["uuid"].upper())
                    if p.get("name"):
                        e["name"] = p["name"]
                    pt["partitions"].append(e)
                self.out.update({k: dict(rc=0, stdout=json.dumps({"partitiontable": pt})) for k in reads})

    def arrays(self):
        lines = []
        mdstat = "Personalities : [raid1]\n"
        for key, a in self.sc.get("arrays", {}).items():
            members = self.md_members.get(key, [])
            mu, name, meta = a.get("uuid", md_uid(key, "md")), a.get("name", "host:" + key), a.get("metadata", "1.2")
            listed = a.get("superblock_members", members)
            for m in members:
                self.member_sb[m] = (mu, name)
                if meta == "1.0" and "fs" in (a.get("content") or {}):
                    self.member_fs[m] = (a["content"]["fs"], a["content"].get("uuid", uid("md:" + key, "fs")))
            named = f" name={name}" if a.get("examine_name", True) else ""
            lines.append(
                f"ARRAY /dev/md/{name.split(':')[-1]}  level=raid1 metadata={meta} num-devices={len(listed)} "
                f"UUID={mu}{named}\n   devices={','.join(listed)}"
            )
            dev = a.get("dev")
            if not dev:
                continue
            inside = [m for m in members if m not in a.get("removed", [])]
            size = a.get("size", min(self.blk[m]["size"] for m in members) - 128 * MIB)
            for m in inside:
                self.node(dev, a.get("level", "raid1"), size, m)
            exp = [f"MD_LEVEL={a.get('level', 'raid1')}", f"MD_DEVICES={len(members)}", f"MD_METADATA={meta}"]
            exp += [f"MD_UUID={mu}", f"MD_DEVNAME={name.split(':')[-1]}", f"MD_NAME={name}"]
            for i, m in enumerate(inside):
                tag = m.replace("/", "_")[1:]
                exp += [f"MD_DEVICE_{tag}_ROLE={i}", f"MD_DEVICE_{tag}_DEV={a.get('detail_paths', {}).get(m, m)}"]
            self.out["mdadm-detail:" + os.path.basename(dev)] = dict(rc=0, stdout="\n".join(exp) + "\n")
            marked = [
                f"{os.path.basename(m)}[{i}]{'(F)' if m in a.get('failed', []) else '(S)' if m in a.get('spare', []) else ''}"
                for i, m in enumerate(inside)
            ]
            mdstat += f"{os.path.basename(dev)} : active {a.get('level', 'raid1')} {' '.join(marked)}\n"
            self.out["md-degraded:" + os.path.basename(dev)] = dict(rc=0, stdout=f"{a.get('degraded', 0)}\n")
            self.content(dev, size, a.get("content"), "md:" + key)
        self.out["mdadm-examine"] = dict(rc=0, stdout="".join(line + "\n" for line in lines))
        self.out["mdstat"] = dict(rc=0, stdout=mdstat)

    def probes(self):
        for did, dev in self.drive_devs.items():
            if dev in self.member_sb:
                mu, name = self.member_sb[dev]
                self.out["md-member:" + did] = dict(rc=0, stdout=f"MD_LEVEL=raid1\nMD_NAME={name}\nMD_UUID={mu}\n")
            else:
                self.out["md-member:" + did] = dict(rc=1, stdout="")
        for name, b in self.blk.items():
            if b["type"] not in ("disk", "part", "crypt") and not b["type"].startswith("raid"):
                continue
            table = self.tables.get(name) if b["type"] == "disk" else None
            signs = [dict(type=t, uuid=None) for t in {"gpt": ["gpt", "gpt", "PMBR"], "dos": ["dos"]}.get(table, [])]
            if b["fstype"]:
                signs.append(dict(type=b["fstype"], uuid=b["uuid"]))
            if name in self.member_fs:
                signs.append(dict(type=self.member_fs[name][0], uuid=self.member_fs[name][1]))
            # wipefs lists a LUKS2 volume twice, once for each of its headers.
            signs += [s for s in signs if s["type"] == "crypto_LUKS"]
            self.out["wipefs:" + os.path.basename(name)] = dict(rc=0, stdout=json.dumps({"signatures": signs}))

    def tree(self, name):
        n = {k: v for k, v in self.blk[name].items() if k not in ("fstype", "uuid")}
        if self.kids.get(name):
            n["children"] = [self.tree(k) for k in self.kids[name]]
        return n

    def lvm(self, kind, rows):
        return dict(rc=0, stdout=json.dumps({"report": [{kind: rows}]}))

    def run(self):
        self.drives()
        self.arrays()
        self.probes()
        roots = [n for n in self.order if self.blk[n]["type"] == "disk"]
        self.out["lsblk"] = dict(rc=0, stdout=json.dumps({"blockdevices": [self.tree(r) for r in roots]}))
        fs = [dict(target=t, source=s, fstype=f) for t, s, f in sorted(self.mounts)]
        top = [dict(f, children=[x for x in fs if x["target"] != "/"]) for f in fs if f["target"] == "/"]
        self.out["findmnt"] = dict(rc=0, stdout=json.dumps({"filesystems": top or fs}))
        fstab = self.sc.get("fstab")
        if fstab is None:
            fstab = [
                dict(target=t, source=s if s.startswith("/dev/mapper/") else "UUID=" + self.blk[s]["uuid"])
                for t, s, _ in sorted(self.mounts)
            ]
        self.out["fstab"] = dict(rc=0, stdout=json.dumps({"filesystems": fstab}))
        self.out["crypttab"] = dict(rc=0, stdout=self.sc.get("crypttab", ""))
        rows = [{k: v for k, v in p.items() if k != "_listed"} for p in self.pvs]
        self.out["pvs"] = self.lvm("pv", [r for r, p in zip(rows, self.pvs, strict=True) if p["_listed"]])
        self.out["pvs-all"] = self.lvm("pv", rows)
        self.out["vgs"] = self.lvm("vg", [dict(v, pv_count=str(v["pv_count"])) for v in self.vgs.values()])
        self.out["lvs"] = self.lvm("lv", self.lvs)
        self.out["pvs-segments"] = self.lvm("pvseg", self.segs)
        for dev, lk in self.luks.items():
            self.out["luks-dump:" + os.path.basename(dev)] = dict(
                rc=0,
                stdout=f"LUKS header information\nVersion:       \t2\nUUID:          \t{lk['uuid']}\n"
                f"Label:         \t{lk['label'] or '(no label)'}\n\nData segments:\n  0: crypt\n"
                f"\toffset: {lk['offset']} [bytes]\n\tlength: (whole device)\n\tsector: {lk['sector']} [bytes]\n\n"
                "Keyslots:\n  0: luks2\n\tKey:        512 bits\n",
            )
        for name, c in self.crypt.items():
            self.out["crypt-status:" + name] = dict(
                rc=0,
                stdout=f"/dev/mapper/{name} is active and is in use.\n  type:    LUKS2\n  device:  {c['device']}\n"
                f"  sector size:  {c['sector']}\n  offset:  {c['offset']} sectors\n  size:    {c['size']} sectors\n",
            )
        doms = self.sc.get("domains")
        self.out["domains"] = (
            dict(rc=127, stdout="") if doms is None else dict(rc=0, stdout="".join(d + "\n" for d in doms))
        )
        for vm, disks in (doms or {}).items():
            xml = [f"<domain type='kvm'><name>{vm}</name><devices>"]
            for i, disk in enumerate(disks):
                target = "vd" + chr(ord("a") + i)
                if "pool" in disk:
                    xml.append(f"<disk type='volume'><source pool='{disk['pool']}' volume='{disk['volume']}'/>")
                else:
                    xml.append(f"<disk type='block'><source dev='{disk['dev']}'/>")
                    name = disk.get(
                        "resolves_to", self.alias.get(disk["dev"], disk["dev"] if disk["dev"] in self.blk else None)
                    )
                    self.out[f"vm-disk:{vm}:{target}"] = (
                        dict(rc=0, stdout=name + "\n") if name else dict(rc=32, stdout="")
                    )
                xml.append(f"<target dev='{target}' bus='virtio'/></disk>")
            self.out["dumpxml:" + vm] = dict(rc=0, stdout="".join(xml) + "</devices></domain>\n")
        for k, v in self.sc.get("override", {}).items():
            if v is None:
                self.out.pop(k, None)
            else:
                self.out[k] = v
        return {"commands": self.out}


def render(sc):
    return Render(copy.deepcopy(sc)).run()


# The hosts: what each scenario starts from.


def system_parts(dev_uuid_base="a0000000-0000-4000-8000-00000000000"):
    """A system drive as the install leaves it: BIOS boot, /boot of 1 GiB, and an encrypted root of 40 GiB."""
    return [
        {"n": 1, "start": 2048, "size": 2048, "type": BIOS, "uuid": dev_uuid_base + "1"},
        {
            "n": 2,
            "start": 4096,
            "size": 2097152,
            "type": LINUX,
            "uuid": dev_uuid_base + "2",
            "content": {"fs": "ext4", "mount": "/boot", "uuid": "b0000000-0000-4000-8000-000000000002"},
        },
        {
            "n": 3,
            "start": 2101248,
            "size": 83886080,
            "type": LINUX,
            "uuid": dev_uuid_base + "3",
            "content": {"luks": {"uuid": ROOT_LUKS, "label": None, "content": {"pv": root_pv()}}},
        },
    ]


def root_pv():
    return {"vg": "system", "lvs": [{"name": "root", "extents": 10235, "open": True, "fs": "xfs", "mount": "/"}]}


def host():
    """A host fresh from the install: the system on A, B blank, libvirt with no VMs."""
    return {
        "drives": {
            A: {"dev": DEV_A, "size": 512 * GIB, "partitions": system_parts()},
            B: {"dev": DEV_B, "size": 512 * GIB},
        },
        "crypttab": f"luks-{ROOT_LUKS} UUID={ROOT_LUKS} none luks\n",
        "domains": {},
    }


def vms_part(size=100 * GIB // 512, **content):
    luks = {"uuid": VMS_LUKS, "label": "vms", "content": {"pv": {"vg": "vms", "lvs": []}}}
    luks.update(content)
    return {"n": 4, "start": 85987328, "size": size, "type": T_LUKS, "name": "vms", "content": {"luks": luks}}


def built():
    """host() with its storage built: vms a slice of A, data the whole of B, both encrypted."""
    sc = host()
    sc["drives"][A]["partitions"].append(vms_part())
    sc["drives"][B]["content"] = data_luks()
    return sc


def data_luks(**luks):
    lk = {"uuid": DATA_LUKS, "label": "data", "content": {"pv": {"vg": "data", "lvs": []}}}
    lk.update(luks)
    return {"luks": lk}


def declared(*vgs, **changes):
    """The host file of host(): vms 100 GiB on A and data on B, both encrypted, unless volume groups are given."""
    d = {
        "storage": {
            "system": {"on": A, "boot_gib": 1, "root_gib": 40, "encrypted": True, "fs": "xfs"},
            "volume_groups": dict(vgs)
            if vgs
            else {"vms": {"on": A, "size_gib": 100, "encrypted": True}, "data": {"on": B, "encrypted": True}},
        },
        "hardware_drives": [A, B],
        "has_passphrase": True,
        "check_mode": False,
    }
    d.update(changes)
    return d


def hdd_host(sc=None):
    """A host with an hdd array of the whole drives C and D beside A and B."""
    sc = sc or host()
    sc["drives"][C] = {"dev": DEV_C, "size": 1024 * GIB}
    sc["drives"][D] = {"dev": DEV_D, "size": 1024 * GIB}
    return sc


def hdd_built(sc=None):
    sc = hdd_host(sc)
    sc["drives"][C]["content"] = sc["drives"][D]["content"] = {"md": "hdd"}
    sc["arrays"] = {"hdd": {"dev": "/dev/md127", "content": data_luks(label="hdd", uuid=HDD_LUKS)}}
    sc["arrays"]["hdd"]["content"]["luks"]["content"] = {"pv": {"vg": "hdd", "lvs": []}}
    return sc


HDD_LUKS = "d0000000-0000-4000-8000-0000000000a0"


def hdd_declared(**vgs):
    d = declared(("hdd", {"on": "hdd", "encrypted": True}), *vgs.items())
    d["storage"]["arrays"] = {"hdd": {"raid": 1, "drives": [C, D]}}
    d["hardware_drives"] = [A, B, C, D]
    return d


def mirror_parts(i):
    """A drive of a mirrored system as the install leaves it: ESP, /boot and the root, each a member of an array."""
    u = f"e0000000-0000-4000-8000-0000000000{i}"
    return [
        {"n": 1, "start": 4096, "size": 524288, "type": ESP, "uuid": u + "1", "content": {"md": "0"}},
        {"n": 2, "start": 528384, "size": 2097152, "type": T_RAID, "uuid": u + "2", "content": {"md": "1"}},
        {"n": 3, "start": 2625536, "size": 83886080, "type": T_RAID, "uuid": u + "3", "content": {"md": "2"}},
        {"n": 4, "start": 2048, "size": 2048, "type": BIOS, "uuid": u + "4"},
    ]


MIRROR_ROOT_LUKS = "e0000000-0000-4000-8000-0000000000cc"


def mirrored():
    """A host with its system on a mirror of H1 and H2, as the install leaves it."""
    luks = {
        "uuid": MIRROR_ROOT_LUKS,
        "label": None,
        "content": {"pv": dict(root_pv(), lvs=[dict(root_pv()["lvs"][0], extents=10227)])},
    }
    return {
        "drives": {
            H1: {"dev": DEV_C, "size": 1024 * GIB, "firstlba": 34, "partitions": mirror_parts(1)},
            H2: {"dev": DEV_D, "size": 1024 * GIB, "firstlba": 34, "partitions": mirror_parts(2)},
        },
        "arrays": {
            "0": {
                "name": "rescue:0",
                "dev": "/dev/md0",
                "metadata": "1.0",
                "size": 268369920,
                "content": {"fs": "vfat", "mount": "/boot/efi", "uuid": "EE00-0001"},
            },
            "1": {
                "name": "rescue:1",
                "dev": "/dev/md1",
                "size": 1071644672,
                "content": {"fs": "ext4", "mount": "/boot", "uuid": "e0000000-0000-4000-8000-0000000000bb"},
            },
            "2": {"name": "rescue:2", "dev": "/dev/md2", "size": 42915069952, "content": {"luks": luks}},
        },
        "crypttab": f"luks-{MIRROR_ROOT_LUKS} UUID={MIRROR_ROOT_LUKS} none luks\n",
        "domains": {},
    }


def mirror_declared(*vgs, **changes):
    """The host file of mirrored(): vms 20 GiB on the system array, encrypted, unless volume groups are given."""
    d = {
        "storage": {
            "arrays": {"system": {"raid": 1, "drives": [H1, H2]}},
            "system": {"on": "system", "boot_gib": 1, "root_gib": 40, "encrypted": True, "fs": "xfs"},
            "volume_groups": dict(vgs) if vgs else {"vms": {"on": "system", "size_gib": 20, "encrypted": True}},
        },
        "hardware_drives": [H1, H2],
        "has_passphrase": True,
        "check_mode": False,
    }
    d.update(changes)
    return d


VMS_MD = "e0000000:00004000:80000000:000000a5"


def mirror_built(size=20 * GIB // 512):
    """mirrored() with vms built: a partition named vms on each drive, an array of them, LUKS and a volume group."""
    sc = mirrored()
    start = 86511616
    for did in (H1, H2):
        sc["drives"][did]["partitions"].append(
            {"n": 5, "start": start, "size": size, "type": T_RAID, "name": "vms", "content": {"md": "vms"}}
        )
    luks = {"uuid": VMS_LUKS, "label": "vms", "content": {"pv": {"vg": "vms", "lvs": []}}}
    sc["arrays"]["vms"] = {"dev": "/dev/md127", "uuid": VMS_MD, "content": {"luks": luks}}
    return sc


def part_at(drive, n, start, guid=None):
    """The reference of a partition, with the GUID a scenario gives it unless another is named."""
    return {"drive": drive, "number": n, "partuuid": guid or uid(drive, n, "part"), "start": start}


def holding(ref, kind, uuid):
    return dict(ref, holds={"type": kind, "uuid": uuid})


def references(v):
    """Each reference to a device in an action, its own drive and number included, at any depth."""
    if isinstance(v, dict):
        if {"drive", "array", "on"} & set(v):
            yield v
        for x in v.values():
            yield from references(x)
    elif isinstance(v, list):
        for x in v:
            yield from references(x)


def paths(cmds, ref):
    """The names a reference's device has in /dev, from the raw outputs alone; an action isn't one."""
    if "action" in ref:
        return
    if "array" in ref:
        yield "/dev/disk/by-id/md-uuid-" + ref["array"]
    elif ref.get("mapper"):
        yield "/dev/mapper/" + ref["mapper"]
    elif "number" in ref:
        disk = (cmds.get("resolve:" + ref["drive"], {}).get("stdout") or "").strip()
        yield pnode(disk, ref["number"]) if disk else ref["drive"]
    elif "drive" in ref:
        yield "/dev/disk/by-id/" + ref["drive"]


def breaches(observation, result):
    """Each way the plan touches the protected set, worked out from the raw outputs alone, never by asking the planner.

    The protected set: the chain under /, /boot, every BIOS boot and EFI partition on every disk under / and what sits
    on them, every PV of the root's volume group, and for each md array among them, the partitions its superblock
    names. No action may name one, re-create a system drive's table or name a protected partition by number."""
    cmds = observation["commands"]
    if not result.get("actions"):
        return []
    nodes, parents = {}, {}

    def walk(n, parent):
        nodes[n["name"]] = dict(n)
        parents.setdefault(n["name"], set())
        if parent:
            parents[n["name"]].add(parent)
        for c in n.get("children") or []:
            walk(c, n["name"])

    def report(key):
        return json.loads(cmds[key]["stdout"])["report"][0].popitem()[1]

    for n in json.loads(cmds["lsblk"]["stdout"])["blockdevices"]:
        walk(n, None)
    for k, c in cmds.items():
        disk = (
            (cmds.get("resolve:" + k.split(":", 1)[1], {}).get("stdout") or "").strip()
            if k.startswith("sfdisk:")
            else ""
        )
        if not disk or c.get("rc", 0) != 0:
            continue
        by_n = {
            int(re.search(r"(\d+)$", p["node"]).group(1)): p["uuid"]
            for p in json.loads(c["stdout"])["partitiontable"].get("partitions", [])
        }
        for n in [n for n in nodes if nodes[n]["type"] == "part" and disk in parents[n]]:
            nodes[n]["partn"] = int(re.search(r"(\d+)$", n).group(1))
            nodes[n]["partuuid"] = (by_n.get(nodes[n]["partn"]) or "").lower()
    for n in nodes:
        c = cmds.get("wipefs:" + n.rsplit("/", 1)[-1], {})
        if c.get("rc", 0) == 0 and (c.get("stdout") or "").strip():
            nodes[n]["uuids"] = {(x.get("uuid") or "").lower() for x in json.loads(c["stdout"])["signatures"]} - {""}

    def closure(name, edges):
        seen, todo = {name}, [name]
        while todo:
            for p in edges.get(todo.pop(), ()):
                if p not in seen:
                    seen.add(p)
                    todo.append(p)
        return seen

    kids = {}
    for n, ps in parents.items():
        for p in ps:
            kids.setdefault(p, set()).add(n)

    def up(name):
        return closure(name, parents)

    def down(name):
        return closure(name, kids)

    def flat(fs):
        for f in fs:
            yield f
            yield from flat(f.get("children") or [])

    def resolve(s):
        m = re.match(r"/dev/disk/by-(id|partuuid|uuid)/(.+)$", s)
        if not m:
            return s
        if m.group(1) == "id":
            return (cmds.get("resolve:" + m.group(2), {}).get("stdout") or "").strip() or s
        want = m.group(2).lower()
        key = "partuuid" if m.group(1) == "partuuid" else "uuids"
        found = [
            n for n in nodes if (nodes[n].get(key) == want if key == "partuuid" else want in nodes[n].get(key, ()))
        ]
        return found[0] if len(found) == 1 else s

    mounts = {
        f["target"]: re.sub(r"\[.*\]$", "", f["source"])
        for f in flat(json.loads(cmds["findmnt"]["stdout"])["filesystems"])
    }
    if "/" not in mounts:
        return []
    chain = up(mounts["/"])
    disks = {n for n in chain if nodes[n]["type"] == "disk"}
    root_lv = [lv for lv in report("lvs") if mounts["/"] in (lv.get("lv_dm_path"), lv.get("lv_path"))]
    vg_uuid = root_lv[0]["vg_uuid"] if root_lv else None
    vg_name = root_lv[0]["vg_name"] if root_lv else None
    names = set(chain) - disks
    if "/boot" in mounts:
        names |= up(mounts["/boot"]) - disks
    for pv in report("pvs-all"):
        if vg_uuid and pv.get("vg_uuid") == vg_uuid:
            names |= up(pv["pv_name"]) - disks
    sys_ids = [
        k.split(":", 1)[1]
        for k, c in cmds.items()
        if k.startswith("resolve:") and (c.get("stdout") or "").strip() in disks
    ]
    boot_parts = set()
    for sid in sys_ids:
        for p in json.loads(cmds["sfdisk:" + sid]["stdout"])["partitiontable"].get("partitions", []):
            if (p.get("type") or "").upper() in (BIOS, ESP):
                boot_parts.add(p["uuid"].lower())
    for n in [n for n in nodes if (nodes[n].get("partuuid") or "") in boot_parts]:
        names |= down(n)
    md_uuids = set()
    for n in [n for n in names if nodes[n]["type"].startswith("raid")]:
        detail = cmds.get("mdadm-detail:" + n.rsplit("/", 1)[-1], {}).get("stdout") or ""
        md_uuids |= {m.group(1).lower() for m in re.finditer(r"(?m)^MD_UUID=(\S+)$", detail)}
    for block in re.split(r"(?m)^(?=ARRAY)", cmds["mdadm-examine"].get("stdout") or ""):
        u, d = re.search(r"UUID=(\S+)", block), re.search(r"devices=(\S+)", block)
        if u and d and u.group(1).lower() in md_uuids:
            names |= {resolve(x) for x in d.group(1).split(",") if resolve(x) in nodes}
    partuuids = {(nodes[n].get("partuuid") or "").lower() for n in names} - {""}
    numbers = {d: {nodes[n].get("partn") for n in names if nodes[n]["type"] == "part" and d in up(n)} for d in disks}
    forbidden = {s.lower() for s in names | partuuids | disks | md_uuids | {vg_uuid, vg_name} - {None}}
    forbidden |= {"/dev/disk/by-id/md-uuid-" + u for u in md_uuids}
    forbidden |= {s.lower() for sid in sys_ids for s in (sid, "/dev/disk/by-id/" + sid)}
    protected = {n.lower() for n in names} | {d.lower() for d in disks}

    def strings(v):
        if isinstance(v, str):
            yield v
        elif isinstance(v, dict):
            yield from paths(cmds, v)
            for x in [x for k, x in v.items() if k != "drive"]:
                yield from strings(x)
        elif isinstance(v, list):
            for x in v:
                yield from strings(x)

    bad = []
    for a in result["actions"]:
        rest = {k: v for k, v in a.items() if k not in ("drive", "drive_dev")}
        if a.get("mapper"):
            rest["_mapper"] = "/dev/mapper/" + a["mapper"]
        found = set(strings(rest))
        hits = sorted({s for s in found if s.lower() in forbidden})
        hits += sorted(
            s for s in found - set(hits) if resolve(s) in nodes and {n.lower() for n in down(resolve(s))} & protected
        )
        if hits:
            bad.append(f"{a['action']} {a.get('target')} names {', '.join(hits)}")
        on = {resolve("/dev/disk/by-id/" + a["drive"]) if a.get("drive") else None, a.get("drive_dev")} & disks
        if on and (a.get("new_table") or a["action"] == "wipe_drive"):
            bad.append(f"{a['action']} {a.get('target')} re-creates or wipes the system drive's table")
        at = [r for r in references(a) if "number" in r]
        for r in [
            r for r in at if any(r["number"] in numbers[d] for d in {resolve("/dev/disk/by-id/" + r["drive"])} & disks)
        ]:
            bad.append(
                f"{a['action']} {a.get('target')} names the protected partition {r['number']} of the system drive"
            )
    return bad


def off_drives(observation, decl, result):
    """Each action that reaches a device not wholly on the host file's drives, worked out from the raw outputs alone."""
    cmds = observation["commands"]
    if not result.get("actions"):
        return []
    parents, kinds = {}, {}

    def walk(n, parent):
        kinds[n["name"]] = n["type"]
        parents.setdefault(n["name"], set()).update({parent} - {None})
        for c in n.get("children") or []:
            walk(c, n["name"])

    def out(key):
        c = cmds.get(key) or {}
        return (c.get("stdout") or "") if c.get("rc", 0) == 0 else ""

    for n in json.loads(cmds["lsblk"]["stdout"])["blockdevices"]:
        walk(n, None)
    by_base = {n.rsplit("/", 1)[-1]: n for n in kinds}
    alias = {}
    for key in cmds:
        kind, _, name = key.partition(":")
        if kind == "resolve":
            alias[f"/dev/disk/by-id/{name}"] = out(key).strip()
        elif kind == "sfdisk" and out(key):
            for p in json.loads(out(key))["partitiontable"].get("partitions", []):
                alias[f"/dev/disk/by-partuuid/{p['uuid'].lower()}"] = p["node"]
        elif kind == "mdadm-detail":
            for u in re.findall(r"(?m)^MD_UUID=(\S+)$", out(key)):
                alias[f"/dev/disk/by-id/md-uuid-{u.lower()}"] = f"/dev/{name}"
        elif kind == "wipefs" and out(key).strip() and name in by_base:
            for sig in json.loads(out(key))["signatures"]:
                if sig.get("uuid"):
                    alias[f"/dev/disk/by-uuid/{sig['uuid'].lower()}"] = by_base[name]
    hw = {out("resolve:" + d).strip() for d in decl["hardware_drives"]} - {""}

    def disks(name):
        seen, todo = {name}, [name]
        while todo:
            for p in parents.get(todo.pop(), ()):
                if p not in seen:
                    seen.add(p)
                    todo.append(p)
        return {n for n in seen if kinds[n] == "disk"}

    def strings(v):
        if isinstance(v, str):
            yield v
        elif isinstance(v, dict):
            yield from paths(cmds, v)
            for x in [x for k, x in v.items() if k != "drive"]:
                yield from strings(x)
        elif isinstance(v, list):
            for x in v:
                yield from strings(x)

    bad = []
    for a in result["actions"]:
        found = set(strings(a)) | ({"/dev/mapper/" + a["mapper"]} if a.get("mapper") else set())
        names = {alias.get(s) or alias.get(s.lower()) or s for s in found}
        off = sorted(n for n in names if n in kinds and disks(n) - hw)
        if a.get("drive") and a["drive"] not in decl["hardware_drives"]:
            off.append(a["drive"])
        if off:
            bad.append(f"{a['action']} {a.get('target')} reaches {', '.join(off)}, off the host file's drives")
    return bad


def plan(sc=None, decl=None, observation=None):
    """The plan of a host, checked against the protected set and the host file's drives from the raw outputs alone."""
    observation = observation or render(sc or host())
    decl = decl or declared()
    result = storage_plan(observation, decl)
    assert breaches(observation, result) == []
    assert off_drives(observation, decl, result) == []
    return result


def errors(sc=None, decl=None, observation=None):
    return plan(sc, decl, observation)["errors"]


def steps(result):
    """The actions of a plan as `action target`, in order."""
    return [f"{a['action']} {a['target']}" for a in result["actions"]]


def actions(sc=None, decl=None, observation=None):
    result = plan(sc, decl, observation)
    assert result["errors"] == []
    return steps(result)


def edit(sc, key, value):
    """Overrides one command's result in a scenario: a str is the stdout of an exit 0, None removes the key."""
    sc.setdefault("override", {})[key] = {"rc": 0, "stdout": value} if isinstance(value, str) else value
    return sc


ROOT_MAPPER = f"/dev/mapper/luks-{ROOT_LUKS}"
# What stays with the devices of built() and hdd_built(), from the partition or drive up.
VMS_AT = {"mapper": f"luks-{VMS_LUKS}", "on": holding(part_at(A, 4, 85987328), "crypto_LUKS", VMS_LUKS)}
VMS_PV = holding(VMS_AT, "LVM2_member", lvm_uid(f"{A}:4:luks", "pv"))
DATA_AT = {"mapper": f"luks-{DATA_LUKS}", "on": holding({"drive": B}, "crypto_LUKS", DATA_LUKS)}
HDD_AT = {
    "array": md_uid("hdd", "md"),
    "members": [holding({"drive": d}, "linux_raid_member", member_uid(md_uid("hdd", "md"))) for d in (C, D)],
}
A1, A2, A3, A4 = (pnode(DEV_A, n) for n in range(1, 5))


# Hosts as the host file describes them


def test_a_blank_host_gets_the_slice_after_the_root_and_the_whole_drive_encrypted_in_layer_order():
    result = plan()
    assert (result["errors"], result["notes"]) == ([], [])
    assert steps(result) == [
        "create_partition vms",
        "format_luks data",
        "format_luks vms",
        "open_luks data",
        "open_luks vms",
        "create_vg data",
        "create_vg vms",
    ]
    vms = uid_of(result, "create_partition")
    assert result["actions"][0] == {
        "action": "create_partition",
        "target": "vms",
        "vg": "vms",
        "drive": A,
        "drive_dev": DEV_A,
        "number": 4,
        "start": 85987328,
        "end": 85987328 + 100 * GIB // 512 - 1,
        "typecode": "8309",
        "name": "vms",
        "partuuid": vms,
        "at": part_at(A, 4, 85987328, vms),
        "new_table": False,
        "devs": [],
    }
    by = {(a["action"], a["target"]): a for a in result["actions"]}
    assert by["format_luks", "data"]["at"] == {"drive": B}
    assert by["format_luks", "vms"]["at"] == by["open_luks", "vms"]["at"] == part_at(A, 4, 85987328, vms)
    assert by["create_vg", "vms"] == {
        "action": "create_vg",
        "target": "vms",
        "vg": "vms",
        "at": {"mapper": None, "on": part_at(A, 4, 85987328, vms)},
        "encrypted": True,
        "replaces": [],
        "devs": [],
    }


def uid_of(result, action):
    return next(a["partuuid"] for a in result["actions"] if a["action"] == action)


def test_unencrypted_volume_groups_get_an_lvm_partition_and_no_luks():
    result = plan(decl=declared(("vms", {"on": A, "size_gib": 100}), ("data", {"on": B})))
    assert steps(result) == ["create_partition vms", "create_vg data", "create_vg vms"]
    by = {a["target"]: a for a in result["actions"] if a["action"] == "create_vg"}
    assert result["actions"][0]["typecode"] == "8e00"
    assert by["data"]["at"] == {"drive": B}
    assert by["vms"]["at"] == part_at(A, 4, 85987328, result["actions"][0]["partuuid"])


@pytest.mark.parametrize(
    "sc, decl",
    [(built, declared), (hdd_built, hdd_declared), (mirror_built, mirror_declared)],
    ids=["one system drive", "data array", "mirrored system"],
)
def test_a_built_host_plans_nothing(sc, decl):
    result = plan(sc(), decl())
    assert (result["errors"], result["actions"], result["notes"]) == ([], [], [])
    assert result["root_vg_uuid"] == lvm_uid("system", "vg")


def test_a_blank_data_array_is_created_from_its_drives_then_encrypted():
    result = plan(hdd_host(), hdd_declared())
    assert steps(result) == ["create_array hdd", "format_luks hdd", "open_luks hdd", "create_vg hdd"]
    array = result["actions"][0]
    assert array["members"] == [{"drive": C}, {"drive": D}]
    assert array["devs"] == [DEV_C, DEV_D]
    on = [holding(m, "linux_raid_member", array["uuid"]) for m in array["members"]]
    assert array["at"] == result["actions"][1]["at"] == {"array": array["uuid"], "members": on}


# Reading the observation


@pytest.mark.parametrize(
    "key, command",
    [
        ("lsblk", "lsblk --json --bytes --paths -o NAME,TYPE,SIZE,PKNAME,START,LOG-SEC,MOUNTPOINTS"),
        ("domains", "virsh list --all --name"),
        (f"resolve:{B}", "readlink -e /dev/disk/by-id/<id>"),
        (f"md-member:{A}", "mdadm --examine --export /dev/disk/by-id/<id>"),
    ],
)
def test_an_observation_without_a_key_is_refused_naming_it_and_its_command(key, command):
    assert errors(edit(host(), key, None)) == [f"the observation has no {key} ({command})"]


@pytest.mark.parametrize(
    "key, result, error",
    [
        ("lsblk", {"rc": 1, "stdout": ""}, "lsblk failed with exit code 1"),
        ("findmnt", "  \n", "findmnt printed nothing"),
        ("pvs", {"rc": 5, "stdout": ""}, "pvs failed with exit code 5"),
        ("lvs", '{"report": []}', "lvs isn't an LVM report"),
        ("vgs", '{"report": [{"vg": {}}]}', "vgs isn't an LVM report"),
        ("pvs-segments", "not json", "pvs-segments isn't an LVM report"),
        ("vgs", '{"report": [{"vg": []}, {"vg": []}]}', "vgs isn't an LVM report"),
    ],
    ids=["lsblk fails", "findmnt empty", "pvs fails", "no report", "rows not a list", "not json", "two reports"],
)
def test_a_command_that_fails_or_prints_no_report_is_refused_never_read_as_none(key, result, error):
    assert error in errors(edit(built(), key, result))


@pytest.mark.parametrize(
    "key, stdout, error",
    [
        ("lsblk", "not json", "lsblk isn't lsblk --json output"),
        ("lsblk", "[]", "lsblk isn't lsblk --json output"),
        ("findmnt", "not json", "findmnt isn't findmnt --json output"),
        ("fstab", "not json", "fstab isn't findmnt --fstab --json output"),
        (f"sfdisk:{B}", "not json", f"sfdisk:{B} isn't sfdisk --json output"),
        (f"sfdisk:{B}", "{}", f"sfdisk:{B} isn't sfdisk --json output"),
        ("dumpxml:web", "<domain", "dumpxml:web isn't virsh dumpxml output"),
    ],
    ids=["lsblk not json", "lsblk not an object", "findmnt", "fstab", "sfdisk not json", "sfdisk no table", "dumpxml"],
)
def test_output_that_isnt_in_its_commands_format_is_refused_naming_it(key, stdout, error):
    sc = built()
    sc["domains"] = {"web": []}
    result = plan(edit(sc, key, stdout))
    assert error in result["errors"]
    assert result["actions"] == []


@pytest.mark.parametrize(
    "key, expected",
    [
        ("fstab", ["/boot is not in /etc/fstab: it can't be told from the drive's other partitions"]),
        ("crypttab", []),
    ],
)
@pytest.mark.parametrize("rc", [1, 127])
def test_no_fstab_or_crypttab_reads_as_empty(key, expected, rc):
    assert errors(edit(host(), key, {"rc": rc, "stdout": ""})) == expected


def test_a_failing_fstab_is_refused():
    assert errors(edit(host(), "fstab", {"rc": 2, "stdout": ""}))[0] == "fstab failed with exit code 2"


def test_a_drive_that_doesnt_resolve_is_refused():
    assert errors(edit(host(), f"resolve:{B}", {"rc": 1, "stdout": ""})) == [
        f"the drive {B} isn't on the host (/dev/disk/by-id/{B} doesn't resolve)"
    ]


def test_a_drive_that_resolves_to_a_partition_is_refused():
    assert errors(edit(host(), f"resolve:{B}", A3 + "\n")) == [
        f"{B} resolves to {A3}, which is a part, not a whole drive"
    ]


def test_a_drive_that_resolves_to_a_device_lsblk_doesnt_list_is_refused():
    assert errors(edit(host(), f"resolve:{B}", "/dev/sdz\n")) == [f"{B} resolves to /dev/sdz, which lsblk doesn't list"]


def test_two_ids_for_one_drive_are_refused_naming_both():
    sc = host()
    sc["drives"]["nvme-B-alias"] = dict(sc["drives"][B])
    obs = render(sc)
    for k in ("resolve", "sfdisk", "md-member"):
        obs["commands"][f"{k}:nvme-B-alias"] = obs["commands"][f"{k}:{B}"]
    obs["commands"]["lsblk"]["stdout"] = render(host())["commands"]["lsblk"]["stdout"]
    result = errors(observation=obs, decl=declared(hardware_drives=[A, B, "nvme-B-alias"]))
    assert result == [f"{B} and nvme-B-alias in hardware.drives are the same drive {DEV_B}: list each drive once"]


def test_a_mount_findmnt_shows_and_lsblk_doesnt_is_refused():
    obs = render(host())
    tree = json.loads(obs["commands"]["lsblk"]["stdout"])
    tree["blockdevices"][0]["children"][1]["mountpoints"] = [None]
    obs["commands"]["lsblk"]["stdout"] = json.dumps(tree)
    assert errors(observation=obs) == [f"findmnt shows {A2} mounted at /boot, and lsblk doesn't"]


def test_findmnt_brackets_on_a_bind_source_are_the_device():
    obs = render(host())
    fs = json.loads(obs["commands"]["findmnt"]["stdout"])
    fs["filesystems"][0]["children"].append({"target": "/srv", "source": A2 + "[/srv]", "fstype": "ext4"})
    obs["commands"]["findmnt"]["stdout"] = json.dumps(fs)
    assert errors(observation=obs) == [f"findmnt shows {A2} mounted at /srv, and lsblk doesn't"]


def test_what_lsblk_would_print_from_udevs_database_doesnt_change_the_plan():
    obs = render(built())
    tree = json.loads(obs["commands"]["lsblk"]["stdout"])

    def stale(node):
        node.update(
            fstype="ext4", uuid="00000000-0000-4000-8000-000000000000", partuuid="00000000-0000-4000-8000-000000000001"
        )
        node.update(partlabel="stale", partn=9)
        for child in node.get("children") or []:
            stale(child)

    for node in tree["blockdevices"]:
        stale(node)
    obs["commands"]["lsblk"]["stdout"] = json.dumps(tree)
    assert plan(observation=obs) == plan(built())


# What wipefs reads on each device


@pytest.mark.parametrize(
    "result, error",
    [
        ({"rc": 1, "stdout": ""}, "wipefs:nvme1n1 failed with exit code 1"),
        ("not json", "wipefs:nvme1n1 isn't wipefs --json output"),
        ({"rc": 0, "stdout": '{"sigs": []}'}, "wipefs:nvme1n1 isn't wipefs --json output"),
        (None, "the observation has no wipefs:nvme1n1"),
    ],
    ids=["fails", "not json", "wrong shape", "missing"],
)
def test_a_wipefs_reading_that_fails_or_isnt_its_output_is_refused_not_read_as_blank(result, error):
    assert errors(edit(host(), "wipefs:nvme1n1", result)) == [error]


def wipefs(*signs):
    return json.dumps({"signatures": [{"type": t, "uuid": u} for t, u in signs]})


def test_a_second_signature_of_a_kept_kind_is_refused_saying_how_to_clear_it():
    sc = edit(
        built(), "wipefs:nvme1n1", wipefs(("crypto_LUKS", DATA_LUKS), ("xfs", "f0000000-0000-4000-8000-000000000001"))
    )
    assert errors(sc) == [
        f"{DEV_B} carries several signatures (crypto_LUKS, xfs), one of a kind the role keeps: check it by hand; "
        f"`wipefs --all {DEV_B}` clears it if nothing on it is needed"
    ]


def test_leftover_mixed_signatures_on_a_drive_that_holds_nothing_kept_are_wiped_naming_them():
    sc = edit(host(), "wipefs:nvme1n1", wipefs(("xfs", None), ("zfs_member", None)))
    result = plan(sc)
    wipe = result["actions"][0]
    assert steps(result)[0] == f"wipe_drive {B}"
    assert wipe["holds"] == ["mixed signatures (xfs, zfs_member)"]


def test_mixed_signatures_on_a_slice_partition_are_what_its_volume_group_replaces():
    sc = built()
    del sc["drives"][A]["partitions"][3]["content"]
    sc["drives"][A]["partitions"][3]["type"] = T_LVM
    edit(sc, "wipefs:nvme0n1p4", wipefs(("xfs", None), ("ext4", None)))
    result = plan(sc, declared(("vms", {"on": A, "size_gib": 100}), ("data", {"on": B, "encrypted": True})))
    assert result["errors"] == []
    assert [a["replaces"] for a in result["actions"] if a["action"] == "create_vg" and a["target"] == "vms"] == [
        ["mixed signatures (ext4, xfs)"]
    ]


@pytest.mark.parametrize(
    "stdout, error",
    [
        (wipefs(), f"the kernel has a LUKS mapping on {DEV_B}, and wipefs finds nothing on it"),
        (
            wipefs(("xfs", "f0000000-0000-4000-8000-000000000001")),
            f"the kernel has a LUKS mapping on {DEV_B}, and wipefs finds xfs on it",
        ),
    ],
    ids=["nothing", "another filesystem"],
)
def test_a_device_wipefs_reads_as_something_else_than_the_kernel_has_open_is_refused(stdout, error):
    assert error in errors(edit(built(), "wipefs:nvme1n1", stdout))


def test_a_partition_table_wipefs_finds_and_sfdisk_misses_is_refused():
    assert errors(edit(host(), "wipefs:nvme1n1", wipefs(("PMBR", None), ("gpt", None)))) == [
        f"wipefs finds a partition table (gpt, PMBR) on {DEV_B}, and sfdisk reads none"
    ]


def test_a_partition_table_sfdisk_reads_and_wipefs_misses_is_refused():
    assert errors(edit(host(), "wipefs:nvme0n1", wipefs())) == [
        f"sfdisk reads a gpt partition table on {DEV_A}, and wipefs finds none"
    ]


def test_signatures_off_the_host_files_drives_are_never_read():
    sc = host()
    sc["unlisted"] = {"usb-X": {"dev": "/dev/sdz", "size": 8 * GIB}}
    assert errors(edit(sc, "wipefs:sdz", None)) == []


# What LVM reports


def lvm_rows(obs, key):
    return json.loads(obs["commands"][key]["stdout"])["report"][0].popitem()[1]


def set_rows(obs, key, rows):
    kind = list(json.loads(obs["commands"][key]["stdout"])["report"][0])[0]
    obs["commands"][key]["stdout"] = json.dumps({"report": [{kind: rows}]})
    return obs


DATA_MAPPER = f"/dev/mapper/luks-{DATA_LUKS}"


def test_two_volume_groups_with_one_name_are_refused():
    obs = render(built())
    vgs = lvm_rows(obs, "vgs")
    data = next(v for v in vgs if v["vg_name"] == "data")
    data["vg_name"] = "vms"
    for rows in ("pvs", "pvs-all"):
        set_rows(
            obs, rows, [dict(p, vg_name="vms") if p["vg_uuid"] == data["vg_uuid"] else p for p in lvm_rows(obs, rows)]
        )
    set_rows(obs, "vgs", vgs)
    uuids = ", ".join(sorted([data["vg_uuid"], lvm_uid("vms", "vg")]))
    assert errors(observation=obs) == [f"two volume groups are named vms ({uuids}): rename one by hand"]


def test_lvm_reports_that_disagree_with_each_other_are_refused_not_read_as_fewer_volume_groups():
    obs = render(built())
    set_rows(obs, "vgs", [v for v in lvm_rows(obs, "vgs") if v["vg_name"] != "data"])
    u = lvm_uid("data", "vg")
    assert errors(observation=obs) == [
        f"pvs shows {DATA_MAPPER} in the volume group data ({u}), which vgs doesn't list"
    ]


def test_a_logical_volume_in_a_volume_group_vgs_doesnt_list_is_refused():
    obs = render(built())
    set_rows(
        obs, "lvs", lvm_rows(obs, "lvs") + [dict(lvm_rows(obs, "lvs")[0], lv_name="x", vg_uuid="nope", vg_name="gone")]
    )
    assert errors(observation=obs) == ["lvs shows x in the volume group gone (nope), which vgs doesn't list"]


def test_a_volume_group_whose_physical_volume_count_differs_from_pvs_is_refused():
    obs = render(built())
    set_rows(obs, "vgs", [dict(v, pv_count="2") if v["vg_name"] == "data" else v for v in lvm_rows(obs, "vgs")])
    assert errors(observation=obs) == ["vgs counts 2 physical volumes in data, and pvs shows 1"]


def test_segments_that_dont_account_for_the_allocated_extents_are_refused():
    obs = render(built())
    set_rows(
        obs,
        "pvs-all",
        [dict(p, pv_pe_alloc_count="7") if p["vg_name"] == "data" else p for p in lvm_rows(obs, "pvs-all")],
    )
    assert errors(observation=obs) == [f"pvs-segments accounts for 0 of the 7 allocated extents of {DATA_MAPPER}"]


def test_segments_that_dont_cover_every_extent_are_refused():
    obs = render(built())
    set_rows(obs, "pvs-segments", [s for s in lvm_rows(obs, "pvs-segments") if s["pv_name"] != DATA_MAPPER])
    n = (512 * GIB - 16 * MIB - MIB) // EXTENT
    assert errors(observation=obs) == [f"pvs-segments covers 0 of the {n} extents of {DATA_MAPPER}"]


def test_a_logical_volume_whose_attributes_cant_be_read_is_refused_not_read_as_closed():
    obs = render(built())
    set_rows(obs, "lvs", [dict(lv, lv_attr="-wi") for lv in lvm_rows(obs, "lvs")])
    assert errors(observation=obs) == ["can't read the attributes of the logical volume /dev/system/root (-wi)"]


def test_lvm_reporting_a_physical_volume_wipefs_finds_no_signature_on_is_refused():
    obs = render(built())
    obs["commands"][f"wipefs:luks-{DATA_LUKS}"]["stdout"] = wipefs()
    assert errors(observation=obs) == [
        f"LVM reports {DATA_MAPPER} as a physical volume of data, and wipefs finds no LVM signature on it: check it by hand"
    ]


def test_an_lvm_signature_lvm_doesnt_report_is_refused():
    sc = host()
    sc["drives"][B]["content"] = {"fs": "ext4"}
    obs = edit(sc, "wipefs:nvme1n1", wipefs(("LVM2_member", "a0000000-0000-4000-8000-0000000000f1")))
    assert errors(obs) == [f"wipefs finds an LVM signature on {DEV_B} that LVM doesn't report: check it by hand"]


def test_a_physical_volume_lsblk_doesnt_list_is_refused():
    obs = render(built())
    set_rows(
        obs,
        "pvs-all",
        lvm_rows(obs, "pvs-all") + [dict(lvm_rows(obs, "pvs-all")[0], pv_name="/dev/sdq", vg_uuid="", vg_name="")],
    )
    assert errors(observation=obs) == ["LVM reports /dev/sdq as a physical volume, which lsblk doesn't list"]


def hdd_plain():
    """hdd_built() with the hdd volume group straight on its array, unencrypted."""
    sc = hdd_built()
    sc["arrays"]["hdd"]["content"] = {"pv": {"vg": "hdd", "lvs": []}}
    return sc


def hdd_plain_declared():
    d = hdd_declared()
    d["storage"]["volume_groups"]["hdd"] = {"on": "hdd"}
    return d


def test_a_device_lvm_names_by_its_md_name_is_the_one_lsblk_names_by_kernel_name():
    obs = render(hdd_plain())
    for rows in ("pvs", "pvs-all", "pvs-segments"):
        set_rows(
            obs, rows, [dict(p, pv_name=p["pv_name"].replace("/dev/md127", "/dev/md/hdd")) for p in lvm_rows(obs, rows)]
        )
    assert plan(observation=obs, decl=hdd_plain_declared())["errors"] == []
    assert plan(observation=obs, decl=hdd_plain_declared())["actions"] == []


def plain_built():
    """built() with vms and data unencrypted: each volume group's physical volume straight on its device."""
    sc = host()
    part = vms_part()
    part.update(type=T_LVM, content={"pv": {"vg": "vms", "lvs": []}})
    sc["drives"][A]["partitions"].append(part)
    sc["drives"][B]["content"] = {"pv": {"vg": "data", "lvs": []}}
    return sc


def plain_declared():
    return declared(("vms", {"on": A, "size_gib": 100}), ("data", {"on": B}))


@pytest.mark.parametrize(
    "device, path",
    [
        (DEV_B, f"/dev/disk/by-id/{B}"),
        (A4, f"/dev/disk/by-partuuid/{uid(A, 4, 'part')}"),
    ],
    ids=["by-id", "by-partuuid"],
)
def test_a_physical_volume_lvm_names_by_a_stable_path_is_the_device_lsblk_names(device, path):
    obs = render(plain_built())
    for rows in ("pvs", "pvs-all", "pvs-segments"):
        set_rows(obs, rows, [dict(p, pv_name=path) if p["pv_name"] == device else p for p in lvm_rows(obs, rows)])
    assert plan(observation=obs, decl=plain_declared()) == plan(plain_built(), plain_declared())


def test_a_physical_volume_lvm_names_by_a_guid_two_partitions_have_is_taken_for_neither():
    sc = cloned(plain_built(), A, key="drives", only=4)
    sc["drives"]["usb-Z"]["partitions"][0]["content"] = None
    obs, path = render(sc), f"/dev/disk/by-partuuid/{uid(A, 4, 'part')}"
    for rows in ("pvs", "pvs-all", "pvs-segments"):
        set_rows(obs, rows, [dict(p, pv_name=path) if p["pv_name"] == A4 else p for p in lvm_rows(obs, rows)])
    found = errors(observation=obs, decl=dict(plain_declared(), hardware_drives=[A, B, "usb-Z"]))
    assert found[:2] == [
        f"wipefs finds an LVM signature on {A4} that LVM doesn't report: check it by hand",
        f"LVM reports {path} as a physical volume, which lsblk doesn't list",
    ]


def test_a_physical_volume_named_by_its_arrays_md_uuid_path_is_the_array():
    obs = render(hdd_plain())
    path = "/dev/disk/by-id/md-uuid-" + md_uid("hdd", "md").upper()
    for rows in ("pvs", "pvs-all", "pvs-segments"):
        set_rows(obs, rows, [dict(p, pv_name=p["pv_name"].replace("/dev/md127", path)) for p in lvm_rows(obs, rows)])
    assert plan(observation=obs, decl=hdd_plain_declared())["actions"] == []


# What md reports


def test_mdadm_missing_while_lsblk_shows_an_array_is_refused():
    result = errors(edit(hdd_built(), "mdadm-examine", {"rc": 127, "stdout": ""}), hdd_declared())
    assert result[0] == "mdadm isn't installed, and /dev/md127 is an md array"


def test_mdadm_missing_while_wipefs_finds_an_md_signature_is_refused():
    sc = hdd_host()
    sc["drives"][C]["content"] = {"md": "old"}
    sc["arrays"] = {"old": {}}
    result = errors(edit(sc, "mdadm-examine", {"rc": 127, "stdout": ""}), hdd_declared())
    assert result[0] == f"mdadm isn't installed, and {DEV_C} has an md signature"


@pytest.mark.parametrize(
    "result",
    [{"rc": 0, "stdout": ""}, {"rc": 1, "stdout": ""}],
    ids=["prints nothing", "exits 1 with nothing"],
)
def test_an_assembled_array_mdadm_examine_scan_doesnt_list_is_refused_never_rebuilt(result):
    u = md_uid("hdd", "md")
    assert errors(edit(hdd_built(), "mdadm-examine", result), hdd_declared()) == [
        f"the md superblock on {DEV_C} (array host:hdd) isn't in mdadm --examine --scan",
        f"the md superblock on {DEV_D} (array host:hdd) isn't in mdadm --examine --scan",
        f"/dev/md127 ({u}) isn't in mdadm --examine --scan",
    ]


def test_an_array_without_mdadm_detail_is_refused():
    assert errors(edit(hdd_built(), "mdadm-detail:md127", None), hdd_declared()) == [
        "the observation has no mdadm-detail:md127"
    ]


@pytest.mark.parametrize(
    "key, result",
    [
        ("md-degraded:md127", None),
        ("md-degraded:md127", "x\n"),
        ("mdadm-detail:md127", "MD_LEVEL=raid1\n"),
    ],
    ids=["no degraded count", "degraded not a number", "no uuid"],
)
def test_an_array_whose_detail_or_degraded_count_cant_be_read_is_refused(key, result):
    assert "can't read mdadm --detail or the degraded count of /dev/md127" in errors(
        edit(hdd_built(), key, result), hdd_declared()
    )


def test_an_md_signature_mdadm_examine_of_the_drive_doesnt_show_is_refused():
    result = errors(edit(hdd_built(), f"md-member:{C}", {"rc": 1, "stdout": ""}), hdd_declared())
    assert result[0] == f"wipefs finds an md signature on {DEV_C}, and mdadm --examine of {C} shows no superblock"


def test_a_superblock_wipefs_doesnt_find_is_refused():
    result = errors(edit(hdd_built(), "wipefs:sda", wipefs()), hdd_declared())
    assert (
        f"mdadm --examine of {C} shows the superblock of host:hdd, and wipefs finds no md signature on {DEV_C}"
        in result
    )


def test_a_superblock_mdadm_printed_with_a_failing_exit_is_refused():
    obs = render(hdd_built())
    obs["commands"][f"md-member:{C}"]["rc"] = 2
    assert errors(observation=obs, decl=hdd_declared()) == [f"mdadm --examine of {C} printed a superblock and exited 2"]


def test_mdadm_examine_of_a_drive_that_prints_only_its_partition_table_means_no_superblock():
    sc = edit(
        host(), f"md-member:{A}", "ID_PART_TABLE_UUID=a0000000-0000-4000-8000-000000000000\nID_PART_TABLE_TYPE=gpt\n"
    )
    assert errors(sc) == []


def test_mdadm_missing_on_a_drive_skips_comparing_its_superblock():
    assert errors(edit(hdd_built(), f"md-member:{C}", {"rc": 127, "stdout": ""}), hdd_declared())[0].startswith(
        f"hdd: the members of the array hdd disagree: {DEV_C} no superblock"
    )


@pytest.mark.parametrize("sc, decl", [(host, declared), (hdd_built, hdd_declared)], ids=["no arrays", "a data array"])
def test_mdadm_examine_scans_exit_code_decides_nothing(sc, decl):
    obs = render(sc())
    obs["commands"]["mdadm-examine"]["rc"] = 1
    assert plan(observation=obs, decl=decl()) == plan(sc(), decl())


def test_mdadm_detail_and_examine_scan_naming_different_members_are_refused():
    sc = hdd_built()
    sc["arrays"]["hdd"]["superblock_members"] = [DEV_C]
    assert errors(sc, hdd_declared()) == [
        f"the md superblock on {DEV_D} (array host:hdd) isn't in mdadm --examine --scan",
        f"mdadm --detail of /dev/md127 names {DEV_C}, {DEV_D}, and mdadm --examine --scan names {DEV_C}",
    ]


def test_an_array_whose_superblocks_name_members_by_by_id_path_is_found_and_kept():
    sc = hdd_built()
    sc["arrays"]["hdd"]["superblock_members"] = [f"/dev/disk/by-id/{C}", f"/dev/disk/by-id/{D}"]
    assert actions(sc, hdd_declared()) == []


def test_an_array_mdadm_lists_without_a_name_is_found_by_its_device_path():
    sc = hdd_built()
    sc["arrays"]["hdd"].update(name="hdd", examine_name=False)
    assert actions(sc, hdd_declared()) == []


def test_examine_scan_lines_between_an_array_and_its_devices_are_skipped():
    obs = render(hdd_built())
    obs["commands"]["mdadm-examine"]["stdout"] = obs["commands"]["mdadm-examine"]["stdout"].replace(
        "\n   devices=", "\n   spares=0\n   devices="
    )
    assert plan(observation=obs, decl=hdd_declared())["actions"] == []


# What cryptsetup reports


def test_a_luks_header_without_its_dump_is_refused():
    assert errors(edit(built(), "luks-dump:nvme1n1", None)) == ["the observation has no luks-dump:nvme1n1"]


def test_a_luks_header_whose_dump_fails_is_refused_rather_than_erased():
    assert errors(edit(built(), "luks-dump:nvme1n1", {"rc": 1, "stdout": ""})) == [
        "luks-dump:nvme1n1 failed with exit code 1",
        f"can't read the LUKS header on {DEV_B}: luksDump shows UUID none, wipefs {DATA_LUKS}",
    ]


def test_a_luks_dump_of_another_header_is_refused():
    other = "c0000000-0000-4000-8000-0000000000ff"
    stdout = render(built())["commands"]["luks-dump:nvme1n1"]["stdout"].replace(DATA_LUKS, other)
    assert errors(edit(built(), "luks-dump:nvme1n1", stdout)) == [
        f"can't read the LUKS header on {DEV_B}: luksDump shows UUID {other}, wipefs {DATA_LUKS}"
    ]


def test_a_luks_mapping_without_its_status_is_refused():
    assert errors(edit(built(), f"crypt-status:luks-{DATA_LUKS}", None)) == [
        f"the observation has no crypt-status:luks-{DATA_LUKS}"
    ]


@pytest.mark.parametrize(
    "stdout",
    ["  type: LUKS2\n  size:  100 sectors\n", "  device:  /dev/nvme1n1\n  size:  0 sectors\n"],
    ids=["no device", "no size"],
)
def test_a_luks_mapping_whose_status_cant_be_read_is_refused(stdout):
    assert errors(edit(built(), f"crypt-status:luks-{DATA_LUKS}", stdout)) == [
        f"can't read the status of the LUKS mapping {DATA_MAPPER}"
    ]


def test_a_luks_mapping_whose_status_names_another_device_than_lsblk_is_refused():
    sc = built()
    sc["drives"][B]["content"]["luks"]["status_device"] = "/dev/sdq"
    assert errors(sc) == [f"cryptsetup status of {DATA_MAPPER} names /dev/sdq, and lsblk shows it on {DEV_B}"]


# What libvirt reports


def test_virsh_list_failing_is_refused():
    assert errors(edit(host(), "domains", {"rc": 1, "stdout": ""})) == [
        "virsh list failed with exit code 1: libvirt is installed and didn't answer"
    ]


def test_virsh_missing_means_libvirt_isnt_installed_yet_so_no_vms():
    assert errors(edit(host(), "domains", {"rc": 127, "stdout": ""})) == []


@pytest.mark.parametrize(
    "key, result, error",
    [
        ("dumpxml:web", None, "the observation has no dumpxml:web"),
        ("dumpxml:web", {"rc": 1, "stdout": ""}, "dumpxml:web failed with exit code 1"),
        ("vm-disk:web:vda", None, "the observation has no vm-disk:web:vda"),
        ("vm-disk:web:vda", {"rc": 1, "stdout": ""}, "vm-disk:web:vda failed with exit code 1"),
    ],
    ids=["no definition", "definition fails", "no disk lookup", "disk lookup fails"],
)
def test_a_vm_whose_definition_or_disk_cant_be_read_is_refused_not_read_as_using_nothing(key, result, error):
    sc = built()
    sc["domains"] = {"web": [{"dev": DEV_B}]}
    assert errors(edit(sc, key, result)) == [error]


def test_a_vm_disk_path_that_names_no_device_holds_nothing():
    sc = host()
    sc["drives"][B]["partitions"] = [{"n": 1, "start": 2048, "size": 2048, "content": {"fs": "ext4"}}]
    sc["domains"] = {"web": [{"dev": "/dev/gone"}, {"pool": "vms", "volume": "web"}]}
    assert actions(sc, declared(("vms", {"on": A, "size_gib": 100, "encrypted": True}))) == [
        f"wipe_drive {B}",
        "create_partition vms",
        "format_luks vms",
        "open_luks vms",
        "create_vg vms",
    ]


@pytest.mark.parametrize(
    "disk",
    [
        "<disk type='file' device='cdrom'><target dev='sda' bus='sata'/></disk>",
        "<disk type='file'><source file='/var/lib/x.iso'/><target dev='sdb'/></disk>",
    ],
    ids=["no source", "a file"],
)
def test_a_vm_disk_that_is_no_block_device_or_volume_holds_nothing(disk):
    sc = built()
    sc["domains"] = {"web": []}
    edit(sc, "dumpxml:web", f"<domain><devices>{disk}</devices></domain>")
    assert actions(sc, declared(VMS_DECL))[:2] == ["retire_pool data", "remove_vg data"]


# The host file's storage block


def with_vgs(decl, **vgs):
    """A host file with exactly these volume groups."""
    decl["storage"]["volume_groups"] = vgs
    return decl


def plain_root():
    """host() with its root unencrypted: the root's volume group straight on partition 3."""
    sc = host()
    sc["drives"][A]["partitions"][2]["content"] = {"pv": root_pv()}
    sc["crypttab"] = ""
    return sc


@pytest.mark.parametrize("name", ["system", "images"])
def test_a_volume_group_named_system_or_images_is_refused(name):
    assert errors(decl=with_vgs(declared(), **{name: {"on": B}})) == [
        f"the volume group {name} is reserved: system is the root's volume group, images is the dir pool"
    ]


def test_an_encrypted_volume_group_on_an_unencrypted_system_is_refused():
    decl = declared(("vms", {"on": A, "size_gib": 100, "encrypted": True}))
    decl["storage"]["system"]["encrypted"] = False
    assert errors(plain_root(), decl) == [
        "the volume group vms is encrypted, and the system isn't: an encrypted volume group needs an encrypted root, "
        "where its keyfile lives"
    ]


def test_an_unencrypted_root_plans_unencrypted_volume_groups():
    decl = plain_declared()
    decl["storage"]["system"]["encrypted"] = False
    assert actions(plain_root(), decl) == ["create_partition vms", "create_vg data", "create_vg vms"]


def test_encrypted_volume_groups_without_a_passphrase_are_refused():
    assert errors(decl=declared(has_passphrase=False)) == [
        "luks_passphrase isn't set, and the volume groups data, vms are encrypted"
    ]


@pytest.mark.parametrize(
    "vgs, error",
    [
        (
            {"vms": {"on": A, "size_gib": 100}, "more": {"on": A}, "rest": {"on": A}},
            "the system drive carries the volume groups more and rest without a size_gib: at most one can take the rest "
            "of the drive",
        ),
        (
            {"data": {"on": "nvme-Z"}},
            "the volume group data is on nvme-Z, which is neither an array nor a drive in hardware.drives",
        ),
        ({"data": {"on": B}, "more": {"on": B}}, f"{B} is used by the volume group data and the volume group more"),
        ({"data": {"on": B}, "s": {"on": B, "size_gib": 10}}, f"{B} is used by the volume group data and the slices s"),
    ],
    ids=["two unsized on the system drive", "unknown device", "one drive twice", "whole and sliced"],
)
def test_volume_groups_that_cant_share_their_device_are_refused(vgs, error):
    assert errors(decl=with_vgs(declared(), **vgs)) == [error]


@pytest.mark.parametrize(
    "change, expected",
    [
        (
            lambda d: d["storage"]["volume_groups"].update(more={"on": "hdd"}),
            ["the array hdd is used by the volume group hdd and the volume group more"],
        ),
        (
            lambda d: d["storage"]["volume_groups"].update(more={"on": C}),
            [f"{C} is used by the array hdd and the volume group more"],
        ),
        (
            lambda d: d["storage"]["volume_groups"]["hdd"].update(size_gib=10),
            ["the volume group hdd takes a slice of the array hdd: an array is used whole"],
        ),
        (
            lambda d: d["storage"]["volume_groups"].pop("hdd"),
            [
                "the array hdd carries no volume group, so nothing can use it: put a volume group on it, or remove it from storage.arrays"
            ],
        ),
        (lambda d: d["hardware_drives"].remove(D), [f"the array member {D} isn't in hardware.drives"]),
    ],
    ids=[
        "two volume groups on an array",
        "a member used by a volume group",
        "a slice of an array",
        "an array unused",
        "a member not a drive",
    ],
)
def test_an_array_is_used_whole_by_one_volume_group(change, expected):
    decl = hdd_declared()
    change(decl)
    assert errors(hdd_host(), decl) == expected


@pytest.mark.parametrize(
    "vgs, extra, expected",
    [
        (
            {"vms": {"on": "system", "encrypted": True}, "more": {"on": "system"}},
            {},
            [
                "the system array carries the volume groups more and vms without a size_gib: at most one can take the "
                "rest of its drives"
            ],
        ),
        (
            {"vms": {"on": H1}},
            {},
            [f"the volume group vms is on {H1}, a drive of the system array system: put it on the array"],
        ),
        (
            {"vms": {"on": "system"}},
            {"vms": {"raid": 1, "drives": []}},
            [
                "the volume group vms on the system array has the name of the array vms: its mirror is /dev/md/vms too",
                "the array vms carries no volume group, so nothing can use it: put a volume group on it, or remove it "
                "from storage.arrays",
            ],
        ),
    ],
    ids=["two unsized", "on a drive of the system array", "named like an array"],
)
def test_volume_groups_on_a_mirrored_system_go_on_its_array(vgs, extra, expected):
    decl = with_vgs(mirror_declared(), **vgs)
    decl["storage"]["arrays"].update(extra)
    assert errors(mirrored(), decl) == expected


def test_a_system_array_drive_outside_hardware_drives_is_refused():
    decl = no_vms()
    decl["storage"]["arrays"]["system"]["drives"].append("ata-X")
    assert errors(mirrored(), decl) == ["the array member ata-X isn't in hardware.drives"]


# The system drive: what the install made, and what is never touched


def test_a_root_lsblk_doesnt_list_is_refused():
    obs = render(host())
    fs = json.loads(obs["commands"]["findmnt"]["stdout"])
    fs["filesystems"][0]["source"] = "rootfs"
    obs["commands"]["findmnt"]["stdout"] = json.dumps(fs)
    assert errors(observation=obs) == ["the root's device (findmnt /) isn't in lsblk"]


def test_a_root_on_md_is_refused_when_storage_system_on_names_a_drive():
    decl = with_vgs(mirror_declared(), **{})
    decl["storage"]["system"]["on"] = H1
    del decl["storage"]["arrays"]
    assert errors(mirrored(), decl) == [
        f"the root is on an md array (/dev/md2), and storage.system.on {H1} names a drive, not an array. {REINSTALL}"
    ]


def test_a_root_on_two_disks_is_refused():
    sc = host()
    sc["drives"][B]["content"] = {"pv": dict(root_pv(), lvs=[dict(root_pv()["lvs"][0], segments=[[0, 10]])])}
    assert errors(sc, with_vgs(declared())) == [
        f"the root sits on 2 disks ({DEV_B}, {DEV_A}); one is expected. {REINSTALL}"
    ]


def test_a_system_drive_outside_hardware_drives_is_refused():
    decl = with_vgs(declared())
    decl["storage"]["system"]["on"] = "nvme-Z"
    assert errors(decl=decl) == ["storage.system.on nvme-Z isn't in hardware.drives"]


@pytest.mark.parametrize(
    "drives, on, error",
    [
        ([A, B], B, f"the disk under / is {DEV_A} ({A}), not storage.system.on {B}. {REINSTALL}"),
        ([B], B, f"the disk under / is {DEV_A} (not in hardware.drives), not storage.system.on {B}. {REINSTALL}"),
    ],
    ids=["another drive", "a drive the host file lacks"],
)
def test_a_system_drive_that_isnt_the_disk_under_root_is_refused(drives, on, error):
    decl = with_vgs(declared(hardware_drives=drives))
    decl["storage"]["system"]["on"] = on
    assert errors(decl=decl) == [error]


def test_a_root_that_isnt_a_logical_volume_is_refused():
    sc = host()
    sc["drives"][A]["partitions"][2]["content"] = {"fs": "xfs", "mount": "/"}
    assert errors(sc, with_vgs(declared())) == [
        f"the root isn't a logical volume on one partition of {DEV_A}. {REINSTALL}"
    ]


@pytest.mark.parametrize(
    "sc, system, error",
    [
        (host, {"encrypted": False}, f"the root is encrypted, and storage.system.encrypted is false. {REINSTALL}"),
        (
            plain_root,
            {"encrypted": True},
            f"the root is not encrypted, and storage.system.encrypted is true. {REINSTALL}",
        ),
        (host, {"fs": "ext4"}, f"the root's filesystem is xfs, not ext4. {REINSTALL}"),
    ],
    ids=["encrypted", "not encrypted", "filesystem"],
)
def test_a_root_whose_encryption_or_filesystem_isnt_the_declared_one_is_refused(sc, system, error):
    decl = with_vgs(declared())
    decl["storage"]["system"].update(system)
    assert errors(sc(), decl) == [error]


def test_a_system_drive_whose_table_isnt_gpt_is_refused():
    sc = host()
    sc["drives"][A]["table"] = "dos"
    assert errors(sc) == [f"{DEV_A} ({A}) has a dos partition table, not GPT. {REINSTALL}"]


def test_a_system_drive_without_a_partition_table_is_refused():
    sc = edit(edit(host(), f"sfdisk:{A}", {"rc": 1, "stdout": ""}), "wipefs:nvme0n1", wipefs())
    assert errors(sc) == [f"{DEV_A} ({A}) has no partition table, not GPT. {REINSTALL}"]


def test_a_system_drive_without_a_bios_boot_or_efi_partition_is_refused():
    sc = host()
    sc["drives"][A]["partitions"][0]["type"] = LINUX
    assert errors(sc) == [f"{DEV_A} ({A}) has no BIOS boot or EFI partition. {REINSTALL}"]


@pytest.mark.parametrize(
    "system, error",
    [
        ({"boot_gib": 2}, f"/boot ({A2}) is 1.00 GiB, not boot_gib 2. {REINSTALL}"),
        ({"root_gib": 50}, f"the root's partition ({A3}) is 40.00 GiB, not root_gib 50. {REINSTALL}"),
    ],
    ids=["boot", "root"],
)
def test_boot_or_a_root_partition_whose_size_isnt_the_declared_one_is_refused(system, error):
    decl = declared()
    decl["storage"]["system"].update(system)
    assert errors(decl=decl) == [error]


def test_boot_off_the_system_drive_is_refused():
    sc = host()
    boot = sc["drives"][A]["partitions"].pop(1)
    sc["drives"][B]["partitions"] = [dict(boot, n=1)]
    assert errors(sc, with_vgs(declared())) == [
        f"/boot ({pnode(DEV_B, 1)}) isn't a partition of the system drive. {REINSTALL}"
    ]


@pytest.mark.parametrize(
    "fstab, mounted, error",
    [
        (
            [{"target": "/", "source": "/dev/mapper/system-root"}],
            True,
            "/boot is not in /etc/fstab: it can't be told from the drive's other partitions",
        ),
        (
            [{"target": "/boot", "source": "UUID=b0000000-0000-4000-8000-000000000002"}],
            False,
            "/boot is in /etc/fstab but not mounted: mount it, then run again",
        ),
        (
            [{"target": "/boot", "source": "UUID=b0000000-0000-4000-8000-0000000000ff"}],
            True,
            f"/boot in /etc/fstab (UUID=b0000000-0000-4000-8000-0000000000ff) isn't the device mounted there ({A2})",
        ),
        (
            [{"target": "/boot", "source": A3}],
            True,
            f"/boot in /etc/fstab ({A3}) isn't the device mounted there ({A2})",
        ),
    ],
    ids=["not in fstab", "not mounted", "another uuid", "another device"],
)
def test_boot_is_the_device_fstab_names_and_that_is_mounted_there(fstab, mounted, error):
    sc = host()
    sc["fstab"] = fstab
    if not mounted:
        del sc["drives"][A]["partitions"][1]["content"]["mount"]
    assert errors(sc) == [error]


@pytest.mark.parametrize(
    "source",
    ["UUID=B0000000-0000-4000-8000-000000000002", "PARTUUID=a0000000-0000-4000-8000-000000000002", A2],
    ids=["uuid in any case", "partuuid", "device"],
)
def test_boot_in_fstab_is_found_by_uuid_partuuid_or_device(source):
    sc = host()
    sc["fstab"] = [{"target": "/boot", "source": source}]
    assert errors(sc) == []


# A system on a mirror: what the install made, and what is never touched

DEV_H1, DEV_H2 = DEV_C, DEV_D


def no_vms(decl=None):
    return with_vgs(decl or mirror_declared())


def test_a_root_not_on_md_is_refused_when_storage_system_on_names_an_array():
    decl = with_vgs(declared())
    decl["storage"]["arrays"] = {"sys": {"raid": 1, "drives": [A, B]}}
    decl["storage"]["system"]["on"] = "sys"
    assert errors(decl=decl) == [
        f"the root isn't on an md array, and storage.system.on sys names an array. {REINSTALL}"
    ]


def mirror_with(change, decl_change=None):
    sc = mirrored()
    change(sc)
    decl = no_vms()
    if decl_change:
        decl_change(decl)
    return errors(sc, decl)


def extra_drive(content):
    def change(sc):
        sc["drives"]["ata-X"] = {"dev": "/dev/sdc", "size": 1024 * GIB, **content}

    return change


def add_x(decl):
    decl["hardware_drives"].append("ata-X")


def test_a_mirrored_root_on_raid0_is_refused():
    assert mirror_with(lambda sc: sc["arrays"]["2"].update(level="raid0")) == [
        f"the root's array /dev/md2 is raid0, not RAID1. {REINSTALL}"
    ]


def test_a_mirrored_root_on_two_stacked_arrays_is_refused():
    sc = mirrored()
    luks = sc["arrays"]["2"].pop("content")
    sc["arrays"]["2"]["content"] = {"md": "3"}
    sc["arrays"]["3"] = {"name": "rescue:3", "dev": "/dev/md3", "size": 42915069952 - 128 * MIB, "content": luks}
    luks["luks"]["content"]["pv"]["lvs"][0]["extents"] = 10000
    assert errors(sc, no_vms()) == [f"the root sits on 2 md arrays (/dev/md3, /dev/md2); one is expected. {REINSTALL}"]


def test_a_mirrored_root_with_a_member_off_the_system_drives_is_refused():
    part = {"partitions": [{"n": 1, "start": 2048, "size": 83886080, "content": {"md": "2"}}]}
    assert mirror_with(extra_drive(part), add_x) == [
        f"the root's array /dev/md2 has the member /dev/sdc1 on ata-X, which isn't a drive of the array system. {REINSTALL}"
    ]


def test_a_mirrored_root_with_no_member_on_the_declared_drives_is_refused():
    def decl(d):
        d["hardware_drives"] += ["ata-X", "ata-Y"]
        d["storage"]["arrays"]["system"]["drives"] = ["ata-X", "ata-Y"]

    def sc(s):
        s["drives"]["ata-X"] = {"dev": "/dev/sdc", "size": 1024 * GIB}
        s["drives"]["ata-Y"] = {"dev": "/dev/sde", "size": 1024 * GIB}

    assert mirror_with(sc, decl) == [
        "the root's array /dev/md2 has no member on a drive of the array system (ata-X, ata-Y): the running root isn't "
        f"the system the host file describes. {REINSTALL}"
    ]


def test_a_mirrored_root_with_two_members_on_one_drive_is_refused():
    def sc(s):
        s["drives"][H1]["partitions"].append({"n": 5, "start": 86511616, "size": 83886080, "content": {"md": "2"}})

    assert mirror_with(sc) == [f"the root's array /dev/md2 has 2 members on {H1}; one is expected. {REINSTALL}"]


def test_a_mirrored_root_with_no_member_on_a_drive_and_not_degraded_is_refused():
    assert mirror_with(lambda sc: sc["drives"][H2]["partitions"][2].pop("content")) == [
        f"the root's array /dev/md2 has no member on {H2}, a drive of the array system, and isn't degraded. {REINSTALL}"
    ]


def test_a_mirrored_root_whose_volume_group_spans_another_drive_is_refused():
    pv = {"pv": dict(root_pv(), lvs=[dict(root_pv()["lvs"][0], extents=100)])}
    assert mirror_with(extra_drive({"content": pv}), add_x) == [
        f"the disks under / are {DEV_H1}, {DEV_H2}, /dev/sdc, not the drives of the array system ({H1}, {H2}). {REINSTALL}"
    ]


@pytest.mark.parametrize(
    "content",
    [
        {"fs": "xfs", "mount": "/"},
        {"luks": {"uuid": MIRROR_ROOT_LUKS, "content": {"luks": {"content": {"pv": root_pv() | {"pe_count": 10235}}}}}},
    ],
    ids=["a filesystem on the array", "two LUKS layers"],
)
def test_a_mirrored_root_that_isnt_a_logical_volume_on_its_array_is_refused(content):
    assert mirror_with(lambda sc: sc["arrays"]["2"].update(content=content)) == [
        f"the root isn't a logical volume on the array /dev/md2. {REINSTALL}"
    ]


def test_an_unencrypted_mirrored_root_is_read_as_one():
    def sc(s):
        s["arrays"]["2"]["content"] = {"pv": dict(root_pv(), lvs=[dict(root_pv()["lvs"][0], extents=10227)])}

    assert mirror_with(sc, lambda d: d["storage"]["system"].update(encrypted=False)) == []


def test_mirrored_boot_that_isnt_an_array_is_refused():
    def sc(s):
        del s["arrays"]["1"]
        s["drives"][H1]["partitions"][1]["content"] = {
            "fs": "ext4",
            "mount": "/boot",
            "uuid": "e0000000-0000-4000-8000-0000000000bb",
        }
        del s["drives"][H2]["partitions"][1]["content"]

    assert mirror_with(sc) == [
        f"/boot ({pnode(DEV_H1, 2)}) isn't a RAID1 array of one partition on each drive of the array system. {REINSTALL}"
    ]


def test_mirrored_boot_with_no_member_on_a_drive_is_refused():
    assert mirror_with(lambda sc: sc["drives"][H2]["partitions"][1].pop("content")) == [
        f"/boot (/dev/md1) isn't a RAID1 array of one partition on each drive of the array system. {REINSTALL}"
    ]


def test_mirrored_boot_not_in_fstab_is_refused():
    sc = mirrored()
    sc["fstab"] = [{"target": "/", "source": "/dev/mapper/system-root"}]
    assert errors(sc, no_vms()) == ["/boot is not in /etc/fstab: it can't be told from the drive's other partitions"]


def test_a_mirrored_system_drive_whose_table_isnt_gpt_is_refused():
    assert mirror_with(lambda sc: sc["drives"][H2].update(table="dos")) == [
        f"{DEV_H2} ({H2}) has a dos partition table, not GPT. {REINSTALL}"
    ]


def test_a_mirrored_system_drive_without_a_partition_table_is_refused():
    sc = edit(edit(mirrored(), f"sfdisk:{H2}", {"rc": 1, "stdout": ""}), "wipefs:sdb", wipefs())
    assert errors(sc, no_vms()) == [f"{DEV_H2} ({H2}) has no partition table, not GPT. {REINSTALL}"]


def test_a_mirrored_system_drive_without_a_bios_boot_or_efi_partition_is_refused():
    def sc(s):
        s["drives"][H2]["partitions"][0]["type"] = T_RAID
        s["drives"][H2]["partitions"][3]["type"] = LINUX

    assert mirror_with(sc) == [f"{DEV_H2} ({H2}) has no BIOS boot or EFI partition. {REINSTALL}"]


@pytest.mark.parametrize(
    "system, expected",
    [
        (
            {"boot_gib": 2},
            [f"/boot ({pnode(d, 2)}) is 1.00 GiB, not boot_gib 2. {REINSTALL}" for d in (DEV_H1, DEV_H2)],
        ),
        (
            {"root_gib": 50},
            [
                f"the root's partition ({pnode(d, 3)}) is 40.00 GiB, not root_gib 50. {REINSTALL}"
                for d in (DEV_H1, DEV_H2)
            ],
        ),
    ],
    ids=["boot", "root"],
)
def test_mirrored_boot_or_root_partitions_whose_size_isnt_the_declared_one_are_refused(system, expected):
    assert mirror_with(lambda sc: None, lambda d: d["storage"]["system"].update(system)) == expected


def test_a_mirrored_host_with_nothing_declared_beside_its_system_plans_nothing():
    result = plan(mirrored(), no_vms())
    assert (result["errors"], result["actions"], result["notes"]) == ([], [], [])


def test_a_mirrored_host_plans_nothing_whatever_the_kernel_calls_its_drives():
    sc = mirrored()
    sc["drives"][H1]["dev"], sc["drives"][H2]["dev"] = DEV_H2, DEV_H1
    assert actions(sc, no_vms()) == []


def test_the_guard_refuses_a_mirrored_hosts_arrays_their_members_and_every_boot_partition(tmp_path, capsys):
    parts = {pnode(d, n) for d in (DEV_H1, DEV_H2) for n in (1, 2, 3, 4)}
    mapper = f"/dev/mapper/luks-{MIRROR_ROOT_LUKS}"
    assert guarded(tmp_path, capsys, mirrored(), no_vms()) == parts | {
        DEV_H1,
        DEV_H2,
        "/dev/md0",
        "/dev/md1",
        "/dev/md2",
        mapper,
        "/dev/mapper/system-root",
    }


@pytest.mark.parametrize(
    "key, signs, error",
    [
        (
            "wipefs:sda2",
            [("linux_raid_member", None), ("vfat", None)],
            f"{pnode(DEV_H1, 2)} carries several signatures (linux_raid_member, vfat), one of a kind the role keeps",
        ),
        (
            "wipefs:sda1",
            [("linux_raid_member", None), ("ext4", None)],
            f"{pnode(DEV_H1, 1)} carries several signatures (ext4, linux_raid_member), one of a kind the role keeps",
        ),
    ],
    ids=["a member of another array", "another filesystem"],
)
def test_only_a_member_of_the_array_mounted_at_boot_efi_may_carry_vfat_beside_its_superblock(key, signs, error):
    assert errors(edit(mirrored(), key, wipefs(*signs)), no_vms())[0].startswith(error)


def test_the_efi_arrays_members_carrying_vfat_are_refused_once_it_isnt_mounted_at_boot_efi():
    sc = mirrored()
    del sc["arrays"]["0"]["content"]["mount"]
    assert errors(sc, no_vms())[0].startswith(
        f"{pnode(DEV_H1, 1)} carries several signatures (linux_raid_member, vfat), one of a kind the role keeps"
    )


def test_an_efi_array_whose_partitions_arent_typed_esp_is_protected_as_mounted_at_boot_efi(tmp_path, capsys):
    sc = mirrored()
    for did in (H1, H2):
        sc["drives"][did]["partitions"][0]["type"] = T_RAID
    assert {"/dev/md0", pnode(DEV_H1, 1), pnode(DEV_H2, 1)} <= guarded(tmp_path, capsys, sc, no_vms())


def test_an_efi_array_with_its_superblock_at_the_start_and_not_mounted_is_protected_through_its_partitions(
    tmp_path, capsys
):
    sc = mirrored()
    sc["arrays"]["0"]["metadata"] = "1.2"
    del sc["arrays"]["0"]["content"]["mount"]
    result = plan(sc, no_vms())
    assert (result["errors"], result["actions"]) == ([], [])
    assert "/dev/md0" in guarded(tmp_path, capsys, sc, no_vms())


# The kernel's partitions against the drive's table


def vms_built(**change):
    sc = built()
    sc["drives"][A]["partitions"][3].update(change)
    return sc


@pytest.mark.parametrize(
    "change, error",
    [
        (
            {"kernel_size": GIB},
            f"{A4} is 1.00 GiB in the kernel and 100.00 GiB in the partition table; run `partx -u {DEV_A}` or reboot, "
            "then run again",
        ),
        (
            {"kernel_start": 85987329},
            f"{A4} starts at byte {85987329 * 512} in the kernel and at byte {85987328 * 512} in the partition table; "
            f"run `partx -u {DEV_A}` or reboot, then run again",
        ),
        (
            {"disk_missing": True},
            f"{A4} is in the kernel but not in the partition table of {A}: a partition change didn't reach the kernel, "
            "or the reverse; reboot, then run again",
        ),
        (
            {"kernel_missing": True},
            f"partition 4 of {A} is in the partition table but not in the kernel; run `partx -u {DEV_A}` or reboot, then "
            "run again",
        ),
    ],
    ids=["size", "start", "not in the table", "not in the kernel"],
)
def test_a_partition_the_kernel_and_the_table_disagree_on_is_refused(change, error):
    assert error in errors(vms_built(**change))


def test_a_drive_of_4096_byte_sectors_is_read_in_its_own_sectors():
    sc = built()
    drive = sc["drives"][A]
    drive["sector"] = 4096
    for p in drive["partitions"]:
        p["start"], p["size"] = p["start"] // 8, p["size"] // 8
    assert actions(sc) == []
    drive["partitions"][3]["kernel_start"] = drive["partitions"][3]["start"] + 1
    start = drive["partitions"][3]["start"]
    assert errors(sc)[0].startswith(
        f"{A4} starts at byte {(start + 1) * 4096} in the kernel and at byte {start * 4096} in the partition table"
    )


# What each declared volume group finds on its device


def test_a_gpt_name_on_two_partitions_is_refused():
    sc = vms_built()
    sc["drives"][B]["content"] = None
    sc["drives"][B]["partitions"] = [{"n": 1, "start": 2048, "size": 2048, "name": "vms"}]
    assert errors(sc, with_vgs(declared(), vms={"on": A, "size_gib": 100, "encrypted": True})) == [
        f"the GPT name vms is on {A} partition 4 and {B} partition 1: rename or remove one by hand"
    ]


def test_a_gpt_name_on_two_partitions_of_one_system_drive_is_refused():
    sc = mirrored()
    for did, n, start in ((H1, 5, VMS_PART_START), (H1, 6, VMS_PART_START + 4096), (H2, 5, VMS_PART_START)):
        sc["drives"][did]["partitions"].append({"n": n, "start": start, "size": 2048, "type": T_RAID, "name": "vms"})
    assert errors(sc, mirror_declared()) == [
        f"the GPT name vms is on {H1} partition 5 and {H1} partition 6 and {H2} partition 5: rename or remove one by hand"
    ]


@pytest.mark.parametrize(
    "layer, expected",
    [
        ("luks", ["format_luks vms", "open_luks vms", "create_vg vms"]),
        ("pv", ["create_vg vms"]),
    ],
    ids=["after create_partition", "after format_luks"],
)
def test_a_run_interrupted_carries_on_from_the_layer_that_is_missing(layer, expected):
    sc = built()
    part = sc["drives"][A]["partitions"][3]
    if layer == "luks":
        part["content"] = None
    else:
        part["content"]["luks"]["content"] = None
    result = plan(sc)
    assert steps(result) == expected
    assert result["actions"][0]["at"] == (VMS_AT if layer == "pv" else part_at(A, 4, 85987328))


@pytest.mark.parametrize(
    "drive, holds",
    [
        ({"content": {"fs": "ext4"}}, ["ext4"]),
        (
            {
                "partitions": [
                    {"n": 1, "start": 2048, "size": 2048, "name": "old", "content": {"fs": "ext4"}},
                    {"n": 2, "start": 4096, "size": 2048},
                ]
            },
            ["a gpt partition table", "partition 1 (old): ext4", "partition 2"],
        ),
        (
            {"partitions": [{"n": 1, "start": 2048, "size": 2048}], "table": "dos"},
            ["a dos partition table", "partition 1"],
        ),
    ],
    ids=["a filesystem", "a table and partitions", "a dos table"],
)
def test_a_drive_that_holds_something_its_whole_volume_group_needs_is_wiped_first_naming_what_it_holds(drive, holds):
    sc = host()
    sc["drives"][B].update(drive)
    result = plan(sc)
    assert [s for s in steps(result) if "vms" not in s] == [
        f"wipe_drive {B}",
        "format_luks data",
        "open_luks data",
        "create_vg data",
    ]
    assert result["actions"][0]["holds"] == holds
    assert result["actions"][0]["at"] == {"drive": B}


def test_a_drive_that_nothing_declares_is_wiped_naming_what_it_holds():
    sc = host()
    sc["drives"][B]["content"] = {"fs": "ext4"}
    result = plan(sc, with_vgs(declared()))
    assert steps(result) == [f"wipe_drive {B}"]
    assert result["actions"][0]["holds"] == ["ext4"]


def test_a_blank_drive_that_nothing_declares_is_left_alone():
    assert actions(decl=with_vgs(declared())) == []


def test_slices_on_a_blank_drive_other_than_the_system_drive_get_a_new_partition_table():
    decl = with_vgs(
        declared(),
        data={"on": B, "size_gib": 100, "encrypted": True},
        more={"on": B, "size_gib": 50, "encrypted": True},
    )
    result = plan(decl=decl)
    parts = [
        (a["vg"], a["number"], a["start"], a["new_table"])
        for a in result["actions"]
        if a["action"] == "create_partition"
    ]
    assert parts == [("data", 1, 2048, True), ("more", 2, 2048 + 100 * GIB // 512, False)]


@pytest.mark.parametrize(
    "drive, first",
    [
        ({"content": {"fs": "ext4"}}, [f"wipe_drive {B}"]),
        (
            {"partitions": [{"n": 1, "start": 2048, "size": 2048, "content": {"fs": "ext4"}}]},
            [f"delete_partition {B}:1"],
        ),
        ({"partitions": [{"n": 1, "start": 2048, "size": 2048}], "table": "dos"}, [f"wipe_drive {B}"]),
    ],
    ids=[
        "a filesystem on the drive: wiped, new table",
        "a gpt table: its stray partition deleted",
        "a dos table: wiped, new table",
    ],
)
def test_a_drive_for_slices_keeps_its_gpt_table_and_loses_anything_else(drive, first):
    sc = host()
    sc["drives"][B].update(drive)
    result = plan(sc, with_vgs(declared(), data={"on": B, "size_gib": 100, "encrypted": True}))
    assert steps(result) == first + ["create_partition data", "format_luks data", "open_luks data", "create_vg data"]
    assert result["actions"][1]["new_table"] == (first[0].startswith("wipe"))


def test_in_check_mode_a_closed_luks_volume_on_a_declared_device_is_a_note_and_nothing_is_planned_above_it():
    sc = built()
    sc["drives"][B]["content"]["luks"]["open"] = False
    result = plan(sc, declared(check_mode=True))
    assert (result["errors"], result["actions"]) == ([], [])
    assert result["notes"] == [
        f"data: the LUKS volume on {DEV_B} is closed; would open it; its contents are unknown until then"
    ]


def test_outside_check_mode_a_luks_volume_still_closed_after_prepare_is_refused():
    sc = built()
    sc["drives"][B]["content"]["luks"]["open"] = False
    assert errors(sc) == [
        f"data: the LUKS volume on {DEV_B} is still closed after prepare: open it by hand, or take data out of the host file"
    ]


@pytest.mark.parametrize(
    "label, data, expected",
    [
        ("data", {"on": B}, [f"erase_luks {DEV_B}", "create_vg data"]),
        (
            "old",
            {"on": B, "encrypted": True},
            [f"erase_luks {DEV_B}", "format_luks data", "open_luks data", "create_vg data"],
        ),
    ],
    ids=["the volume group unencrypted", "another label"],
)
def test_a_closed_luks_volume_the_run_doesnt_keep_is_erased_without_being_opened(label, data, expected):
    sc = built()
    sc["drives"][B]["content"]["luks"].update(open=False, label=label)
    result = plan(sc, declared(VMS_DECL, ("data", data)))
    assert result["notes"] == [
        f"data: the LUKS volume on {DEV_B} is closed and not kept; it is erased without being opened"
    ]
    assert steps(result) == expected


def open_twice(obs):
    """Opens the LUKS volume on B a second time, as a mapping named twice."""
    tree = json.loads(obs["commands"]["lsblk"]["stdout"])
    b = next(d for d in tree["blockdevices"] if d["name"] == DEV_B)
    b["children"].append(dict(b["children"][0], name="/dev/mapper/twice", children=[]))
    obs["commands"]["lsblk"]["stdout"] = json.dumps(tree)
    obs["commands"]["crypt-status:twice"] = obs["commands"][f"crypt-status:luks-{DATA_LUKS}"]
    obs["commands"]["wipefs:twice"] = {"rc": 0, "stdout": wipefs()}
    return obs


def test_a_luks_volume_open_twice_is_refused():
    obs = open_twice(render(built()))
    assert f"data: the LUKS volume on {DEV_B} is open twice ({DATA_MAPPER}, /dev/mapper/twice)" in errors(
        observation=obs
    )


def test_a_declared_physical_volume_only_the_unrestricted_view_shows_is_added_to_the_devices_file_first():
    sc = built()
    sc["drives"][B]["content"]["luks"]["content"]["pv"]["in_devices_file"] = False
    result = plan(sc)
    assert result["actions"] == [
        {
            "action": "add_to_devices_file",
            "target": DATA_MAPPER,
            "at": dict(DATA_AT, holds={"type": "LVM2_member", "uuid": lvm_uid(f"{B}:luks", "pv"), "unlisted": True}),
            "devs": [DATA_MAPPER],
        }
    ]


def test_a_renamed_volume_group_is_removed_under_its_old_name_and_created_under_the_new_one():
    result = plan(
        built(),
        declared(("vms", {"on": A, "size_gib": 100, "encrypted": True}), ("store", {"on": B, "encrypted": True})),
    )
    assert steps(result) == [
        "retire_pool data",
        "remove_vg data",
        f"close_luks luks-{DATA_LUKS}",
        f"erase_luks {DEV_B}",
        "format_luks store",
        "open_luks store",
        "create_vg store",
    ]
    by = {a["action"]: a for a in result["actions"]}
    assert by["retire_pool"]["undefine"] is True
    assert by["remove_vg"]["vg_uuid"] == lvm_uid("data", "vg")
    assert by["remove_vg"]["pvs"] == [holding(DATA_AT, "LVM2_member", lvm_uid(f"{B}:luks", "pv"))]
    assert by["erase_luks"] == {
        "action": "erase_luks",
        "target": DEV_B,
        "at": holding({"drive": B}, "crypto_LUKS", DATA_LUKS),
        "uuid": DATA_LUKS,
        "keyfile": "data",
        "devs": [DEV_B],
    }
    assert by["format_luks"]["at"] == {"drive": B}


def test_a_declared_volume_group_spread_over_another_drive_is_made_again_on_its_own_device_saying_so():
    sc = built()
    sc["drives"][C] = {"dev": DEV_C, "size": 512 * GIB, "content": {"pv": {"vg": "data", "lvs": []}}}
    decl = declared()
    decl["hardware_drives"].append(C)
    result = plan(sc, decl)
    assert steps(result) == ["retire_pool data", "remove_vg data", f"wipe_drive {C}", "create_vg data"]
    assert result["notes"] == [
        f"data: the volume group also spans {DEV_C}, beyond {B}: it is removed with its volumes and made again on {B}"
    ]


def test_a_volume_group_inside_a_kept_luks_volume_under_another_name_is_made_anew_inside_it():
    sc = built()
    sc["drives"][B]["content"]["luks"]["content"]["pv"]["vg"] = "old"
    sc["drives"][B]["content"]["luks"]["content"]["pv"]["lvs"] = [{"name": "disk", "extents": 10}]
    result = plan(sc)
    assert steps(result) == ["retire_pool old", "remove_vg old", "create_vg data"]
    assert result["actions"][-1]["at"] == DATA_AT
    removal = result["actions"][1]
    assert (removal["luks"], removal["overwrite"]) == ([], removal["pvs"]), (
        "the keys stay, so the volumes stay readable"
    )


def test_a_volume_group_moved_to_another_device_is_removed_where_it_was_and_created_where_it_goes():
    sc = built()
    sc["drives"][C] = {"dev": DEV_C, "size": 512 * GIB}
    decl = declared(("vms", {"on": A, "size_gib": 100, "encrypted": True}), ("data", {"on": C, "encrypted": True}))
    decl["hardware_drives"].append(C)
    assert actions(sc, decl) == [
        "retire_pool data",
        "remove_vg data",
        f"close_luks luks-{DATA_LUKS}",
        f"erase_luks {DEV_B}",
        f"wipe_drive {B}",
        "format_luks data",
        "open_luks data",
        "create_vg data",
    ]


@pytest.mark.parametrize(
    "sc, decl, expected",
    [
        (
            built,
            lambda: declared(("vms", {"on": A, "size_gib": 100, "encrypted": True}), ("data", {"on": B})),
            [
                "retire_pool data",
                "remove_vg data",
                f"close_luks luks-{DATA_LUKS}",
                f"erase_luks {DEV_B}",
                "create_vg data",
            ],
        ),
        (
            plain_built,
            declared,
            [
                "retire_pool data",
                "retire_pool vms",
                "remove_vg data",
                "remove_vg vms",
                f"delete_partition {A}:4",
                "create_partition vms",
                "format_luks data",
                "format_luks vms",
                "open_luks data",
                "open_luks vms",
                "create_vg data",
                "create_vg vms",
            ],
        ),
    ],
    ids=["to plain, whole drive", "to encrypted, whole drive and slice"],
)
def test_flipping_encryption_removes_from_the_luks_layer_up_and_on_a_slice_the_partition_too(sc, decl, expected):
    result = plan(sc(), decl())
    assert steps(result) == expected
    assert {a["undefine"] for a in result["actions"] if a["action"] == "retire_pool"} == {False}


def test_a_physical_volume_in_no_volume_group_is_what_a_new_one_replaces():
    sc = host()
    sc["drives"][B]["content"] = {"pv": {}}
    result = plan(sc, with_vgs(declared(), data={"on": B}))
    assert result["actions"] == [
        {
            "action": "create_vg",
            "target": "data",
            "vg": "data",
            "at": {"drive": B},
            "encrypted": False,
            "replaces": ["a physical volume in no volume group"],
            "devs": [DEV_B],
        }
    ]


def test_a_filesystem_on_a_kept_slice_partition_is_what_its_luks_volume_replaces():
    sc = vms_built(content={"fs": "ext4"})
    result = plan(sc)
    fmt = next(a for a in result["actions"] if a["action"] == "format_luks" and a["target"] == "vms")
    assert fmt["replaces"] == ["ext4"]
    assert fmt["devs"] == [A4]


# Data arrays

HDD_MD = "/dev/md127"
HDD_MAPPER = f"/dev/mapper/luks-{HDD_LUKS}"


def test_an_array_whose_members_disagree_is_refused_naming_each_superblock():
    sc = hdd_host()
    sc["drives"][C]["content"] = {"md": "hdd"}
    sc["arrays"] = {"hdd": {}}
    assert errors(sc, hdd_declared()) == [
        f"hdd: the members of the array hdd disagree: {DEV_C} {md_uid('hdd', 'md')}, {DEV_D} no superblock. "
        "Check them by hand (mdadm --examine)"
    ]


def test_an_array_found_on_other_drives_than_declared_is_refused():
    sc = hdd_built()
    sc["drives"]["ata-E"] = {"dev": "/dev/sde", "size": 1024 * GIB, "content": {"md": "hdd"}}
    decl = hdd_declared()
    decl["hardware_drives"].append("ata-E")
    assert errors(sc, decl) == [
        f"hdd: the array hdd is on {DEV_C}, {DEV_D}, /dev/sde, and the host file says {DEV_C}, {DEV_D}: changing an "
        "array's drives is done by hand"
    ]


def test_in_check_mode_an_array_not_assembled_is_a_note_and_nothing_is_planned_on_it():
    sc = hdd_built()
    del sc["arrays"]["hdd"]["dev"]
    result = plan(sc, dict(hdd_declared(), check_mode=True))
    assert (result["errors"], result["actions"]) == ([], [])
    assert result["notes"] == [
        "hdd: the array hdd is on its drives but not assembled; would assemble it; its contents are unknown until then"
    ]


def test_outside_check_mode_an_array_still_not_assembled_after_prepare_is_refused():
    sc = hdd_built()
    del sc["arrays"]["hdd"]["dev"]
    assert errors(sc, hdd_declared()) == [
        "hdd: the array hdd is on its drives but still not assembled after prepare: assemble it by hand "
        "(mdadm --assemble --scan)"
    ]


def test_a_degraded_array_holds_what_is_on_it_and_the_rest_of_the_host_is_still_planned():
    sc = hdd_built()
    sc["arrays"]["hdd"].update(degraded=1)
    result = plan(sc, hdd_declared(vms={"on": A, "size_gib": 100, "encrypted": True}))
    assert result["errors"] == []
    assert result["notes"] == [
        f"hdd: the array hdd ({HDD_MD}) is degraded, recovering or misses a member (has {DEV_C}, {DEV_D}): nothing on "
        "it changes this run; replace the drive by hand or let the recovery finish, then run again"
    ]
    assert steps(result) == ["create_partition vms", "format_luks vms", "open_luks vms", "create_vg vms"]


def test_a_degraded_data_array_on_a_mirrored_host_doesnt_hold_the_system_array():
    sc = mirrored()
    sc["drives"]["ata-E"] = {"dev": "/dev/sde", "size": 1024 * GIB, "content": {"md": "hdd"}}
    sc["drives"]["ata-F"] = {"dev": "/dev/sdf", "size": 1024 * GIB, "content": {"md": "hdd"}}
    hdd = data_luks(label="hdd", uuid=HDD_LUKS, content={"pv": {"vg": "hdd", "lvs": []}})
    sc["arrays"]["hdd"] = {"dev": "/dev/md100", "degraded": 1, "content": hdd}
    decl = mirror_declared(
        ("vms", {"on": "system", "size_gib": 20, "encrypted": True}), ("hdd", {"on": "hdd", "encrypted": True})
    )
    decl["storage"]["arrays"]["hdd"] = {"raid": 1, "drives": ["ata-E", "ata-F"]}
    decl["hardware_drives"] += ["ata-E", "ata-F"]
    result = plan(sc, decl)
    assert result["errors"] == []
    assert result["notes"] == [
        "hdd: the array hdd (/dev/md100) is degraded, recovering or misses a member (has /dev/sde, /dev/sdf): "
        "nothing on it changes this run; replace the drive by hand or let the recovery finish, then run again"
    ]
    assert steps(result)[-1] == "create_vg vms"


def test_a_degraded_data_array_whose_removed_member_keeps_its_superblock_is_refused():
    sc = hdd_built()
    sc["arrays"]["hdd"].update(degraded=1, removed=[DEV_D])
    assert errors(sc, hdd_declared()) == [
        f"mdadm --detail of {HDD_MD} names {DEV_C}, and mdadm --examine --scan names {DEV_C}, {DEV_D}"
    ]


def test_an_array_assembled_under_another_name_is_found_by_its_superblock_and_kept():
    sc = hdd_built()
    sc["arrays"]["hdd"].update(dev="/dev/md126", name="rescue:hdd")
    assert actions(sc, hdd_declared()) == []


def test_an_array_member_that_holds_something_else_is_wiped_and_another_array_on_it_stopped_first():
    sc = hdd_host()
    sc["drives"][C]["content"] = {"md": "old"}
    sc["drives"][D]["content"] = {"fs": "ext4"}
    sc["arrays"] = {"old": {"dev": "/dev/md5", "content": {"fs": "xfs"}}}
    result = plan(sc, hdd_declared())
    assert steps(result) == [
        "stop_array /dev/md5",
        f"wipe_drive {C}",
        f"wipe_drive {D}",
        "create_array hdd",
        "format_luks hdd",
        "open_luks hdd",
        "create_vg hdd",
    ]
    assert result["actions"][0] == {
        "action": "stop_array",
        "target": "/dev/md5",
        "uuid": md_uid("old", "md"),
        "at": {
            "array": md_uid("old", "md"),
            "members": [holding({"drive": C}, "linux_raid_member", member_uid(md_uid("old", "md")))],
        },
        "members": [holding({"drive": C}, "linux_raid_member", member_uid(md_uid("old", "md")))],
        "warnings": {DEV_C: STILL_READABLE.replace("hdd", "old").replace(D, C)},
        "devs": ["/dev/md5", DEV_C],
    }
    assert [line.split()[:2] for line in storage_erases(result["actions"])][0] == ["stop_array", "/dev/md5"]


def test_an_array_member_of_the_declared_array_is_never_wiped():
    sc = hdd_built()
    assert actions(sc, hdd_declared()) == []


def test_a_member_of_a_kept_array_that_also_carries_a_partition_table_is_refused_never_wiped():
    sc = hdd_built()
    sc["drives"][C]["table"] = "gpt"
    assert errors(sc, hdd_declared()) == [
        f"{name} is kept, and a removal would reach it; nothing was planned"
        for name in sorted([DEV_C, HDD_MD, HDD_MAPPER])
    ]


def test_an_undeclared_array_is_stopped_after_its_volume_group_and_luks_volume_and_its_drives_wiped():
    result = plan(hdd_built(), declared(hardware_drives=[A, B, C, D]))
    assert [s for s in steps(result) if not s.endswith(("vms", "data"))] == [
        "retire_pool hdd",
        "remove_vg hdd",
        f"close_luks luks-{HDD_LUKS}",
        f"erase_luks {HDD_MD}",
        f"stop_array {HDD_MD}",
        f"wipe_drive {C}",
        f"wipe_drive {D}",
    ]
    assert next(a for a in result["actions"] if a["action"] == "erase_luks")["at"]["holds"]["uuid"] == HDD_LUKS


NO_HDD = {"decl": declared(hardware_drives=[A, B, C, D])}
WIPE_IT = (
    "A new volume on that space can hold it too. Before the drive leaves the host, and only once nothing on the host uses any of it, "
    "wipe it whole or destroy it: docs/troubleshooting/host-storage.md"
)
STILL_READABLE = (
    f"the array hdd doesn't write to {D}: any copy of the array's data there isn't erased, and can still be read, with the old key "
    f"or passphrase if it was encrypted. {WIPE_IT}"
)


def hdd_lines(result):
    """The lines of the plan's erases that are about the hdd array and what is on it."""
    return [x for x in storage_erases(result["actions"]) if "hdd" in x or HDD_MD in x or C in x or D in x]


def test_removing_an_encrypted_mirror_with_a_failed_member_says_which_drive_still_opens():
    sc = hdd_built()
    sc["arrays"]["hdd"].update(degraded=1, failed=[DEV_D])
    result = plan(sc, **NO_HDD)
    assert (result["errors"], result["notes"]) == ([], [STILL_READABLE])
    assert hdd_lines(result) == [
        "retire_pool hdd",
        "remove_vg hdd",
        f"erase_luks {HDD_MD} (but not on {D})",
        f"stop_array {HDD_MD}",
        f"wipe_drive {C} (holds linux_raid_member)",
        f"wipe_drive {D} (holds linux_raid_member, and keeps any copy of the array's data)",
    ]


def test_removing_an_unencrypted_mirror_with_a_failed_member_says_which_drive_it_does_not_overwrite():
    sc = hdd_plain()
    sc["arrays"]["hdd"].update(degraded=1, failed=[DEV_D])
    sc["arrays"]["hdd"]["content"]["pv"]["lvs"] = [{"name": "disk", "extents": 256}]
    result = plan(sc, **NO_HDD)
    assert (result["errors"], result["notes"]) == ([], [STILL_READABLE])
    assert hdd_lines(result)[1] == (
        "remove_vg hdd (first overwrites its volumes disk with zeros: 1.00 GiB, about a minute on a hard disk that "
        f"writes 150 MB/s, but not on {D})"
    )


def hdd_on_partitions():
    """host() with an undeclared encrypted hdd array over a partition of the system drive, which failed in it, and one of B."""
    sc = host()
    sc["drives"][A]["partitions"].append({"n": 4, "start": 85987328, "size": 2**21, "content": {"md": "hdd"}})
    sc["drives"][B]["partitions"] = [{"n": 1, "start": 2048, "size": 2**21, "content": {"md": "hdd"}}]
    sc["arrays"] = {"hdd": {"dev": HDD_MD, "degraded": 1, "failed": [DEV_A + "p4"]}}
    sc["arrays"]["hdd"]["content"] = data_luks(label="hdd", uuid=HDD_LUKS)
    return sc


def test_a_failed_member_on_the_system_drive_is_named_by_its_partition_and_the_drive_is_wiped_only_once_unused():
    result = plan(hdd_on_partitions(), declared(("data", {"on": B, "encrypted": True})))
    assert (result["errors"], result["notes"]) == ([], [STILL_READABLE.replace(D, f"partition 4 of {A}")])
    assert [x for x in storage_erases(result["actions"]) if A in x] == [
        f"erase_luks {HDD_MD} (but not on partition 4 of {A})",
        f"delete_partition {A}:4 (keeps any copy of the array's data)",
    ]


def test_a_failed_drive_that_gets_a_new_volume_group_in_the_same_plan_is_wiped_only_once_unused():
    sc = hdd_built()
    sc["arrays"]["hdd"].update(degraded=1, failed=[DEV_D])
    later = declared(("later", {"on": D, "encrypted": False}), hardware_drives=[A, B, C, D])
    result = plan(sc, later)
    assert (result["errors"], result["notes"]) == ([], [STILL_READABLE])
    assert [storage_describe(a) for a in result["actions"] if D in storage_describe(a)][1:] == [
        f"wipe_drive {D} (holds linux_raid_member, and keeps any copy of the array's data)",
        f"create_vg later (on {D})",
    ]


def test_a_drive_wiped_with_the_partition_that_failed_says_that_it_keeps_its_data():
    sc = hdd_on_partitions()
    sc["arrays"]["hdd"]["failed"] = [DEV_B + "p1"]
    result = plan(sc, declared(("vms", {"on": A, "size_gib": 100, "encrypted": True})))
    assert [x for x in storage_erases(result["actions"]) if x.startswith("wipe_drive")] == [
        f"wipe_drive {B} (holds a gpt partition table, partition 1: linux_raid_member, and keeps any copy of the array's data)"
    ]


def test_a_spare_of_a_whole_mirror_is_warned_of_without_saying_that_it_holds_a_copy():
    sc = hdd_built()
    sc["drives"][B]["content"] = {"md": "hdd"}
    sc["arrays"]["hdd"].update(spare=[DEV_B])
    result = plan(sc, **NO_HDD)
    assert (result["errors"], result["notes"]) == ([], [STILL_READABLE.replace(D, B)])
    assert [x for x in storage_erases(result["actions"]) if B in x] == [
        f"erase_luks {HDD_MD} (but not on {B})",
        f"wipe_drive {B} (holds linux_raid_member, and keeps any copy of the array's data)",
    ]


@pytest.mark.parametrize("degraded", [0, 1], ids=["whole", "being rebuilt"])
def test_removing_a_mirror_that_writes_to_both_drives_warns_of_nothing(degraded):
    sc = hdd_built()
    sc["arrays"]["hdd"].update(degraded=degraded)
    result = plan(sc, **NO_HDD)
    assert (result["errors"], result["notes"]) == ([], [])
    assert hdd_lines(result)[2:] == [
        f"erase_luks {HDD_MD}",
        f"stop_array {HDD_MD}",
        f"wipe_drive {C} (holds linux_raid_member)",
        f"wipe_drive {D} (holds linux_raid_member)",
    ]


def test_a_mirror_whose_group_a_stopped_run_already_erased_still_says_which_drive_keeps_its_data():
    sc = hdd_built()
    sc["arrays"]["hdd"].update(degraded=1, failed=[DEV_D], content={})
    result = plan(sc, **NO_HDD)
    assert (result["errors"], result["notes"]) == ([], [STILL_READABLE])


# The line of a mirror in /proc/mdstat on AlmaLinux 10, recorded with its second member in each state.
MDSTAT = {
    "whole": "md127 : active raid1 nvme2n1[1] nvme1n1[0]",
    "failed": "md127 : active raid1 nvme2n1[1](F) nvme1n1[0]",
    "removed": "md127 : active raid1 nvme1n1[0]",
    "being rebuilt": "md127 : active raid1 nvme2n1[2] nvme1n1[0]",
    "spare": "md127 : active raid1 nvme2n1[3](S) nvme3n1[2] nvme1n1[0]",
}


@pytest.mark.parametrize(
    "state, left",
    [("whole", []), ("being rebuilt", []), ("failed", ["second"]), ("spare", ["second"]), ("removed", ["second"])],
)
def test_a_run_warns_of_the_members_the_array_did_not_write_to_when_it_was_stopped(state, left):
    mdstat = (
        f"Personalities : [raid1]\nmd1 : active raid1 nvme2n1[0]\n{MDSTAT[state]}\n      3142656 blocks super 1.2\n"
    )
    warnings = {"/dev/nvme1n1": "first", "/dev/nvme2n1": "second"}
    assert storage_unwritten(mdstat, "/dev/md127", warnings) == left


@pytest.mark.parametrize("mdstat", ["", "Personalities : [raid1]\nunused devices: <none>\n"], ids=["empty", "no array"])
def test_an_array_that_mdstat_does_not_list_is_refused_and_not_taken_for_whole(mdstat):
    with pytest.raises(ValueError, match="doesn't say which members /dev/md127 writes to"):
        storage_unwritten(mdstat, "/dev/md127", {"/dev/nvme1n1": "first"})
    obs = render(hdd_built())
    obs["commands"]["mdstat"] = {"rc": 0, "stdout": mdstat}
    assert errors(observation=obs, decl=hdd_declared()) == [
        f"can't read in /proc/mdstat which members {HDD_MD} writes to"
    ]


def test_an_array_not_assembled_and_not_declared_is_stopped_by_its_name():
    sc = hdd_built()
    del sc["arrays"]["hdd"]["dev"]
    result = plan(sc, with_vgs(declared(hardware_drives=[A, B, C, D])))
    assert steps(result) == ["stop_array host:hdd", f"wipe_drive {C}", f"wipe_drive {D}"]
    assert result["actions"][0]["at"] is None


def test_an_undeclared_array_over_two_partitions_of_one_drive_is_stopped_and_the_drive_wiped():
    sc = host()
    sc["drives"][B]["partitions"] = [
        {"n": 1, "start": 2048, "size": 2097152, "type": T_RAID, "content": {"md": "x"}},
        {"n": 2, "start": 2099200, "size": 2097152, "type": T_RAID, "content": {"md": "x"}},
    ]
    sc["arrays"] = {"x": {"dev": "/dev/md9", "content": {"fs": "ext4"}}}
    result = plan(sc, with_vgs(declared()))
    assert steps(result) == ["stop_array /dev/md9", f"wipe_drive {B}"]
    assert result["actions"][1]["devs"] == [DEV_B, pnode(DEV_B, 1), pnode(DEV_B, 2)]
    assert result["actions"][1]["partitions"] == [part_at(B, 2, 2099200), part_at(B, 1, 2048)]


def test_an_array_with_a_member_outside_hardware_drives_is_refused():
    sc = hdd_built()
    assert errors(sc, with_vgs(declared(hardware_drives=[A, B, C]))) == [
        f"the md array host:hdd has members outside hardware.drives ({DEV_D}): remove it by hand"
    ]


def test_an_encryption_flip_on_a_kept_array_recreates_what_is_above_it_and_keeps_the_array():
    decl = hdd_declared()
    decl["storage"]["volume_groups"]["hdd"] = {"on": "hdd"}
    result = plan(hdd_built(), decl)
    assert [s for s in steps(result) if not s.endswith(("vms", "data"))] == [
        "retire_pool hdd",
        "remove_vg hdd",
        f"close_luks luks-{HDD_LUKS}",
        f"erase_luks {HDD_MD}",
        "create_vg hdd",
    ]
    assert next(a for a in result["actions"] if a["action"] == "create_vg" and a["target"] == "hdd")["at"] == HDD_AT


def test_a_renamed_volume_group_on_a_kept_array_recreates_it_on_the_array():
    decl = hdd_declared()
    sc = hdd_built()
    sc["arrays"]["hdd"]["content"]["luks"]["label"] = "old"
    sc["arrays"]["hdd"]["content"]["luks"]["content"]["pv"]["vg"] = "old"
    result = plan(sc, decl)
    assert [s for s in steps(result) if not s.endswith(("vms", "data"))] == [
        "retire_pool old",
        "remove_vg old",
        f"close_luks luks-{HDD_LUKS}",
        f"erase_luks {HDD_MD}",
        "format_luks hdd",
        "open_luks hdd",
        "create_vg hdd",
    ]


# Removing what nothing declares

VMS_DECL = ("vms", {"on": A, "size_gib": 100, "encrypted": True})


def data_with(lvs, **pv):
    """built() with these logical volumes in data."""
    sc = built()
    sc["drives"][B]["content"]["luks"]["content"]["pv"].update(lvs=lvs, **pv)
    return sc


def test_an_undeclared_volume_group_on_the_system_drive_goes_from_the_pool_down_to_its_partition():
    result = plan(built(), declared(("data", {"on": B, "encrypted": True})))
    assert steps(result) == [
        "retire_pool vms",
        "remove_vg vms",
        f"close_luks luks-{VMS_LUKS}",
        f"erase_luks {A4}",
        f"delete_partition {A}:4",
    ]
    assert result["actions"][0] == {"action": "retire_pool", "target": "vms", "vg": "vms", "undefine": True, "devs": []}
    assert result["actions"][2] == {
        "action": "close_luks",
        "target": f"luks-{VMS_LUKS}",
        "at": VMS_AT,
        "devs": [f"/dev/mapper/luks-{VMS_LUKS}"],
    }
    assert result["actions"][4] == {
        "action": "delete_partition",
        "target": f"{A}:4",
        "drive": A,
        "number": 4,
        "at": part_at(A, 4, 85987328),
        "keeps_data": False,
        "devs": [A4],
    }


def test_the_plan_says_which_volumes_of_an_unencrypted_group_it_overwrites_and_how_long_that_takes():
    sc = plain_built()
    sc["drives"][B]["content"]["pv"]["lvs"] = [
        {"name": "c-w-1-system", "extents": 25600},
        {"name": "c-cp-1-system", "extents": 51200, "segments": [[25600, 25600], [60000, 25600]]},
        {"name": "[lvol0_pmspare]", "extents": 256, "segments": [[90000, 256]]},
    ]
    result = plan(sc, declared(("vms", {"on": A, "size_gib": 100})))
    removal = next(a for a in result["actions"] if a["action"] == "remove_vg")
    assert (removal["luks"], removal["overwrite"]) == ([], removal["pvs"])
    assert storage_erases(result["actions"])[1] == (
        "remove_vg data (first overwrites its volumes c-cp-1-system, c-w-1-system with zeros: 301.00 GiB, "
        "about 36 minutes on a hard disk that writes 150 MB/s)"
    )


def test_a_removed_group_on_two_drives_is_made_unreadable_on_both():
    sc = plain_built()
    sc["drives"][B]["content"]["pv"]["lvs"] = [{"name": "one", "extents": 128000}]
    sc["drives"][C] = {
        "dev": DEV_C,
        "size": 2048 * GIB,
        "content": {"pv": {"vg": "data", "lvs": [{"name": "two", "extents": 384000}]}},
    }
    decl = declared(("vms", {"on": A, "size_gib": 100}))
    decl["hardware_drives"].append(C)
    result = plan(sc, decl)
    removal = next(a for a in result["actions"] if a["action"] == "remove_vg")
    assert [pv["drive"] for pv in removal["pvs"]] == [B, C]
    assert (removal["luks"], removal["overwrite"]) == ([], removal["pvs"])
    assert storage_erases(result["actions"])[1] == (
        "remove_vg data (first overwrites its volumes one, two with zeros: 2000.00 GiB, "
        "about 4 hours on a hard disk that writes 150 MB/s)"
    )


def test_a_group_with_only_a_hidden_volume_left_names_it():
    sc = plain_built()
    sc["drives"][B]["content"]["pv"]["lvs"] = [{"name": "[lvol0_pmspare]", "extents": 1}]
    line = storage_erases(plan(sc, declared(("vms", {"on": A, "size_gib": 100})))["actions"])[1]
    assert line.startswith(
        "remove_vg data (first overwrites its volumes [lvol0_pmspare] with zeros: 0.00 GiB, about a minute on"
    )


def test_an_encrypted_group_loses_its_keys_and_has_nothing_overwritten():
    result = plan(data_with([{"name": "disk", "extents": 10}]), declared(VMS_DECL))
    removal = next(a for a in result["actions"] if a["action"] == "remove_vg")
    assert removal["luks"] == [
        {"target": DEV_B, "at": holding({"drive": B}, "crypto_LUKS", DATA_LUKS), "uuid": DATA_LUKS}
    ]
    assert removal["overwrite"] == []
    assert storage_erases(result["actions"])[1] == "remove_vg data"


def test_a_group_with_no_volume_left_announces_no_overwrite():
    result = plan(plain_built(), declared(("vms", {"on": A, "size_gib": 100})))
    assert storage_erases(result["actions"])[1] == "remove_vg data"


def test_every_range_a_volume_has_is_overwritten_and_free_ones_are_not():
    text = """  1048576,4194304,0,10,disk,
  1048576,4194304,10,5,,
  1048576,4194304,15,2,[pool_tdata],
"""
    assert storage_allocated(text) == [[1048576, 41943040], [63963136, 8388608]]
    assert storage_allocated("  1048576,4194304,0,255,,\n") == []


@pytest.mark.parametrize(
    "text", ["", "\n", "  1048576,4194304,0,10,disk\n", "  1048576,4194304,,10,disk,\n", "no such device"]
)
def test_an_answer_that_isnt_a_physical_volumes_ranges_is_never_read_as_no_volumes(text):
    for read in (storage_allocated, storage_moved, storage_overwriting):
        with pytest.raises(ValueError, match="pvs doesn't say which extents are in use"):
            read(text)


def test_a_removal_interrupted_after_its_volume_group_carries_on_with_the_luks_volume_and_the_partition():
    sc = built()
    sc["drives"][A]["partitions"][3]["content"]["luks"]["content"] = None
    assert steps(plan(sc, declared(("data", {"on": B, "encrypted": True})))) == [
        f"close_luks luks-{VMS_LUKS}",
        f"erase_luks {pnode(DEV_A, 4)}",
        f"delete_partition {A}:4",
    ]


def test_an_undeclared_physical_volume_missing_from_the_devices_file_is_added_before_its_volume_group_is_removed():
    sc = data_with([], in_devices_file=False)
    assert actions(sc, declared(VMS_DECL))[:3] == [
        f"add_to_devices_file {DATA_MAPPER}",
        "retire_pool data",
        "remove_vg data",
    ]


def test_an_undeclared_partition_is_deleted_unless_something_on_it_is_mounted():
    sc = vms_built(content={"fs": "ext4"}, type=LINUX, name="")
    assert actions(sc, declared(("data", {"on": B, "encrypted": True}))) == [f"delete_partition {A}:4"]
    sc["drives"][A]["partitions"][3]["content"]["mount"] = "/srv"
    assert errors(sc, declared(("data", {"on": B, "encrypted": True}))) == [
        f"{A4} is mounted at /srv and would be removed: unmount it, or declare what holds it"
    ]


@pytest.mark.parametrize(
    "domains, lv, busy",
    [
        ({"web": [{"dev": "/dev/data/disk"}]}, {}, "VMs web"),
        ({"web": [{"pool": "data", "volume": "disk"}], "db": [{"dev": "/dev/mapper/data-disk"}]}, {}, "VMs db, web"),
        ({}, {}, "no VM references it"),
        (None, {}, "libvirt isn't running, so VMs are unknown"),
    ],
    ids=["a running VM", "VMs by pool and by path", "nothing known", "no libvirt"],
)
def test_a_volume_group_with_an_open_logical_volume_is_never_removed_naming_what_uses_it(domains, lv, busy):
    sc = data_with([dict({"name": "disk", "extents": 10, "open": True, "fs": "ext4"}, **lv)])
    sc["domains"] = domains
    assert errors(sc, declared(VMS_DECL)) == [
        f"the volume group data would be removed, and these logical volumes are open: /dev/data/disk ({busy}). Stop "
        "what uses them first; removing VMs is OpenTofu's"
    ]


def test_a_volume_group_with_a_mounted_logical_volume_is_never_removed():
    sc = data_with([{"name": "disk", "extents": 10, "open": True, "fs": "ext4", "mount": "/srv"}])
    assert errors(sc, declared(VMS_DECL)) == [
        "the volume group data would be removed, and these logical volumes are open: /dev/data/disk (mounted at /srv). "
        "Stop what uses them first; removing VMs is OpenTofu's",
        "/dev/mapper/data-disk is mounted at /srv and would be removed: unmount it, or declare what holds it",
    ]


def test_a_volume_group_whose_logical_volumes_only_stopped_vms_reference_is_removed():
    sc = data_with([{"name": "disk", "extents": 10}])
    sc["domains"] = {"web": [{"pool": "data", "volume": "disk"}]}
    assert actions(sc, declared(VMS_DECL))[:2] == ["retire_pool data", "remove_vg data"]


def test_a_volume_group_with_an_interrupted_pvmove_is_never_removed():
    sc = data_with([{"name": "[pvmove0]", "extents": 10, "attr": "p-C-ao----"}])
    assert errors(sc, declared(VMS_DECL)) == [
        "the volume group data has an interrupted pvmove ([pvmove0]) and would be removed: finish it with `pvmove` first"
    ]


def test_a_volume_group_with_a_physical_volume_outside_hardware_drives_is_never_changed():
    sc = built()
    sc["unlisted"] = {"usb-Z": {"dev": "/dev/sdz", "size": 8 * GIB, "content": {"pv": {"vg": "data"}}}}
    assert errors(sc, declared(VMS_DECL)) == [
        "the volume group data has physical volumes outside hardware.drives (/dev/sdz): it is never changed; move or "
        "remove it by hand"
    ]


def test_a_volume_group_outside_hardware_drives_is_left_alone_unless_the_host_file_declares_its_name():
    sc = host()
    sc["unlisted"] = {"usb-Z": {"dev": "/dev/sdz", "size": 8 * GIB, "content": {"pv": {"vg": "data"}}}}
    assert actions(sc, declared(VMS_DECL)) == [
        "create_partition vms",
        "format_luks vms",
        "open_luks vms",
        "create_vg vms",
    ]
    assert "a volume group named data is on /dev/sdz, outside hardware.drives" in errors(sc)


USB_LUKS = "c0000000-0000-4000-8000-0000000000ee"


@pytest.mark.parametrize(
    "luks",
    [{"content": {"pv": {"vg": "usb", "lvs": []}}}, {"open": False}],
    ids=["open, with a volume group inside", "closed"],
)
def test_a_luks_volume_on_a_drive_outside_hardware_drives_is_never_closed_or_erased(luks):
    sc = built()
    usb = data_luks(uuid=USB_LUKS, label="usb", **luks)
    sc["unlisted"] = {"usb-Z": {"dev": "/dev/sdz", "size": 8 * GIB, "content": usb}}
    assert actions(sc) == []


@pytest.mark.parametrize(
    "action",
    [
        {"action": "erase_luks", "target": "usb", "device": "/dev/sdz"},
        {"action": "erase_luks", "target": "usb", "device": f"/dev/disk/by-uuid/{USB_LUKS}"},
        {"action": "close_luks", "target": "usb", "mapper": f"luks-{USB_LUKS}"},
        {"action": "wipe_drive", "target": "usb-Z", "drive": "usb-Z"},
        {"action": "remove_vg", "target": "usb", "pvs": [f"/dev/mapper/luks-{USB_LUKS}"]},
    ],
    ids=["by kernel name", "by uuid", "by mapper", "by drive id", "below it"],
)
def test_the_invariant_refuses_an_action_that_reaches_a_drive_outside_hardware_drives(action):
    sc = built()
    usb = data_luks(uuid=USB_LUKS, label="usb", content={"pv": {"vg": "usb", "lvs": []}})
    sc["unlisted"] = {"usb-Z": {"dev": "/dev/sdz", "size": 8 * GIB, "content": usb}}
    obs = render(sc)
    assert off_drives(obs, declared(), {"actions": [action]}) != []
    assert off_drives(obs, declared(), {"actions": [{"action": "wipe_drive", "target": B, "drive": B}]}) == []


@pytest.mark.parametrize(
    "source, kept",
    [
        (f"UUID={DATA_LUKS}", VMS_DECL),
        (f"UUID={DATA_LUKS.upper()}", VMS_DECL),
        (f"/dev/disk/by-uuid/{DATA_LUKS}", VMS_DECL),
        (f"/dev/disk/by-uuid/{DATA_LUKS.upper()}", VMS_DECL),
        (f"/dev/disk/by-id/{B}", VMS_DECL),
        (DEV_B, VMS_DECL),
        (f"/dev/disk/by-id/{A}-part4", ("data", {"on": B, "encrypted": True})),
        (f"PARTUUID={uid(A, 4, 'part').upper()}", ("data", {"on": B, "encrypted": True})),
        (f"/dev/disk/by-partuuid/{uid(A, 4, 'part')}", ("data", {"on": B, "encrypted": True})),
        (A4, ("data", {"on": B, "encrypted": True})),
    ],
    ids=[
        "UUID=",
        "UUID= in upper case",
        "by-uuid",
        "by-uuid in upper case",
        "the drive by id",
        "the drive's kernel name",
        "the partition by id",
        "PARTUUID=",
        "by-partuuid",
        "the partition's kernel name",
    ],
)
def test_a_luks_volume_a_crypttab_line_outside_the_roles_block_names_is_never_erased(source, kept):
    sc = built()
    sc["crypttab"] += f"old {source} none luks\n"
    device = DEV_B if kept is VMS_DECL else A4
    assert errors(sc, declared(kept)) == [
        f'/etc/crypttab line "old {source} none luks" outside the storage role\'s block opens {device}, which the run '
        "would erase. If nothing needs that volume, delete the line on the host and run again: "
        "sed -i '/^old[[:space:]]/d' /etc/crypttab"
    ]


def test_the_crypttab_refusals_command_deletes_only_that_volumes_line(tmp_path):
    sc = built()
    sc["crypttab"] += f"old.vol UUID={DATA_LUKS} none luks\n"
    command = errors(sc, declared(VMS_DECL))[0].split("run again: ", 1)[1]
    crypttab = tmp_path / "crypttab"
    others = ["oldXvol UUID=a none luks", "old.vol2 UUID=b none luks", "# BEGIN storage role", "# END storage role"]
    crypttab.write_text("\n".join([others[0], f"old.vol UUID={DATA_LUKS} none luks", *others[1:]]) + "\n")
    subprocess.run(command.replace("/etc/crypttab", shlex.quote(str(crypttab))), shell=True, check=True)
    assert crypttab.read_text().splitlines() == others


def test_crypttab_lines_inside_the_roles_block_comments_and_short_lines_never_stop_an_erase():
    sc = built()
    sc["crypttab"] += (
        f"# BEGIN storage role\nluks-{DATA_LUKS} UUID={DATA_LUKS} /etc/luks/data.key luks\n# END storage role\n"
    )
    sc["crypttab"] += f"# old UUID={DATA_LUKS}\nlonely\n"
    assert f"erase_luks {DEV_B}" in actions(sc, declared(VMS_DECL))


@pytest.mark.parametrize(
    "label, keyfile",
    [("data", "data"), ("../x", None), ("x*", None), (None, None), ("vms", None)],
    ids=["a plain name", "a path", "a glob", "no label", "a declared encrypted volume group's"],
)
def test_an_erased_luks_volume_names_its_keyfile_only_by_a_plain_label_no_declared_volume_group_uses(label, keyfile):
    sc = built()
    sc["drives"][B]["content"]["luks"]["label"] = label
    result = plan(sc, declared(VMS_DECL))
    assert next(a for a in result["actions"] if a["action"] == "erase_luks")["keyfile"] == keyfile


def test_a_luks_header_inside_a_logical_volume_is_never_erased():
    obs = render(data_with([{"name": "guest", "extents": 10, "fs": "crypto_LUKS"}]))
    guest = "f0000000-0000-4000-8000-0000000000f1"
    obs["commands"]["wipefs:data-guest"] = {"rc": 0, "stdout": wipefs(("crypto_LUKS", guest))}
    dump = obs["commands"]["luks-dump:nvme1n1"]["stdout"].replace(DATA_LUKS, guest).replace("data", "guest")
    obs["commands"]["luks-dump:data-guest"] = {"rc": 0, "stdout": dump}
    assert actions(observation=obs) == []


def test_a_drive_whose_open_luks_volume_a_vm_uses_directly_is_never_wiped():
    sc = built()
    sc["domains"] = {"web": [{"dev": DATA_MAPPER}]}
    assert errors(sc, declared(VMS_DECL)) == [
        f"{DATA_MAPPER} is used by the VM web and would be removed. Stop what uses it first; removing VMs is OpenTofu's"
    ]


def test_a_vm_disk_named_by_any_path_is_resolved_by_lsblk():
    sc = built()
    sc["domains"] = {"web": [{"dev": f"/dev/disk/by-id/{B}", "resolves_to": DEV_B}]}
    assert errors(sc, declared(VMS_DECL)) == [
        f"{DEV_B} is used by the VM web and would be removed. Stop what uses it first; removing VMs is OpenTofu's"
    ]


def test_a_drive_a_vm_uses_whose_luks_header_would_be_erased_is_refused():
    sc = built()
    sc["domains"] = {"web": [{"dev": DEV_B}]}
    assert errors(sc, declared(VMS_DECL, ("data", {"on": B}))) == [
        f"{DEV_B} is used by the VM web and would be removed. Stop what uses it first; removing VMs is OpenTofu's"
    ]


def root_pv_elsewhere(kind):
    """A host with a PV of the root's volume group on a drive of the host file that declares nothing on it."""
    if kind == "one system drive":
        sc = host()
        sc["drives"][B]["content"] = {"pv": {"vg": "system"}}
        return sc, declared(VMS_DECL), B, DEV_B
    sc = mirrored()
    sc["drives"]["ata-X"] = {"dev": "/dev/sdc", "size": 1024 * GIB, "content": {"pv": {"vg": "system"}}}
    return sc, no_vms(mirror_declared(hardware_drives=[H1, H2, "ata-X"])), "ata-X", "/dev/sdc"


SYSTEM_KINDS = ["one system drive", "mirrored system"]


@pytest.mark.parametrize("kind", SYSTEM_KINDS)
def test_a_physical_volume_of_the_roots_volume_group_on_another_drive_is_never_wiped(kind):
    sc, decl, _, dev = root_pv_elsewhere(kind)
    assert errors(sc, decl) == [
        f"{dev} is protected (the root, /boot or the root's volume group), and a removal would reach it; nothing was "
        "planned"
    ]


@pytest.mark.parametrize("encrypted", [True, False], ids=["encrypted", "unencrypted"])
@pytest.mark.parametrize("kind", SYSTEM_KINDS)
def test_a_physical_volume_of_the_roots_volume_group_is_never_given_to_a_volume_group(kind, encrypted):
    sc, decl, did, dev = root_pv_elsewhere(kind)
    decl["storage"]["volume_groups"]["data"] = {"on": did, "encrypted": encrypted}
    assert errors(sc, decl) == [
        f"data: {dev} is protected (the root, /boot or the root's volume group): it is never changed; move it off by hand"
    ]


def test_a_partition_named_for_a_volume_group_that_the_roots_volume_group_uses_is_never_taken():
    sc = host()
    part = vms_part()
    part["content"]["luks"]["content"] = {"pv": {"vg": "system"}}
    sc["drives"][A]["partitions"].append(part)
    assert errors(sc) == [
        f"vms: {VMS_MAPPER} is protected (the root, /boot or the root's volume group): it is never changed; move it off "
        "by hand"
    ]


def test_a_mounted_filesystem_on_a_kept_partition_is_never_overwritten():
    sc = vms_built(content={"fs": "ext4", "mount": "/srv"})
    assert errors(sc) == [f"vms: {A4} is mounted at /srv and would be overwritten: unmount it, or move it off by hand"]


# Placing slices on a drive

VMS_START = 85987328
LAST_A = 512 * GIB // 512 - 34
VMS_MAPPER = f"/dev/mapper/luks-{VMS_LUKS}"


def vms(size_gib=100, **spec):
    return ("vms", {"on": A, "size_gib": size_gib, "encrypted": True, **spec})


def test_an_unsized_volume_group_on_the_system_drive_takes_the_rest_after_the_sized_slices():
    decl = with_vgs(declared(), vms={"on": A, "encrypted": True}, small={"on": A, "size_gib": 10, "encrypted": True})
    result = plan(decl=decl)
    parts = [
        (a["vg"], a["number"], a["start"], a["end"]) for a in result["actions"] if a["action"] == "create_partition"
    ]
    assert parts == [
        ("small", 4, VMS_START, VMS_START + 10 * GIB // 512 - 1),
        ("vms", 5, VMS_START + 10 * GIB // 512, LAST_A),
    ]


def test_a_new_slice_goes_in_the_first_free_space_that_fits():
    sc = vms_built()
    far = LAST_A - 10 * GIB // 512 + 1
    sc["drives"][A]["partitions"].append(
        {
            "n": 5,
            "start": far,
            "size": 10 * GIB // 512,
            "type": T_LUKS,
            "name": "small",
            "content": {"luks": {"label": "small", "content": {"pv": {"vg": "small"}}}},
        }
    )
    decl = declared(
        vms(),
        ("small", {"on": A, "size_gib": 10, "encrypted": True}),
        ("more", {"on": A, "size_gib": 10, "encrypted": True}),
    )
    result = plan(sc, decl)
    new = VMS_START + 100 * GIB // 512
    assert [(a["number"], a["start"], a["end"]) for a in result["actions"] if a["action"] == "create_partition"] == [
        (6, new, new + 10 * GIB // 512 - 1)
    ]


def test_slices_that_dont_fit_the_drives_free_space_are_refused():
    free = (LAST_A - VMS_START + 1) * 512
    assert errors(decl=declared(vms(1000))) == [
        f"the slice vms (1000.00 GiB) doesn't fit on {A}: its largest free space is {free / GIB:.2f} GiB"
    ]


@pytest.mark.parametrize("spare, fits", [(33, True), (32, False)], ids=["fits", "one sector short"])
def test_a_slice_on_a_blank_drive_ends_before_the_backup_gpt(spare, fits):
    sc = host()
    sc["drives"][B] = {"dev": DEV_B, "size": (2048 + 100 * GIB // 512 + spare) * 512}
    result = plan(sc, declared(VMS_DECL, ("data", {"on": B, "size_gib": 100, "encrypted": True})))
    assert ("create_partition data" in steps(result)) == fits
    assert result["errors"] == (
        [] if fits else [f"the slice data (100.00 GiB) doesn't fit on {B}: its largest free space is 100.00 GiB"]
    )


def test_an_unsized_slice_with_less_than_a_gib_left_is_refused():
    sc = host()
    sc["drives"][A]["size"] = 41 * GIB + 512 * MIB
    assert errors(sc, declared(("vms", {"on": A, "encrypted": True}))) == [
        f"the slice vms, which takes the rest of {A}, has less than 1 GiB left"
    ]


def test_a_sized_slice_added_beside_an_unsized_one_shrinks_the_unsized_one_to_make_room():
    sc = vms_built(size=LAST_A - VMS_START + 1)
    decl = with_vgs(declared(), vms={"on": A, "encrypted": True}, small={"on": A, "size_gib": 10, "encrypted": True})
    result = plan(sc, decl)
    small = (LAST_A + 1 - 10 * GIB // 512) // 2048 * 2048
    assert [
        (a["action"], a.get("direction"), a.get("end"))
        for a in result["actions"]
        if a.get("vg") == "vms" and a["action"].startswith("resize")
    ] == [
        ("resize_pv", "shrink", None),
        ("resize_luks", "shrink", None),
        ("resize_partition", "shrink", small - 1),
    ]
    assert [(a["start"], a["end"]) for a in result["actions"] if a["action"] == "create_partition"] == [
        (small, small + 10 * GIB // 512 - 1)
    ]


def test_a_sized_slice_that_doesnt_fit_even_after_shrinking_the_unsized_one_is_refused():
    sc = vms_built(size=LAST_A - VMS_START + 1)
    decl = with_vgs(declared(), vms={"on": A, "encrypted": True}, big={"on": A, "size_gib": 470, "encrypted": True})
    assert errors(sc, decl) == [f"the slice big (470.00 GiB) doesn't fit on {A}: its largest free space is 0.00 GiB"]


def test_an_unsized_slice_within_a_mib_of_the_drives_end_is_left_as_it_is():
    sc = vms_built(size=LAST_A - VMS_START + 1 - 100)
    assert actions(sc, declared(("vms", {"on": A, "encrypted": True}), ("data", {"on": B, "encrypted": True}))) == []


def small_after_vms(**small):
    sc = built()
    part = {"n": 5, "start": VMS_START + 100 * GIB // 512, "size": 10 * GIB // 512, "type": T_LUKS, "name": "small"}
    part["content"] = {"luks": {"label": "small", "content": {"pv": {"vg": "small"}}}}
    part.update(small)
    sc["drives"][A]["partitions"].append(part)
    return sc


def test_growing_the_last_slice_beyond_the_drive_is_refused_with_the_space_there_is():
    room = (512 * GIB // 512 - 34 - VMS_START + 1) * 512 / GIB
    assert errors(built(), declared(vms(1024), DATA_DECL)) == [
        f"the slice vms can't grow to 1024.00 GiB on {A}: there is room for {room:.2f} GiB up to the end of the drive"
    ]


@pytest.mark.parametrize(
    "small, decl, name",
    [
        ({}, {"small": {"on": A, "size_gib": 10, "encrypted": True}}, " (small)"),
        ({"type": LINUX, "name": "", "content": {"pv": {"vg": "system"}}}, {}, ""),
        (
            {"start": VMS_START + 200 * GIB // 512 - 1},
            {"small": {"on": A, "size_gib": 10, "encrypted": True}},
            " (small)",
        ),
    ],
    ids=["a declared slice", "a protected partition", "one starting at the grown slice's last sector"],
)
def test_a_grow_is_refused_when_the_next_partition_is_in_the_way_naming_it(small, decl, name):
    d = declared(vms(200), ("data", {"on": B, "encrypted": True}), *decl.items())
    assert errors(small_after_vms(**small), d) == [
        f"the slice vms can't grow to 200.00 GiB on {A}: partition 5{name} is in the way"
    ]


# Resizing what is kept: shrinks top down, grows bottom up


def resizes(result):
    return [a for a in result["actions"] if a["action"].startswith(("resize_", "pvmove", "resume_"))]


def test_a_larger_size_gib_grows_the_partition_then_the_luks_volume_then_the_physical_volume():
    result = plan(built(), declared(vms(200), ("data", {"on": B, "encrypted": True})))
    assert result["errors"] == []
    assert result["actions"] == [
        {
            "action": "resize_partition",
            "target": "vms",
            "vg": "vms",
            "drive": A,
            "number": 4,
            "partuuid": uid(A, 4, "part"),
            "start": VMS_START,
            "end": VMS_START + 200 * GIB // 512 - 1,
            "sector": 512,
            "name": "vms",
            "typecode": "8309",
            "at": VMS_AT["on"],
            "luks": VMS_AT,
            "devs": [A4],
            "direction": "grow",
            "upper_bytes": 0,
        },
        {
            "action": "resize_luks",
            "target": "vms",
            "vg": "vms",
            "at": VMS_PV,
            "direction": "grow",
            "size": None,
            "devs": [VMS_MAPPER],
        },
        {
            "action": "resize_pv",
            "target": "vms",
            "vg": "vms",
            "at": VMS_PV,
            "direction": "grow",
            "size": None,
            "devs": [VMS_MAPPER],
        },
    ]


@pytest.mark.parametrize(
    "luks, pv, expected",
    [
        ({"size": 100 * GIB - 16 * MIB}, {}, ["resize_luks grow", "resize_pv grow"]),
        ({}, {"dev_size": 100 * GIB - 16 * MIB}, ["resize_pv grow"]),
    ],
    ids=["after the partition", "after the LUKS volume"],
)
def test_a_grow_interrupted_carries_on_from_the_layer_that_is_short(luks, pv, expected):
    sc = vms_built(size=200 * GIB // 512)
    sc["drives"][A]["partitions"][3]["content"]["luks"].update(luks)
    sc["drives"][A]["partitions"][3]["content"]["luks"]["content"]["pv"].update(pv)
    result = plan(sc, declared(vms(200), ("data", {"on": B, "encrypted": True})))
    assert [f"{a['action']} {a['direction']}" for a in result["actions"]] == expected


def vms_lvs(lvs, **pv):
    sc = built()
    sc["drives"][A]["partitions"][3]["content"]["luks"]["content"]["pv"].update(lvs=lvs, **pv)
    return sc


SHRUNK = declared(vms(50), ("data", {"on": B, "encrypted": True}))
L_T = 50 * GIB - 16 * MIB


def test_a_smaller_size_gib_moves_the_data_off_the_end_then_shrinks_the_physical_volume_luks_volume_and_partition():
    lvs = [
        {"name": "a", "extents": 1000, "segments": [[0, 1000]]},
        {"name": "c", "extents": 1000, "segments": [[12000, 1000]]},
        {"name": "b", "extents": 1000, "segments": [[20000, 1000]]},
    ]
    result = plan(vms_lvs(lvs), SHRUNK)
    assert [(a["action"], a.get("source"), a.get("dest"), a.get("size")) for a in result["actions"]] == [
        ("pvmove", "12795-12999", ["1000-1204"], None),
        ("pvmove", "20000-20999", ["1205-2204"], None),
        ("resize_pv", None, None, L_T),
        ("resize_luks", None, None, L_T // 512),
        ("resize_partition", None, None, None),
    ]
    part = result["actions"][-1]
    assert (part["direction"], part["end"], part["upper_bytes"]) == (
        "shrink",
        VMS_START + 50 * GIB // 512 - 1,
        50 * GIB,
    )
    assert result["actions"][0] == {
        "action": "pvmove",
        "target": "vms",
        "vg": "vms",
        "at": VMS_PV,
        "direction": "shrink",
        "source": "12795-12999",
        "dest": ["1000-1204"],
        "tag": None,
        "devs": [VMS_MAPPER],
    }


def test_a_move_spreads_over_several_free_ranges():
    lvs = [
        {"name": "a", "extents": 10, "segments": [[0, 10]]},
        {"name": "c", "extents": 10, "segments": [[20, 10]]},
        {"name": "b", "extents": 30, "segments": [[20000, 30]]},
    ]
    result = plan(vms_lvs(lvs), SHRUNK)
    assert [(a["source"], a["dest"]) for a in result["actions"] if a["action"] == "pvmove"] == [
        ("20000-20029", ["10-19", "30-49"])
    ]


def test_an_unencrypted_slice_shrinks_its_physical_volume_and_partition():
    result = plan(plain_built(), with_vgs(declared(), vms={"on": A, "size_gib": 50}, data={"on": B}))
    n_t = (50 * GIB - MIB) // EXTENT
    assert [
        (a["action"], a["size"] if a["action"] == "resize_pv" else a["upper_bytes"]) for a in result["actions"]
    ] == [
        ("resize_pv", 50 * GIB),
        ("resize_partition", MIB + n_t * EXTENT),
    ]
    assert result["actions"][1]["luks"] is None and result["actions"][1]["typecode"] == "8e00"


@pytest.mark.parametrize(
    "luks, pv, expected",
    [
        ({}, {"pe_count": (L_T - MIB) // EXTENT}, ["resize_luks", "resize_partition"]),
        ({"size": L_T}, {"pe_count": (L_T - MIB) // EXTENT}, ["resize_partition"]),
    ],
    ids=["after the physical volume", "after the LUKS volume"],
)
def test_a_shrink_interrupted_carries_on_from_there(luks, pv, expected):
    sc = vms_lvs([{"name": "a", "extents": 1000}], **pv)
    sc["drives"][A]["partitions"][3]["content"]["luks"].update(luks)
    assert [a["action"] for a in plan(sc, SHRUNK)["actions"]] == expected


def test_a_shrink_is_refused_while_a_logical_volume_is_open_naming_the_vms_that_use_it():
    sc = vms_lvs([{"name": "disk", "extents": 1000, "open": True}])
    sc["domains"] = {"web": [{"pool": "vms", "volume": "disk"}], "db": [{"dev": "/dev/vms/disk"}], "idle": []}
    assert errors(sc, SHRUNK) == [
        "the volume group vms would be shrunk, and these logical volumes are open: /dev/vms/disk (VMs db, web). Stop "
        "what uses them first; removing VMs is OpenTofu's"
    ]


def test_a_shrink_below_what_the_logical_volumes_take_is_refused():
    assert errors(vms_lvs([{"name": "big", "extents": 20000}]), SHRUNK) == [
        "vms: its logical volumes take 78.12 GiB, more than a 50.00 GiB slice holds"
    ]


def test_an_interrupted_pvmove_is_resumed_first_and_nothing_else_is_planned_for_its_volume_group():
    lvs = [
        {"name": "a", "extents": 1000, "segments": [[20000, 1000]]},
        {"name": "[pvmove0]", "extents": 1000, "segments": [[1000, 1000]], "attr": "p-C-ao----"},
    ]
    result = plan(vms_lvs(lvs), SHRUNK)
    assert result["actions"] == [
        {"action": "resume_pvmove", "target": "vms", "vg": "vms", "at": VMS_PV, "devs": [VMS_MAPPER]}
    ]
    assert result["notes"] == ["vms: a pvmove was interrupted; it is resumed, and the next run plans the rest"]


def test_the_boot_is_wired_after_a_resumed_pvmove_though_the_rest_is_left_to_the_next_run():
    after = vms_lvs([{"name": "a", "extents": 1000, "segments": [[1000, 1000]]}])
    left = ["after the run, the plan still has actions: resize_pv vms, resize_luks vms, resize_partition vms"]
    assert storage_wiring(render(after), SHRUNK)["errors"] == left
    assert storage_wiring(render(after), SHRUNK, ["data"])["errors"] == left
    wiring = storage_wiring(render(after), SHRUNK, ["vms"])
    assert wiring["errors"] == []
    assert [luks["vg"] for luks in wiring["luks"]] == ["data", "vms"]


def test_a_resumed_pvmove_that_is_still_unfinished_after_the_run_is_an_error():
    lvs = [
        {"name": "a", "extents": 1000, "segments": [[20000, 1000]]},
        {"name": "[pvmove0]", "extents": 1000, "segments": [[1000, 1000]], "attr": "p-C-ao----"},
    ]
    assert storage_wiring(render(vms_lvs(lvs)), SHRUNK, ["vms"])["errors"] == [
        "after the run, the plan still has actions: resume_pvmove vms"
    ]


# Overwriting the extents that a shrink moved a volume off

PLAIN_SHRUNK = with_vgs(declared(), vms={"on": A, "size_gib": 50}, data={"on": B})
# The extents that 50 GiB holds: a volume with one at or past it is moved.
KEPT_EXTENTS = (50 * GIB - MIB) // EXTENT


def plain_vms(lvs, *tags):
    """plain_built() with these logical volumes in vms, and the extents its tags name as emptied by a move."""
    sc = plain_built()
    tags = ["ours", *(f"autark8s.overwrite={t}" for t in tags)]
    sc["drives"][A]["partitions"][3]["content"]["pv"].update(lvs=lvs, tags=tags)
    return sc


def lv(name, *segments, **more):
    return {"name": name, "extents": sum(n for _, n in segments), "segments": [list(x) for x in segments], **more}


def overwrites(result):
    """What the plan does, the extents each move records and the GiB each overwrite writes."""
    return [
        (a["action"], a.get("tag") or (a["size"] / GIB if a["action"] == "overwrite_moved" else None))
        for a in result["actions"]
    ]


SLICE_RESIZED = [("resize_pv", None), ("resize_partition", None)]


def test_a_shrink_records_what_each_move_empties_and_overwrites_it_before_the_resize():
    result = plan(plain_vms([lv("a", (12543, 512)), lv("b", (20000, 512))]), PLAIN_SHRUNK)
    assert result["errors"] == []
    assert overwrites(result) == [
        ("pvmove", "autark8s.overwrite=12799-13054"),
        ("pvmove", "autark8s.overwrite=20000-20511"),
        ("overwrite_moved", 3.0),
        *SLICE_RESIZED,
    ]
    assert storage_describe(result["actions"][2]) == (
        "overwrite_moved vms (where its volumes were moved from, with zeros: 3.00 GiB, about a minute on a hard disk that "
        "writes 150 MB/s)"
    )
    assert storage_erases(result["actions"]) == []
    assert result["notes"] == []


def test_a_shrink_that_moves_nothing_overwrites_nothing():
    assert overwrites(plan(plain_vms([lv("a", (0, 512))]), PLAIN_SHRUNK)) == SLICE_RESIZED


def test_a_shrink_of_an_encrypted_group_records_and_overwrites_nothing():
    result = plan(vms_lvs([lv("b", (20000, 512))]), SHRUNK)
    assert overwrites(result) == [("pvmove", None), SLICE_RESIZED[0], ("resize_luks", None), SLICE_RESIZED[1]]


def test_a_shrink_cut_off_before_a_move_plans_it_again():
    assert overwrites(plan(plain_vms([lv("b", (20000, 512))], "20000-20511"), PLAIN_SHRUNK)) == [
        ("pvmove", "autark8s.overwrite=20000-20511"),
        ("overwrite_moved", 2.0),
        *SLICE_RESIZED,
    ]


def test_a_shrink_cut_off_after_the_move_overwrites_what_it_emptied():
    result = plan(plain_vms([lv("b", (0, 512))], "20000-20255", "20256-20511"), PLAIN_SHRUNK)
    assert overwrites(result) == [("overwrite_moved", 2.0), *SLICE_RESIZED]
    assert result["notes"] == []


def test_a_shrink_cut_off_in_the_move_overwrites_once_the_move_is_finished():
    moving = [lv("b", (20000, 512)), lv("[pvmove0]", (0, 512), attr="p-C-ao----")]
    assert overwrites(plan(plain_vms(moving, "20000-20511"), PLAIN_SHRUNK)) == [
        ("resume_pvmove", None),
        ("overwrite_moved", 2.0),
    ]


OVERWRITING = lv("autark8s-overwrite", (20000, 512), tags="autark8s.temporary")


def test_the_volume_a_cut_off_overwrite_left_goes_first_and_its_extents_are_free_for_a_move():
    result = plan(
        plain_vms([lv("autark8s-overwrite", (0, 512), tags="autark8s.temporary"), lv("b", (20000, 512))], "0-511"),
        PLAIN_SHRUNK,
    )
    assert overwrites(result) == [
        ("drop_overwrite", None),
        ("pvmove", "autark8s.overwrite=20000-20511"),
        ("overwrite_moved", 2.0),
        *SLICE_RESIZED,
    ]
    assert result["actions"][1]["dest"] == ["0-511"]


def test_an_overwrite_that_still_runs_stops_the_plan():
    still = [lv("b", (0, 512)), dict(OVERWRITING, open=True)]
    assert errors(plain_vms(still, "20000-20511"), PLAIN_SHRUNK) == [
        "the volume group vms is still being overwritten where a run that was cut off moved its volumes from. Run again "
        "once `pgrep -x blkdiscard` on the host prints nothing"
    ]


@pytest.mark.parametrize("tags", [(), ("20000-20511",)], ids=["no record", "cut off between the record and the move"])
def test_someone_elses_volume_of_that_name_is_moved_like_any_other_and_never_removed(tags):
    result = plan(plain_vms([dict(OVERWRITING, tags="ours")], *tags), PLAIN_SHRUNK)
    assert overwrites(result) == [
        ("pvmove", "autark8s.overwrite=20000-20511"),
        ("overwrite_moved", 2.0),
        *SLICE_RESIZED,
    ]


def test_a_volume_with_the_temporary_ones_tag_and_another_name_stays():
    result = plan(plain_vms([lv("guest-system", (0, 512), tags="ours,autark8s.temporary")]), plain_declared())
    assert (result["errors"], result["notes"], result["actions"]) == ([], [], [])


@pytest.mark.parametrize("size", [100, 60, 200], ids=["the old size", "another smaller size", "a larger size"])
def test_recorded_extents_are_overwritten_whatever_size_the_host_file_has_by_then(size):
    sc = plain_vms([lv("b", (0, 512), open=size != 60)], "20000-20511")
    result = plan(sc, with_vgs(declared(), vms={"on": A, "size_gib": size}, data={"on": B}))
    assert result["errors"] == []
    assert overwrites(result)[0] == ("overwrite_moved", 2.0)


# What lvm2 2.03.41 printed while a pvmove ran in a group with a snapshot, and with two ranges recorded.
RECORDED_MOVE = """  1048576,4194304,0,64,kept,TAGS
  1048576,4194304,64,336,,TAGS
  1048576,4194304,400,64,disk,TAGS
  1048576,4194304,464,136,,TAGS
  1048576,4194304,600,16,before,TAGS
  1048576,4194304,616,184,,TAGS
  1048576,4194304,800,3072,[pvmove0],TAGS
  1048576,4194304,3872,128,,TAGS
  1048576,4194304,4000,3072,[pvmove0],TAGS
  1048576,4194304,7072,607,,TAGS
""".replace("TAGS", "autark8s.overwrite=4000-7071,autark8s.overwrite=420-620,ours")


def test_a_volume_an_unfinished_move_or_a_snapshot_has_is_never_overwritten():
    assert storage_moved(RECORDED_MOVE) == {
        "ranges": ["464-599", "616-620"],
        "count": 141,
        "tags": ["autark8s.overwrite=4000-7071", "autark8s.overwrite=420-620"],
    }
    assert storage_overwriting(RECORDED_MOVE) == []
    allocated = [
        [MIB + first * EXTENT, count * EXTENT]
        for first, count in ((0, 64), (400, 64), (464, 136), (600, 16), (616, 5), (800, 3072), (4000, 3072))
    ]
    assert storage_allocated(RECORDED_MOVE) == allocated


def test_recorded_extents_that_a_volume_has_by_then_are_left_out_and_named():
    sc = plain_vms([lv("b", (0, 512)), lv("new", (20100, 56)), lv("[lvol0_pmspare]", (20200, 56))], "20000-20511")
    result = plan(sc, plain_declared())
    assert overwrites(result) == [("overwrite_moved", 400 * EXTENT / GIB)]
    assert result["notes"] == [
        f"vms: a run that was cut off meant to overwrite the extents {extents}, which the volume {name} has now, so they "
        "stay as they are. If it was made after that run, it can read there what another volume held"
        for extents, name in (("20100-20155", "new"), ("20200-20255", "[lvol0_pmspare]"))
    ]


def test_a_record_whose_extents_all_have_a_volume_only_goes():
    result = plan(plain_vms([lv("b", (20000, 512))], "20000-20511"), plain_declared())
    assert [storage_describe(a) for a in result["actions"]] == [
        "overwrite_moved vms (nothing is left to overwrite, and the record of it goes)"
    ]


def test_extents_a_move_goes_to_are_not_counted_as_overwritten():
    result = plan(plain_vms([lv("a", (0, 1000)), lv("b", (20000, 512))], "1000-1255"), PLAIN_SHRUNK)
    assert result["actions"][0]["dest"] == ["1000-1511"]
    assert overwrites(result)[1] == ("overwrite_moved", 2.0)


def test_removing_a_group_overwrites_the_recorded_extents_too():
    removed = with_vgs(declared(), data={"on": B})
    lines = [
        storage_erases(plan(plain_vms(lvs, "20000-20511"), removed)["actions"])[1]
        for lvs in ([lv("b", (0, 512))], [], [lv("b", (0, 512)), OVERWRITING])
    ]
    assert [line.split(", about")[0] for line in lines] == [
        "remove_vg vms (first overwrites its volumes b with zeros: 4.00 GiB",
        "remove_vg vms (first overwrites where its volumes were moved from with zeros: 2.00 GiB",
        "remove_vg vms (first overwrites its volumes b with zeros: 4.00 GiB",
    ]


@pytest.mark.parametrize("tag", ["", "400", "500-400", "400-500-600"])
def test_a_record_that_names_no_range_of_extents_is_refused(tag):
    assert errors(plain_vms([], tag), plain_declared()) == [
        f"the volume group vms: the tag autark8s.overwrite={tag} names no range of extents. Look at it with `vgs -o vg_tags`"
    ]


def test_the_boot_is_not_wired_while_recorded_extents_are_left():
    assert storage_wiring(render(plain_vms([], "20000-20511")), plain_declared())["errors"] == [
        "after the run, the plan still has actions: overwrite_moved vms"
    ]


def test_a_luks_volume_larger_than_its_device_allows_is_refused():
    sc = vms_built()
    sc["drives"][A]["partitions"][3]["content"]["luks"]["size"] = 100 * GIB
    sc["drives"][A]["partitions"][3]["content"]["luks"]["content"]["pv"]["dev_size"] = 100 * GIB - 16 * MIB
    assert errors(sc) == [f"vms: the LUKS volume {VMS_MAPPER} is larger than its device allows; check it by hand"]


def test_a_physical_volume_larger_than_its_device_is_refused():
    assert errors(vms_lvs([], pe_count=30000)) == [
        f"vms: the physical volume {VMS_MAPPER} is larger than its device; check it by hand"
    ]


@pytest.mark.parametrize(
    "sc, decl, mapper",
    [
        (lambda: built(), declared, DATA_MAPPER),
        (lambda: hdd_built(), hdd_declared, HDD_MAPPER),
    ],
    ids=["a whole drive", "an array"],
)
def test_a_luks_volume_smaller_than_its_whole_device_grows_with_its_physical_volume(sc, decl, mapper):
    s = sc()
    content = s["drives"][B]["content"] if mapper == DATA_MAPPER else s["arrays"]["hdd"]["content"]
    content["luks"]["size"] = 256 * GIB
    result = plan(s, decl())
    assert [(a["action"], a["direction"], a["devs"]) for a in result["actions"]] == [
        ("resize_luks", "grow", [mapper]),
        ("resize_pv", "grow", [mapper]),
    ]


def test_a_luks_volume_short_of_its_device_by_less_than_a_luks_sector_is_left_as_it_is():
    sc = vms_built()
    lk = sc["drives"][A]["partitions"][3]["content"]["luks"]
    lk["size"] = lk["content"]["pv"]["dev_size"] = 100 * GIB - 16 * MIB - 512
    assert actions(sc) == []


def test_a_slice_whose_volume_group_is_made_anew_still_takes_its_size():
    sc = vms_built()
    sc["drives"][A]["partitions"][3]["content"]["luks"]["content"] = None
    result = plan(sc, SHRUNK)
    assert steps(result) == ["resize_luks vms", "resize_partition vms", "create_vg vms"]
    assert result["actions"][-1]["at"] == VMS_AT and result["actions"][-1]["devs"] == [VMS_MAPPER]


# Volume groups on the system array

VMS_PART_START = 86511616
LAST_H = 1024 * GIB // 512 - 34
REPLACE = "docs/procedures/replace-a-mirrored-drive.md"


def mirror_vms(size_gib=20, **spec):
    return mirror_declared(("vms", {"on": "system", "size_gib": size_gib, "encrypted": True, **spec}))


def test_a_mirrored_host_fresh_from_the_install_gets_vms_as_a_partition_on_each_drive_an_array_luks_and_a_volume_group():
    result = plan(mirrored(), mirror_declared())
    assert steps(result) == [
        "create_partition vms",
        "create_partition vms",
        "create_array vms",
        "format_luks vms",
        "open_luks vms",
        "create_vg vms",
    ]
    parts = [a for a in result["actions"] if a["action"] == "create_partition"]
    end = VMS_PART_START + 20 * GIB // 512 - 1
    assert [
        (a["drive"], a["drive_dev"], a["number"], a["start"], a["end"], a["typecode"], a["new_table"]) for a in parts
    ] == [
        (H1, DEV_H1, 5, VMS_PART_START, end, "fd00", False),
        (H2, DEV_H2, 5, VMS_PART_START, end, "fd00", False),
    ]
    array = result["actions"][2]
    assert array["members"] == [part_at(a["drive"], 5, VMS_PART_START, a["partuuid"]) for a in parts]
    on = [holding(m, "linux_raid_member", array["uuid"]) for m in array["members"]]
    assert array["at"] == result["actions"][3]["at"] == {"array": array["uuid"], "members": on}


def test_without_size_gib_the_mirror_takes_the_rest_of_the_smaller_drive():
    sc = mirrored()
    sc["drives"][H2]["size"] = 512 * GIB
    result = plan(sc, mirror_declared(("vms", {"on": "system", "encrypted": True})))
    assert {(a["start"], a["end"]) for a in result["actions"] if a["action"] == "create_partition"} == {
        (VMS_PART_START, 512 * GIB // 512 - 34)
    }


def test_a_new_mirror_goes_in_the_first_free_space_on_every_system_drive():
    sc = mirrored()
    far = VMS_PART_START + 30 * GIB // 512
    for did in (H1, H2):
        sc["drives"][did]["partitions"].append({"n": 6, "start": far, "size": LAST_H - far + 1, "type": BIOS})
    result = plan(sc, mirror_declared())
    assert {(a["number"], a["start"]) for a in result["actions"] if a["action"] == "create_partition"} == {
        (5, VMS_PART_START)
    }
    assert errors(sc, mirror_vms(40)) == [
        "the volume group vms (40.00 GiB) doesn't fit on the array system: its largest free space is 30.00 GiB"
    ]
    assert errors(sc, mirror_declared(("vms", {"on": "system", "encrypted": True}))) == [
        "the volume group vms, which takes the rest of the array system, has less than 1 GiB left"
    ]


def test_a_vms_mirror_assembled_under_another_name_is_kept():
    sc = mirror_built()
    sc["arrays"]["vms"].update(name="rescue:vms", dev="/dev/md126")
    assert actions(sc, mirror_declared()) == []


@pytest.mark.parametrize(
    "decl, error",
    [
        (
            mirror_vms(2000),
            "the volume group vms (2000.00 GiB) doesn't fit on the array system: its largest free space is "
            f"{(LAST_H - VMS_PART_START + 1) * 512 / GIB:.2f} GiB",
        ),
    ],
    ids=["too big"],
)
def test_a_mirror_that_doesnt_fit_the_system_drives_is_refused(decl, error):
    assert errors(mirrored(), decl) == [error]


def test_an_unsized_mirror_with_less_than_a_gib_left_is_refused():
    sc = mirrored()
    for did in (H1, H2):
        sc["drives"][did]["size"] = VMS_PART_START * 512 + 512 * MIB
    assert errors(sc, mirror_declared(("vms", {"on": "system", "encrypted": True}))) == [
        "the volume group vms, which takes the rest of the array system, has less than 1 GiB left"
    ]


def test_system_drives_of_different_sector_sizes_are_refused_a_mirror():
    sc = mirrored()
    sc["drives"][H2]["sector"] = 4096
    for p in sc["drives"][H2]["partitions"]:
        p["start"], p["size"] = p["start"] // 8, p["size"] // 8
    assert errors(sc, mirror_declared()) == [
        "the drives of the array system have different sector sizes (512, 4096): mirror drives alike"
    ]


@pytest.mark.parametrize(
    "decl, asked",
    [
        (mirror_vms(30), "30.00 GiB"),
        (
            mirror_declared(("vms", {"on": "system", "encrypted": True})),
            f"the rest of the drives ({(LAST_H - VMS_PART_START + 1) * 512 / GIB:.2f} GiB)",
        ),
    ],
    ids=["size_gib", "the rest"],
)
def test_a_size_change_on_the_system_array_is_refused_naming_the_way_round_it(decl, asked):
    assert errors(mirror_built(), decl) == [
        f"vms: a volume group on the system array can't change size: its partitions are 20.00 GiB, and the host file "
        f"asks for {asked}. Take vms out of the host file and run, then put it back with the new size and run again; "
        "its volumes are lost"
    ]


def test_an_unsized_mirror_up_to_a_kept_partition_after_it_keeps_its_size():
    sc = mirror_built()
    for did in (H1, H2):
        sc["drives"][did]["partitions"].append(
            {"n": 6, "start": VMS_PART_START + 20 * GIB // 512, "size": 2048, "type": BIOS}
        )
    decl = mirror_declared(("vms", {"on": "system", "encrypted": True}))
    assert errors(sc, decl) == []


def test_a_volume_group_taken_off_the_system_array_is_removed_from_both_drives():
    assert actions(mirror_built(), no_vms()) == [
        "retire_pool vms",
        "remove_vg vms",
        f"close_luks luks-{VMS_LUKS}",
        "erase_luks /dev/md127",
        "stop_array /dev/md127",
        f"delete_partition {H1}:5",
        f"delete_partition {H2}:5",
    ]


def test_removing_a_mirror_is_refused_while_a_vm_uses_one_of_its_volumes():
    sc = mirror_built()
    sc["arrays"]["vms"]["content"]["luks"]["content"]["pv"]["lvs"] = [{"name": "disk", "extents": 10, "open": True}]
    sc["domains"] = {"web": [{"pool": "vms", "volume": "disk"}]}
    assert errors(sc, no_vms()) == [
        "the volume group vms would be removed, and these logical volumes are open: /dev/vms/disk (VMs web). Stop what "
        "uses them first; removing VMs is OpenTofu's"
    ]


def test_an_encryption_flip_on_the_system_array_recreates_what_is_above_its_mirror():
    decl = mirror_declared(("vms", {"on": "system", "size_gib": 20}))
    assert actions(mirror_built(), decl) == [
        "retire_pool vms",
        "remove_vg vms",
        f"close_luks luks-{VMS_LUKS}",
        "erase_luks /dev/md127",
        "create_vg vms",
    ]


def test_a_mirror_on_its_partitions_but_not_assembled_is_a_note_in_check_mode_and_refused_outside_it():
    sc = mirror_built()
    del sc["arrays"]["vms"]["dev"]
    result = plan(sc, mirror_declared(check_mode=True))
    assert (result["errors"], result["actions"]) == ([], [])
    assert result["notes"] == [
        "vms: the array vms is on its partitions but not assembled; would assemble it; its contents are unknown until then"
    ]
    assert errors(sc, mirror_declared()) == [
        "vms: the array vms is on its partitions but still not assembled after prepare: assemble it by hand "
        "(mdadm --assemble --scan)"
    ]


def half_vms(content):
    """mirrored() with a partition named vms on H1 only, holding content."""
    sc = mirrored()
    part = {"n": 5, "start": VMS_PART_START, "size": 20 * GIB // 512, "type": T_RAID, "name": "vms"}
    if content:
        part["content"] = content
    sc["drives"][H1]["partitions"].append(part)
    return sc


def test_a_partition_named_vms_on_one_drive_only_holding_nothing_is_replaced_on_both():
    result = plan(half_vms(None), mirror_declared())
    assert result["notes"] == [
        f"vms: the partitions named vms ({H1} partition 5: nothing) aren't one mirror on every drive of the array system, "
        "and nothing is on them; they are deleted and made again"
    ]
    assert steps(result)[:3] == [f"delete_partition {H1}:5", "create_partition vms", "create_partition vms"]


@pytest.mark.parametrize(
    "content, type_, what",
    [
        ({"md": "vms"}, T_RAID, "the md superblock of host:vms"),
        ({"luks": {"label": "vms", "open": False}}, T_RAID, "a LUKS header labelled vms"),
        ({"luks": {"label": None, "open": False}}, T_RAID, "a LUKS header with no label"),
        ({"fs": "ext4"}, LINUX, "ext4"),
    ],
    ids=["a superblock", "a LUKS header", "an unlabelled LUKS header", "another type code with a filesystem"],
)
def test_the_surviving_half_of_a_mirror_is_refused_not_deleted(content, type_, what):
    sc = half_vms(content)
    sc["drives"][H1]["partitions"][4]["type"] = type_
    if "md" in content:
        sc["arrays"]["vms"] = {}
    assert errors(sc, mirror_declared()) == [
        f"vms: the partitions named vms aren't one mirror on every drive of the array system, and they hold something: "
        f"{H1} partition 5: {what}; {H2}: no partition named vms. Nothing on them is deleted: check them by hand, or "
        "take vms out of the host file to have them removed"
    ]


def vms_on_third_partition(sc):
    sc["drives"][H1]["partitions"].append(
        {"n": 6, "start": VMS_PART_START + 20 * GIB // 512, "size": 20 * GIB // 512, "type": T_RAID, "name": "spare"}
    )
    sc["drives"][H1]["partitions"][-1]["content"] = {"md": "vms"}
    return sc


def vms_typed_linux(sc):
    for did in (H1, H2):
        sc["drives"][did]["partitions"][4]["type"] = LINUX
    return sc


@pytest.mark.parametrize(
    "change", [vms_on_third_partition, vms_typed_linux], ids=["a third member", "another type code"]
)
def test_a_mirror_that_isnt_exactly_its_two_raid_partitions_is_refused_not_kept(change):
    assert errors(change(mirror_built()), mirror_declared()) == [
        f"vms: the partitions named vms aren't one mirror on every drive of the array system, and they hold something: "
        f"{H1} partition 5: the md superblock of host:vms; {H2} partition 5: the md superblock of host:vms. Nothing "
        "on them is deleted: check them by hand, or take vms out of the host file to have them removed"
    ]


def open_on(observation, dev):
    """The observation with a device-mapper device lsblk shows open on dev, and no signature under it."""
    tree = json.loads(observation["commands"]["lsblk"]["stdout"])

    def walk(n):
        if n["name"] == dev:
            n["children"] = [
                dict(name="/dev/mapper/lin", type="dm", size=1, pkname=dev, start=None, mountpoints=[None])
            ]
            n["children"][0]["log-sec"] = 512
        for c in n.get("children") or []:
            walk(c)

    for n in tree["blockdevices"]:
        walk(n)
    observation["commands"]["lsblk"]["stdout"] = json.dumps(tree)
    return observation


@pytest.mark.parametrize(
    "observation, what",
    [
        (
            lambda: render(edit(half_vms(None), "wipefs:sda5", wipefs(("xfs", None), ("ext4", None)))),
            "mixed signatures (ext4, xfs)",
        ),
        (lambda: open_on(render(half_vms(None)), pnode(DEV_H1, 5)), "something open on it"),
    ],
    ids=["mixed signatures", "a mapping open on it"],
)
def test_the_surviving_half_of_a_mirror_with_mixed_signatures_or_a_mapping_open_on_it_is_refused(observation, what):
    assert errors(observation=observation(), decl=mirror_declared()) == [
        f"vms: the partitions named vms aren't one mirror on every drive of the array system, and they hold something: "
        f"{H1} partition 5: {what}; {H2}: no partition named vms. Nothing on them is deleted: check them by hand, or "
        "take vms out of the host file to have them removed"
    ]


def test_taking_the_volume_group_out_of_the_host_file_removes_its_surviving_half():
    sc = half_vms({"md": "vms"})
    sc["arrays"]["vms"] = {}
    assert actions(sc, no_vms()) == ["stop_array host:vms", f"delete_partition {H1}:5"]


# While the system array isn't whole


def gone(sc):
    """A mirrored host with H2 gone: every array runs degraded on H1."""
    del sc["drives"][H2]
    for a in sc["arrays"].values():
        a["degraded"] = 1
    for k in ("resolve", "sfdisk", "md-member"):
        edit(sc, f"{k}:{H2}", {"rc": 1, "stdout": ""})
    return sc


def held_note(*why):
    return (
        f"the system array system isn't whole: {'; '.join(why)}. Nothing on its drives changes this run: replace the "
        f"drive with {REPLACE}, or let the recovery finish, then run again"
    )


def degraded(name, md, has):
    return f"{name} ({md}) is degraded, recovering or misses a member (has {has})"


GONE_WHY = [
    f"the drive {H2} isn't on the host",
    degraded("rescue:0", "/dev/md0", pnode(DEV_H1, 1)),
    degraded("rescue:1", "/dev/md1", pnode(DEV_H1, 2)),
    degraded("host:vms", "/dev/md127", pnode(DEV_H1, 5)),
    degraded("rescue:2", "/dev/md2", pnode(DEV_H1, 3)),
]


def held_refusal(*what):
    return (
        f"the system array system isn't whole, so its drives don't change this run, and the plan would change them "
        f"({', '.join(what)}): make it whole first with {REPLACE}, then run again"
    )


@pytest.mark.parametrize(
    "decl",
    [mirror_declared, lambda: mirror_declared(("vms", {"on": "system", "encrypted": True}))],
    ids=["as declared", "taking the rest, the smaller drive missing"],
)
def test_nothing_asked_on_the_system_drives_while_a_drive_is_gone_is_a_note_not_a_refusal(decl):
    result = plan(gone(mirror_built()), decl())
    assert (result["errors"], result["actions"], result["notes"]) == ([], [], [held_note(*GONE_WHY)])


def test_the_other_drives_are_still_planned_while_the_system_array_isnt_whole():
    sc = gone(mirror_built())
    sc["drives"][B] = {"dev": DEV_B, "size": 512 * GIB}
    decl = mirror_declared()
    decl["storage"]["volume_groups"]["data"] = {"on": B, "encrypted": True}
    decl["hardware_drives"].append(B)
    assert actions(sc, decl) == ["format_luks data", "open_luks data", "create_vg data"]


@pytest.mark.parametrize(
    "sc, decl, what",
    [
        (
            mirrored,
            mirror_declared,
            ["create_partition vms", "create_array vms", "format_luks vms", "open_luks vms", "create_vg vms"],
        ),
        (
            mirror_built,
            no_vms,
            [
                "remove_vg vms",
                f"close_luks luks-{VMS_LUKS}",
                "erase_luks /dev/md127",
                "stop_array /dev/md127",
                f"delete_partition {H1}:5",
            ],
        ),
        (mirror_built, lambda: mirror_vms(30), ["vms from 20.00 GiB to 30.00 GiB"]),
        (mirror_built, lambda: mirror_declared(("vms", {"on": "system", "size_gib": 20})), ["vms unencrypted"]),
    ],
    ids=["added", "removed", "resized", "decrypted"],
)
def test_a_change_on_the_system_drives_is_refused_while_the_system_array_isnt_whole(sc, decl, what):
    assert errors(gone(sc()), decl()) == [held_refusal(*what)]


def test_a_volume_group_declared_encrypted_is_refused_while_held_when_its_array_carries_another_label():
    sc = gone(mirror_built())
    sc["arrays"]["vms"]["content"]["luks"]["label"] = "other"
    assert errors(sc, mirror_declared()) == [held_refusal("vms encrypted")]


def test_a_stray_partition_on_a_system_drive_is_refused_while_held_naming_what_would_change():
    sc = gone(mirror_built())
    sc["drives"][H1]["partitions"].append(
        {"n": 6, "start": VMS_PART_START + 20 * GIB // 512, "size": 2048, "type": LINUX}
    )
    assert errors(sc, mirror_declared()) == [held_refusal(f"delete_partition {H1}:6")]


def test_a_mirror_held_while_the_system_array_isnt_whole_doesnt_change_the_surviving_half_refusal():
    sc = gone(half_vms({"md": "vms"}))
    sc["arrays"]["vms"] = {}
    assert errors(sc, mirror_declared())[0].startswith(
        "vms: the partitions named vms aren't one mirror on every drive of the array system, and they hold something: "
        f"{H1} partition 5: the md superblock of host:vms."
    )


def blank_h2(degraded_=1):
    """A mirrored host whose H2 is present and blank, the arrays running on H1."""
    sc = mirror_built()
    sc["drives"][H2] = {"dev": DEV_H2, "size": 1024 * GIB, "firstlba": 34}
    for a in sc["arrays"].values():
        a["degraded"] = degraded_
    return sc


def test_a_system_drive_present_and_blank_is_held_while_the_roots_array_runs_on_the_other():
    result = plan(blank_h2(), mirror_declared())
    why = [f"{DEV_H2} ({H2}) is blank, with no partition table"] + GONE_WHY[1:]
    assert (result["errors"], result["actions"], result["notes"]) == ([], [], [held_note(*why)])


@pytest.mark.parametrize(
    "content, holds",
    [
        ({"fs": "ext4"}, "ext4"),
        (data_luks(label="data archive"), "a LUKS header"),
        ({"pv": {"vg": "old", "lvs": []}}, "LVM2_member"),
        ({"md": "old"}, "the md superblock of host:old"),
    ],
    ids=["a filesystem", "LUKS", "a physical volume", "an array's member"],
)
def test_a_held_system_drive_with_no_partition_table_is_named_with_what_it_holds(content, holds):
    sc = blank_h2()
    sc["drives"][H2]["content"] = content
    if "md" in content:
        sc["arrays"]["old"] = {"dev": "/dev/md126"}
    result = plan(sc, mirror_declared())
    why = [f"{DEV_H2} ({H2}) has no partition table, but holds {holds}"] + GONE_WHY[1:]
    assert (result["actions"], result["notes"]) == ([], [held_note(*why)])


def test_a_held_system_drive_with_mixed_signatures_is_named_with_them():
    sc = edit(blank_h2(), "wipefs:sdb", wipefs(("xfs", None), ("zfs_member", None)))
    result = plan(sc, mirror_declared())
    why = [f"{DEV_H2} ({H2}) has no partition table, but holds mixed signatures (xfs, zfs_member)"] + GONE_WHY[1:]
    assert (result["actions"], result["notes"]) == ([], [held_note(*why)])


def test_a_replacement_partitioned_for_the_system_but_not_yet_for_its_mirror_is_held():
    sc = mirror_built()
    sc["drives"][H2]["partitions"].pop()
    sc["arrays"]["vms"]["degraded"] = 1
    result = plan(sc, mirror_declared())
    assert (result["errors"], result["actions"]) == ([], [])
    assert result["notes"] == [held_note(degraded("host:vms", "/dev/md127", pnode(DEV_H1, 5)))]


def test_a_blank_system_drive_under_a_whole_roots_array_is_refused():
    assert errors(blank_h2(0), no_vms())[0] == (
        f"the root's array /dev/md2 has no member on {H2}, a drive of the array system, and isn't degraded. {REINSTALL}"
    )


def test_a_system_drive_with_a_table_that_isnt_gpt_is_refused_while_the_roots_array_runs_on_the_other():
    sc = blank_h2()
    sc["drives"][H2].update(table="dos", partitions=[{"n": 1, "start": 2048, "size": 2048}])
    assert errors(sc, mirror_declared()) == [f"{DEV_H2} ({H2}) has a dos partition table, not GPT. {REINSTALL}"]


def removed_from_root(sc):
    """H2's root partition removed from the root's array, still carrying its superblock."""
    sc["arrays"]["2"].update(degraded=1, removed=[pnode(DEV_H2, 3)])
    return sc


def test_a_member_removed_from_the_roots_array_that_keeps_its_superblock_holds_the_system_array():
    result = plan(removed_from_root(mirror_built()), mirror_declared())
    assert (result["errors"], result["actions"]) == ([], [])
    assert result["notes"] == [held_note(degraded("rescue:2", "/dev/md2", pnode(DEV_H1, 3)))]


def test_a_removed_member_on_a_drive_off_the_system_array_is_refused():
    sc = mirrored()
    sc["drives"]["ata-X"] = {
        "dev": "/dev/sdc",
        "size": 1024 * GIB,
        "partitions": [{"n": 1, "start": 2048, "size": 83886080, "content": {"md": "2"}}],
    }
    sc["arrays"]["2"].update(degraded=1, removed=["/dev/sdc1"])
    decl = no_vms()
    decl["hardware_drives"].append("ata-X")
    md = sorted([pnode(DEV_H1, 3), pnode(DEV_H2, 3)])
    assert errors(sc, decl) == [
        f"mdadm --detail of /dev/md2 names {', '.join(md)}, and mdadm --examine --scan names {', '.join(md + ['/dev/sdc1'])}"
    ]


def test_an_array_that_isnt_degraded_with_a_member_its_detail_doesnt_name_is_refused():
    sc = mirror_built()
    sc["arrays"]["vms"].update(degraded=0, removed=[pnode(DEV_H2, 5)])
    assert errors(sc, mirror_declared()) == [
        f"mdadm --detail of /dev/md127 names {pnode(DEV_H1, 5)}, and mdadm --examine --scan names "
        f"{pnode(DEV_H1, 5)}, {pnode(DEV_H2, 5)}"
    ]


def test_a_removed_member_that_is_a_whole_system_drive_is_refused():
    sc = mirror_built()
    sc["arrays"]["vms"].update(degraded=1, removed=[pnode(DEV_H2, 5)], superblock_members=[pnode(DEV_H1, 5), DEV_H2])
    assert (
        f"mdadm --detail of /dev/md127 names {pnode(DEV_H1, 5)}, and mdadm --examine --scan names {pnode(DEV_H1, 5)}, "
        f"{DEV_H2}"
    ) in errors(sc, mirror_declared())


# The planner's own guard: no action touches the protected set


def guard(tmp_path, capsys, observation, decl, bad):
    """The guard's refusals of a hand-written plan, as `storage_plan.py --guard` gives them."""
    files = []
    for name, value in (("o", observation), ("d", decl), ("p", {"actions": bad})):
        files.append(str(tmp_path / f"{name}.json"))
        (tmp_path / f"{name}.json").write_text(json.dumps(value))
    assert main(["storage_plan.py", "--guard", *files]) == 0
    return json.loads(capsys.readouterr().out)["errors"]


def guarded(tmp_path, capsys, sc, decl):
    """The devices of a host that the guard refuses an action on, however it names them: by path, partition number or array UUID."""
    observation = render(sc)
    rows = lsblk_rows(json.loads(observation["commands"]["lsblk"]["stdout"])["blockdevices"])
    ways = {n["name"]: [{"devs": [n["name"]]}] for n in rows}
    for did, drive in sc["drives"].items():
        for p in drive.get("partitions", []):
            ways[pnode(drive["dev"], p["n"])].append({"drive": did, "number": p["n"]})
    for name, array in sc.get("arrays", {}).items():
        ways[array["dev"]].append({"uuid": array.get("uuid") or md_uid(name, "md")})

    def refused(way):
        return guard(tmp_path, capsys, observation, decl, [{"action": "x", "target": "x", **way}]) != []

    return {name for name, tries in ways.items() if all(map(refused, tries))}


def test_the_guard_refuses_the_chain_under_the_root_and_boot_and_no_other_device(tmp_path, capsys):
    assert guarded(tmp_path, capsys, built(), declared()) == {
        DEV_A,
        A1,
        A2,
        A3,
        ROOT_MAPPER,
        "/dev/mapper/system-root",
    }


ROOT_PART = uid(A, 3, "part")


@pytest.mark.parametrize(
    "bad, refusal",
    [
        (
            {"action": "delete_partition", "target": "x", "at": part_at(A, 2, 4096)},
            f"delete_partition x reaches {A2}, which is protected; nothing was planned",
        ),
        (
            {"action": "format_luks", "target": "x", "at": {"drive": A}},
            f"format_luks x reaches {DEV_A}, which is protected; nothing was planned",
        ),
        (
            {
                "action": "delete_partition",
                "target": "x",
                "drive": B,
                "number": 1,
                "partuuid": "A0000000-0000-4000-8000-000000000003",
            },
            "delete_partition x names A0000000-0000-4000-8000-000000000003, which is protected; nothing was planned",
        ),
        (
            {"action": "remove_vg", "target": "system", "vg": "system"},
            "remove_vg system names system, which is protected; nothing was planned",
        ),
        (
            {"action": "remove_vg", "target": "x", "vg_uuid": lvm_uid("system", "vg")},
            f"remove_vg x names {lvm_uid('system', 'vg')}, which is protected; nothing was planned",
        ),
        (
            {"action": "erase_luks", "target": A2, "device": A2},
            f"erase_luks {A2} reaches {A2}, which is protected; nothing was planned",
        ),
        (
            {
                "action": "wipe_drive",
                "target": "x",
                "partition_paths": ["/dev/disk/by-partuuid/a0000000-0000-4000-8000-000000000001"],
            },
            "wipe_drive x reaches /dev/disk/by-partuuid/a0000000-0000-4000-8000-000000000001, which is protected; nothing was planned",
        ),
        (
            {"action": "format_luks", "target": "x", "device": A},
            f"format_luks x reaches {A}, which is protected; nothing was planned",
        ),
        (
            {"action": "close_luks", "target": "x", "at": {"mapper": f"luks-{ROOT_LUKS}", "on": {"drive": B}}},
            f"close_luks x reaches /dev/mapper/luks-{ROOT_LUKS}, which is protected; nothing was planned",
        ),
        (
            {"action": "wipe_drive", "target": "x", "drive": A},
            "wipe_drive x would re-create the system drive's table; nothing was planned",
        ),
        (
            {"action": "create_partition", "target": "x", "drive": A, "number": 4, "new_table": True},
            "create_partition x would re-create the system drive's table; nothing was planned",
        ),
        (
            {"action": "delete_partition", "target": "x", "drive": A, "number": 1},
            "delete_partition x names partition 1 of the system drive, which is protected; nothing was planned",
        ),
        (
            {"action": "erase_luks", "target": "root", "device": f"/dev/disk/by-uuid/{ROOT_LUKS}"},
            f"erase_luks root reaches /dev/disk/by-uuid/{ROOT_LUKS}, which is protected; nothing was planned",
        ),
    ],
    ids=[
        "a protected partition by reference",
        "the system drive by reference",
        "a protected partition's uuid",
        "the root's volume group by name",
        "the root's volume group by uuid",
        "/boot",
        "the BIOS boot partition by partuuid",
        "the system drive by id",
        "the root's LUKS mapping",
        "wiping the system drive",
        "a new table on the system drive",
        "a protected partition by number",
        "the root's LUKS header by uuid",
    ],
)
def test_the_guard_and_the_invariant_refuse_a_plan_that_touches_the_protected_set(tmp_path, capsys, bad, refusal):
    observation = render(built())
    assert guard(tmp_path, capsys, observation, declared(), [bad]) == [refusal]
    assert breaches(observation, {"actions": [bad]}) != []


@pytest.mark.parametrize(
    "bad, refusal",
    [
        (
            {"action": "stop_array", "target": "x", "uuid": "x", "md_path": "/dev/md1"},
            "stop_array x reaches /dev/md1, which is protected; nothing was planned",
        ),
        (
            {"action": "delete_partition", "target": "x", "drive": H2, "number": 4},
            "delete_partition x names partition 4 of the system drive, which is protected; nothing was planned",
        ),
        (
            {"action": "stop_array", "target": "x", "members": [pnode(DEV_H2, 1)]},
            f"stop_array x reaches {pnode(DEV_H2, 1)}, which is protected; nothing was planned",
        ),
        (
            {"action": "stop_array", "target": "x", "uuid": md_uid("1", "md")},
            f"stop_array x names {md_uid('1', 'md')}, which is protected; nothing was planned",
        ),
    ],
    ids=["/boot's array", "a boot partition on the second drive", "an EFI array member", "/boot's array by md UUID"],
)
def test_the_guard_and_the_invariant_refuse_a_plan_that_touches_a_mirrored_hosts_protected_set(
    tmp_path, capsys, bad, refusal
):
    observation = render(mirrored())
    assert guard(tmp_path, capsys, observation, no_vms(), [bad]) == [refusal]
    assert breaches(observation, {"actions": [bad]}) != []


def test_a_plan_with_an_action_on_the_protected_set_is_refused_whole(monkeypatch):
    bad = {"action": "delete_partition", "target": "x", "at": part_at(A, 2, 4096), "devs": [A2]}
    monkeypatch.setattr(Planner, "_held_changes", lambda planner: planner.actions.append(bad))
    result = plan(built(), declared(VMS_DECL))
    assert (result["errors"], result["actions"]) == (
        [f"delete_partition x reaches {A2}, which is protected; nothing was planned"],
        [],
    )


def test_the_guard_passes_a_plan_that_only_touches_other_drives(tmp_path, capsys):
    bad = {"action": "wipe_drive", "target": B, "drive": B, "device": f"/dev/disk/by-id/{B}"}
    assert guard(tmp_path, capsys, render(built()), declared(), [bad]) == []


# Observing: the follow-up commands


def first_round(observation):
    """The observation's first round: the static keys and the drives' own."""
    keep = (
        "lsblk",
        "findmnt",
        "fstab",
        "crypttab",
        "pvs",
        "pvs-all",
        "vgs",
        "lvs",
        "pvs-segments",
        "mdadm-examine",
        "mdstat",
        "domains",
    )
    return {
        "commands": {
            k: v
            for k, v in observation["commands"].items()
            if k in keep or k.split(":")[0] in ("resolve", "sfdisk", "md-member")
        }
    }


def run_probes(probes, full):
    return {p["key"]: full["commands"][p["key"]] for p in probes}


def test_the_probes_name_every_follow_up_command_in_two_rounds_and_the_vm_disks_after_them():
    sc = cloned(hdd_built(built()), B)
    sc["domains"] = {"web": [{"dev": "/dev/data/disk"}, {"pool": "vms", "volume": "x"}]}
    full = render(sc)
    first = first_round(full)
    second = {"commands": {**first["commands"], **run_probes(storage_probes(first, {}), full)}}
    third = {"commands": {**second["commands"], **run_probes(storage_probes(second, {}), full)}}
    third["commands"].update(run_probes(storage_vm_probes(third, {}), full))
    listed = {f"table:{os.path.basename(d['dev'])}" for d in sc["drives"].values()}
    assert sorted(third["commands"]) == sorted(set(full["commands"]) - listed)
    assert not [p for p in storage_probes(first, {}) if p["key"].startswith("luks-dump:")]


def test_each_probe_runs_the_command_its_key_names():
    full = render(hdd_built(built()))
    probes = {p["key"]: p["argv"] for p in storage_probes(full, {})}
    assert probes["mdadm-detail:md127"] == ["mdadm", "--detail", "--export", "/dev/md127"]
    assert probes["md-degraded:md127"] == ["cat", "/sys/block/md127/md/degraded"]
    assert probes[f"crypt-status:luks-{DATA_LUKS}"] == ["cryptsetup", "status", f"luks-{DATA_LUKS}"]
    assert probes["wipefs:nvme0n1p4"] == ["wipefs", "--json", "--output", "TYPE,UUID", A4]
    assert probes["luks-dump:nvme1n1"] == ["cryptsetup", "luksDump", "/dev/nvme1n1"]
    assert "wipefs:system-root" not in probes
    assert "table:nvme1n1" not in probes
    probes = {p["key"]: p["argv"] for p in storage_probes(render(cloned(built(), B)), {})}
    assert probes["table:sdz"] == ["sfdisk", "--json", USB]


@pytest.mark.parametrize(
    "key, result",
    [
        ("lsblk", {"rc": 1, "stdout": ""}),
        ("lsblk", {"rc": 0, "stdout": " "}),
        ("lsblk", {"rc": 0, "stdout": "not json"}),
        ("domains", {"rc": 127, "stdout": ""}),
    ],
    ids=["lsblk fails", "lsblk prints nothing", "lsblk not json", "no libvirt"],
)
def test_the_probes_name_nothing_a_failed_listing_doesnt_show(key, result):
    sc = built()
    sc["domains"] = {"web": []}
    obs = render(sc)
    obs["commands"][key] = result
    probes = [p["key"].split(":")[0] for p in storage_probes(obs, {})]
    assert ("wipefs" in probes, "dumpxml" in probes) == (key != "lsblk", key != "domains")


def test_vm_probes_name_each_block_disks_device_and_skip_volumes_and_unreadable_definitions():
    sc = built()
    sc["domains"] = {"web": [{"pool": "vms", "volume": "x"}, {"dev": "/dev/data/disk"}], "db": [{"dev": DEV_B}]}
    obs = render(sc)
    obs["commands"]["dumpxml:db"]["rc"] = 1
    obs["commands"]["dumpxml:bad"] = {"rc": 0, "stdout": "<domain"}
    assert storage_vm_probes(obs, {}) == [
        {
            "key": "vm-disk:web:vdb",
            "argv": ["lsblk", "--nodeps", "--noheadings", "--paths", "--output", "NAME", "/dev/data/disk"],
        }
    ]


def test_the_drive_commands_resolve_read_the_table_and_the_superblock_of_each_drive():
    assert storage_drive_commands([A]) == [
        {"key": f"resolve:{A}", "argv": ["readlink", "-e", f"/dev/disk/by-id/{A}"]},
        {"key": f"sfdisk:{A}", "argv": ["sfdisk", "--json", f"/dev/disk/by-id/{A}"]},
        {"key": f"md-member:{A}", "argv": ["mdadm", "--examine", "--export", f"/dev/disk/by-id/{A}"]},
    ]


def test_collecting_keeps_each_commands_exit_code_and_output_and_adds_to_an_observation():
    results = [
        {"item": {"key": "lsblk"}, "rc": 0, "stdout": "{}", "stderr": "x"},
        {"item": {"key": "domains"}, "rc": 127},
    ]
    assert storage_collect(results, {"commands": {"vgs": {"rc": 0, "stdout": "v"}}}) == {
        "commands": {
            "vgs": {"rc": 0, "stdout": "v"},
            "lsblk": {"rc": 0, "stdout": "{}"},
            "domains": {"rc": 127, "stdout": ""},
        }
    }
    assert storage_collect([]) == {"commands": {}}


LUKS1_DUMP = (
    "LUKS header information for /dev/nvme1n1\n\nVersion:       \t1\nCipher name:   \taes\nPayload offset:\t4096\n"
    "MK bits:       \t512\nMK digest:     \t3a 1f 00\nMK salt:       \t3a 1f 00\nMK iterations: \t1000\n"
    f"UUID:          \t{DATA_LUKS}\n\nKey Slot 0: ENABLED\n\tIterations:  \t1000\n\tSalt:        \t3a 1f 00\n"
    "\tKey material offset:\t8\nKey Slot 1: DISABLED\n"
)


def test_a_saved_luks1_header_keeps_no_salt_digest_or_key_slot():
    obs = render(built())
    obs["commands"]["luks-dump:nvme1n1"]["stdout"] = LUKS1_DUMP
    kept = storage_dump_safe(obs)["commands"]["luks-dump:nvme1n1"]["stdout"]
    assert f"UUID:          \t{DATA_LUKS}" in kept
    assert not re.search(r"(?i)salt|digest|key slot|key material|iterations", kept)


def test_the_saved_observation_keeps_only_a_luks_headers_uuid_label_and_data_segment_and_still_plans_the_same():
    obs = render(built())
    obs["commands"]["luks-dump:nvme1n1"]["stdout"] += "\tSalt:  3a 1f 00\n"
    safe = storage_dump_safe(obs)
    assert safe["commands"]["luks-dump:nvme1n1"]["stdout"] == (
        f"LUKS header information\nVersion:       \t2\nUUID:          \t{DATA_LUKS}\nLabel:         \tdata\n"
        "Data segments:\n  0: crypt\n\toffset: 16777216 [bytes]\n\tlength: (whole device)\n\tsector: 4096 [bytes]\n"
    )
    assert safe["commands"]["lsblk"] == obs["commands"]["lsblk"]
    assert storage_plan(safe, declared()) == storage_plan(obs, declared())


# What the role's other steps take from the observation


def test_prepare_names_the_luks_volumes_the_run_keeps_and_whether_each_is_open():
    sc = built()
    sc["drives"][B]["content"]["luks"]["open"] = False
    assert storage_prepare(render(sc), declared()) == [
        {"vg": "data", "device": DEV_B, "at": DATA_AT["on"], "uuid": DATA_LUKS, "label": "data", "open": False},
        {"vg": "vms", "device": A4, "at": VMS_AT["on"], "uuid": VMS_LUKS, "label": "vms", "open": True},
    ]


@pytest.mark.parametrize(
    "data, vms",
    [
        (("data", {"on": B}), ("vms", {"on": A, "size_gib": 100})),
        (("store", {"on": B, "encrypted": True}), VMS_DECL),
        (("data", {"on": C, "encrypted": True}), VMS_DECL),
    ],
    ids=["unencrypted", "renamed", "moved to a drive not observed"],
)
def test_prepare_never_names_a_luks_volume_the_run_will_erase(data, vms):
    expected = ["vms"] if vms[1].get("encrypted") else []
    assert [p["vg"] for p in storage_prepare(render(built()), declared(vms, data))] == expected


@pytest.mark.parametrize(
    "array",
    [{}, {"dev": "/dev/md126", "name": "rescue:hdd"}, {"name": "hdd", "examine_name": False}],
    ids=["as made", "assembled under another name", "listed without a name"],
)
def test_prepare_finds_an_arrays_luks_volume_whatever_it_assembled_as(array):
    sc = hdd_built()
    sc["arrays"]["hdd"].update(array)
    assert storage_prepare(render(sc), hdd_declared()) == [
        {
            "vg": "hdd",
            "device": array.get("dev", HDD_MD),
            "at": holding(HDD_AT, "crypto_LUKS", HDD_LUKS),
            "uuid": HDD_LUKS,
            "label": "hdd",
            "open": True,
        }
    ]


def test_prepare_finds_a_mirrors_luks_volume_on_the_system_array():
    members = [holding(part_at(d, 5, VMS_PART_START), "linux_raid_member", member_uid(VMS_MD)) for d in (H1, H2)]
    at = holding({"array": VMS_MD, "members": members}, "crypto_LUKS", VMS_LUKS)
    assert storage_prepare(render(mirror_built()), mirror_declared()) == [
        {"vg": "vms", "device": "/dev/md127", "at": at, "uuid": VMS_LUKS, "label": "vms", "open": True}
    ]


def second_hdd(sc, *drives):
    """Another host's array hdd, on drives of its own, that holds a closed LUKS volume labelled hdd too."""
    for i, did in enumerate(drives):
        sc["drives"][did] = {"dev": f"/dev/sd{'ef'[i]}", "size": 1024 * GIB, "content": {"md": "other"}}
    sc["arrays"]["other"] = {"dev": "/dev/md126", "name": "otherhost:hdd"}
    sc["arrays"]["other"]["content"] = data_luks(label="hdd", uuid=VMS_LUKS, open=False)
    return sc


def second_vms_mirror(sc):
    """Another host's array vms, on two whole drives beside the mirrored system's, with a closed LUKS volume."""
    for did, dev in (("ata-E", "/dev/sde"), ("ata-F", "/dev/sdf")):
        sc["drives"][did] = {"dev": dev, "size": 1024 * GIB, "content": {"md": "other"}}
    sc["arrays"]["other"] = {"dev": "/dev/md126", "name": "otherhost:vms"}
    sc["arrays"]["other"]["content"] = data_luks(label="vms", uuid=DATA_LUKS, open=False)
    return sc


def with_its_uuid(sc, key, running=False):
    """A scenario whose array on other drives has the UUID of its array key, which is assembled only when running."""
    sc["arrays"]["other"]["uuid"] = sc["arrays"][key].get("uuid", md_uid(key, "md"))
    if not running:
        del sc["arrays"][key]["dev"]
    return sc


def on_drives(decl, *more):
    decl["hardware_drives"] += more
    return decl


def two_vms_slices(sc):
    """built() with a second partition of A named vms, that holds a LUKS volume labelled vms."""
    twin = dict(vms_part(size=20 * GIB // 512, uuid=HDD_LUKS, open=False), n=5, start=85987328 + 100 * GIB // 512)
    sc["drives"][A]["partitions"].append(twin)
    return sc


def another_arrays_drive(sc):
    """hdd_built() whose D is a drive of another host's array hdd, with C's array running without its second drive."""
    sc["arrays"]["hdd"]["degraded"] = 1
    sc["drives"][D]["content"] = {"md": "other"}
    sc["arrays"]["other"] = {"dev": "/dev/md126", "name": "otherhost:hdd", "degraded": 1}
    sc["arrays"]["other"]["content"] = data_luks(label="hdd", uuid=VMS_LUKS, open=False)
    return sc


def hdd_with_a_third_member(sc):
    """hdd_built() with a drive in its array that the host file doesn't give it."""
    sc["drives"]["ata-E"] = {"dev": "/dev/sde", "size": 1024 * GIB, "content": {"md": "hdd"}}
    return sc


def one_scan_line(sc):
    """A scenario whose arrays with the UUID of vms are one line of mdadm's scan, with the members of all of them."""
    lines = render(sc)["commands"]["mdadm-examine"]["stdout"].split("ARRAY ")
    same = [x for x in lines if VMS_MD in x]
    members = ",".join(x.strip().split("devices=")[-1] for x in same)
    line = f"/dev/md/vms  level=raid1 metadata=1.2 num-devices=2 UUID={VMS_MD} name=host:vms\n   devices={members}\n"
    return edit(sc, "mdadm-examine", "ARRAY ".join([x for x in lines if x not in same] + [line]))


def vms_mirror_split(sc):
    """A mirrored host whose array vms runs twice, once on each half, with its LUKS volume closed."""
    sc["arrays"]["vms"]["content"]["luks"]["open"] = False
    sc["drives"][H2]["partitions"][-1]["content"] = {"md": "half"}
    sc["arrays"]["vms"]["degraded"] = 1
    sc["arrays"]["half"] = dict(sc["arrays"]["vms"], dev="/dev/md126", name="host:vms")
    return one_scan_line(sc)


def vms_with_another_type(sc):
    sc["drives"][A]["partitions"][-1]["type"] = LINUX
    return sc


@pytest.mark.parametrize(
    "sc, decl, devices",
    [
        (
            lambda: second_hdd(hdd_built(), "ata-E", "ata-F"),
            lambda: on_drives(hdd_declared(), "ata-E", "ata-F"),
            [HDD_MD],
        ),
        (
            lambda: second_vms_mirror(mirror_built()),
            lambda: on_drives(mirror_declared(), "ata-E", "ata-F"),
            ["/dev/md127"],
        ),
        (
            lambda: with_its_uuid(second_hdd(hdd_built(), "ata-E", "ata-F"), "hdd"),
            lambda: on_drives(hdd_declared(), "ata-E", "ata-F"),
            [],
        ),
        (
            lambda: edit(with_its_uuid(second_hdd(hdd_built(), "ata-E", "ata-F"), "hdd"), "mdadm-examine", ""),
            lambda: on_drives(hdd_declared(), "ata-E", "ata-F"),
            [],
        ),
        (
            lambda: with_its_uuid(second_hdd(hdd_built(), "ata-E", "ata-F"), "hdd", running=True),
            lambda: on_drives(hdd_declared(), "ata-E", "ata-F"),
            [HDD_MD],
        ),
        (
            lambda: one_scan_line(with_its_uuid(second_vms_mirror(mirror_built()), "vms")),
            lambda: on_drives(mirror_declared(), "ata-E", "ata-F"),
            [],
        ),
        (lambda: hdd_with_a_third_member(hdd_built()), lambda: on_drives(hdd_declared(), "ata-E"), []),
        (lambda: another_arrays_drive(hdd_built()), hdd_declared, []),
        (lambda: vms_mirror_split(mirror_built()), mirror_declared, []),
        (lambda: two_vms_slices(built()), lambda: declared(VMS_DECL), []),
        (lambda: vms_with_another_type(built()), lambda: declared(VMS_DECL), []),
    ],
    ids=[
        "an array on other drives",
        "a mirror off the system drives",
        "the declared UUID running on other drives only",
        "the declared UUID running on other drives only, with an empty scan",
        "the declared UUID running on other drives too",
        "a mirror's UUID running off the system drives only",
        "an array with a member on another drive too",
        "two arrays on the declared drives",
        "one array running twice",
        "two partitions",
        "a partition the plan deletes",
    ],
)
def test_prepare_names_only_the_volume_on_the_one_device_the_plan_chooses(sc, decl, devices):
    assert [p["device"] for p in storage_prepare(render(sc()), decl())] == devices


def hdd_without_d(sc):
    """hdd_built() with D dead: the array runs on C, and D's name leads nowhere."""
    del sc["drives"][D]
    sc["arrays"]["hdd"]["degraded"] = 1
    for k in ("resolve", "sfdisk", "md-member"):
        edit(sc, f"{k}:{D}", {"rc": 1, "stdout": ""})
    return sc


def hdd_with_blank_d(sc):
    """hdd_built() with D replaced by a blank drive."""
    sc["drives"][D] = {"dev": DEV_D, "size": 1024 * GIB}
    sc["arrays"]["hdd"]["degraded"] = 1
    return sc


def vms_partition_copied(sc):
    """mirror_built() with H2 replaced: its table is copied from H1, and its vms partition isn't in the array yet."""
    sc["drives"][H2]["partitions"][-1]["content"] = None
    sc["arrays"]["vms"]["degraded"] = 1
    return sc


@pytest.mark.parametrize(
    "sc, decl, device",
    [
        (lambda: hdd_without_d(hdd_built()), hdd_declared, HDD_MD),
        (lambda: hdd_with_blank_d(hdd_built()), hdd_declared, HDD_MD),
        (lambda: gone(mirror_built()), mirror_declared, "/dev/md127"),
        (lambda: blank_h2(), mirror_declared, "/dev/md127"),
        (lambda: vms_partition_copied(mirror_built()), mirror_declared, "/dev/md127"),
    ],
    ids=[
        "a data drive gone",
        "a data drive replaced",
        "a system drive gone",
        "a system drive replaced",
        "a system drive partitioned again",
    ],
)
def test_prepare_still_names_the_volume_of_an_array_that_misses_a_drive(sc, decl, device):
    assert [p["device"] for p in storage_prepare(render(sc()), decl())] == [device]


def test_prepare_names_nothing_for_volume_groups_without_luks():
    assert storage_prepare(render(plain_built()), plain_declared()) == []


def test_prepare_and_reprobe_name_nothing_from_an_observation_missing_a_key():
    obs = render(edit(built(), "lsblk", None))
    assert (storage_prepare(obs, declared()), storage_reprobe(obs, declared())) == ([], [])


def test_reprobe_names_the_drives_partitions_arrays_and_luks_mappings_on_the_host_files_drives_never_a_logical_volume():
    sc = hdd_built(built())
    sc["unlisted"] = {"usb-Z": {"dev": "/dev/sdz", "size": 8 * GIB, "content": {"fs": "ext4"}}}
    assert storage_reprobe(render(sc), hdd_declared()) == sorted(
        [DEV_A, A1, A2, A3, A4, DEV_B, DEV_C, DEV_D, HDD_MD, ROOT_MAPPER, VMS_MAPPER, DATA_MAPPER, HDD_MAPPER]
    )


def esc(s):
    return s.replace("-", "\\x2d")


def test_wiring_lists_the_crypttab_lines_the_units_libvirt_waits_for_and_the_roots_luks_uuid():
    assert storage_wiring(render(built()), declared()) == {
        "errors": [],
        "crypttab": [
            f"luks-{DATA_LUKS} UUID={DATA_LUKS} /etc/luks/data.key luks,nofail,x-systemd.device-timeout=90s",
            f"luks-{VMS_LUKS} UUID={VMS_LUKS} /etc/luks/vms.key luks,nofail,x-systemd.device-timeout=90s",
        ],
        "units": [
            f"systemd-cryptsetup@{esc('luks-' + DATA_LUKS)}.service",
            f"systemd-cryptsetup@{esc('luks-' + VMS_LUKS)}.service",
        ],
        "mdadm": [],
        "luks": [
            {"vg": "data", "at": DATA_AT["on"], "uuid": DATA_LUKS},
            {"vg": "vms", "at": VMS_AT["on"], "uuid": VMS_LUKS},
        ],
        "arrays": False,
        "root_luks_uuid": ROOT_LUKS,
        "root_luks_device": A3,
        "root_md_uuid": None,
        "omit_mdraid": False,
    }


def test_wiring_gives_an_arrays_mdadm_line_and_device_units_for_unencrypted_volume_groups():
    sc = hdd_plain()
    sc["drives"][A]["partitions"].append(dict(vms_part(), type=T_LVM, content={"pv": {"vg": "vms"}}))
    sc["drives"][B]["content"] = {"pv": {"vg": "data"}}
    decl = hdd_plain_declared()
    decl["storage"]["volume_groups"].update(vms={"on": A, "size_gib": 100}, data={"on": B})
    w = storage_wiring(render(sc), decl)
    u = md_uid("hdd", "md")
    assert (w["errors"], w["crypttab"], w["luks"]) == ([], [], [])
    assert w["mdadm"] == [f"ARRAY /dev/md/hdd metadata=1.2 UUID={u} name=host:hdd"]
    assert w["units"] == [
        f"dev-disk-by\\x2did-{esc(B)}.device",
        f"dev-disk-by\\x2did-md\\x2duuid\\x2d{u}.device",
        f"dev-disk-by\\x2dpartuuid-{esc(uid(A, 4, 'part'))}.device",
    ]
    assert (w["arrays"], w["omit_mdraid"], w["root_md_uuid"]) == (True, True, None)


def test_a_host_with_a_degraded_data_array_is_wired_as_a_whole_one():
    sc = hdd_built()
    sc["arrays"]["hdd"]["degraded"] = 1
    assert storage_wiring(render(sc), hdd_declared()) == storage_wiring(render(hdd_built()), hdd_declared())


@pytest.mark.parametrize("sc", [mirror_built, lambda: gone(mirror_built())], ids=["whole", "degraded"])
def test_wiring_of_a_mirrored_host_keeps_md_in_the_initramfs_and_names_the_roots_array(sc):
    w = storage_wiring(render(sc()), mirror_declared())
    assert w["errors"] == []
    assert w["mdadm"] == [f"ARRAY /dev/md/vms metadata=1.2 UUID={VMS_MD} name=host:vms"]
    assert (w["arrays"], w["omit_mdraid"], w["root_md_uuid"]) == (True, False, md_uid("2", "md"))
    assert (w["root_luks_device"], w["root_luks_uuid"]) == ("/dev/md2", MIRROR_ROOT_LUKS)


def test_wiring_of_an_unencrypted_mirror_waits_for_its_array():
    sc = mirror_built()
    sc["arrays"]["vms"]["content"] = {"pv": {"vg": "vms"}}
    w = storage_wiring(render(sc), mirror_declared(("vms", {"on": "system", "size_gib": 20})))
    assert w["units"] == [f"dev-disk-by\\x2did-md\\x2duuid\\x2d{VMS_MD}.device"]


def test_wiring_of_an_unencrypted_root_names_no_root_luks_volume():
    sc = plain_root()
    sc["drives"][A]["partitions"].append(dict(vms_part(), type=T_LVM, content={"pv": {"vg": "vms"}}))
    decl = with_vgs(declared(), vms={"on": A, "size_gib": 100})
    decl["storage"]["system"]["encrypted"] = False
    w = storage_wiring(render(sc), decl)
    assert (w["errors"], w["root_luks_device"], w["root_luks_uuid"]) == ([], None, None)


@pytest.mark.parametrize(
    "sc, error",
    [
        (
            host,
            "after the run, the plan still has actions: create_partition vms, format_luks data, format_luks vms, "
            "open_luks data, open_luks vms, create_vg data, create_vg vms",
        ),
        (
            lambda: edit(built(), "lsblk", None),
            "the observation has no lsblk (lsblk --json --bytes --paths -o NAME,TYPE,SIZE,PKNAME,START,LOG-SEC,MOUNTPOINTS)",
        ),
    ],
    ids=["actions left", "refused"],
)
def test_wiring_fails_when_the_host_still_differs_from_the_host_file_after_the_run(sc, error):
    w = storage_wiring(render(sc()), declared())
    assert (w["errors"], w["crypttab"], w["units"]) == ([error], [], [])


@pytest.mark.parametrize(
    "path, unit",
    [("/.x/a.b_c:d é/", "\\x2ex-a.b_c:d\\x20\\xe9"), ("/dev/.x", "dev-.x")],
    ids=["a leading dot and non-ascii", "a dot inside"],
)
def test_systemd_escape_escapes_as_systemd_escape_path_does(path, unit):
    assert systemd_escape_path(path) == unit


# Showing the plan


@pytest.mark.parametrize(
    "action, facts, absent",
    [
        ({"action": "wipe_drive", "target": B, "holds": ["ext4", "partition 1"]}, ["ext4", "partition 1"], []),
        ({"action": "wipe_drive", "target": B, "holds": []}, ["nothing"], []),
        (
            {"action": "create_partition", "target": "vms", "number": 4, "drive": A, "start": 2048, "end": 4095},
            ["4", A, "2048", "4095"],
            ["GPT"],
        ),
        (
            {"action": "create_partition", "target": "vms", "number": 4, "drive": A, "start": 2048, "end": 4095}
            | {"new_table": True},
            ["4", A, "2048", "4095", "new GPT"],
            [],
        ),
        ({"action": "resize_partition", "target": "vms", "direction": "grow", "end": 99}, ["grow", "99"], []),
        ({"action": "resize_luks", "target": "vms", "direction": "shrink", "size": 8}, ["shrink", "8 sectors"], []),
        ({"action": "resize_luks", "target": "vms", "direction": "grow", "size": None}, ["grow", "fill"], []),
        ({"action": "resize_pv", "target": "vms", "direction": "shrink", "size": 8}, ["shrink", "8 bytes"], []),
        ({"action": "pvmove", "target": "vms", "source": "5-9", "dest": ["0-1", "3-5"]}, ["5-9", "0-1", "3-5"], []),
        (
            {"action": "format_luks", "target": "vms", "at": part_at(A, 4, 2048), "replaces": ["ext4"]},
            [f"partition 4 of {A}", "replaces ext4"],
            [],
        ),
        ({"action": "format_luks", "target": "vms", "at": {"drive": B}, "replaces": []}, [B], ["replaces"]),
        (
            {"action": "create_vg", "target": "vms", "at": {"array": "0:1", "members": []}, "replaces": ["ext4"]},
            ["the array 0:1", "replaces ext4"],
            ["LUKS"],
        ),
        (
            {"action": "create_vg", "target": "vms", "at": {"mapper": None, "on": part_at(A, 4, 2048)}},
            [f"the LUKS volume on partition 4 of {A}"],
            [],
        ),
        ({"action": "remove_vg", "target": "vms"}, [], []),
    ],
    ids=[
        "a wipe names what it destroys",
        "a wipe of an empty drive says so",
        "a partition's place",
        "a partition on a new table",
        "a grow's end",
        "a shrink's size in sectors",
        "a grow to fill",
        "a shrink's size in bytes",
        "a move's extents",
        "a format names what it replaces",
        "a format on a blank device",
        "a volume group on its device",
        "a volume group on a LUKS volume still to open",
        "an action with nothing more to say",
    ],
)
def test_each_action_is_shown_in_one_line_with_what_the_operator_needs_to_check(action, facts, absent):
    line = storage_describe(action)
    assert line.startswith(f"{action['action']} {action['target']}") and "\n" not in line
    assert [f for f in facts if f not in line] == []
    assert [a for a in absent if a in line] == []


def test_the_erasing_actions_are_listed_apart_and_the_rest_left_out():
    actions = [
        {"action": "wipe_drive", "target": "sdb", "holds": ["vms"]},
        {"action": "remove_vg", "target": "old"},
        {"action": "erase_luks", "target": "md1"},
        {"action": "delete_partition", "target": "sda3"},
        {"action": "retire_pool", "target": "old"},
        {"action": "stop_array", "target": "md5"},
        {"action": "format_luks", "target": "md2", "at": {"drive": B}, "replaces": ["an ext4 file system"]},
        {"action": "format_luks", "target": "md3", "at": {"drive": B}},
        {"action": "create_partition", "target": "sdc1", "number": 1, "drive": "sdc", "start": 2048, "end": 4096},
        {"action": "close_luks", "target": "md4"},
    ]
    erases = storage_erases(actions)
    assert [line.split()[1] for line in erases] == ["sdb", "old", "md1", "sda3", "old", "md5", "md2"]
    assert "holds vms" in erases[0] and "replaces an ext4 file system" in erases[6]


# Two devices with one identity: a cloned drive, or a partition table copied to another one


USB = "/dev/sdz"


def cloned(sc, did, key="unlisted", name="usb-Z", only=None):
    """A scenario with an idle copy of one of its drives, or of one partition of it, off the host file's drives unless told."""
    copy_of = copy.deepcopy(sc["drives"][did])
    copy_of["dev"] = USB
    if only:
        copy_of["partitions"] = [p for p in copy_of["partitions"] if p["n"] == only]
    for p in copy_of.get("partitions", []):
        p.setdefault("uuid", uid(did, p["n"], "part"))
    for c in [copy_of.get("content")] + [p.get("content") for p in copy_of.get("partitions", [])]:
        if c:
            c.pop("mount", None)
            if "luks" in c:
                c["luks"]["open"] = False
    sc.setdefault(key, {})[name] = copy_of
    return sc


def twin_partition(sc, did, n, dev=USB):
    """A scenario with an empty partition that has the GUID of partition n of a drive, alone on a drive it doesn't list."""
    p = next(p for p in sc["drives"][did]["partitions"] if p["n"] == n)
    guid = p.setdefault("uuid", uid(did, n, "part"))
    sc["unlisted"] = {"usb-Z": {"dev": dev, "size": 512 * GIB, "partitions": [{"n": 1, "start": 2048, "size": 4096}]}}
    sc["unlisted"]["usb-Z"]["partitions"][0]["uuid"] = guid
    return sc


DATA_DECL = ("data", {"on": B, "encrypted": True})
ON_USB = f"{USB}, which isn't in hardware.drives"
NO_VMS = declared(("data", {"on": B, "encrypted": True}))


def test_a_cloned_drive_leaves_a_run_that_changes_nothing_alone_and_is_named_in_its_notes():
    result = plan(cloned(built(), B))
    assert (result["errors"], result["actions"]) == ([], [])
    [note] = result["notes"]
    assert note.startswith(f"{DEV_B} (on {B}) and {USB} (on {ON_USB}) have the same LUKS UUID {DATA_LUKS}. Nothing")


@pytest.mark.parametrize(
    "decl",
    [NO_VMS, declared(("vms", {"on": A, "size_gib": 200, "encrypted": True}), DATA_DECL)],
    ids=["removed", "resized"],
)
def test_a_volume_group_whose_drive_has_a_clone_is_not_changed_and_both_are_named(decl):
    [refusal] = errors(cloned(built(), A, only=4), decl)
    same = f"LUKS UUID {VMS_LUKS} and partition GUID {uid(A, 4, 'part')}"
    assert refusal.startswith(
        f"{A4} (on {A}) and {USB}4 (on {ON_USB}) have the same {same}, and the plan would change one"
    )


def test_a_clone_of_the_system_drive_is_refused_even_when_nothing_changes_as_the_next_boot_may_start_it():
    refusals = errors(cloned(built(), A))
    assert refusals[0].startswith("/boot in /etc/fstab (UUID=")
    assert [r.split(" have the same ")[0] for r in refusals[1:]] == [
        f"{pnode(DEV_A, n)} (on {A}) and {USB}{n} (on {ON_USB})" for n in (1, 2, 3, 4)
    ]


def test_a_partition_with_the_guid_of_another_drives_is_not_deleted():
    [refusal] = errors(twin_partition(built(), A, 4), NO_VMS)
    assert refusal.startswith(
        f"{A4} (on {A}) and {USB}1 (on {ON_USB}) have the same partition GUID {uid(A, 4, 'part')}"
    )
    assert "and the plan would change one (remove_vg vms): " in refusal


def test_two_partitions_of_one_drive_with_one_guid_are_not_deleted():
    sc = built()
    guid = sc["drives"][A]["partitions"][3]["uuid"] = uid(A, 4, "part")
    sc["drives"][A]["partitions"].append({"n": 5, "start": 600000000, "size": 1000000, "name": "old", "uuid": guid})
    [refusal] = errors(sc, NO_VMS)
    assert refusal.startswith(f"{A4} (on {A}) and {pnode(DEV_A, 5)} (on {A}) have the same partition GUID {guid}")


def test_a_clone_of_one_drive_doesnt_stop_a_change_on_another():
    result = plan(cloned(built(), B), NO_VMS)
    assert result["errors"] == []
    assert steps(result)[-1] == f"delete_partition {A}:4"
    assert len(result["notes"]) == 1


def test_a_clone_listed_in_hardware_drives_is_not_wiped_as_undeclared():
    decl = declared(hardware_drives=[A, B, C])
    refusals = errors(cloned(built(), B, "drives", C), decl)
    assert [r for r in refusals if r.startswith(f"{DEV_B} (on {B}) and {USB} (on {C}) have the same LUKS UUID")] != []


def test_a_new_partition_whose_guid_another_drive_already_has_is_not_made():
    sc = host()
    guid = uid_of(plan(sc), "create_partition")
    old = {"n": 4, "start": 85987328, "size": 2048, "uuid": guid}
    sc["unlisted"] = {"usb-Z": {"dev": USB, "size": 512 * GIB, "partitions": [old]}}
    [refusal] = errors(sc)
    assert refusal.startswith(
        f"create_partition vms would give the partition GUID {guid}, which {USB}4 (on {ON_USB}) already has"
    )


def test_a_partition_made_again_where_the_plan_deletes_it_may_take_its_guid():
    sc = host()
    guid = uid_of(plan(sc), "create_partition")
    size = 100 * GIB // 512
    old = {"n": 4, "start": 85987328, "size": size, "type": LINUX, "name": "", "uuid": guid}
    sc["drives"][A]["partitions"].append(old)
    result = plan(sc)
    assert result["errors"] == []
    assert steps(result)[:2] == [f"delete_partition {A}:4", "create_partition vms"]


def test_a_new_array_whose_uuid_another_drive_already_has_is_not_made():
    sc = hdd_host()
    uuid = next(a["uuid"] for a in plan(sc, hdd_declared())["actions"] if a["action"] == "create_array")
    sc["unlisted"] = {"usb-Z": {"dev": USB, "size": 1024 * GIB, "content": {"md": "old"}}}
    sc["arrays"] = {"old": {"uuid": uuid}}
    [refusal] = errors(sc, hdd_declared())
    assert refusal.startswith(
        f"create_array hdd would give the array UUID {uuid}, which {USB} (on {ON_USB}) already has"
    )


def test_a_partition_only_the_table_has_still_counts_as_a_copy():
    sc = twin_partition(built(), A, 4)
    sc["unlisted"]["usb-Z"]["partitions"][0]["kernel_missing"] = True
    [refusal] = errors(sc, NO_VMS)
    assert refusal.startswith(
        f"{A4} (on {A}) and partition 1 of {USB} (on {ON_USB}) have the same partition GUID {uid(A, 4, 'part')}, and the plan "
        "would change one (remove_vg vms): "
    )


def test_a_new_partition_whose_guid_only_a_table_has_is_not_made():
    sc = host()
    guid = uid_of(plan(sc), "create_partition")
    old = {"n": 4, "start": 85987328, "size": 2048, "uuid": guid, "kernel_missing": True}
    sc["unlisted"] = {"usb-Z": {"dev": USB, "size": 512 * GIB, "partitions": [old]}}
    [refusal] = errors(sc)
    assert f"which partition 4 of {USB} (on {ON_USB}) already has" in refusal


VMS_ONLY = declared(("vms", {"on": A, "encrypted": True}))
PLAIN_DATA = {"pv": {"vg": "data", "lvs": []}}
DATA_PV = lvm_uid(B, "pv")


def plain_data():
    """built(), with data the physical volume itself on B."""
    sc = built()
    sc["drives"][B]["content"] = copy.deepcopy(PLAIN_DATA)
    return sc


def beside(sc, *signs):
    """A scenario with an unpartitioned drive off the host file on which wipefs finds these signatures."""
    sc["unlisted"] = {"usb-Z": {"dev": USB, "size": 512 * GIB}}
    if ("crypto_LUKS", DATA_LUKS) in signs:
        dump = render(built())["commands"]["luks-dump:" + os.path.basename(DEV_B)]
        edit(sc, "luks-dump:sdz", dump)
    return edit(sc, "wipefs:sdz", wipefs(*signs))


@pytest.mark.parametrize(
    "sc, sign, what",
    [
        (built, ("crypto_LUKS", DATA_LUKS), f"LUKS UUID {DATA_LUKS}"),
        (plain_data, ("LVM2_member", DATA_PV), f"physical volume UUID {DATA_PV}"),
    ],
    ids=["LUKS", "physical volume"],
)
@pytest.mark.parametrize("more", [[], [("ext4", "f0000000-0000-4000-8000-000000000001")]], ids=["alone", "beside ext4"])
def test_every_luks_and_physical_volume_signature_on_another_drive_counts_as_a_copy(sc, sign, what, more):
    [refusal] = errors(beside(sc(), sign, *more), VMS_ONLY)
    assert refusal.startswith(f"{DEV_B} (on {B}) and {USB} (on {ON_USB}) have the same {what}, and the plan would")


def test_one_device_with_its_header_twice_is_not_a_copy():
    sc = beside(built(), ("crypto_LUKS", HDD_LUKS), ("crypto_LUKS", HDD_LUKS))
    assert plan(sc, VMS_ONLY)["notes"] == plan(built(), VMS_ONLY)["notes"]


def test_a_members_signature_off_its_array_counts_as_a_copy_though_mdadms_scan_omits_it():
    array = md_uid("hdd", "md")
    sc = beside(hdd_built(), ("linux_raid_member", member_uid(array)))
    same = f"{DEV_C} (on {C}) and {DEV_D} (on {D}) and {USB} (on {ON_USB}) have the same array UUID {array}"
    [note] = plan(sc, hdd_declared())["notes"]
    assert note.startswith(f"{same}. Nothing on them changes this run")
    [refusal] = errors(sc, declared(hardware_drives=[A, B, C, D]))
    assert refusal.startswith(f"{same}, and the plan would change one (")


def test_a_stopped_array_with_a_copied_member_that_mdadm_lists_is_not_removed():
    sc = hdd_built()
    sc["arrays"]["hdd"]["dev"] = None
    sc["unlisted"] = {"usb-Z": {"dev": USB, "size": 1024 * GIB, "content": {"md": "hdd"}}}
    assert errors(sc, declared(hardware_drives=[A, B, C, D])) == [
        f"the md array host:hdd has members outside hardware.drives ({USB}): remove it by hand"
    ]


def test_what_an_arrays_members_show_of_its_content_is_not_a_copy():
    sc = hdd_built()
    member = ("linux_raid_member", member_uid(md_uid("hdd", "md")))
    for disk in (DEV_C, DEV_D):
        edit(sc, "wipefs:" + os.path.basename(disk), wipefs(member, ("crypto_LUKS", HDD_LUKS)))
    observation = Observation(render(sc), hdd_declared())
    assert observation.twins() == {}


def test_a_new_array_whose_uuid_only_a_signature_has_is_not_made():
    uuid = next(a["uuid"] for a in plan(hdd_host(), hdd_declared())["actions"] if a["action"] == "create_array")
    [refusal] = errors(beside(hdd_host(), ("linux_raid_member", member_uid(uuid))), hdd_declared())
    assert refusal.startswith(
        f"create_array hdd would give the array UUID {uuid}, which {USB} (on {ON_USB}) already has"
    )


UNREADABLE = [{"rc": 1, "stdout": ""}, {"rc": 0, "stdout": ""}, {"rc": 0, "stdout": '{"sigs": []}'}]
UNREADABLE_IDS = ["a failure", "nothing", "another shape"]
RESIZED = declared(("vms", {"on": A, "size_gib": 200, "encrypted": True}), DATA_DECL)


@pytest.mark.parametrize("answer", UNREADABLE, ids=UNREADABLE_IDS)
@pytest.mark.parametrize("decl, change", [(VMS_ONLY, "remove_vg data"), (RESIZED, "resize_partition vms")])
def test_nothing_is_removed_or_resized_beside_a_drive_whose_signatures_cant_be_read(answer, decl, change):
    [refusal] = errors(edit(cloned(built(), B), "wipefs:sdz", answer), decl)
    assert refusal.startswith(f"{USB} (on {ON_USB}) can't be read with `wipefs {USB}`, so it may hold a copy of what")
    assert change in refusal and "): detach it, or run the command by hand to see why it fails" in refusal


@pytest.mark.parametrize("answer", UNREADABLE, ids=UNREADABLE_IDS)
@pytest.mark.parametrize("shown_by", ["the kernel's partition", "wipefs"])
def test_nothing_is_removed_beside_a_drive_that_shows_a_table_which_cant_be_read(answer, shown_by):
    sc = edit(twin_partition(built(), A, 4), "table:sdz", answer)
    if shown_by == "wipefs":
        sc["unlisted"]["usb-Z"]["partitions"][0]["kernel_missing"] = True
    else:
        edit(sc, "wipefs:sdz", wipefs())
    [refusal] = errors(sc, NO_VMS)
    assert refusal.startswith(f"{USB} (on {ON_USB}) can't be read with `sfdisk --json {USB}`, so it may hold a copy")


def beside_partitions(label, *parts):
    """built() beside a drive off the host file with these partitions, whose table has that label."""
    sc = built()
    sc["unlisted"] = {"usb-Z": {"dev": USB, "size": 512 * GIB, "table": label, "partitions": list(parts)}}
    return sc


USB1 = {"n": 1, "start": 2048, "size": 4096}
USB2 = {"n": 2, "start": 8192, "size": 4096, "disk_missing": True}
STALE = f"{USB} (on {ON_USB}) can't be read clearly: the kernel has {USB}2, which its partition table doesn't have"


@pytest.mark.parametrize("label", ["gpt", "dos"])
@pytest.mark.parametrize("others", [[], [USB1]], ids=["an empty table", "a table with another partition"])
@pytest.mark.parametrize("decl, change", [(VMS_ONLY, "remove_vg data"), (RESIZED, "resize_partition vms")])
def test_nothing_is_removed_or_resized_beside_a_drive_whose_table_lacks_a_partition_of_the_kernel(
    label, others, decl, change
):
    [refusal] = errors(beside_partitions(label, *copy.deepcopy(others), dict(USB2)), decl)
    assert refusal.startswith(f"{STALE}, so it may hold a copy of what the plan would change (")
    assert change in refusal
    assert refusal.endswith(f"): detach it, or run `blockdev --rereadpt {USB}`, then run again")


def test_a_partitioned_mapping_on_a_drive_off_the_host_file_isnt_taken_for_a_drive_with_an_old_table():
    sc = built()
    sc["unlisted"] = {"usb-Z": {"dev": USB, "size": 8 * GIB, "content": {"luks": {"uuid": HDD_LUKS, "mapper": "usb"}}}}
    obs = render(sc)
    tree = json.loads(obs["commands"]["lsblk"]["stdout"])
    part = {
        "name": "/dev/mapper/usb1",
        "type": "part",
        "size": GIB,
        "start": 2048,
        "log-sec": 512,
        "mountpoints": [None],
    }
    next(d for d in tree["blockdevices"] if d["name"] == USB)["children"][0]["children"] = [part]
    obs["commands"]["lsblk"]["stdout"] = json.dumps(tree)
    obs["commands"]["wipefs:usb1"] = {"rc": 0, "stdout": wipefs()}
    assert plan(observation=obs, decl=NO_VMS)["errors"] == []


def test_a_run_with_nothing_to_remove_goes_on_beside_a_drive_whose_table_lacks_a_partition_of_the_kernel():
    result = plan(beside_partitions("gpt", dict(USB2)))
    assert (result["errors"], result["actions"]) == ([], [])
    assert result["notes"] == [
        f"{STALE}. This run removes and resizes nothing; one that does is refused until {USB} can be read"
    ]


@pytest.mark.parametrize("label, parts", [("gpt", []), ("dos", []), ("gpt", [USB1]), ("dos", [USB1])])
def test_a_drive_whose_table_and_kernel_agree_stops_nothing_and_isnt_mentioned(label, parts):
    result = plan(beside_partitions(label, *copy.deepcopy(parts)), NO_VMS)
    assert (result["errors"], result["notes"]) == ([], plan(built(), NO_VMS)["notes"])
    assert steps(result) == actions(built(), NO_VMS)


def test_a_run_with_nothing_to_remove_goes_on_beside_a_drive_that_cant_be_read_and_says_so():
    failed = {"rc": 1, "stdout": ""}
    sc = edit(edit(twin_partition(built(), A, 4), "wipefs:sdz", failed), "table:sdz", failed)
    result = plan(sc)
    assert (result["errors"], result["actions"]) == ([], [])
    assert result["notes"] == [
        f"{USB} (on {ON_USB}) can't be read with `wipefs {USB}` and `sfdisk --json {USB}`. This run removes and resizes "
        f"nothing; one that does is refused until {USB} can be read"
    ]


def test_a_volume_group_is_made_beside_a_drive_that_cant_be_read():
    sc = host()
    sc["unlisted"] = {"usb-Z": {"dev": USB, "size": 512 * GIB}}
    result = plan(edit(sc, "wipefs:sdz", {"rc": 1, "stdout": ""}))
    assert (result["errors"], len(result["notes"])) == ([], 1)
    assert steps(result) == actions(host())


@pytest.mark.parametrize(
    "size, answer", [(512 * GIB, wipefs()), (0, {"rc": 1, "stdout": ""})], ids=["blank", "no medium"]
)
def test_a_blank_drive_or_an_empty_card_reader_stops_nothing_and_isnt_mentioned(size, answer):
    sc = built()
    sc["unlisted"] = {"usb-Z": {"dev": USB, "size": size}}
    result = plan(edit(sc, "wipefs:sdz", answer), NO_VMS)
    assert (result["errors"], result["notes"]) == ([], plan(built(), NO_VMS)["notes"])
    assert steps(result) == actions(built(), NO_VMS)


def test_a_drive_off_the_host_file_whose_table_wasnt_read_is_refused():
    assert errors(edit(cloned(built(), B), "table:sdz", None))[0] == "the observation has no table:sdz"


def test_a_device_nothing_lasting_names_is_refused_not_named_by_its_kernel_name():
    obs = render(built())
    tree = json.loads(obs["commands"]["lsblk"]["stdout"])
    inside = {"name": "/dev/sr9p1", "type": "part", "size": GIB, "start": 0, "log-sec": 512, "mountpoints": [None]}
    data = next(d for d in tree["blockdevices"] if d["name"] == DEV_B)
    data["children"][0]["children"] = [dict(inside, name=f"{DATA_MAPPER}p1")]
    obs["commands"]["lsblk"]["stdout"] = json.dumps(tree)
    signs = {"signatures": [{"type": "crypto_LUKS", "uuid": HDD_LUKS}] * 2}
    obs["commands"][f"wipefs:luks-{DATA_LUKS}p1"] = {"rc": 0, "stdout": json.dumps(signs)}
    dump = obs["commands"]["luks-dump:nvme1n1"]["stdout"].replace(DATA_LUKS, HDD_LUKS)
    obs["commands"][f"luks-dump:luks-{DATA_LUKS}p1"] = {"rc": 0, "stdout": dump}
    assert any(
        e.startswith(f"{DATA_MAPPER}p1 would be changed, and it isn't a drive in hardware.drives")
        for e in errors(observation=obs, decl=declared(VMS_DECL))
    )


# Finding a planned device again, right before it is written to


def reading(sc, *refs):
    """What a host answers when a step looks up references: the commands storage_resolve asks for, from the raw outputs."""
    full = render(sc)["commands"]
    lsblk = json.loads(full["lsblk"]["stdout"])
    numbers = {}

    def number(node):
        numbers.setdefault(node["name"], f"259:{len(numbers)}")
        node["maj:min"] = numbers[node["name"]]
        for c in node.get("children") or []:
            number(c)

    for d in lsblk["blockdevices"]:
        number(d)
    cmds = {"lsblk": {"rc": 0, "stdout": json.dumps(lsblk)}}
    for ref in refs:
        cmds.update({c["key"]: full[c["key"]] for c in storage_resolve_commands(ref) if c["key"] != "lsblk"})
    for key, c in full.items():
        if key.startswith("wipefs:"):
            name = next(n for n in numbers if os.path.basename(n) == key.split(":", 1)[1])
            cmds["wipefs:" + name] = c
    for p in json.loads(full["pvs-all"]["stdout"])["report"][0]["pv"]:
        cmds["pvs:" + p["pv_uuid"]] = {"rc": 0, "stdout": f"  {numbers[p['pv_name']].replace(':', ' ')}\n"}
    return {"commands": cmds}


@pytest.mark.parametrize(
    "sc, ref, device",
    [
        (built, {"drive": B}, DEV_B),
        (built, part_at(A, 4, 85987328), A4),
        (built, VMS_AT["on"], A4),
        (built, VMS_AT, f"/dev/mapper/luks-{VMS_LUKS}"),
        (built, VMS_PV, f"/dev/mapper/luks-{VMS_LUKS}"),
        (built, {"mapper": None, "on": {"drive": B}}, f"/dev/mapper/luks-{DATA_LUKS}"),
        (hdd_built, HDD_AT, "/dev/md127"),
        (hdd_built, holding(HDD_AT, "crypto_LUKS", HDD_LUKS), "/dev/md127"),
    ],
    ids=[
        "a drive",
        "a partition",
        "a partition by what it holds",
        "a LUKS mapping",
        "a physical volume",
        "the mapping of a LUKS volume just made",
        "an array",
        "an array by what it holds",
    ],
)
def test_a_reference_is_found_again_on_the_host_it_was_planned_on(sc, ref, device):
    assert storage_resolve(reading(sc(), ref), ref) == {
        "device": device,
        "problems": [],
        "probes": [],
        "absent": False,
    }


def test_a_reference_follows_its_drive_to_another_kernel_name():
    sc = built()
    sc["drives"][A]["dev"], sc["drives"][B]["dev"] = DEV_B, DEV_A
    assert storage_resolve(reading(sc, VMS_AT), VMS_AT["on"])["device"] == pnode(DEV_B, 4)


@pytest.mark.parametrize("did", [A, B], ids=["the partitioned drive", "the whole drive"])
def test_a_clone_attached_after_the_plan_is_never_what_a_reference_finds(did):
    sc = cloned(built(), did)
    for ref, device in ((VMS_AT["on"], A4), (DATA_AT["on"], DEV_B), (VMS_AT, VMS_MAPPER), (DATA_AT, DATA_MAPPER)):
        assert storage_resolve(reading(sc, ref), ref)["device"] == device


def test_what_a_device_holds_is_asked_for_before_it_is_named():
    full = reading(built(), VMS_PV)
    first = {"commands": {c["key"]: full["commands"][c["key"]] for c in storage_resolve_commands(VMS_PV)}}
    result = storage_resolve(first, VMS_PV)
    assert (result["device"], result["problems"]) == (None, [])
    pv = VMS_PV["holds"]["uuid"]
    assert result["probes"] == [
        {"key": f"wipefs:{A4}", "argv": ["wipefs", "--json", "--output", "TYPE,UUID", A4]},
        {"key": f"wipefs:{VMS_MAPPER}", "argv": ["wipefs", "--json", "--output", "TYPE,UUID", VMS_MAPPER]},
        {"key": f"pvs:{pv}", "argv": ["pvs", "--noheadings", "-o", "pv_major,pv_minor", "--select", f"pv_uuid={pv}"]},
    ]


def test_lvm_isnt_asked_for_a_physical_volume_its_devices_file_doesnt_list():
    ref = dict(VMS_PV, holds=dict(VMS_PV["holds"], unlisted=True))
    seen = reading(built(), ref)
    del seen["commands"]["pvs:" + VMS_PV["holds"]["uuid"]]
    assert storage_resolve(seen, ref)["device"] == VMS_MAPPER


OTHER = "11111111-1111-4111-8111-111111111111"


@pytest.mark.parametrize(
    "ref, key, answer, problem",
    [
        ({"drive": B}, f"resolve:{B}", (1, ""), f"/dev/disk/by-id/{B} names nothing, which isn't a drive"),
        ({"drive": B}, f"resolve:{B}", (0, "/dev/sdq\n"), f"/dev/disk/by-id/{B} names /dev/sdq, which isn't a drive"),
        ({"drive": B}, f"resolve:{B}", (0, A4 + "\n"), f"/dev/disk/by-id/{B} names {A4}, which isn't a drive"),
        ({"drive": B}, "lsblk", (0, ""), "lsblk gave no usable answer"),
        (VMS_AT["on"], f"sfdisk:{A}", (1, ""), f"sfdisk:{A} gave no usable answer"),
        (dict(part_at(A, 4, 85987328), partuuid=OTHER), None, None, f"partition 4 of {A} isn't {OTHER} any more"),
        (part_at(A, 4, 2048), None, None, f"partition 4 of {A} starts at sector 85987328, not at the planned 2048"),
        (part_at(A, 9, 2048), None, None, f"partition 9 of {A} is in the partition table 0 times, not once"),
        (VMS_AT["on"], f"wipefs:{A4}", (1, ""), f"wipefs gave no usable answer for {A4}"),
        (VMS_AT["on"], f"wipefs:{A4}", (0, '{"signatures": []}'), "but nothing with a UUID"),
        (
            VMS_AT["on"],
            f"wipefs:{A4}",
            (0, wipefs(("crypto_LUKS", VMS_LUKS), ("crypto_LUKS", OTHER))),
            f"doesn't hold crypto_LUKS {VMS_LUKS} any more, but crypto_LUKS {VMS_LUKS}, crypto_LUKS {OTHER}",
        ),
        (holding({"drive": B}, "crypto_LUKS", OTHER), None, None, f"{B} ({DEV_B}) doesn't hold crypto_LUKS {OTHER}"),
        ({"mapper": "luks-x", "on": DATA_AT["on"]}, None, None, "/dev/mapper/luks-x isn't the LUKS volume open on"),
        (dict(VMS_AT, on=DATA_AT["on"]), None, None, f"{VMS_MAPPER} isn't the LUKS volume open on {DEV_B}"),
        ({"mapper": None, "on": {"drive": B}}, f"wipefs:{DEV_B}", (0, '{"signatures": []}'), "holds 0 LUKS volumes"),
        (
            {"mapper": None, "on": {"drive": B}},
            f"wipefs:{DEV_B}",
            (0, wipefs(("crypto_LUKS", DATA_LUKS), ("crypto_LUKS", OTHER))),
            f"{DEV_B} holds 2 LUKS volumes, not one",
        ),
        (VMS_PV, "pvs:" + VMS_PV["holds"]["uuid"], (0, ""), "on no device (exit code 0)"),
        (VMS_PV, "pvs:" + VMS_PV["holds"]["uuid"], (5, ""), "on no device (exit code 5)"),
        (VMS_PV, "pvs:" + VMS_PV["holds"]["uuid"], (0, "  8  33\n"), f"on 8:33 (exit code 0), not on {VMS_MAPPER}"),
    ],
    ids=[
        "a drive that isn't there",
        "a drive lsblk doesn't list",
        "a drive's name that leads to a partition",
        "an empty lsblk",
        "an unreadable table",
        "another GUID",
        "another start",
        "no such partition",
        "an unreadable signature",
        "an erased LUKS header",
        "a second LUKS volume beside the planned one",
        "another LUKS volume",
        "a mapping that isn't open",
        "a mapping on another device",
        "no LUKS header under a new mapping",
        "two LUKS headers under a new mapping",
        "a physical volume LVM doesn't list",
        "a failing pvs",
        "a physical volume LVM finds elsewhere",
    ],
)
def test_a_reference_the_host_doesnt_answer_to_names_no_device(ref, key, answer, problem):
    seen = reading(built(), ref)
    if key:
        seen["commands"][key] = {"rc": answer[0], "stdout": answer[1]}
    result = storage_resolve(seen, ref)
    assert result["device"] is None
    assert len(result["problems"]) == 1 and problem in result["problems"][0]


def edited(seen, key, change):
    """Changes the JSON one command answered in a reading."""
    found = json.loads(seen["commands"][key]["stdout"])
    change(found)
    seen["commands"][key] = {"rc": 0, "stdout": json.dumps(found)}
    return seen


def lsblk_rows(nodes):
    for n in nodes:
        yield n
        yield from lsblk_rows(n.get("children") or [])


def test_a_partition_number_the_table_has_twice_names_no_device():
    def twice(table):
        parts = table["partitiontable"]["partitions"]
        parts += [p for p in parts if p["node"].endswith("4")]

    seen = edited(reading(built(), VMS_AT["on"]), f"sfdisk:{A}", twice)
    assert storage_resolve(seen, VMS_AT["on"])["problems"] == [
        f"partition 4 of {A} is in the partition table 2 times, not once"
    ]


def test_a_partition_that_starts_elsewhere_in_the_kernel_names_no_device():
    def moved(tree):
        [row] = [n for n in lsblk_rows(tree["blockdevices"]) if n["name"] == A4]
        row["start"] = 4096

    result = storage_resolve(edited(reading(built(), VMS_AT["on"]), "lsblk", moved), VMS_AT["on"])
    assert (result["device"], result["absent"]) == (None, False)
    assert result["problems"] == [f"partition 4 of {A} is {A4} in the kernel, which starts at byte {4096 * 512}"]


def test_a_mapping_that_also_sits_on_another_device_names_no_device():
    def shared(tree):
        [row] = [n for n in lsblk_rows(tree["blockdevices"]) if n["name"] == VMS_MAPPER]
        [other] = [n for n in tree["blockdevices"] if n["name"] == DEV_B]
        other.setdefault("children", []).append(row)

    result = storage_resolve(edited(reading(built(), VMS_AT), "lsblk", shared), VMS_AT)
    assert result["device"] is None
    assert result["problems"] == [f"{VMS_MAPPER} isn't the LUKS volume open on {A4}"]


def test_a_device_with_a_mappings_name_that_isnt_a_luks_mapping_is_not_found():
    def linear(tree):
        [row] = [n for n in lsblk_rows(tree["blockdevices"]) if n["name"] == VMS_MAPPER]
        row["type"] = "dm"

    result = storage_resolve(edited(reading(built(), VMS_AT), "lsblk", linear), VMS_AT)
    assert (result["device"], result["problems"]) == (None, [f"{VMS_MAPPER} isn't the LUKS volume open on {A4}"])


def test_two_arrays_on_the_planned_members_are_not_one():
    sc = hdd_built()
    sc["drives"][D]["content"] = {"md": "half"}
    sc["arrays"]["half"] = {"dev": "/dev/md126", "uuid": md_uid("hdd", "md"), "name": "host:hdd"}
    result = storage_resolve(reading(sc, HDD_AT), HDD_AT)
    assert result["device"] is None
    assert result["problems"] == [
        f"the array {md_uid('hdd', 'md')} is /dev/md126, /dev/md127 on its members, not one array"
    ]


def test_an_array_on_other_members_than_planned_is_not_found():
    one = dict(HDD_AT, members=HDD_AT["members"][:1])
    [problem] = storage_resolve(reading(hdd_built(), one), one)["problems"]
    assert problem == f"the array {md_uid('hdd', 'md')} is /dev/md127, on {DEV_C}, {DEV_D}, not on {DEV_C}"


def test_a_partition_the_kernel_doesnt_have_is_told_apart_from_a_wrong_one():
    sc = built()
    sc["drives"][A]["partitions"][3]["kernel_missing"] = True
    ref = part_at(A, 4, 85987328)
    result = storage_resolve(reading(sc, ref), ref)
    assert (result["device"], result["absent"]) == (None, True)
    assert result["problems"] == [f"partition 4 of {A} isn't in the kernel"]


# The ops' preflight before destroying a device


def rows(*devs):
    return json.dumps({"blockdevices": [dict({"maj:min": "8:16", "mountpoints": [None]}, **d) for d in devs]})


ME = json.dumps({"blockdevices": [{"name": "/dev/sdb", "maj:min": "8:16"}]})


@pytest.mark.parametrize(
    "tree, below, mounts, problems",
    [
        (rows({"name": "/dev/sdb", "type": "disk"}), [], True, []),
        (
            rows({"name": "/dev/sdb", "type": "disk", "mountpoints": ["/srv", None]}),
            [],
            True,
            ["/dev/sdb is mounted at /srv"],
        ),
        (rows({"name": "/dev/sdb", "type": "disk", "mountpoints": ["/srv"]}), [], False, []),
        (
            rows(
                {"name": "/dev/sdb", "type": "disk"},
                {"name": "/dev/sdb1", "maj:min": "8:17", "type": "part"},
                {"name": "/dev/dm-3", "maj:min": "253:3", "type": "crypt"},
            ),
            ["part"],
            True,
            ["/dev/dm-3 (crypt) is open on it"],
        ),
    ],
    ids=["nothing on it", "mounted", "mounts not checked", "held"],
)
def test_the_preflight_passes_a_device_with_nothing_on_it_and_refuses_one_mounted_or_held(
    tree, below, mounts, problems
):
    assert storage_preflight(tree, ME, below, mounts) == problems


@pytest.mark.parametrize(
    "tree, ident, problem",
    [
        (
            json.dumps({"blockdevices": [{"name": "/dev/sda", "maj:min": "8:0"}]}),
            ME,
            "lsblk lists /dev/sdb (8:16) 0 times, not once, among /dev/sda (8:0)",
        ),
        (json.dumps({"blockdevices": []}), ME, "lsblk lists /dev/sdb (8:16) 0 times, not once, among nothing"),
        (
            rows({"name": "/dev/sdb", "type": "disk"}, {"name": "/dev/sdb", "type": "disk"}),
            ME,
            "lsblk lists /dev/sdb (8:16) 2 times, not once, among /dev/sdb (8:16), /dev/sdb (8:16)",
        ),
        (
            rows({"name": "/dev/sdb", "type": "disk"}),
            json.dumps({"blockdevices": [{"name": "/dev/sdb"}]}),
            "lsblk gives no device number for the device itself",
        ),
        (
            json.dumps({"blockdevices": [{"name": "/dev/sdb", "type": "disk"}]}),
            json.dumps({"blockdevices": [{"name": "/dev/sdb"}]}),
            "lsblk gives no device number for the device itself",
        ),
        (
            rows({"name": "/dev/sdb", "type": "disk"}),
            json.dumps({"blockdevices": []}),
            "lsblk gives 0 rows for the device itself, not one",
        ),
        (
            rows({"name": "/dev/sdb", "type": "disk"}),
            json.dumps(
                {"blockdevices": [{"name": "/dev/sdb", "maj:min": "8:16"}, {"name": "/dev/sdc", "maj:min": "8:32"}]}
            ),
            "lsblk gives 2 rows for the device itself, not one",
        ),
    ],
    ids=[
        "another device",
        "an empty tree",
        "listed twice",
        "no number of its own",
        "no number anywhere",
        "no row of its own",
        "two rows of its own",
    ],
)
def test_the_preflight_refuses_a_device_it_cant_find_exactly_once(tree, ident, problem):
    assert storage_preflight(tree, ident) == [problem]


NVME_ME = json.dumps({"blockdevices": [{"name": "/dev/nvme0n1p2", "maj:min": "259:2"}]})
NVME_PART = {"name": "/dev/nvme0n1p2", "maj:min": "259:2", "type": "part"}
NVME_LV = {"name": "/dev/mapper/vms-a", "maj:min": "253:1", "type": "lvm"}
NVME_LUKS = {"name": "/dev/mapper/luks-x", "maj:min": "253:0", "type": "crypt"}


@pytest.mark.parametrize(
    "devs, below, mounts, problems",
    [
        ([NVME_LUKS, NVME_LV, NVME_PART], ["crypt", "lvm"], False, []),
        ([NVME_LV, NVME_PART], ["crypt", "lvm"], False, []),
        ([NVME_LUKS, NVME_PART], [], True, ["/dev/mapper/luks-x (crypt) is open on it"]),
        ([NVME_LUKS, NVME_LV, NVME_PART], ["crypt"], True, ["/dev/mapper/vms-a (lvm) is open on it"]),
        (
            [dict(NVME_LV, mountpoints=["/srv"]), NVME_PART],
            ["lvm"],
            True,
            ["/dev/mapper/vms-a is mounted at /srv"],
        ),
        (
            [NVME_LUKS, dict(NVME_PART, name="/dev/nvme1n1p2", **{"maj:min": "259:7"})],
            ["crypt"],
            False,
            [
                "lsblk lists /dev/nvme0n1p2 (259:2) 0 times, not once, among /dev/mapper/luks-x (253:0), /dev/nvme1n1p2 (259:7)"
            ],
        ),
        (
            [NVME_LUKS, NVME_PART, NVME_PART],
            ["crypt"],
            False,
            [
                "lsblk lists /dev/nvme0n1p2 (259:2) 2 times, not once, among /dev/mapper/luks-x (253:0), /dev/nvme0n1p2 (259:2), "
                "/dev/nvme0n1p2 (259:2)"
            ],
        ),
    ],
    ids=[
        "encrypted",
        "not encrypted",
        "a LUKS volume open on it",
        "a logical volume the step doesn't allow",
        "what sits on it mounted",
        "another partition",
        "listed twice",
    ],
)
def test_the_preflight_finds_an_nvme_partition_that_lsblk_lists_after_what_sits_on_it(devs, below, mounts, problems):
    assert storage_preflight(rows(*devs), NVME_ME, below, mounts) == problems


def test_the_preflight_knows_a_luks_mapping_by_lsblks_own_name_and_number_for_it():
    tree = json.dumps(
        {"blockdevices": [{"name": "/dev/mapper/luks-x", "maj:min": "253:3", "type": "crypt", "mountpoints": [None]}]}
    )
    ident = json.dumps({"blockdevices": [{"name": "/dev/dm-3", "maj:min": "253:3"}]})
    assert storage_preflight(tree, ident) == []
