# Storage planner fixtures

The storage role's planner (`ansible/ansible_collections/autark8s/host/plugins/filter/storage_plan.py`) reads two documents:

- `observed`: `{"commands": {<key>: {"rc": <exit code>, "stdout": <raw output>}}}`, one entry per command below, run on the host. The planner does all the parsing. A missing tool is `rc` 127. Output that fails, is empty or isn't in its format is a refusal, never "none", except where the tool's silence is itself the answer: `fstab` and `crypttab` (rc 1 or 127), `domains` (no libvirt), a drive's `md-member` (no superblock, checked against lsblk), and `mdadm-examine` printing nothing when no device carries an md signature.
- `declared`: `{"storage": <the host file's storage block>, "hardware_drives": [<by-id names>], "has_passphrase": <bool>, "check_mode": <bool>}`. The passphrase itself never reaches the planner.

`python3 -I storage_plan.py observed.json declared.json` prints `{"errors": [...], "actions": [...], "notes": [...]}`; `--probes observed.json declared.json` prints the follow-up commands, and `--vm-probes` the ones that name each VM block disk's device; `--guard observed.json declared.json plan.json` re-checks a plan's actions against the protected set; `--preflight args.json` runs the ops' preflight check on an `lsblk --json --list` tree; `--collect results.json` turns registered command results into `observed`; `--dump-safe observed.json` cuts each luksDump to what the planner reads, as `storage_dump` saves it; `--prepare` and `--wiring` print what the prepare and wiring steps need; `--keys` prints the keys below.

## Files

- `render.py <scenario.json>` prints `observed` for a host described compactly (drives, partitions, what sits on each, arrays, mounts, VMs). An array's members are whole drives or partitions; an array can be degraded, lack a member that still carries its superblock (`removed`), or rebuild one (`rebuilding`). The tests edit a copy of a scenario with yq, then render it.
- `host-a-blank.json`, `host-a-built.json`, `host-b-blank.json`, `host-b-built.json`: two hosts, freshly installed and with their storage built.
- `host-c-installed.json`, `host-c-built.json`: a host with its system on a mirror of two HDDs, as Hetzner's installimage left it and with the `vms` mirror beside it.
- `host-a.declared.json`, `host-b.declared.json`, `host-c.declared.json`: their `storage` blocks, as the role passes them.
- `host-c-installed.capture.json`: an observation of `host-c` after its install in the tools' own output, as `-e storage_dump=<path>` saves it, with every drive id and UUID an example. Its `lsblk` and `wipefs` entries are rewritten from the capture's own values into what the commands below print: the capture was taken with other columns. A test renders `host-c-installed.json` and compares the two with `view.py`.
- `view.py <storage_plan.py> <observed.json> <declared.json>` prints what the planner's `Observation` reads from an observation, so a rendered scenario can be diffed against a capture.
- `invariant.py <observed.json> <plan.json>` checks a plan against the protected set it computes from the raw outputs alone, without the planner's code. Every test plan passes through it. On a system on a mirror, the protected set covers every drive under `/`, every array under the root, `/boot` and the EFI partitions, and every partition those arrays' superblocks name.

The outputs `render.py` writes follow the tools' formats as documented, not as captured from a host. The first real runs save real observations (`-e storage_dump=<path>`); add them here as fixtures.

## Observation keys

`<id>` is a by-id name from `hardware_drives`; `<md>`, `<dev>` are kernel names without `/dev/` (`md127`, `nvme0n1p4`; for `wipefs`, a mapping is its device-mapper name); `<mapper>` is a device-mapper name; `<vm>` a libvirt domain.

| Key                     | Command                                                                                                                                   |
| ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `lsblk`                 | `lsblk --json --bytes --paths -o NAME,TYPE,SIZE,PKNAME,START,LOG-SEC,MOUNTPOINTS`                                                         |
| `findmnt`               | `findmnt --json -o TARGET,SOURCE,FSTYPE`                                                                                                  |
| `fstab`                 | `findmnt --fstab --json -o TARGET,SOURCE`                                                                                                 |
| `crypttab`              | `cat /etc/crypttab`                                                                                                                       |
| `pvs`                   | `pvs --reportformat json --units b --nosuffix -o pv_name,vg_name,pv_uuid,vg_uuid,dev_size,pv_size,pe_start,pv_pe_count,pv_pe_alloc_count` |
| `pvs-all`               | the same, with `--devicesfile ""`                                                                                                         |
| `vgs`                   | `vgs --devicesfile "" --reportformat json --units b --nosuffix -o vg_name,vg_uuid,vg_extent_size,pv_count`                                |
| `lvs`                   | `lvs -a --devicesfile "" --reportformat json --units b --nosuffix -o lv_name,vg_name,vg_uuid,lv_path,lv_dm_path,lv_attr,lv_size`          |
| `pvs-segments`          | `pvs --devicesfile "" --segments --reportformat json --units b --nosuffix -o pv_name,vg_uuid,pvseg_start,pvseg_size,lv_name`              |
| `mdadm-examine`         | `mdadm --examine --scan --verbose`                                                                                                        |
| `domains`               | `virsh list --all --name`                                                                                                                 |
| `resolve:<id>`          | `readlink -e /dev/disk/by-id/<id>`                                                                                                        |
| `sfdisk:<id>`           | `sfdisk --json /dev/disk/by-id/<id>`                                                                                                      |
| `md-member:<id>`        | `mdadm --examine --export /dev/disk/by-id/<id>`                                                                                           |
| `mdadm-detail:<md>`     | `mdadm --detail --export /dev/<md>`                                                                                                       |
| `md-degraded:<md>`      | `cat /sys/block/<md>/md/degraded`                                                                                                         |
| `luks-dump:<dev>`       | `cryptsetup luksDump /dev/<dev>`                                                                                                          |
| `crypt-status:<mapper>` | `cryptsetup status <mapper>`                                                                                                              |
| `dumpxml:<vm>`          | `virsh dumpxml <vm>`                                                                                                                      |
| `wipefs:<dev>`          | `wipefs --json --output TYPE,UUID <the device's lsblk path>`                                                                              |
| `vm-disk:<vm>:<target>` | `lsblk --nodeps --noheadings --paths --output NAME <the block disk's source path>`                                                        |

The first eleven and the two per drive are observed first; the planner's `storage_probes` filter names the rest from the observation so far, in two rounds: `luks-dump` follows the `wipefs` reading that finds a LUKS header.
