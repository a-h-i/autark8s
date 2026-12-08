# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every admin's SSH key and age key in autark8s.yaml is one `autark8s admin add:ssh` and `add:age`
# would write: it parses, and no other admin (or, for an age key, cluster) has it. Runs
# `autark8s admin check:ssh` and `check:age` on the project at the checked root, never one above it.
# Skipped without autark8s.yaml or the autark8s command.
check_admin_keys() {
  local kind out lines bad=0
  [[ -f $REPO_ROOT/autark8s.yaml ]] || return 0
  command -v autark8s >/dev/null || return 0
  for kind in ssh age; do
    out=$(autark8s --project "$REPO_ROOT" admin "check:$kind" 2>&1) && continue
    mapfile -t lines <<<"$out"
    printf 'autark8s.yaml: %s\n' "${lines[@]}"
    bad=1
  done
  return "$bad"
}
