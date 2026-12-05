# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every module in tofu/modules/, and every root directly under tofu/, that has
# a tests/ folder passes `tofu test`.
check_tofu_test() {
  local d out bad=0
  for d in tofu/modules/*/ tofu/*/; do
    d=${d%/}
    [[ -d $d/tests ]] || continue
    if ! out=$(tofu -chdir="$d" init -backend=false -input=false -no-color 2>&1 \
      && tofu -chdir="$d" test -no-color 2>&1); then
      echo "$d: tofu test failed"
      sed 's/^/  /' <<<"$out"
      bad=1
    fi
  done
  return "$bad"
}
