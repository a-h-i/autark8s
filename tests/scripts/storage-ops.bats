#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the storage role's apply steps (tasks/ops/*.yml, scrub.yml, keyfile.yml and keyfiles.yml), the real task files run by Ansible on
# this machine with a local connection and stub disk tools first on PATH. Each stub records its arguments to one
# file and answers as the real tool does; a call a stub doesn't expect fails. No real disk tool is ever reached.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  if command -v mise >/dev/null 2>&1; then eval "$(mise -C "$repo" env -s bash 2>/dev/null)" || true; fi
  export HOME=$BATS_TEST_TMPDIR/home TMPDIR=$BATS_TEST_TMPDIR/tmp
  mkdir -p "$HOME" "$TMPDIR"
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/ansible-local
  ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  export ANSIBLE_REMOTE_TEMP=$BATS_TEST_TMPDIR/ansible-remote ANSIBLE_PYTHON_INTERPRETER
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections ANSIBLE_NOCOLOR=1
  : >"$ANSIBLE_CONFIG"
  stub=$BATS_TEST_TMPDIR/stub
  mkdir -p "$stub/bin"
  export STUB=$stub STUB_SIZE=1073741824 STUB_GONE="" STUB_PARTX_DELETE=ok
  # The second scrub starts 16 MiB before the end of a 1 GiB device.
  end=$((1073741824 - 16777216))
  uuid=c0c00011:00004000:80000000:00000011
  drive=ata-EXAMPLE_HDD_6TB_S0000003
  m1=/dev/disk/by-partuuid/0b6f3c52-5e7d-4a3f-9c1e-2d7a8b9c0d11
  m2=/dev/disk/by-partuuid/5c9e1a7b-3d2f-4e8a-b6c4-1f0e9d8c7b22
  write_stubs
  cat >"$BATS_TEST_TMPDIR/play.yml" <<'EOF'
- name: Storage op
  hosts: localhost
  gather_facts: false
  tasks:
    - name: Run one of the storage role's apply steps
      ansible.builtin.include_role:
        name: autark8s.host.storage
        tasks_from: "{{ storage_test_op }}"
EOF
}

# The disk tools the ops call, which answer, and the ones they must never call, which only record and fail.
tools=(blockdev blkdiscard wipefs mdadm sgdisk partx lsblk)
tripwires=(udevadm readlink cryptsetup dd pvremove vgchange vgremove sfdisk parted dmsetup)

