# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# No text file holds a merge conflict marker: a line that starts with seven
# '<' or '>' and a space. A '=======' line alone is not counted, since
# Markdown underlines a heading with one.

check_conflict_markers() {
  local f hits bad=0
  while IFS= read -r f; do
    hits=$(grep -InE '^(<<<<<<<|>>>>>>>) ' -- "$f" | cut -d: -f1 | paste -sd, -) || true
    [[ -n $hits ]] || continue
    echo "$f: conflict marker on line $hits"
    bad=1
  done < <(check_files)
  return "$bad"
}
