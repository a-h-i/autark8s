#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the storage role's planner: each renders and edits a scenario from fixtures/storage-plan/, then plans it.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$repo/tests/scripts/fixtures/storage-plan
  planner=$repo/ansible/roles/storage/filter_plugins/storage_plan.py
  s6646=nvme-EXAMPLE_NVME_1TB_S0000001
  s6648=nvme-EXAMPLE_NVME_1TB_S0000002
  s7n=nvme-EXAMPLE_NVME_512GB_S0000003
  s7a=ata-EXAMPLE_HDD_2TB_S0000001
  s7b=ata-EXAMPLE_HDD_2TB_S0000002
  export s6646 s6648 s7n s7a s7b
}

# use <scenario> <host>: copies a scenario and a host's declaration into the test's folder.
use() {
  cp "$fx/$1.json" "$BATS_TEST_TMPDIR/sc.json"
  cp "$fx/$2.declared.json" "$BATS_TEST_TMPDIR/decl.json"
}

# sc <expression>, decl <expression>: edit the scenario or the declaration with yq.
sc() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/sc.json"; }
decl() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/decl.json"; }

# plan: renders the scenario and plans it; $output holds the plan as JSON. Every plan must pass the invariant.
plan() {
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" > "$BATS_TEST_TMPDIR/obs.json"
  run python3 -I "$planner" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
  if [ "$status" -eq 0 ]; then invariant; fi
}

# invariant: the plan never touches the protected set, which fixtures/storage-plan/invariant.py computes from the raw observation alone.
invariant() {
  printf '%s' "$output" > "$BATS_TEST_TMPDIR/plan.json"
  python3 -I "$fx/invariant.py" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/plan.json"
}

# errors, actions, notes: the plan's refusals, its actions as "<action> <target>", or its notes, one per line.
errors() { yq -p json '.errors | join("\n")' <<<"$output"; }
actions() { yq -p json '.actions[] | .action + " " + .target' <<<"$output"; }
notes() { yq -p json '.notes | join("\n")' <<<"$output"; }

# refused <text>: the plan refuses with a message containing text, and plans no action.
refused() {
  local e
  e=$(errors)
  if [[ $e != *"$1"* ]]; then
    echo "expected a refusal containing: $1"
    echo "got: $output"
    return 1
  fi
  [ "$(yq -p json '.actions | length' <<<"$output")" = 0 ]
}

# no_errors: the plan refuses nothing.
no_errors() {
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [ "$(errors)" = "" ] || { echo "unexpected refusal: $(errors)"; return 1; }
}

# --- Input contract, parsing, the protected set and the system drive (task 3)

@test "the fixtures README lists exactly the observation keys the planner knows" {
  run python3 -I "$planner" --keys
  [ "$status" -eq 0 ]
  known=$(sort <<<"$output")
  listed=$(sed -n 's/^| `\([^`]*\)` |.*/\1/p' "$fx/README.md" | sort)
  [ -n "$listed" ]
  [ "$known" = "$listed" ]
}

@test "the probes name the follow-up commands from the first observation, and the planner accepts the result" {
  use host-b-built host-b
  sc '.domains = {"talos-1": [{"pool": "vms", "volume": "talos-1-system"}]}'
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" > "$BATS_TEST_TMPDIR/obs.json"
  run python3 -I "$planner" --probes "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
  [ "$status" -eq 0 ]
  probes=$(yq -p json '.[] | .key + " " + (.argv | join(" "))' <<<"$output")
  [[ "$probes" == *"mdadm-detail:md127 mdadm --detail --export /dev/md127"* ]]
  [[ "$probes" == *"md-degraded:md127 cat /sys/block/md127/md/degraded"* ]]
  [[ "$probes" == *"luks-dump:md127 cryptsetup luksDump /dev/md127"* ]]
  [[ "$probes" == *"luks-dump:nvme0n1p3 cryptsetup luksDump /dev/nvme0n1p3"* ]]
  [[ "$probes" == *"crypt-status:luks-a0000000-0000-4000-8000-000000007700 cryptsetup status luks-a0000000-0000-4000-8000-000000007700"* ]]
  [[ "$probes" == *"dumpxml:talos-1 virsh dumpxml talos-1"* ]]
  [[ "$probes" == *"wipefs:luks-a0000000-0000-4000-8000-000000007700 wipefs --noheadings --output TYPE /dev/mapper/luks-a0000000-0000-4000-8000-000000007700"* ]]
  [[ "$probes" == *"wipefs:sda wipefs --noheadings --output TYPE /dev/sda"* ]]
  [ "$(grep -c '^wipefs:' <<<"$probes")" -eq 11 ]
  [ "$(wc -l <<<"$probes")" -eq 20 ]
}

@test "the role observes with exactly the keys the planner knows" {
  role=$(yq '.storage_commands | keys | .[]' "$repo/ansible/roles/storage/vars/main.yml" | sort)
  known=$(python3 -I "$planner" --keys | grep -v : | sort)
  [ -n "$role" ]
  [ "$role" = "$known" ]
}

@test "the observation wrapper reports a missing tool as exit code 127, and runs a present one as it is" {
  mapfile -t wrap < <(yq '.storage_observe_argv[]' "$repo/ansible/roles/storage/vars/main.yml")
  [ "${#wrap[@]}" -gt 0 ]
  status=0
  output=$("${wrap[@]}" virsh-is-not-installed list --all 2>&1) || status=$?
  [ "$status" -eq 127 ]
  [ -z "$output" ]
  run "${wrap[@]}" printf '%s|' "a b" c
  [ "$status" -eq 0 ]
  [ "$output" = "a b|c|" ]
  run "${wrap[@]}" sh -c 'exit 3'
  [ "$status" -eq 3 ]
}

@test "collecting keeps each command's exit code and output" {
  cat > "$BATS_TEST_TMPDIR/results.json" <<'JSON'
[{"item": {"key": "domains"}, "rc": 127, "stdout": ""},
 {"item": {"key": "mdadm-examine"}, "rc": 2, "stdout": "", "msg": "Error executing command."},
 {"item": {"key": "lsblk"}, "rc": 0, "stdout": "{}"}]
JSON
  run python3 -I "$planner" --collect "$BATS_TEST_TMPDIR/results.json"
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.commands.domains.rc' <<<"$output")" = 127 ]
  [ "$(yq -p json '.commands.mdadm-examine.rc' <<<"$output")" = 2 ]
  [ "$(yq -p json '.commands.lsblk.rc' <<<"$output")" = 0 ]
}

@test "the planner refuses an observation that lacks a key, naming it" {
  use host-a-built host-a
  sc '.override.lvs = null'
  plan
  refused "the observation has no lvs"
}

@test "a built host-a is refused nothing" {
  use host-a-built host-a
  plan
  no_errors
}

@test "the planner refuses a system drive that isn't the disk under /, saying to reinstall" {
  use host-a-built host-a
  decl '.storage.system.drive = strenv(s6648) | .storage.volume_groups.data.on = strenv(s6646) | .storage.volume_groups.vms.on = strenv(s6648)'
  plan
  refused "the disk under / is /dev/nvme1n1 ($s6646), not storage.system.drive $s6648"
  [[ "$(errors)" == *"reinstall"* ]]
}

@test "the planner refuses a system drive whose table isn't GPT, saying to reinstall with FORCE_GPT 2" {
  use host-a-blank host-a
  sc '.drives[strenv(s6646)].table = "dos"'
  plan
  refused "/dev/nvme1n1 ($s6646) has a dos partition table, not GPT"
  [[ "$(errors)" == *"FORCE_GPT 2"* ]]
}

@test "the planner refuses a system drive without a BIOS boot partition" {
  use host-a-blank host-a
  sc '.drives[strenv(s6646)].partitions[0].type = "0FC63DAF-8483-4772-8E79-3D69D8477DE4"'
  plan
  refused "has no BIOS boot partition"
}

@test "the planner refuses /boot or a root partition whose size isn't the declared one" {
  use host-a-blank host-a
  decl '.storage.system.boot_gib = 2'
  plan
  refused "/boot (/dev/nvme1n1p2) is 1.00 GiB, not boot_gib 2"

  use host-a-blank host-a
  decl '.storage.system.root_gib = 50'
  plan
  refused "the root's partition (/dev/nvme1n1p3) is 40.00 GiB, not root_gib 50"
}