write_stubs() {
  local t
  # Every stub records "<tool> <args>" first.
  for t in "${tools[@]}" "${tripwires[@]}"; do
    printf '#!/usr/bin/env bash\necho "%s $*" >> "$STUB/calls"\n' "$t" >"$stub/bin/$t"
  done
  for t in "${tripwires[@]}"; do
    printf 'echo "stub %s: not expected here: $*" >&2\nexit 2\n' "$t" >>"$stub/bin/$t"
  done
  cat >>"$stub/bin/blockdev" <<'EOF'
[[ $1 == --getsize64 && $2 == /dev/* ]] || { echo "stub blockdev: unexpected arguments: $*" >&2; exit 2; }
echo "$STUB_SIZE"
EOF
  # blkdiscard opens its last argument; a path that isn't a device fails as the real tool does on a host.
  cat >>"$stub/bin/blkdiscard" <<'EOF'
[[ $1 == --zeroout && $2 == --offset && $4 == --length ]] || { echo "stub blkdiscard: unexpected arguments: $*" >&2; exit 2; }
[[ ${@: -1} == /dev/* ]] || { echo "blkdiscard: cannot open ${@: -1}: No such file or directory" >&2; exit 1; }
EOF
  cat >>"$stub/bin/wipefs" <<'EOF'
[[ $1 == --all && $2 == --force && $3 == /dev/* ]] || { echo "stub wipefs: unexpected arguments: $*" >&2; exit 2; }
EOF
  cat >>"$stub/bin/mdadm" <<'EOF'
case "$1 $2" in
  "--stop "*) echo "mdadm: stopped $2" >&2 ;;
  "--examine --export") printf 'MD_LEVEL=raid1\nMD_DEVICES=2\nMD_NAME=any:vms\nMD_UUID=%s\nMD_DEVNAME=vms\n' "$STUB_MD_UUID" ;;
  "--zero-superblock "*) ;;
  *) echo "stub mdadm: unexpected arguments: $*" >&2; exit 2 ;;
esac
EOF
  cat >>"$stub/bin/sgdisk" <<'EOF'
case "$1" in
  --info=*) printf 'Partition GUID code: A19D880F-05FC-4D3B-A006-743F0F84911E (Linux RAID)\nPartition unique GUID: %s\nFirst sector: 86511616 (at 41.3 GiB)\n' "${STUB_PARTUUID^^}" ;;
  --delete=*) echo "The operation has completed successfully." ;;
  --zap-all) printf 'GPT data structures destroyed! You may now partition the disk using fdisk or\nother utilities.\n' ;;
  *) echo "stub sgdisk: unexpected arguments: $*" >&2; exit 2 ;;
esac
EOF
  # partx --delete exits 0 for a partition the kernel doesn't have (ENXIO, util-linux 2.40 del_parts), and 1 for
  # any other error, with the message del_parts_warnx prints.
  cat >>"$stub/bin/partx" <<'EOF'
case "$1" in
  --update) ;;
  --delete)
    if [[ $2 == --nr && $STUB_PARTX_DELETE == busy ]]; then echo "partx: /dev/sdb: error deleting partition $3" >&2; exit 1; fi ;;
  *) echo "stub partx: unexpected arguments: $*" >&2; exit 2 ;;
esac
EOF
  # lsblk: its own row and its tree for any device, both with the same MAJ:MIN; a device in STUB_GONE isn't there.
  cat >>"$stub/bin/lsblk" <<'EOF'
dev=${@: -1}
for g in $STUB_GONE; do
  [[ $g == "$dev" ]] && { echo "lsblk: $dev: not a block device" >&2; exit 32; }
done
case "$*" in
  "--json --nodeps --paths --output NAME,MAJ:MIN "*) printf '{"blockdevices": [{"name": "%s", "maj:min": "8:21"}]}\n' "$dev" ;;
  "--json --list --paths --output NAME,MAJ:MIN,TYPE,MOUNTPOINTS "*)
    printf '{"blockdevices": [{"name": "%s", "maj:min": "8:21", "type": "part", "mountpoints": [null]}]}\n' "$dev" ;;
  *) echo "stub lsblk: unexpected arguments: $*" >&2; exit 2 ;;
esac
EOF
  chmod +x "$stub/bin/"*
}

# stubs_first: every disk tool, and every one that must not run, resolves to its stub on the play's PATH.
stubs_first() {
  local t found
  for t in "${tools[@]}" "${tripwires[@]}"; do
    found=$(PATH="$stub/bin:$PATH" command -v "$t" || true)
    [ "$found" = "$stub/bin/$t" ] || {
      echo "$t resolves to $found, not its stub: refusing to run"; return 1
    }
  done
}

# op <op file> <storage_action as JSON>: runs that real op file once; $output is Ansible's, $stub/calls the commands.
op() {
  stubs_first
  printf '{"storage_test_op": "%s", "storage_plan_result": {"protected": []}, "storage_action": %s}\n' "$1" "$2" \
    >"$BATS_TEST_TMPDIR/vars.json"
  : >"$stub/calls"
  PATH="$stub/bin:$PATH" run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/play.yml" \
    -e "@$BATS_TEST_TMPDIR/vars.json"
  local IFS='|'
  if grep -qE "^(${tripwires[*]}) " "$stub/calls"; then
    echo "a tool the op must not call ran:"
    cat "$stub/calls"; return 1
  fi
}

# line <pattern>: the number of the first recorded command matching the extended regex, or 0.
line() { { grep -nE -m1 -- "$1" "$stub/calls" || echo 0; } | cut -d: -f1; }
# calls <pattern>: how many recorded commands match it.
calls() { grep -cE -- "$1" "$stub/calls" || true; }

passes() { [ "$status" -eq 0 ] || {
  echo "$output"
  cat "$stub/calls"; return 1
}; }
fails() { [ "$status" -ne 0 ] || {
  echo "the play should have failed"
  cat "$stub/calls"; return 1
}; }

# stops <message>: the step stopped with that message.
stops() {
  fails
  [[ ${output//$'\n'/ } == *"$1"* ]] || {
    echo "$output"; return 1
  }
}

# no_loop_clash: Ansible didn't warn that a loop's variable was already in use, nor anything else.
no_loop_clash() {
  if [[ $output == *"already in use"* || $output == *"[WARNING]"* ]]; then
    echo "$output"; return 1
  fi
}

# scrubbed <device>: blkdiscard zeroed the first and the last 16 MiB of that device, once each.
scrubbed() {
  local at
  for at in 0 "$end"; do
    [ "$(calls "^blkdiscard --zeroout --offset $at --length 16777216 $1\$")" -eq 1 ] \
      || {
        echo "$1 not scrubbed at offset $at"
        cat "$stub/calls"; return 1
      }
  done
}

# only_devices_scrubbed <n>: blkdiscard ran <n> times, each time on a device path, never on an offset.
only_devices_scrubbed() {
  [ "$(calls '^blkdiscard ')" -eq "$1" ] || {
    echo "expected $1 scrubs"
    cat "$stub/calls"; return 1
  }
  if grep -E '^blkdiscard ' "$stub/calls" | grep -vqE ' /dev/[^ ]+$'; then
    echo "blkdiscard was given something other than a device:"
    grep -E '^blkdiscard ' "$stub/calls"; return 1
  fi
}

@test "stopping an array scrubs each member's device, not the offset" {
  export STUB_MD_UUID=$uuid
  op ops/stop_array "{\"action\": \"stop_array\", \"target\": \"/dev/md127\", \"uuid\": \"$uuid\", \"md\": \"/dev/md127\",
    \"md_path\": \"/dev/disk/by-id/md-uuid-$uuid\", \"members\": [\"/dev/sda5\", \"/dev/sdb5\"],
    \"member_paths\": [\"$m1\", \"$m2\"]}"
  passes
  no_loop_clash
  [ "$(calls "^mdadm --stop /dev/disk/by-id/md-uuid-$uuid\$")" -eq 1 ]
  [ "$(calls "^mdadm --zero-superblock ($m1|$m2)\$")" -eq 2 ]
  scrubbed "$m1"
  scrubbed "$m2"
  only_devices_scrubbed 4
}

@test "wiping a drive scrubs each of its partitions, not the offset" {
  op ops/wipe_drive "{\"action\": \"wipe_drive\", \"target\": \"$drive\", \"drive\": \"$drive\",
    \"device\": \"/dev/disk/by-id/$drive\", \"holds\": [], \"partition_paths\": [\"$m1\", \"$m2\"]}"
  passes
  no_loop_clash
  [ "$(calls "^sgdisk --zap-all /dev/disk/by-id/$drive\$")" -eq 1 ]
  scrubbed "$m1"
  scrubbed "$m2"
  scrubbed "/dev/disk/by-id/$drive"
  only_devices_scrubbed 6
}

# delete_partition: deletes partition 5 of the drive, which carries $m1's PARTUUID.
delete_partition() {
  export STUB_PARTUUID=${m1##*/}
  op ops/delete_partition "{\"action\": \"delete_partition\", \"target\": \"$drive:5\", \"drive\": \"$drive\",
    \"number\": 5, \"partuuid\": \"${m1##*/}\"}"
}

@test "deleting a partition tells the kernel to drop that partition number" {
  delete_partition
  passes
  no_loop_clash
  scrubbed "$m1"
  local deleted dropped updated
  deleted=$(line "^sgdisk --delete=5 /dev/disk/by-id/$drive\$")
  dropped=$(line "^partx --delete --nr 5 /dev/disk/by-id/$drive\$")
  updated=$(line "^partx --update /dev/disk/by-id/$drive\$")
  [ "$deleted" -gt 0 ] && [ "$dropped" -gt "$deleted" ] && [ "$updated" -gt "$dropped" ] \
    || {
      echo "expected sgdisk --delete, then partx --delete --nr 5, then partx --update"
      cat "$stub/calls"; return 1
    }
}

@test "a partition the kernel has already dropped is not an error" {
  # The kernel has no partition 5, so its by-partuuid link is gone, and partx --delete finds nothing to drop.
  export STUB_GONE=$m1
  delete_partition
  passes
  [ "$(calls '^(wipefs|blkdiscard) ')" -eq 0 ] || {
    echo "touched a partition that isn't there"
    cat "$stub/calls"; return 1
  }
  [ "$(calls "^sgdisk --delete=5 /dev/disk/by-id/$drive\$")" -eq 1 ]
  [ "$(calls "^partx --delete --nr 5 /dev/disk/by-id/$drive\$")" -eq 1 ]
  [ "$(calls "^partx --update /dev/disk/by-id/$drive\$")" -eq 1 ]
}

@test "a partition the kernel can't drop fails the step" {
  export STUB_PARTX_DELETE=busy
  delete_partition
  fails
  [[ $output == *"partx: /dev/sdb: error deleting partition 5"* ]] || {
    echo "$output"; return 1
  }
  [ "$(calls '^partx --update ')" -eq 0 ]
}

# step <tasks file> <variables as JSON>: runs that tasks file of the role with those variables.
step() {
  stubs_first
  jq -c --arg op "$1" '. + {storage_test_op: $op}' <<<"$2" >"$BATS_TEST_TMPDIR/vars.json"
  : >"$stub/calls"
  PATH="$stub/bin:$PATH" run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/play.yml" \
    -e "@$BATS_TEST_TMPDIR/vars.json" "${@:3}"
}

# keyfile: runs the role's keyfile step on $key.
keyfile() {
  key=$BATS_TEST_TMPDIR/luks/vms.key
  mkdir -p "${key%/*}"
  step keyfile "{\"storage_keyfile\": \"$key\"}"
}

# keyfiles [ansible-playbook options]: checks the keyfiles of a host file with the encrypted vms and the plain scratch.
keyfiles() {
  mkdir -p "$BATS_TEST_TMPDIR/luks"
  step keyfiles "{\"storage_keyfiles_dir\": \"$BATS_TEST_TMPDIR/luks\",
    \"storage\": {\"volume_groups\": {\"vms\": {\"encrypted\": true}, \"scratch\": {\"encrypted\": false}}}}" "$@"
}

# dd_does <script>: what dd does once it has recorded its call, in place of the stub that must not run.
dd_does() {
  printf '#!/usr/bin/env bash\necho "dd $*" >>"$STUB/calls"\n%s\n' "$1" >"$stub/bin/dd"
}

@test "a new keyfile is 64 bytes only its owner reads, and a second run keeps it" {
  dd_does "exec $(command -v dd) \"\$@\""
  keyfile
  passes
  [ "$(wc -c <"$key")" -eq 64 ]
  [[ $(ls -l "$key") == -rw-------* ]]
  [ "$(ls "${key%/*}")" = vms.key ]
  first=$(sha256sum <"$key")
  keyfile
  passes
  [ "$(calls '^dd ')" -eq 0 ]
  [ "$(sha256sum <"$key")" = "$first" ]
}

@test "a keyfile whose write fails is not left behind for the next run to format with" {
  # dd on a full disk: it creates the file, writes nothing and fails.
  dd_does 'for a; do [[ $a != of=* ]] || : >"${a#of=}"; done; echo "dd: error writing: No space left on device" >&2; exit 1'
  keyfile
  fails
  [ -z "$(ls "${key%/*}")" ]
  dd_does "exec $(command -v dd) \"\$@\""
  keyfile
  passes
  [ "$(wc -c <"$key")" -eq 64 ]
}

@test "an encrypted volume group's keyfile that isn't 64 bytes stops the run, in a dry run too, and is left as it is" {
  mkdir -p "$BATS_TEST_TMPDIR/luks"
  for size in 0 32; do
    head -c "$size" /dev/urandom >"$BATS_TEST_TMPDIR/luks/vms.key"
    for mode in "" --check; do
      keyfiles $mode
      stops "$BATS_TEST_TMPDIR/luks/vms.key holds $size bytes, not the 64 random bytes this role writes"
      [[ ${output//$'\n'/ } == *"the LUKS volume of vms may open for anyone"* ]]
      [ ! -s "$stub/calls" ]
      [ "$(wc -c <"$BATS_TEST_TMPDIR/luks/vms.key")" -eq "$size" ]
    done
  done
}

@test "a 64-byte keyfile, none yet, and a file of no encrypted volume group don't stop the run" {
  keyfiles
  passes
  head -c 64 /dev/urandom >"$BATS_TEST_TMPDIR/luks/vms.key"
  : >"$BATS_TEST_TMPDIR/luks/scratch.key"
  : >"$BATS_TEST_TMPDIR/luks/old.key"
  keyfiles
  passes
}
