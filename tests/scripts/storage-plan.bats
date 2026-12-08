#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the storage planner against what unit tests can't see: the role's observation keys and wrapper, and a
# real capture. The planner's rules are in the collection's unit tests (tests/unit/plugins/filter/test_storage_plan.py).

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$repo/tests/scripts/fixtures/storage-plan
  planner=$repo/ansible/ansible_collections/autark8s/host/plugins/filter/storage_plan.py
}

# errors, actions: the plan's refusals, or its actions as "<action> <target>", one per line.
errors() { yq -p json '.errors | join("\n")' <<<"$output"; }
actions() { yq -p json '.actions[] | .action + " " + .target' <<<"$output"; }

# no_errors: the planner ran and refuses nothing.
no_errors() {
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(errors)" = "" ] || {
    echo "unexpected refusal: $(errors)"; return 1
  }
}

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

@test "a real capture of a mirrored host, its EFI array's members carrying linux_raid_member and vfat, plans nothing" {
  cp "$fx/host-c.declared.json" "$BATS_TEST_TMPDIR/decl.json"
  yq -i -p json -o json 'del(.storage.volume_groups.vms)' "$BATS_TEST_TMPDIR/decl.json"
  cp "$fx/host-c-installed.capture.json" "$BATS_TEST_TMPDIR/obs.json"
  run python3 -I "$planner" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
  no_errors
  [ "$(actions)" = "" ]
}