@test "the planner refuses a root whose encryption or filesystem isn't the declared one" {
  use host-a-blank host-a
  decl '.storage.system.encrypted = false | .storage.volume_groups[].encrypted = false'
  plan
  refused "the root is encrypted, and storage.system.encrypted is false"

  use host-a-blank host-a
  decl '.storage.system.fs = "ext4"'
  plan
  refused "the root's filesystem is xfs, not ext4"
}

@test "the planner refuses /boot that is in fstab but not mounted, or not in fstab" {
  use host-a-blank host-a
  sc '.drives[strenv(s6646)].partitions[1].content.mount = null |
      .fstab = [{"target": "/", "source": "/dev/mapper/system-root"}, {"target": "/boot", "source": "UUID=b0070000-0000-4000-8000-000000000002"}]'
  plan
  refused "/boot is in /etc/fstab but not mounted"

  use host-a-blank host-a
  sc '.fstab = [{"target": "/", "source": "/dev/mapper/system-root"}]'
  plan
  refused "/boot is not in /etc/fstab"
}

@test "the planner refuses two volume groups with one name" {
  use host-a-blank host-a
  sc '.drives[strenv(s6648)].content = {"pv": {"vg": "system", "vg_uuid": "old-system", "lvs": [{"name": "root", "extents": 100}]}}'
  plan
  refused "two volume groups are named system"
}

@test "the planner refuses a root on an md array as out of scope" {
  use host-a-blank host-a
  sc '.drives[strenv(s6646)].partitions[2].content = {"md": "r"} |
      .drives[strenv(s6648)].partitions = [{"n": 1, "start": 2048, "size": 83886080, "content": {"md": "r"}}] |
      .arrays.r = {"name": "rescue:r", "dev": "/dev/md126", "content": {"luks": {"uuid": "a0000000-0000-4000-8000-000000006700", "content": {"pv": {"vg": "system", "lvs": [{"name": "root", "extents": 10000, "open": true, "fs": "xfs", "mount": "/"}]}}}}}'
  plan
  refused "the root is on an md array (/dev/md126), which is out of scope"
}

@test "the planner refuses a drive that resolves to a partition, or isn't on the server" {
  use host-a-built host-a
  sc '.override["resolve:" + strenv(s6648)] = {"rc": 0, "stdout": "/dev/nvme1n1p2\n"}'
  plan
  refused "$s6648 resolves to /dev/nvme1n1p2, which is a part, not a whole drive"

  use host-a-built host-a
  sc '.override["resolve:" + strenv(s6648)] = {"rc": 1, "stdout": ""}'
  plan
  refused "the drive $s6648 isn't on the server"
}

@test "the planner refuses a partition whose size in the kernel differs from the disk's table" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].kernel_size = 1073741824'
  plan
  refused "/dev/nvme1n1p4 is 1.00 GiB in the kernel and 912.00 GiB in the partition table"

  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].disk_missing = true'
  plan
  refused "/dev/nvme1n1p4 is in the kernel but not in the partition table"
}

@test "the planner refuses an encrypted volume group on an unencrypted system, and one without a passphrase" {
  use host-a-blank host-a
  decl '.storage.system.encrypted = false'
  sc '.drives[strenv(s6646)].partitions[2].content = .drives[strenv(s6646)].partitions[2].content.luks.content | .crypttab = ""'
  plan
  refused "the volume group vms is encrypted, and the system isn't"

  use host-a-blank host-a
  decl '.has_passphrase = false'
  plan
  refused "luks_passphrase isn't set"
}

@test "the invariant fails a plan that names the system drive, the root's chain or /boot" {
  use host-a-blank host-a
  plan
  no_errors
  output='{"actions": [{"action": "wipe_drive", "target": "'$s6646'", "devs": []}]}'
  run invariant
  [ "$status" -eq 1 ]
  [[ "$output" == *"breaks the protected set: wipe_drive $s6646 names $s6646"* ]]

  plan
  output='{"actions": [{"action": "delete_partition", "target": "x", "drive": "'$s6646'", "devs": ["/dev/nvme1n1p2"]}]}'
  run invariant
  [ "$status" -eq 1 ]
  [[ "$output" == *"/dev/nvme1n1p2"* ]]

  plan
  output='{"actions": [{"action": "remove_vg", "target": "system", "pvs": ["/dev/mapper/luks-a0000000-0000-4000-8000-000000006700"]}]}'
  run invariant
  [ "$status" -eq 1 ]

  plan
  output='{"actions": [{"action": "delete_partition", "target": "x", "drive": "'$s6646'", "devs": ["/dev/nvme1n1p1"]}]}'
  run invariant
  [ "$status" -eq 1 ]
}

# --- Create, unsized, no change, unknown layers (task 4)

