#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the storage planner against what unit tests can't see: the role's files, its observation wrapper, and a
# real capture. The planner's rules are in the collection's unit tests (tests/unit/plugins/filter/test_storage_plan.py).

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$repo/tests/scripts/fixtures/storage-plan
  planner=$repo/ansible/ansible_collections/autark8s/host/plugins/filter/storage_plan.py
  s6646=nvme-EXAMPLE_NVME_1TB_S0000001
  s6648=nvme-EXAMPLE_NVME_1TB_S0000002
  s7n=nvme-EXAMPLE_NVME_512GB_S0000003
  s7a=ata-EXAMPLE_HDD_2TB_S0000001
  s7b=ata-EXAMPLE_HDD_2TB_S0000002
  hdd1=ata-EXAMPLE_HDD_6TB_S0000001
  hdd2=ata-EXAMPLE_HDD_6TB_S0000002
  export s6646 s6648 s7n s7a s7b hdd1 hdd2
}

# use <scenario> <host>: copies a scenario and a host's declaration into the test's folder.
use() {
  cp "$fx/$1.json" "$BATS_TEST_TMPDIR/sc.json"
  cp "$fx/$2.declared.json" "$BATS_TEST_TMPDIR/decl.json"
}

# sc <expression>, decl <expression>: edit the scenario or the declaration with yq.
sc() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/sc.json"; }
decl() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/decl.json"; }

# errors, actions, notes: the plan's refusals, its actions as "<action> <target>", or its notes, one per line.
errors() { yq -p json '.errors | join("\n")' <<<"$output"; }
actions() { yq -p json '.actions[] | .action + " " + .target' <<<"$output"; }
notes() { yq -p json '.notes | join("\n")' <<<"$output"; }

# no_errors: the plan refuses nothing.
no_errors() {
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(errors)" = "" ] || {
    echo "unexpected refusal: $(errors)"; return 1
  }
}

# --- Input contract, parsing, the protected set and the system drive (task 3)

@test "the fixtures README lists exactly the observation keys the planner knows" {
  run python3 -I "$planner" --keys
  [ "$status" -eq 0 ]
  known=$(sort <<<"$output")
  listed=$(sed -n 's/^| `\([^`]*\)` *|.*/\1/p' "$fx/README.md" | sort)
  [ -n "$listed" ]
  [ "$known" = "$listed" ]
}

@test "the role observes with exactly the keys the planner knows" {
  role=$(yq '.storage_commands | keys | .[]' "$repo/ansible/ansible_collections/autark8s/host/roles/storage/vars/main.yml" | sort)
  known=$(python3 -I "$planner" --keys | grep -v : | sort)
  [ -n "$role" ]
  [ "$role" = "$known" ]
}

