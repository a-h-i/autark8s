#!/usr/bin/env python3
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Renders a host description (a scenario) as the raw command outputs the storage role observes."""

import json
import os
import sys
import uuid as uuidlib

NS = uuidlib.UUID("6f1c0de4-6a0e-4c56-9b8e-0c7f4d0e3a11")
EXTENT = 4 * 1024 * 1024


def uid(*parts):
    return str(uuidlib.uuid5(NS, ":".join(str(p) for p in parts)))


def lvm_uid(*parts):
    h = uuidlib.uuid5(NS, ":".join(str(p) for p in parts)).hex[:32]
    return "-".join([h[:6], h[6:10], h[10:14], h[14:18], h[18:22], h[22:26], h[26:32]])


def md_uid(*parts):
    h = uuidlib.uuid5(NS, ":".join(str(p) for p in parts)).hex
    return ":".join([h[0:8], h[8:16], h[16:24], h[24:32]])


def md_dashed(mu):
    """Returns an md UUID as lsblk prints it on a member: 8-4-4-4-12 hex digits."""
    h = mu.replace(":", "")
    return "-".join([h[0:8], h[8:12], h[12:16], h[16:20], h[20:32]])


class Render:
    def __init__(self, sc):
        self.sc = sc
        self.blk = {}
        self.order = []
        self.kids = {}
        self.mounts = []
        self.pvs = []
        self.lvs = []
        self.alias = {}
        self.vgs = {}
        self.segs = []
        self.luks = {}
        self.crypt = {}
        self.md_members = {}
        self.member_sb = {}
        self.member_fs = {}
        self.drive_devs = {}
        self.tables = {}
        self.out = {}

    def node(self, name, typ, size, parent=None, **kw):
        if name not in self.blk:
            sector = self.blk[parent]["log-sec"] if parent else kw.pop("sector", 512)
            self.blk[name] = dict(
                name=name, type=typ, size=size, pkname=parent, start=None, fstype=None, uuid=None, mountpoints=[None]
            )
            self.blk[name]["log-sec"] = sector
            self.blk[name].update(kw)
            self.order.append(name)
        if parent:
            self.kids.setdefault(parent, [])
            if name not in self.kids[parent]:
                self.kids[parent].append(name)
        return self.blk[name]

    def content(self, dev, size, c, where):
        if not c:
            return
        if "fs" in c:
            self.blk[dev]["fstype"] = c["fs"]
            self.blk[dev]["uuid"] = c.get("uuid", uid(where, "fs"))
            if c.get("mount"):
                self.blk[dev]["mountpoints"] = [c["mount"]]
                self.mounts.append((c["mount"], dev, c["fs"]))
        elif "luks" in c:
            lk = c["luks"]
            u = lk.get("uuid", uid(where, "luks"))
            self.blk[dev]["fstype"] = "crypto_LUKS"
            self.blk[dev]["uuid"] = u
            offset = lk.get("offset", 16 * 1024 * 1024)
            sector = lk.get("sector", 4096)
            self.luks[dev] = dict(uuid=u, label=lk.get("label"), offset=offset, sector=sector)
            if lk.get("open", True):
                name = lk.get("mapper", "luks-" + u)
                path = "/dev/mapper/" + name
                msize = lk.get("size", size - offset)
                self.node(path, "crypt", msize, dev, **{"log-sec": sector})
                self.crypt[name] = dict(
                    device=lk.get("status_device", dev), offset=offset // 512, size=msize // 512, sector=sector
                )
                self.content(path, msize, lk.get("content"), where + ":luks")
        elif "pv" in c:
            self.pv(dev, size, c["pv"], where)
        elif "md" in c:
            arr = c["md"]
            self.blk[dev]["fstype"] = "linux_raid_member"
            self.blk[dev]["uuid"] = uid(arr, "mduuid")
            self.md_members.setdefault(arr, []).append(dev)

    def pv(self, dev, size, p, where):
        vg = p.get("vg", "")
        vg_uuid = p.get("vg_uuid", lvm_uid(vg, "vg") if vg else "")
        pe_start = p.get("pe_start", 1024 * 1024)
        dev_size = p.get("dev_size", size)
        count = p.get("pe_count", (dev_size - pe_start) // EXTENT)
        self.blk[dev]["fstype"] = "LVM2_member"
        self.blk[dev]["uuid"] = p.get("pv_uuid", lvm_uid(where, "pv"))
        used = 0
        pos = 0
        segs = []
        for lv in p.get("lvs", []):
            ranges = lv.get("segments") or [[pos, lv["extents"]]]
            for start, n in ranges:
                segs.append((start, n, lv["name"]))
                used += n
                pos = max(pos, start + n)
            if lv["name"].startswith("[") or lv.get("hidden"):
                continue
            dm = f"/dev/mapper/{vg.replace('-', '--')}-{lv['name'].replace('-', '--')}"
            self.alias[f"/dev/{vg}/{lv['name']}"] = dm
            if lv.get("visible", True):
                self.node(dm, "lvm", sum(n for _, n in ranges) * EXTENT, dev, fstype=lv.get("fs"), uuid=lv.get("uuid"))
                if lv.get("mount"):
                    self.blk[dm]["mountpoints"] = [lv["mount"]]
                    self.mounts.append((lv["mount"], dm, lv.get("fs", "xfs")))
        for lv in p.get("lvs", []):
            if any(x["lv_name"] == lv["name"] and x["vg_uuid"] == vg_uuid for x in self.lvs):
                continue
            attr = lv.get("attr") or (f"-wi-a{'o' if lv.get('open') else '-'}----")
            self.lvs.append(
                dict(
                    lv_name=lv["name"],
                    vg_name=vg,
                    vg_uuid=vg_uuid,
                    lv_path="" if lv["name"].startswith("[") else f"/dev/{vg}/{lv['name']}",
                    lv_dm_path=f"/dev/mapper/{vg.replace('-', '--')}-{lv['name'].strip('[]').replace('-', '--')}",
                    lv_attr=attr,
                    lv_size=str(sum(n for _, n in (lv.get("segments") or [[0, lv["extents"]]])) * EXTENT),
                )
            )
        segs.sort()
        free = []
        cur = 0
        for start, n, _ in segs:
            if start > cur:
                free.append((cur, start - cur))
            cur = max(cur, start + n)
        if cur < count:
            free.append((cur, count - cur))
        for start, n, name in sorted(segs + [(s, n, "") for s, n in free]):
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

    def drives(self):
        for key in ("drives", "unlisted"):
            for did, d in self.sc.get(key, {}).items():
                dev = d["dev"]
                if key == "drives":
                    self.drive_devs[did] = dev
                sector = d.get("sector", 512)
                size = d["size"]
                self.node(dev, "disk", size, sector=sector)
                parts = d.get("partitions", [])
                for p in parts:
                    sep = "p" if dev[-1].isdigit() else ""
                    pdev = f"{dev}{sep}{p['n']}"
                    pu = p.get("uuid", uid(did, p["n"], "part"))
                    p["uuid"] = pu
                    psize = p["size"] * sector
                    self.node(
                        pdev,
                        "part",
                        p.get("kernel_size", psize),
                        dev,
                        start=p.get("kernel_start", p["start"]) * sector // 512,
                    )
                    if p.get("kernel_missing"):
                        self.kids[dev].remove(pdev)
                        self.order.remove(pdev)
                        del self.blk[pdev]
                        continue
                    self.content(pdev, psize, p.get("content"), f"{did}:{p['n']}")
                self.content(dev, size, d.get("content"), did)
                if key == "drives" or d.get("by_id", True):
                    self.out["resolve:" + did] = dict(rc=0, stdout=dev + "\n")
                table = d.get("table", "gpt" if parts else None)
                self.tables[dev] = table
                if table:
                    pt = dict(
                        label=table,
                        id=uid(did, "table").upper() if table == "gpt" else "0x1234abcd",
                        device=dev,
                        unit="sectors",
                        sectorsize=sector,
                        partitions=[],
                    )
                    if table == "gpt":
                        pt["firstlba"] = d.get("firstlba", 2048 if sector == 512 else 256)
                        pt["lastlba"] = size // sector - (34 if sector == 512 else 6)
                    for p in parts:
                        if p.get("disk_missing"):
                            continue
                        e = dict(
                            node=f"{dev}{'p' if dev[-1].isdigit() else ''}{p['n']}",
                            start=p["start"],
                            size=p.get("disk_size", p["size"]),
                            type=p.get("type", "E6D6D379-F507-44C2-A23C-238F2A3DF928"),
                            uuid=p["uuid"].upper(),
                        )
                        if p.get("name"):
                            e["name"] = p["name"]
                        pt["partitions"].append(e)
                    self.out["sfdisk:" + did] = dict(rc=0, stdout=json.dumps({"partitiontable": pt}, indent=3))
                else:
                    self.out["sfdisk:" + did] = dict(
                        rc=1,
                        stdout="",
                        stderr=f"sfdisk: /dev/disk/by-id/{did}: does not contain a recognized partition table",
                    )

    def arrays(self):
        """Renders each array over its members, whole drives or partitions. An array's `removed` members still carry
        its superblock and are out of it; its `rebuilding` members are in it as spares; metadata 1.0 shows the
        filesystem on each member too."""
        lines = []
        for key, a in self.sc.get("arrays", {}).items():
            members = self.md_members.get(key, [])
            mu = a.get("uuid", md_uid(key, "md"))
            name = a.get("name", key)
            meta = a.get("metadata", "1.2")
            listed = a.get("superblock_members", members)
            for m in members:
                self.member_sb[m] = (mu, name)
                if self.blk[m]["type"] == "part":
                    self.blk[m]["uuid"] = md_dashed(mu)
                if meta == "1.0" and "fs" in (a.get("content") or {}):
                    self.member_fs[m] = (a["content"]["fs"], a["content"].get("uuid", uid("md:" + key, "fs")))
            lines.append(
                f"ARRAY /dev/md/{name.split(':')[-1]}  level=raid1 metadata={meta} num-devices={a.get('raid_devices', len(listed))} UUID={mu}{' name=' + name if a.get('examine_name', True) else ''}\n   devices={','.join(listed)}"
            )
            dev = a.get("dev")
            if not dev:
                continue
            inside = [m for m in members if m not in a.get("removed", [])]
            size = a.get("size", min(self.blk[m]["size"] for m in members) - 128 * 1024 * 1024)
            for m in inside:
                self.node(dev, a.get("level", "raid1"), size, m)
            base = os.path.basename(dev)
            exp = [
                "MD_LEVEL=" + a.get("level", "raid1"),
                f"MD_DEVICES={a.get('raid_devices', len(members))}",
                "MD_METADATA=" + meta,
                "MD_UUID=" + mu,
                "MD_DEVNAME=" + name.split(":")[-1],
                "MD_NAME=" + name,
            ]
            for i, m in enumerate(inside):
                tag = m.replace("/", "_")[1:]
                role = "spare" if m in a.get("rebuilding", []) else f"{i}"
                exp += [f"MD_DEVICE_{tag}_ROLE={role}", f"MD_DEVICE_{tag}_DEV={m}"]
            self.out["mdadm-detail:" + base] = dict(rc=0, stdout="\n".join(exp) + "\n")
            self.out["md-degraded:" + base] = dict(rc=0, stdout=f"{a.get('degraded', 0)}\n")
            self.content(dev, size, a.get("content"), "md:" + key)
        self.out["mdadm-examine"] = dict(rc=0, stdout="\n".join(lines) + ("\n" if lines else ""))

    def probes(self):
        for did, dev in self.drive_devs.items():
            if dev in self.member_sb:
                mu, name = self.member_sb[dev]
                self.out["md-member:" + did] = dict(
                    rc=0,
                    stdout=f"MD_LEVEL=raid1\nMD_DEVICES=2\nMD_NAME={name}\nMD_UUID={mu}\n"
                    "MD_UPDATE_TIME=1763500000\nMD_EVENTS=42\n",
                )
            else:
                self.out["md-member:" + did] = dict(rc=1, stdout="")
        for name, b in self.blk.items():
            if b["type"] not in ("disk", "part", "crypt") and not b["type"].startswith("raid"):
                continue
            table = (
                {"gpt": ["gpt", "gpt", "PMBR"], "dos": ["dos"]}.get(self.tables.get(name), [])
                if b["type"] == "disk"
                else []
            )
            signs = [dict(type=t, uuid=None) for t in table]
            if b["fstype"] and name not in self.sc.get("wipefs_blank", []):
                signs.append(dict(type=b["fstype"], uuid=b["uuid"]))
            if name in self.member_fs:
                signs.append(dict(type=self.member_fs[name][0], uuid=self.member_fs[name][1]))
            self.out["wipefs:" + os.path.basename(name)] = dict(
                rc=0, stdout=json.dumps({"signatures": signs}, indent=3)
            )

    def tree(self, name):
        """Returns a device as lsblk prints it: the kernel's columns only."""
        n = {k: v for k, v in self.blk[name].items() if k not in ("fstype", "uuid")}
        ks = self.kids.get(name, [])
        if ks:
            n["children"] = [self.tree(k) for k in ks]
        return n

    def lvm_report(self, kind, rows):
        return json.dumps({"report": [{kind: rows}]}, indent=2)

    def run(self):
        self.drives()
        self.arrays()
        self.probes()
        for n in self.sc.get("lsblk_unmounted", []):
            self.blk[n]["mountpoints"] = [None]
        roots = [n for n in self.order if self.blk[n]["type"] == "disk"]
        self.out["lsblk"] = dict(rc=0, stdout=json.dumps({"blockdevices": [self.tree(r) for r in roots]}, indent=3))
        fs = [dict(target=t, source=s, fstype=f) for t, s, f in sorted(self.mounts)]
        root = [f for f in fs if f["target"] == "/"]
        rest = [f for f in fs if f["target"] != "/"]
        sysfs = [dict(target="/proc", source="proc", fstype="proc")]
        if root:
            top = dict(root[0])
            top["children"] = sysfs + rest
            fsl = [top]
        else:
            fsl = sysfs + rest
        self.out["findmnt"] = dict(rc=0, stdout=json.dumps({"filesystems": fsl}, indent=3))
        fstab = self.sc.get("fstab")
        if fstab is None:
            fstab = []
            for t, s, f in sorted(self.mounts):
                src = s if s.startswith("/dev/mapper/") else "UUID=" + (self.blk[s]["uuid"] or "")
                fstab.append(dict(target=t, source=src))
            fstab += self.sc.get("fstab_extra", [])
        self.out["fstab"] = dict(rc=0, stdout=json.dumps({"filesystems": fstab}, indent=3))
        self.out["crypttab"] = dict(rc=0, stdout=self.sc.get("crypttab", ""))
        self.pvs = [p for p in self.pvs if p["pv_name"] not in self.sc.get("lvm_hidden", [])]
        listed = [{k: v for k, v in p.items() if k != "_listed"} for p in self.pvs if p["_listed"]]
        allpvs = [{k: v for k, v in p.items() if k != "_listed"} for p in self.pvs]
        self.out["pvs"] = dict(rc=0, stdout=self.lvm_report("pv", listed))
        self.out["pvs-all"] = dict(rc=0, stdout=self.lvm_report("pv", allpvs))
        vgs = [
            dict(v, pv_count=str(v["pv_count"]))
            for v in self.vgs.values()
            if v["vg_name"] not in self.sc.get("vgs_hidden", [])
        ]
        self.out["vgs"] = dict(rc=0, stdout=self.lvm_report("vg", vgs))
        self.out["lvs"] = dict(rc=0, stdout=self.lvm_report("lv", self.lvs))
        self.out["pvs-segments"] = dict(rc=0, stdout=self.lvm_report("pvseg", self.segs))
        for dev, l in self.luks.items():
            self.out["luks-dump:" + os.path.basename(dev)] = dict(
                rc=0,
                stdout=(
                    "LUKS header information\nVersion:       \t2\nEpoch:         \t3\nMetadata area: \t16384 [bytes]\n"
                    f"Keyslots area: \t16744448 [bytes]\nUUID:          \t{l['uuid']}\nLabel:         \t{l['label'] or '(no label)'}\n"
                    "Subsystem:     \t(no subsystem)\nFlags:       \t(no flags)\n\nData segments:\n  0: crypt\n"
                    f"\toffset: {l['offset']} [bytes]\n\tlength: (whole device)\n\tcipher: aes-xts-plain64\n\tsector: {l['sector']} [bytes]\n\n"
                    "Keyslots:\n  0: luks2\n\tKey:        512 bits\n\tPBKDF:      argon2id\n"
                    "\tSalt:       3a 1f 00 9c 5e 2b 77 41 d0 aa 13 6f 82 c4 19 e5\n\tArea offset:32768 [bytes]\n"
                    "\tDigest ID:  0\nTokens:\nDigests:\n  0: pbkdf2\n\tHash:       sha256\n"
                    "\tSalt:       9b 02 4c 11 e8 5d 3f a6 70 2e c9 84 1b 66 d3 0a\n"
                    "\tDigest:     4f 8a 21 c3 9e 07 b5 66 12 d8 3c 90 af 41 7e 25\n"
                ),
            )
        for name, c in self.crypt.items():
            self.out["crypt-status:" + name] = dict(
                rc=0,
                stdout=(
                    f"/dev/mapper/{name} is active and is in use.\n  type:    LUKS2\n  cipher:  aes-xts-plain64\n"
                    f"  keysize: 512 bits\n  key location: keyring\n  device:  {c['device']}\n  sector size:  {c['sector']}\n"
                    f"  offset:  {c['offset']} sectors\n  size:    {c['size']} sectors\n  mode:    read/write\n"
                ),
            )
        doms = self.sc.get("domains")
        if doms is None:
            self.out["domains"] = dict(rc=127, stdout="")
        else:
            self.out["domains"] = dict(rc=0, stdout="".join(d + "\n" for d in doms) + "\n")
            for d, disks in doms.items():
                xml = ["<domain type='kvm'>", f"  <name>{d}</name>", "  <devices>"]
                for i, disk in enumerate(disks):
                    target = "vd" + chr(ord("a") + i)
                    if "pool" in disk:
                        xml.append(
                            "    <disk type='volume' device='disk'>\n      <driver name='qemu' type='raw'/>\n"
                            f"      <source pool='{disk['pool']}' volume='{disk['volume']}'/>\n      <target dev='{target}' bus='virtio'/>\n    </disk>"
                        )
                    else:
                        xml.append(
                            f"    <disk type='block' device='disk'>\n      <source dev='{disk['dev']}'/>\n"
                            f"      <target dev='{target}' bus='virtio'/>\n    </disk>"
                        )
                        name = disk.get(
                            "resolves_to", self.alias.get(disk["dev"], disk["dev"] if disk["dev"] in self.blk else None)
                        )
                        self.out[f"vm-disk:{d}:{target}"] = (
                            dict(rc=0, stdout=name + "\n") if name else dict(rc=32, stdout="")
                        )
                xml += ["  </devices>", "</domain>"]
                self.out["dumpxml:" + d] = dict(rc=0, stdout="\n".join(xml) + "\n")
        for alias, did in self.sc.get("aliases", {}).items():
            for k in ("resolve", "sfdisk", "md-member"):
                self.out[k + ":" + alias] = dict(self.out[k + ":" + did])
        for k, v in self.sc.get("override", {}).items():
            if v is None:
                self.out.pop(k, None)
            else:
                self.out[k] = v
        return {"commands": self.out}


if __name__ == "__main__":
    with open(sys.argv[1]) as f:
        print(json.dumps(Render(json.load(f)).run(), indent=1))