@test "a blank host-a gets the vms slice after the root and the data drive whole, encrypted, in layer order" {
  use host-a-blank host-a
  plan
  no_errors
  [ "$(actions)" = "create_partition vms
format_luks data
format_luks vms
open_luks data
open_luks vms
create_vg data
create_vg vms" ]
  [ "$(yq -p json '.actions[0] | [.drive, .number, .start, .end, .typecode, .name, .new_table] | join(" ")' <<<"$output")" = \
    "$s6646 4 85987328 1998589951 8309 vms false" ]
  [ "$(yq -p json '.actions[] | select(.action == "format_luks" and .vg == "data") | .device' <<<"$output")" = "/dev/disk/by-id/$s6648" ]
  partuuid=$(yq -p json '.actions[0].partuuid' <<<"$output")
  [ "$(yq -p json '.actions[] | select(.action == "format_luks" and .vg == "vms") | .device' <<<"$output")" = "/dev/disk/by-partuuid/$partuuid" ]
}

@test "a blank host-b gets the vms slice and the hdd mirror of both drives, encrypted" {
  use host-b-blank host-b
  plan
  no_errors
  [ "$(actions)" = "create_partition vms
create_array hdd
format_luks hdd
format_luks vms
open_luks hdd
open_luks vms
create_vg hdd
create_vg vms" ]
  [ "$(yq -p json '.actions[1].members | join(" ")' <<<"$output")" = "/dev/disk/by-id/$s7a /dev/disk/by-id/$s7b" ]
  uuid=$(yq -p json '.actions[1].uuid' <<<"$output")
  [[ $uuid =~ ^[0-9a-f]{8}:[0-9a-f]{8}:[0-9a-f]{8}:[0-9a-f]{8}$ ]]
  [ "$(yq -p json '.actions[] | select(.action == "format_luks" and .vg == "hdd") | .device' <<<"$output")" = "/dev/disk/by-id/md-uuid-$uuid" ]
}

@test "unencrypted volume groups get an LVM partition and no LUKS" {
  use host-a-blank host-a
  decl '.storage.volume_groups[].encrypted = false'
  plan
  no_errors
  [ "$(actions)" = "create_partition vms
create_vg data
create_vg vms" ]
  [ "$(yq -p json '.actions[0].typecode' <<<"$output")" = 8e00 ]
}

@test "built servers get no action" {
  use host-a-built host-a
  plan
  no_errors
  [ "$(actions)" = "" ]

  use host-b-built host-b
  plan
  no_errors
  [ "$(actions)" = "" ]
}

@test "an unsized volume group on the system drive is a partition to its last usable sector, after the sized slices" {
  use host-a-blank host-a
  decl 'del(.storage.volume_groups.vms.size_gib) | .storage.volume_groups.small = {"on": strenv(s6646), "size_gib": 10, "encrypted": true}'
  plan
  no_errors
  [ "$(yq -p json '.actions[] | select(.action == "create_partition") | [.vg, .number, .start, .end] | join(" ")' <<<"$output")" = \
    "small 4 85987328 106958847
vms 5 106958848 2000409230" ]
  [ "$(yq -p json '[.actions[] | select(.action == "wipe_drive")] | length' <<<"$output")" = 0 ]
}

@test "the planner refuses two unsized volume groups on the system drive" {
  use host-a-blank host-a
  decl 'del(.storage.volume_groups.vms.size_gib) | .storage.volume_groups.more = {"on": strenv(s6646), "encrypted": true}'
  plan
  refused "the system drive carries the volume groups more and vms without a size_gib"
}

@test "the planner refuses slices that don't fit the drive's free space" {
  use host-a-blank host-a
  decl '.storage.volume_groups.vms.size_gib = 913'
  plan
  refused "the slice vms (913.00 GiB) doesn't fit on $s6646"
}

@test "slices on a blank drive other than the system drive get a new partition table" {
  use host-a-blank host-a
  decl '.storage.volume_groups.data.size_gib = 100 | .storage.volume_groups.more = {"on": strenv(s6648), "size_gib": 50, "encrypted": true}'
  plan
  no_errors
  [ "$(yq -p json '.actions[] | select(.action == "create_partition" and .drive == strenv(s6648)) | [.vg, .number, .start, .new_table] | join(" ")' <<<"$output")" = \
    "data 1 2048 true
more 2 209717248 false" ]
}

@test "a drive that holds something a declared volume group needs is wiped first, naming what it holds" {
  use host-a-blank host-a
  sc '.drives[strenv(s6648)].content = {"fs": "ext4"}'
  plan
  no_errors
  [ "$(actions | grep -v vms)" = "wipe_drive $s6648
format_luks data
open_luks data
create_vg data" ]
  [[ "$(yq -p json '.actions[0].holds | join(", ")' <<<"$output")" == *"ext4"* ]]
}

@test "in check mode, a closed LUKS volume on a declared device is a note, and nothing is planned above it" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.open = false'
  decl '.check_mode = true'
  plan
  no_errors
  [ "$(actions)" = "" ]
  [[ "$(notes)" == *"data: the LUKS volume on /dev/nvme0n1 is closed; would open it; its contents are unknown until then"* ]]
}

@test "outside check mode, a LUKS volume still closed on a declared device after prepare is a refusal" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.open = false'
  plan
  refused "data: the LUKS volume on /dev/nvme0n1 is still closed after prepare"
}

@test "an array not assembled is a note in check mode and a refusal outside it" {
  use host-b-built host-b
  sc '.arrays.hdd.dev = null'
  decl '.check_mode = true'
  plan
  no_errors
  [ "$(actions)" = "" ]
  [[ "$(notes)" == *"hdd: the array hdd is on its drives but not assembled; would assemble it; its contents are unknown until then"* ]]

  decl '.check_mode = false'
  plan
  refused "hdd: the array hdd is on its drives but still not assembled after prepare"
}

# --- Resize (task 5)

# resized: the resize actions as "<action> <direction> <size, or fill> <end> <source> <dest>", one per line.
resized() {
  yq -p json '.actions[] | select(.action | test("^(resume_pvmove|pvmove|resize_)")) |
    [.action, .direction // "", (if has("size") then (.size // "fill" | tostring) else "" end), (.end // "" | tostring), .source // "", (.dest // [] | join(","))] |
    map(select(. != "")) | join(" ")' <<<"$output"
}

@test "a larger size_gib grows the partition, then the LUKS volume, then the physical volume" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].size = 1887436800'
  plan
  no_errors
  [ "$(resized)" = "resize_partition grow 1998589951
resize_luks grow fill
resize_pv grow fill" ]
  [ "$(actions | grep -cv '^resize_')" = 0 ]
}

@test "a grow interrupted after the partition grows only the LUKS volume and the physical volume" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content.luks.size = 966334349312'
  plan
  no_errors
  [ "$(resized)" = "resize_luks grow fill
resize_pv grow fill" ]

  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content.luks.content.pv.dev_size = 979224182784 |
      .drives[strenv(s6646)].partitions[3].content.luks.content.pv.pe_count = 230000'
  plan
  no_errors
  [ "$(resized)" = "resize_pv grow fill" ]
}

@test "the planner refuses a grow when the next partition is in the way, naming it" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].size = 1887436800 |
      .drives[strenv(s6646)].partitions += [{"n": 5, "start": 1973424128, "size": 10485760, "type": "CA7D7CCB-63ED-4C53-861C-1742536059CC", "name": "small",
        "content": {"luks": {"label": "small", "content": {"pv": {"vg": "small"}}}}}]'
  decl '.storage.volume_groups.small = {"on": strenv(s6646), "size_gib": 5, "encrypted": true}'
  plan
  refused "the slice vms can't grow to 912.00 GiB on $s6646: partition 5 (small) is in the way"
}

@test "a smaller size_gib moves the data off the end, then shrinks the physical volume, the LUKS volume and the partition" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content.luks.content.pv.lvs = [
        {"name": "a", "extents": 1000, "segments": [[0, 1000]]},
        {"name": "c", "extents": 1000, "segments": [[204000, 1000]]},
        {"name": "b", "extents": 1000, "segments": [[220000, 1000]]}]'
  decl '.storage.volume_groups.vms.size_gib = 800'
  plan
  no_errors
  [ "$(resized)" = "pvmove shrink 204795-204999 1000-1204
pvmove shrink 220000-220999 1205-2204
resize_pv shrink 858976681984
resize_luks shrink 1677688832
resize_partition shrink 1763708927" ]
}

@test "the planner refuses a shrink while a logical volume is open, naming it and the VMs that use it" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content.luks.content.pv.lvs = [{"name": "talos-1-system", "extents": 1000, "open": true}] |
      .domains = {"talos-1": [{"pool": "vms", "volume": "talos-1-system"}], "talos-2": [{"dev": "/dev/vms/talos-1-system"}], "other": []}'
  decl '.storage.volume_groups.vms.size_gib = 800'
  plan
  refused "the volume group vms would be shrunk, and these logical volumes are open: /dev/vms/talos-1-system (VMs talos-1, talos-2)"
}

@test "the planner refuses a shrink below what the logical volumes take" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content.luks.content.pv.lvs = [{"name": "big", "extents": 210000}]'
  decl '.storage.volume_groups.vms.size_gib = 800'
  plan
  refused "vms: its logical volumes take 820.31 GiB, more than a 800.00 GiB slice holds"
}

@test "a shrink interrupted after the move, or after the physical volume, carries on from there" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content.luks.content.pv.lvs = [{"name": "a", "extents": 1000, "segments": [[0, 1000]]}]'
  decl '.storage.volume_groups.vms.size_gib = 800'
  plan
  no_errors
  [ "$(resized)" = "resize_pv shrink 858976681984
resize_luks shrink 1677688832
resize_partition shrink 1763708927" ]

  sc '.drives[strenv(s6646)].partitions[3].content.luks.content.pv.pe_count = 204795'
  plan
  no_errors
  [ "$(resized)" = "resize_luks shrink 1677688832
resize_partition shrink 1763708927" ]

  sc '.drives[strenv(s6646)].partitions[3].content.luks.size = 858976681984'
  plan
  no_errors
  [ "$(resized)" = "resize_partition shrink 1763708927" ]
}

@test "an interrupted pvmove is resumed first, and nothing else is planned for its volume group in that run" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content.luks.content.pv.lvs = [
        {"name": "a", "extents": 1000, "segments": [[220000, 1000]]}, {"name": "[pvmove0]", "extents": 1000, "segments": [[1000, 1000]], "attr": "p-C-ao----"}]'
  decl '.storage.volume_groups.vms.size_gib = 800'
  plan
  no_errors
  [ "$(resized)" = "resume_pvmove" ]
  [[ "$(notes)" == *"vms: a pvmove was interrupted; it is resumed, and the next run plans the rest"* ]]
}

@test "a sized slice added beside an unsized one on the system drive shrinks the unsized one to make room" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].size = 1914421248'
  decl 'del(.storage.volume_groups.vms.size_gib) | .storage.volume_groups.small = {"on": strenv(s6646), "size_gib": 10, "encrypted": true}'
  plan
  no_errors
  [ "$(resized | sed -n '$p')" = "resize_partition shrink 1979437055" ]
  [ "$(yq -p json '.actions[] | select(.action == "create_partition") | [.vg, .start, .end] | join(" ")' <<<"$output")" = "small 1979437056 2000408575" ]
}

# --- Removal, rebuild, in use, reinstall and interrupted runs (task 6)