@test "the observation wrapper reports a missing tool as exit code 127, and runs a present one as it is" {
  mapfile -t wrap < <(yq '.storage_observe_argv[]' "$repo/ansible/ansible_collections/autark8s/host/roles/storage/vars/main.yml")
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

# --- Create, unsized, no change, unknown layers (task 4)

# --- Resize (task 5)

# --- Removal, rebuild, in use, reinstall and interrupted runs (task 6)

# --- Prepare and wiring (tasks 8 and 12)

# filter <mode>: renders the scenario and runs the planner's --<mode> filter on it.
filter() {
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" >"$BATS_TEST_TMPDIR/obs.json"
  run python3 -I "$planner" "--$1" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
}

# --- Output the planner can't read is a refusal, never a guess

# --- Review round: positive, consistent evidence before anything is destroyed

# --- The ops' shared preflight

# --- Sweep: other places where an absent answer could decide a removal

# --- A system on a mirror

# view <observed.json>: prints what the planner's Observation reads from an observation, for a diff.
view() {
  python3 -I "$fx/view.py" "$planner" "$1" "$BATS_TEST_TMPDIR/decl.json"
}

@test "the rendered host-c-installed is the capture in every field the planner reads" {
  use host-c-installed host-c
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" >"$BATS_TEST_TMPDIR/obs.json"
  view "$fx/host-c-installed.capture.json" >"$BATS_TEST_TMPDIR/capture-view.json"
  view "$BATS_TEST_TMPDIR/obs.json" >"$BATS_TEST_TMPDIR/rendered-view.json"
  [ "$(yq -p json -oy '.devs | length' "$BATS_TEST_TMPDIR/capture-view.json")" -eq 15 ]
  diff "$BATS_TEST_TMPDIR/capture-view.json" "$BATS_TEST_TMPDIR/rendered-view.json"
}

@test "a real capture of a mirrored host, its EFI array's members carrying linux_raid_member and vfat, plans nothing" {
  use host-c-installed host-c
  decl 'del(.storage.volume_groups.vms)'
  cp "$fx/host-c-installed.capture.json" "$BATS_TEST_TMPDIR/obs.json"
  run python3 -I "$planner" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
  no_errors
  [ "$(actions)" = "" ]
}

# --- Volume groups on the system array

# --- A system array that isn't whole

states="degraded recovering member-missing drive-missing"

# --- The boot wiring of a mirrored host

# wired <fields>: prints the wiring result's fields, joined by spaces, nulls as "null".
wired() { yq -p json "[$1] | map(tostring) | join(\" \")" <<<"$output"; }

@test "wiring.yml refuses an mdadm.conf that doesn't name the root's array" {
  # The install's lines name the system's arrays outside the role's block, and the wiring checks the root's is there.
  [ "$(yq '.[] | select(.name == "Refuse an mdadm.conf that doesn'"'"'t name the root'"'"'s array") | .["ansible.builtin.assert"].that' \
    "$repo/ansible/ansible_collections/autark8s/host/roles/storage/tasks/wiring.yml")" = "storage_mdadm_conf_text.content | b64decode is search('UUID=' ~ storage_wiring_result.root_md_uuid)" ]
}

@test "wiring.yml's tasks for the dracut drop-in, the initramfs rebuild and the kernel arguments read those two fields" {
  w=$repo/ansible/ansible_collections/autark8s/host/roles/storage/tasks/wiring.yml
  when() { yq '.[] | select(.name == "'"$1"'") | .when' "$w"; }
  [ "$(when 'Leave md out of the initramfs, so the arrays assemble after root and open by keyfile')" = "storage_wiring_result.omit_mdraid" ]
  [ "$(when 'Remove the initramfs setting where md stays in it')" = "not storage_wiring_result.omit_mdraid" ]
  [[ "$(when 'Read what the initramfs holds')" == "storage_wiring_result.omit_mdraid or storage_wiring_result.root_md_uuid is truthy or"* ]]
  rebuild=$(when 'Rebuild the initramfs when what it holds of md or of the SSH unlock is not what is wanted')
  [[ $rebuild == *"storage_wiring_result.omit_mdraid and 'mdraid' in storage_initramfs.stdout_lines"* ]]
  [[ $rebuild == *"storage_wiring_result.root_md_uuid is truthy and ('mdraid' not in storage_initramfs.stdout_lines or storage_mdadm_conf is changed)"* ]]
  [ "$(yq '.[] | select(.name == "Make the initramfs assemble only the root'"'"'s array") | .["ansible.builtin.command"]' "$w")" = \
    "grubby --update-kernel=ALL --args=rd.md.uuid={{ storage_wiring_result.root_md_uuid }}" ]
  [[ "$(when 'Make the initramfs assemble only the root'"'"'s array')" == *"reject('search', 'rd.md.uuid=' ~ storage_wiring_result.root_md_uuid)"* ]]
}

# --- Review round 1

# --- Review round 2

# --- The final review

# surviving_half: vms isn't assembled, its superblock is on the first drive's partition 5, and the second drive's
# partition 5 is there and blank.
surviving_half() { sc 'del(.arrays.vms.dev) | .drives[strenv(hdd2)].partitions[4].content = null'; }
