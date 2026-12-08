# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every admin's SSH key in autark8s.yaml is one `autark8s admin add:ssh` would write: it parses as
# its kind, has no comment, and no other admin has it. Runs `autark8s admin check:ssh` on the
# project at the checked root, never one above it. Skipped without autark8s.yaml or the autark8s command.
check_admin_ssh_keys() {
  local out lines
  [[ -f $REPO_ROOT/autark8s.yaml ]] || return 0
  command -v autark8s >/dev/null || return 0
  out=$(autark8s --project "$REPO_ROOT" admin check:ssh 2>&1) && return 0
  mapfile -t lines <<<"$out"
  printf 'autark8s.yaml: %s\n' "${lines[@]}"
  return 1
}