@test "an undeclared volume group on the system drive goes from the pool down to its partition, and the table stays" {
  use host-a-built host-a
  decl 'del(.storage.volume_groups.vms)'
  plan
  no_errors
  [ "$(actions)" = "retire_pool vms
remove_vg vms
close_luks luks-c0000000-0000-4000-8000-000000006704
erase_luks /dev/nvme1n1p4
delete_partition $s6646:4" ]
  [ "$(yq -p json '.actions[0].undefine' <<<"$output")" = true ]
  [ "$(yq -p json '.actions[3].keyfile' <<<"$output")" = vms ]
}

@test "an undeclared array is stopped after its volume group and LUKS volume, and its drives are wiped" {
  use host-b-built host-b
  decl 'del(.storage.volume_groups.hdd) | del(.storage.arrays)'
  plan
  no_errors
  [ "$(actions)" = "retire_pool hdd
remove_vg hdd
close_luks luks-d0000000-0000-4000-8000-0000000077a0
erase_luks /dev/md127
stop_array /dev/md127
wipe_drive $s7a
wipe_drive $s7b" ]
}

@test "an undeclared partition is deleted, unless something on it is mounted" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions += [{"n": 5, "start": 1998589952, "size": 1048576, "content": {"fs": "ext4"}}]'
  plan
  no_errors
  [ "$(actions)" = "delete_partition $s6646:5" ]

  sc '.drives[strenv(s6646)].partitions[4].content.mount = "/srv"'
  plan
  refused "/dev/nvme1n1p5 is mounted at /srv and would be removed"
}

@test "a drive in hardware.drives that nothing declares is wiped, and the plan names what it holds" {
  use host-a-built host-a
  decl 'del(.storage.volume_groups.data)'
  plan
  no_errors
  [ "$(actions)" = "retire_pool data
remove_vg data
close_luks luks-d0000000-0000-4000-8000-000000006648
erase_luks /dev/nvme0n1
wipe_drive $s6648" ]
  [ "$(yq -p json '.actions[] | select(.action == "wipe_drive") | .holds | join(", ")' <<<"$output")" = crypto_LUKS ]
}

@test "a renamed volume group is removed under its old name and created under the new one" {
  use host-a-built host-a
  decl '.storage.volume_groups.bulk = .storage.volume_groups.data | del(.storage.volume_groups.data)'
  plan
  no_errors
  [ "$(actions)" = "retire_pool data
remove_vg data
close_luks luks-d0000000-0000-4000-8000-000000006648
erase_luks /dev/nvme0n1
format_luks bulk
open_luks bulk
create_vg bulk" ]
}

@test "a volume group moved to another device is removed where it was and created where it goes" {
  use host-a-built host-a
  decl '.storage.volume_groups.vms = {"on": strenv(s6648), "encrypted": true} | del(.storage.volume_groups.data)'
  plan
  no_errors
  [ "$(actions)" = "retire_pool data
retire_pool vms
remove_vg data
remove_vg vms
close_luks luks-c0000000-0000-4000-8000-000000006704
close_luks luks-d0000000-0000-4000-8000-000000006648
erase_luks /dev/nvme0n1
erase_luks /dev/nvme1n1p4
delete_partition $s6646:4
format_luks vms
open_luks vms
create_vg vms" ]
  [ "$(yq -p json '.actions[1].undefine' <<<"$output")" = false ]
}

@test "flipping encryption removes from the LUKS layer up, and on a slice the partition too" {
  use host-a-built host-a
  decl '.storage.volume_groups.data.encrypted = false'
  plan
  no_errors
  [ "$(actions)" = "retire_pool data
remove_vg data
close_luks luks-d0000000-0000-4000-8000-000000006648
erase_luks /dev/nvme0n1
create_vg data" ]
  [ "$(yq -p json '.actions[-1].device' <<<"$output")" = "/dev/disk/by-id/$s6648" ]

  use host-a-built host-a
  decl '.storage.volume_groups.vms.encrypted = false'
  plan
  no_errors
  [ "$(actions)" = "retire_pool vms
remove_vg vms
close_luks luks-c0000000-0000-4000-8000-000000006704
erase_luks /dev/nvme1n1p4
delete_partition $s6646:4
create_partition vms
create_vg vms" ]
}

@test "the planner refuses to remove a volume group with an open logical volume, naming the VMs, running or stopped, that use it" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.content.pv.lvs = [{"name": "disk-1", "extents": 10, "open": true}, {"name": "disk-2", "extents": 10}] |
      .domains = {"running": [{"pool": "data", "volume": "disk-1"}], "stopped": [{"dev": "/dev/data/disk-1"}], "other": [{"pool": "data", "volume": "disk-2"}]}'
  decl 'del(.storage.volume_groups.data)'
  plan
  refused "the volume group data would be removed, and these logical volumes are open: /dev/data/disk-1 (VMs running, stopped)"
}

@test "a volume group whose logical volumes only stopped VMs reference is removed" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.content.pv.lvs = [{"name": "disk-1", "extents": 10}] | .domains = {"stopped": [{"pool": "data", "volume": "disk-1"}]}'
  decl 'del(.storage.volume_groups.data)'
  plan
  no_errors
  [[ "$(actions)" == *"remove_vg data"* ]]
}

@test "the planner refuses a volume group with a physical volume outside hardware.drives" {
  use host-a-built host-a
  sc '.unlisted = {"usb-1": {"dev": "/dev/sdz", "size": 100000000000, "content": {"pv": {"vg": "mixed", "vg_uuid": "mixed-1"}}}} |
      .drives[strenv(s6648)].content.luks.content.pv = {"vg": "mixed", "vg_uuid": "mixed-1"}'
  plan
  refused "the volume group mixed has physical volumes outside hardware.drives (/dev/sdz)"
}

@test "the planner refuses a GPT name used on two partitions" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content = null | .drives[strenv(s6648)].partitions = [{"n": 1, "start": 2048, "size": 2048, "name": "vms"}]'
  plan
  refused "the GPT name vms is on $s6646 partition 4 and $s6648 partition 1"
}

@test "a degraded or recovering array holds only what is on it; the rest of the host is still planned" {
  use host-b-built host-b
  sc '.arrays.hdd.degraded = 1'
  decl '.storage.volume_groups.hdd.encrypted = false | .storage.volume_groups.vms.size_gib = 430'
  plan
  no_errors
  [[ "$(notes)" == *"hdd: the array hdd (/dev/md127) is degraded, recovering or misses a member"* ]]
  [ "$(actions | grep -c hdd)" = 0 ]
  [ "$(actions | grep -c 'resize_partition vms')" = 1 ]
}

@test "the planner refuses to erase a LUKS volume that a crypttab line outside the role's block names" {
  use host-a-built host-a
  sc '.crypttab = .crypttab + "luks-d0000000-0000-4000-8000-000000006648 UUID=d0000000-0000-4000-8000-000000006648 none luks\n"'
  decl 'del(.storage.volume_groups.data)'
  plan
  refused "/etc/crypttab names d0000000-0000-4000-8000-000000006648 outside the storage role's block, and the run would erase it"

  sc '.crypttab = "# BEGIN storage role\nluks-d0000000-0000-4000-8000-000000006648 UUID=d0000000-0000-4000-8000-000000006648 /etc/luks/data.key luks,nofail\n# END storage role\n"'
  plan
  no_errors
}

@test "a declared physical volume only the unrestricted view shows is added to the devices file first" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.content.pv.in_devices_file = false'
  plan
  no_errors
  [ "$(actions)" = "add_to_devices_file /dev/mapper/luks-d0000000-0000-4000-8000-000000006648" ]

  decl 'del(.storage.volume_groups.data)'
  plan
  no_errors
  [ "$(actions | head -2)" = "add_to_devices_file /dev/mapper/luks-d0000000-0000-4000-8000-000000006648
retire_pool data" ]
}

@test "after a reinstall, an array assembled under another name is found by its superblock and kept" {
  use host-b-built host-b
  sc '.arrays.hdd.name = "localhost:hdd" | .arrays.hdd.dev = "/dev/md126"'
  plan
  no_errors
  [ "$(actions)" = "" ]
}

@test "an array member that holds something else is wiped, and another array on it is stopped, before the array is created" {
  use host-b-blank host-b
  sc '.drives[strenv(s7a)].partitions = [{"n": 1, "start": 2048, "size": 2048, "content": {"fs": "xfs"}}] |
      .drives[strenv(s7b)].content = {"md": "old"} | .arrays.old = {"name": "rescue:old"}'
  plan
  no_errors
  [ "$(actions | grep -v vms)" = "stop_array rescue:old
wipe_drive $s7a
wipe_drive $s7b
create_array hdd
format_luks hdd
open_luks hdd
create_vg hdd" ]
}

@test "a run interrupted after create_partition, or after format_luks, carries on from the layer that is missing" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content = null'
  plan
  no_errors
  [ "$(actions)" = "format_luks vms
open_luks vms
create_vg vms" ]
  [[ "$(yq -p json '.actions[0].device' <<<"$output")" == /dev/disk/by-partuuid/* ]]

  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content.luks.content = null'
  plan
  no_errors
  [ "$(actions)" = "create_vg vms" ]
  [ "$(yq -p json '.actions[0].device' <<<"$output")" = /dev/mapper/luks-c0000000-0000-4000-8000-000000006704 ]
}

@test "a removal interrupted after its volume group carries on with the LUKS volume and the partition" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content.luks.content = null'
  decl 'del(.storage.volume_groups.vms)'
  plan
  no_errors
  [ "$(actions)" = "close_luks luks-c0000000-0000-4000-8000-000000006704
erase_luks /dev/nvme1n1p4
delete_partition $s6646:4" ]
}

# --- Prepare and wiring (tasks 8 and 12)

# filter <mode>: renders the scenario and runs the planner's --<mode> filter on it.
filter() {
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" > "$BATS_TEST_TMPDIR/obs.json"
  run python3 -I "$planner" "--$1" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
}

@test "prepare names only the LUKS volumes the run keeps, so it never opens one it will erase" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.open = false'
  filter prepare
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.[] | [.vg, .device, .label, .open] | join(" ")' <<<"$output")" = "data /dev/nvme0n1 data false
vms /dev/nvme1n1p4 vms true" ]

  decl '.storage.volume_groups.bulk = .storage.volume_groups.data | del(.storage.volume_groups.data)'
  filter prepare
  [ "$(yq -p json '.[] | .vg' <<<"$output")" = "vms" ]
}

@test "a closed LUKS volume on a declared device that the run doesn't keep is erased without being opened" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.open = false'
  decl '.storage.volume_groups.bulk = .storage.volume_groups.data | del(.storage.volume_groups.data)'
  plan
  no_errors
  [ "$(actions)" = "erase_luks /dev/nvme0n1
format_luks bulk
open_luks bulk
create_vg bulk" ]
  [[ "$(notes)" == *"bulk: the LUKS volume on /dev/nvme0n1 is closed and not kept; it is erased without being opened"* ]]
}

@test "prepare finds an array's LUKS volume under whatever name the array assembled as" {
  use host-b-built host-b
  sc '.arrays.hdd.dev = "/dev/md126" | .arrays.hdd.content.luks.open = false'
  filter prepare
  [ "$(yq -p json '.[] | select(.vg == "hdd") | [.device, .open] | join(" ")' <<<"$output")" = "/dev/md126 false" ]
}

@test "prepare finds an array that mdadm lists without a name, by its device path" {
  use host-b-built host-b
  sc '.arrays.hdd.content.luks.open = false'
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" |
    yq -p json -o json '.commands["mdadm-examine"].stdout |= sub(" name=[^\n]*", "")' > "$BATS_TEST_TMPDIR/obs.json"
  [[ "$(yq -p json '.commands["mdadm-examine"].stdout' "$BATS_TEST_TMPDIR/obs.json")" != *name=* ]]
  run python3 -I "$planner" --prepare "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
  [ "$(yq -p json '.[] | select(.vg == "hdd") | [.label, .open] | join(" ")' <<<"$output")" = "hdd false" ]
}

@test "wiring lists the crypttab lines, the units libvirt waits for, and the root's LUKS UUID" {
  use host-a-built host-a
  filter wiring
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.errors | length' <<<"$output")" = 0 ]
  [ "$(yq -p json '.crypttab | join("\n")' <<<"$output")" = "luks-d0000000-0000-4000-8000-000000006648 UUID=d0000000-0000-4000-8000-000000006648 /etc/luks/data.key luks,nofail,x-systemd.device-timeout=10s
luks-c0000000-0000-4000-8000-000000006704 UUID=c0000000-0000-4000-8000-000000006704 /etc/luks/vms.key luks,nofail,x-systemd.device-timeout=10s" ]
  [ "$(yq -p json '.units | join("\n")' <<<"$output")" = 'systemd-cryptsetup@luks\x2dd0000000\x2d0000\x2d4000\x2d8000\x2d000000006648.service
systemd-cryptsetup@luks\x2dc0000000\x2d0000\x2d4000\x2d8000\x2d000000006704.service' ]
  [ "$(yq -p json '[.root_luks_uuid, .root_luks_device, .arrays] | join(" ")' <<<"$output")" = "a0000000-0000-4000-8000-000000006700 /dev/nvme1n1p3 false" ]
  [ "$(yq -p json '.luks[] | [.vg, .device] | join(" ")' <<<"$output")" = "data /dev/nvme0n1
vms /dev/nvme1n1p4" ]
}

@test "wiring gives an array's mdadm.conf line, and device units for unencrypted volume groups" {
  use host-b-built host-b
  filter wiring
  [ "$(yq -p json '.mdadm | join("\n")' <<<"$output")" = "ARRAY /dev/md/hdd metadata=1.2 UUID=a0faaae9:d6c15b8a:b918489a:0822f108 name=host-b:hdd" ]
  [ "$(yq -p json '.arrays' <<<"$output")" = true ]

  use host-a-built host-a
  sc '.drives[strenv(s6648)].content = .drives[strenv(s6648)].content.luks.content |
      .drives[strenv(s6646)].partitions[3].content = .drives[strenv(s6646)].partitions[3].content.luks.content |
      .drives[strenv(s6646)].partitions[3].type = "E6D6D379-F507-44C2-A23C-238F2A3DF928"'
  decl '.storage.volume_groups[].encrypted = false'
  filter wiring
  [ "$(yq -p json '.errors | length' <<<"$output")" = 0 ]
  partuuid=$(yq -p json '.commands.lsblk.stdout' "$BATS_TEST_TMPDIR/obs.json" | yq -p json '.. | select(tag == "!!map") | select(.name == "/dev/nvme1n1p4") | .partuuid')
  [ "$(yq -p json '.units | join("\n")' <<<"$output")" = "dev-disk-by\\x2did-nvme\\x2dEXAMPLE_NVME_1TB_S0000002.device
dev-disk-by\\x2dpartuuid-${partuuid//-/\\x2d}.device" ]
  [ "$(yq -p json '.crypttab | length' <<<"$output")" = 0 ]
}

@test "wiring fails when the server still differs from the host file after the run" {
  use host-a-blank host-a
  filter wiring
  [[ "$(yq -p json '.errors | join("\n")' <<<"$output")" == *"after the run, the plan still has actions: create_partition vms"* ]]
}

# --- Output the planner can't read is a refusal, never a guess

@test "the planner refuses a LUKS header or a LUKS mapping whose output it can't read, rather than erase it" {
  use host-a-built host-a
  sc '.override["luks-dump:nvme0n1"] = {"rc": 0, "stdout": "LUKS header information\nVersion: 2\n"}'
  plan
  refused "can't read the LUKS header on /dev/nvme0n1"

  use host-a-built host-a
  sc '.override["crypt-status:luks-d0000000-0000-4000-8000-000000006648"] = {"rc": 0, "stdout": "/dev/mapper/x is active.\n"}'
  plan
  refused "can't read the status of the LUKS mapping /dev/mapper/luks-d0000000-0000-4000-8000-000000006648"
}

@test "the planner refuses an LVM report that failed, rather than read it as empty" {
  use host-a-built host-a
  sc '.override["pvs-all"] = {"rc": 5, "stdout": ""}'
  plan
  refused "pvs-all failed with exit code 5"
}

# --- Review round: positive, consistent evidence before anything is destroyed

@test "an assembled array is never rebuilt when mdadm --examine --scan prints nothing, fails, or is missing" {
  use host-b-built host-b
  sc '.override["mdadm-examine"] = {"rc": 0, "stdout": ""}'
  plan
  refused "the md superblock on /dev/sda (array host-b:hdd) isn't in mdadm --examine --scan"

  use host-b-built host-b
  sc '.override["mdadm-examine"].rc = 1'
  plan
  refused "the md superblock on /dev/sda (array host-b:hdd) isn't in mdadm --examine --scan"

  use host-b-built host-b
  sc '.override["mdadm-examine"] = {"rc": 127, "stdout": ""}'
  plan
  refused "mdadm isn't installed, and /dev/md127 is an md array"
}

@test "an array whose superblocks name members by by-id path is found and kept" {
  use host-b-built host-b
  sc '.arrays.hdd.superblock_members = ["/dev/disk/by-id/" + strenv(s7a), "/dev/disk/by-id/" + strenv(s7b)]'
  plan
  no_errors
  [ "$(actions)" = "" ]
}

@test "the planner refuses an array when its member superblocks, lsblk and mdadm --detail disagree" {
  use host-b-built host-b
  sc '.override["md-member:" + strenv(s7a)] = {"rc": 1, "stdout": ""}'
  plan
  refused "lsblk sees an md signature on /dev/sda, and mdadm --examine of $s7a shows no superblock"

  use host-b-built host-b
  sc '.override["mdadm-detail:md127"] = {"rc": 0, "stdout": "MD_LEVEL=raid1\nMD_UUID=00000000:00000000:00000000:00000000\nMD_NAME=x:hdd\nMD_DEVICE_dev_sda_DEV=/dev/sda\nMD_DEVICE_dev_sdb_DEV=/dev/sdb\n"}'
  plan
  refused "/dev/md127 (00000000:00000000:00000000:00000000) isn't in mdadm --examine --scan"
}

@test "two hardware.drives ids for one drive are refused, naming both" {
  use host-a-built host-a
  sc '.aliases = {"nvme-EXAMPLE_NVME_1TB_S0000002_1": strenv(s6648)} |
    .drives[strenv(s6648)].content.luks.content.pv.lvs = [{"name": "vm1-disk", "extents": 100, "open": true}] |
    .domains = {"vm1": [{"pool": "data", "volume": "vm1-disk"}]}'
  decl '.hardware_drives += ["nvme-EXAMPLE_NVME_1TB_S0000002_1"]'
  plan
  refused "$s6648 and ${s6648}_1 in hardware.drives are the same drive /dev/nvme0n1"
}

@test "a drive whose open LUKS volume a VM uses directly is never wiped" {
  use host-a-built host-a
  sc '.drives["ata-X_1"] = {"dev": "/dev/sda", "size": 2000398934016, "content": {"luks": {
      "uuid": "e0000000-0000-4000-8000-000000000001", "label": "foreign", "content": {"fs": "ext4"}}}} |
    .domains = {"vm1": [{"dev": "/dev/mapper/luks-e0000000-0000-4000-8000-000000000001"}]}'
  decl '.hardware_drives += ["ata-X_1"]'
  plan
  refused "/dev/mapper/luks-e0000000-0000-4000-8000-000000000001 is used by the VM vm1 and would be removed"
}

@test "a physical volume of the root's volume group on another drive is never formatted, given to a volume group, or wiped" {
  for change in '.' '.storage.volume_groups.data.encrypted = false' 'del(.storage.volume_groups.data)'; do
    use host-a-built host-a
    sc '.drives[strenv(s6648)].content = {"pv": {"vg": "system", "lvs": []}}'
    decl "$change"
    plan
    refused "/dev/nvme0n1 is protected (the root, /boot or the root's volume group)"
  done
}

# crafted_plans: prints one action per line, each touching the protected set of the rendered scenario in obs.json.
crafted_plans() {
  local d=$BATS_TEST_TMPDIR lsblk boot root vg
  lsblk=$(yq -p json -oy '.commands.lsblk.stdout' "$d/obs.json")
  boot=$(yq -p json -oy '.. | select(tag == "!!map") | select(.name == "/dev/nvme1n1p2") | .partuuid' <<<"$lsblk")
  root=$(yq -p json -oy '.. | select(tag == "!!map") | select(.name == "/dev/nvme1n1p3") | .partuuid' <<<"$lsblk")
  vg=$(yq -p json -oy '.commands.vgs.stdout' "$d/obs.json" | yq -p json -oy '.report[0].vg[] | select(.vg_name == "system") | .vg_uuid')
  cat <<JSON
{"action": "create_partition", "target": "vms", "drive": "$s6646", "drive_dev": "/dev/nvme1n1", "number": 5, "new_table": true, "devs": []}
{"action": "delete_partition", "target": "$s6646:2", "drive": "$s6646", "number": 2, "partuuid": "${boot^^}", "devs": []}
{"action": "resize_partition", "target": "vms", "drive": "$s6646", "number": 3, "partuuid": "$root", "devs": []}
{"action": "remove_vg", "target": "system", "vg": "system", "vg_uuid": "$vg", "pvs": [], "devs": []}
{"action": "create_vg", "target": "system", "vg": "system", "devs": []}
{"action": "create_vg", "target": "data", "vg": "data", "device": "/dev/nvme0n1", "devs": ["/dev/nvme0n1"]}
{"action": "wipe_drive", "target": "x", "drive": "$s6646", "devs": []}
{"action": "format_luks", "target": "vms", "vg": "vms", "device": "/dev/disk/by-partuuid/$root", "devs": []}
{"action": "wipe_drive", "target": "data", "device": "/dev/disk/by-id/$s6648", "devs": []}
{"action": "create_vg", "target": "data", "vg": "data", "device": "/dev/disk/by-id/$s6648", "devs": []}
{"action": "close_luks", "target": "root", "mapper": "luks-a0000000-0000-4000-8000-000000006700", "devs": []}
{"action": "erase_luks", "target": "root", "device": "/dev/disk/by-uuid/a0000000-0000-4000-8000-000000006700", "devs": []}
JSON
}

@test "the invariant and the planner's own guard reject each plan that touches the protected set" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content = {"pv": {"vg": "system", "lvs": []}}'
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" > "$BATS_TEST_TMPDIR/obs.json"
  n=0
  while read -r a; do
    n=$((n + 1))
    output="{\"actions\": [$a]}"
    run invariant
    [ "$status" -eq 1 ] || { echo "the invariant passed: $a"; return 1; }
    printf '%s' "{\"actions\": [$a]}" > "$BATS_TEST_TMPDIR/crafted.json"
    run python3 -I "$planner" --guard "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json" "$BATS_TEST_TMPDIR/crafted.json"
    [ "$status" -eq 0 ] || { echo "$output"; return 1; }
    [ "$(yq -p json '.errors | length' <<<"$output")" -gt 0 ] || { echo "the guard passed: $a"; return 1; }
  done < <(crafted_plans)
  [ "$n" -eq 12 ]
}

@test "LVM's report decides what a physical volume is, and lsblk disagreeing with it is refused" {
  m=/dev/mapper/luks-d0000000-0000-4000-8000-000000006648
  use host-a-built host-a
  sc '.lsblk_blank = ["'$m'"]'
  plan
  refused "LVM reports $m as a physical volume of data, and lsblk shows no LVM signature on it"

  use host-a-built host-a
  sc '.lvm_hidden = ["'$m'"]'
  decl 'del(.storage.volume_groups.data)'
  plan
  refused "lsblk sees an LVM signature on $m that LVM doesn't report"
}

@test "LVM reports that disagree with each other are refused, not read as fewer volume groups" {
  m=/dev/mapper/luks-d0000000-0000-4000-8000-000000006648
  use host-a-built host-a
  sc '.vgs_hidden = ["data"] | .drives[strenv(s6648)].content.luks.content.pv.lvs = [{"name": "vm1-disk", "extents": 100, "open": true}]'
  decl 'del(.storage.volume_groups.data)'
  plan
  refused "pvs shows $m in the volume group data"
  refused "lvs shows vm1-disk in the volume group data"

  use host-a-built host-a
  sc '.lvm_hidden = ["'$m'"] | .lsblk_blank = ["'$m'"]'
  decl 'del(.storage.volume_groups.data)'
  plan
  refused "vgs counts 1 physical volumes in data, and pvs shows 0"
}

@test "a LUKS mapping whose cryptsetup status names another device than lsblk is refused" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.status_device = "/dev/sdz"'
  decl 'del(.storage.volume_groups.data)'
  plan
  refused "cryptsetup status of /dev/mapper/luks-d0000000-0000-4000-8000-000000006648 names /dev/sdz, and lsblk shows it on /dev/nvme0n1"
}

@test "an LVM report, lsblk or findmnt that prints nothing, is missing, or isn't in its format is refused, not read as none" {
  for key in pvs pvs-all vgs lvs pvs-segments; do
    for case in '{"rc": 0, "stdout": ""}|printed nothing' '{"rc": 0, "stdout": "{}"}|isn'"'"'t an LVM report' \
      '{"rc": 127, "stdout": ""}|failed with exit code 127'; do
      use host-a-built host-a
      sc '.drives[strenv(s6648)].content.luks.content.pv.lvs = [{"name": "vm1-disk", "extents": 100, "open": true}] |
        .domains = {"vm1": [{"pool": "data", "volume": "vm1-disk"}]} | .override["'$key'"] = '"${case%%|*}"
      decl 'del(.storage.volume_groups.data)'
      plan
      refused "$key ${case#*|}"
    done
  done
  for key in lsblk findmnt; do
    use host-a-built host-a
    sc '.override["'$key'"] = {"rc": 0, "stdout": ""}'
    plan
    refused "$key printed nothing"
  done
}

@test "a mounted filesystem on a kept partition is never overwritten" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content = {"fs": "ext4", "mount": "/srv"}'
  plan
  refused "/dev/nvme1n1p4 is mounted at /srv and would be overwritten"

  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.content = {"fs": "ext4", "mount": "/srv"}'
  plan
  refused "/dev/mapper/luks-d0000000-0000-4000-8000-000000006648 is mounted at /srv and would be overwritten"
}

@test "a signature or partition table that lsblk or sfdisk misses, and wipefs finds, is refused, not read as a blank device" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.open = false | .lsblk_blank = ["/dev/nvme0n1"]'
  plan
  refused "wipefs finds crypto_LUKS on /dev/nvme0n1, and lsblk shows nothing"

  use host-a-built host-a
  sc '.override["wipefs:nvme0n1"] = {"rc": 0, "stdout": "crypto_LUKS\nxfs\n"}'
  plan
  refused "wipefs finds crypto_LUKS, xfs on /dev/nvme0n1, and lsblk shows crypto_LUKS"

  use host-a-blank host-a
  sc '.override["wipefs:nvme0n1"] = {"rc": 0, "stdout": "gpt\nPMBR\n"}'
  plan
  refused "wipefs finds a partition table (gpt, PMBR) on /dev/nvme0n1, and sfdisk reads none"

  use host-a-built host-a
  sc '.override["wipefs:nvme0n1"] = {"rc": 1, "stdout": ""}'
  plan
  refused "wipefs:nvme0n1 failed with exit code 1"
}

@test "a LUKS label that isn't a plain name never names the keyfile to delete" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.label = "../vms"'
  decl 'del(.storage.volume_groups.data)'
  plan
  no_errors
  [ "$(yq -p json '.actions[] | select(.action == "erase_luks") | [.label, .keyfile] | join(" ")' <<<"$output")" = "../vms " ]
}

@test "the planner refuses a declared volume group named system or images" {
  for name in system images; do
    use host-a-blank host-a
    decl '.storage.volume_groups["'$name'"] = .storage.volume_groups.data | del(.storage.volume_groups.data)'
    plan
    refused "the volume group $name is reserved"
  done
}

# --- The ops' shared preflight

@test "the plan carries the protected set and the root's volume group, for the ops' preflight" {
  use host-a-built host-a
  plan
  no_errors
  [ "$(yq -p json '.protected | join(" ")' <<<"$output")" = "/dev/mapper/luks-a0000000-0000-4000-8000-000000006700 /dev/mapper/system-root /dev/nvme1n1p1 /dev/nvme1n1p2 /dev/nvme1n1p3" ]
  vg=$(yq -p json -oy '.commands.vgs.stdout' "$BATS_TEST_TMPDIR/obs.json" | yq -p json '.report[0].vg[] | select(.vg_name == "system") | .vg_uuid')
  [ "$(yq -p json '.root_vg_uuid' <<<"$output")" = "$vg" ]
}

@test "destructive actions name what they destroy by stable paths: PARTUUID, by-id, md UUID" {
  use host-b-built host-b
  decl 'del(.storage.volume_groups.hdd) | del(.storage.arrays)'
  plan
  no_errors
  [ "$(yq -p json '.actions[] | select(.action == "stop_array") | [.md_path, (.member_paths | join(","))] | join(" ")' <<<"$output")" = \
    "/dev/disk/by-id/md-uuid-a0faaae9:d6c15b8a:b918489a:0822f108 /dev/disk/by-id/$s7a,/dev/disk/by-id/$s7b" ]
  [ "$(yq -p json '.actions[] | select(.action == "erase_luks") | .dev_type' <<<"$output")" = "raid1" ]

  use host-a-built host-a
  sc '.drives[strenv(s6648)] = {"dev": "/dev/nvme0n1", "size": 1024209543168, "partitions": [
      {"n": 1, "start": 2048, "size": 2048, "uuid": "e1000000-0000-4000-8000-000000000001", "content": {"fs": "ext4"}}]}'
  decl 'del(.storage.volume_groups.data)'
  plan
  no_errors
  [ "$(yq -p json '.actions[] | select(.action == "wipe_drive") | .partition_paths | join(",")' <<<"$output")" = \
    "/dev/disk/by-partuuid/e1000000-0000-4000-8000-000000000001" ]
}

# preflight <tree rows> <device row> <below> <mounts>: runs the preflight filter on lsblk's tree and own row for a path.
preflight() {
  local protected='["/dev/nvme1n1p2", "/dev/nvme1n1p3", "/dev/mapper/system-root"]'
  printf '{"tree": %s, "ident": %s, "protected": %s, "below": %s, "mounts": %s}' \
    "$(yq -n -oj -I0 "{\"blockdevices\": $1} | tojson")" "$(yq -n -oj -I0 "{\"blockdevices\": [$2]} | tojson")" \
    "$protected" "$3" "$4" > "$BATS_TEST_TMPDIR/pf.json"
  run python3 -I "$planner" --preflight "$BATS_TEST_TMPDIR/pf.json"
}

@test "the preflight passes a device with nothing on it, and refuses one that is protected, mounted, or held" {
  sda='{"name": "/dev/sda", "maj:min": "8:0", "type": "disk", "mountpoints": [null]}'
  sda1='{"name": "/dev/sda1", "maj:min": "8:1", "type": "part", "mountpoints": [null]}'
  preflight "[$sda, $sda1]" "$sda" '["part"]' true
  [ "$status" -eq 0 ]
  [ "$output" = "[]" ]

  preflight "[$sda, $sda1, {\"name\": \"/dev/mapper/luks-x\", \"maj:min\": \"253:3\", \"type\": \"crypt\", \"mountpoints\": [null]}]" "$sda" '["part"]' true
  [[ "$output" == *"/dev/mapper/luks-x (crypt) is open on it"* ]]

  preflight "[$sda, {\"name\": \"/dev/sda1\", \"maj:min\": \"8:1\", \"type\": \"part\", \"mountpoints\": [\"/srv\"]}]" "$sda" '["part"]' true
  [[ "$output" == *"/dev/sda1 is mounted at /srv"* ]]

  preflight '[{"name": "/dev/nvme1n1", "maj:min": "259:0", "type": "disk", "mountpoints": [null]},
    {"name": "/dev/nvme1n1p2", "maj:min": "259:2", "type": "part", "mountpoints": ["/boot"]}]' \
    '{"name": "/dev/nvme1n1", "maj:min": "259:0"}' '["part"]' false
  [[ "$output" == *"/dev/nvme1n1p2 is protected"* ]]
  [[ "$output" != *"mounted"* ]]

  preflight '[{"name": "/dev/sdb", "maj:min": "8:16", "type": "disk", "mountpoints": [null]}]' "$sda" '[]' true
  [[ "$output" == *"lsblk lists /dev/sdb (8:16) first, not /dev/sda (8:0)"* ]]
}

@test "the preflight knows a LUKS mapping by lsblk's own name and number for it, as lsblk prints a dm device" {
  m='{"name": "/dev/mapper/luks-d0000000-0000-4000-8000-000000006648", "maj:min": "253:3", "type": "crypt", "mountpoints": [null]}'
  preflight "[$m]" "$m" '[]' true
  [ "$status" -eq 0 ]
  [ "$output" = "[]" ]

  preflight "[$m, {\"name\": \"/dev/mapper/data-vm1\", \"maj:min\": \"253:4\", \"type\": \"lvm\", \"mountpoints\": [null]}]" "$m" '[]' true
  [[ "$output" == *"/dev/mapper/data-vm1 (lvm) is open on it"* ]]
}

@test "the saved observation keeps only a LUKS header's UUID, label and data segment, and still plans the same" {
  use host-a-built host-a
  plan
  no_errors
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" > "$BATS_TEST_TMPDIR/full.json"
  run python3 -I "$planner" --dump-safe "$BATS_TEST_TMPDIR/full.json"
  [ "$status" -eq 0 ]
  printf '%s' "$output" > "$BATS_TEST_TMPDIR/obs.json"
  dump=$(yq -p json -oy '.commands["luks-dump:nvme0n1"].stdout' "$BATS_TEST_TMPDIR/obs.json")
  [[ $dump == *"UUID:"*"d0000000-0000-4000-8000-000000006648"* ]]
  [[ $dump == *"Label:"*"data"* ]]
  [[ $dump == *"offset: 16777216 [bytes]"* ]]
  [[ $dump != *"Salt"* && $dump != *"Digest"* && $dump != *"PBKDF"* && $dump != *"Keyslots"* ]]
  run python3 -I "$planner" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
  no_errors
  [ "$(actions)" = "" ]
}

# --- Sweep: other places where an absent answer could decide a removal

@test "a VM whose definition can't be read is refused, not read as using nothing" {
  use host-a-built host-a
  sc '.domains = {"vm1": [{"pool": "vms", "volume": "x"}]} | .override["dumpxml:vm1"] = {"rc": 1, "stdout": ""}'
  plan
  refused "dumpxml:vm1 failed with exit code 1"
}

@test "pvs-segments that don't account for every extent pvs counts are refused" {
  use host-a-built host-a
  sc '.drives[strenv(s6646)].partitions[3].content.luks.content.pv.lvs = [{"name": "a", "extents": 1000}] |
    .override["pvs-segments"] = {"rc": 0, "stdout": "{\"report\": [{\"pvseg\": []}]}"}'
  plan
  refused "pvs-segments accounts for 0 of the 1000 allocated extents of /dev/mapper/luks-c0000000-0000-4000-8000-000000006704"
}

@test "a logical volume whose attributes can't be read is refused, not read as closed" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.content.pv.lvs = [{"name": "vm1-disk", "extents": 100, "attr": "-wi"}]'
  decl 'del(.storage.volume_groups.data)'
  plan
  refused "can't read the attributes of the logical volume /dev/data/vm1-disk (-wi)"
}

@test "a mount findmnt shows and lsblk doesn't is refused" {
  use host-a-built host-a
  sc '.drives[strenv(s6648)].content.luks.content = {"fs": "ext4", "mount": "/srv"} |
    .lsblk_unmounted = ["/dev/mapper/luks-d0000000-0000-4000-8000-000000006648"]'
  decl 'del(.storage.volume_groups.data)'
  plan
  refused "findmnt shows /dev/mapper/luks-d0000000-0000-4000-8000-000000006648 mounted at /srv, and lsblk doesn't"
}

@test "mdadm --examine of a drive that prints only its partition table means no superblock, as lsblk and wipefs agree" {
  use host-a-built host-a
  sc '.override["md-member:" + strenv(s6646)] = {"rc": 0, "stdout": "MD_METADATA=gpt\n"}'
  plan
  no_errors
  [ "$(actions)" = "" ]
}

@test "mdadm's exit code decides nothing: its output, checked against the drives, does" {
  use host-a-built host-a
  sc '.override["mdadm-examine"] = {"rc": 1, "stdout": ""}'
  plan
  no_errors
  [ "$(actions)" = "" ]

  use host-b-built host-b
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" | yq -p json -o json '.commands["mdadm-examine"].rc = 1' > "$BATS_TEST_TMPDIR/obs.json"
  run python3 -I "$planner" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
  no_errors
  [ "$(actions)" = "" ]
}

@test "mdadm --examine --scan exiting 1 with no output is a refusal whenever lsblk or mdadm --detail shows an md device" {
  use host-b-built host-b
  sc '.override["mdadm-examine"] = {"rc": 1, "stdout": ""}'
  plan
  refused "/dev/md127 (a0faaae9:d6c15b8a:b918489a:0822f108) isn't in mdadm --examine --scan"
  refused "the md superblock on /dev/sda (array host-b:hdd) isn't in mdadm --examine --scan"

  use host-b-built host-b
  sc '.unlisted = {"ata-X_1": .drives[strenv(s7a)], "ata-Y_2": .drives[strenv(s7b)]} | del(.drives[strenv(s7a)]) | del(.drives[strenv(s7b)]) |
    .override["mdadm-examine"] = {"rc": 1, "stdout": ""}'
  decl 'del(.storage.volume_groups.hdd) | del(.storage.arrays) | .hardware_drives = [strenv(s7n)]'
  plan
  refused "/dev/md127 (a0faaae9:d6c15b8a:b918489a:0822f108) isn't in mdadm --examine --scan"
}

@test "an encryption flip or a renamed volume group on a kept array re-creates what is above the array and keeps the array" {
  use host-b-built host-b
  decl '.storage.volume_groups.hdd.encrypted = false'
  plan
  no_errors
  [ "$(actions)" = "retire_pool hdd
remove_vg hdd
close_luks luks-d0000000-0000-4000-8000-0000000077a0
erase_luks /dev/md127
create_vg hdd" ]

  use host-b-built host-b
  decl '.storage.volume_groups.slow = .storage.volume_groups.hdd | del(.storage.volume_groups.hdd)'
  plan
  no_errors
  [ "$(actions)" = "retire_pool hdd
remove_vg hdd
close_luks luks-d0000000-0000-4000-8000-0000000077a0
erase_luks /dev/md127
format_luks slow
open_luks slow
create_vg slow" ]
}

@test "a VM disk named by any path is resolved by lsblk, and a removal that reaches it is refused" {
  use host-a-built host-a
  sc '.domains = {"vm1": [{"dev": "/dev/disk/by-id/" + strenv(s6648), "resolves_to": "/dev/nvme0n1"}]}'
  decl 'del(.storage.volume_groups.data)'
  plan
  refused "/dev/nvme0n1 is used by the VM vm1 and would be removed"

  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" > "$BATS_TEST_TMPDIR/obs.json"
  run python3 -I "$planner" --vm-probes "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.[] | .key + " " + (.argv | join(" "))' <<<"$output")" = \
    "vm-disk:vm1:vda lsblk --nodeps --noheadings --paths --output NAME /dev/disk/by-id/$s6648" ]
}

@test "a VM disk path that names no device holds nothing; one lsblk can't read is refused" {
  use host-a-built host-a
  sc '.domains = {"vm1": [{"dev": "/dev/disk/by-id/gone"}]}'
  decl 'del(.storage.volume_groups.data)'
  plan
  no_errors

  sc '.override["vm-disk:vm1:vda"] = {"rc": 1, "stdout": ""}'
  plan
  refused "vm-disk:vm1:vda failed with exit code 1"
}

@test "virsh list failing is a refusal; virsh missing means libvirt isn't installed yet, so no VMs" {
  use host-a-built host-a
  sc '.override.domains = {"rc": 1, "stdout": ""}'
  plan
  refused "virsh list failed with exit code 1"

  use host-a-built host-a
  sc '.override.domains = {"rc": 127, "stdout": ""}'
  plan
  no_errors
}

@test "a device LVM names by another path than lsblk (/dev/md/<name>) is the same device, not a disagreement" {
  use host-b-built host-b
  sc '.arrays.hdd.content = {"pv": {"vg": "hdd", "lvs": []}}'
  decl '.storage.volume_groups.hdd.encrypted = false'
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" > "$BATS_TEST_TMPDIR/obs.json"
  for k in pvs pvs-all pvs-segments; do
    K=$k yq -i -p json -o json '.commands[strenv(K)].stdout |= sub("\"/dev/md127\"", "\"/dev/md/hdd\"")' "$BATS_TEST_TMPDIR/obs.json"
  done
  [[ "$(yq -p json -oy '.commands["pvs-all"].stdout' "$BATS_TEST_TMPDIR/obs.json")" == *'"/dev/md/hdd"'* ]]
  run python3 -I "$planner" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
  no_errors
  [ "$(actions)" = "" ]
}

@test "a drive with leftover mixed signatures that holds nothing kept or in use is wiped; one mixing in a kept layer type is refused" {
  use host-a-built host-a
  sc '.drives["ata-X_1"] = {"dev": "/dev/sda", "size": 2000398934016} | .override["wipefs:sda"] = {"rc": 0, "stdout": "zfs_member\next4\n"}'
  decl '.hardware_drives += ["ata-X_1"]'
  plan
  no_errors
  [ "$(actions)" = "wipe_drive ata-X_1" ]
  [ "$(yq -p json '.actions[0].holds | join(",")' <<<"$output")" = "mixed signatures (ext4, zfs_member)" ]

  use host-a-blank host-a
  sc '.override["wipefs:nvme0n1"] = {"rc": 0, "stdout": "zfs_member\next4\n"}'
  plan
  no_errors
  [ "$(actions | head -1)" = "wipe_drive $s6648" ]

  use host-a-built host-a
  sc '.drives["ata-X_1"] = {"dev": "/dev/sda", "size": 2000398934016} | .override["wipefs:sda"] = {"rc": 0, "stdout": "crypto_LUKS\next4\n"}'
  decl '.hardware_drives += ["ata-X_1"]'
  plan
  refused "/dev/sda carries several signatures (crypto_LUKS, ext4), one of a kind the role keeps"
}

@test "a declared array with no volume group on it is refused, never stopped or wiped" {
  use host-b-built host-b
  decl 'del(.storage.volume_groups.hdd)'
  plan
  refused "the array hdd carries no volume group, so nothing can use it: put a volume group on it, or remove it from storage.arrays"
}
