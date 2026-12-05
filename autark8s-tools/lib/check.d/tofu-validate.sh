# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every root module in tofu/clusters/ passes `tofu validate`. Passes when there are none.
check_tofu_validate() {
  local d out data cache bad=0
  # One provider cache for the run: the roots share most of their providers.
  cache=$(mktemp -d) || return 1
  for d in tofu/clusters/*/; do
    d=${d%/}
    [[ -d $d ]] || continue
    data=$(mktemp -d) || return 1
    if ! out=$(TF_DATA_DIR=$data TF_PLUGIN_CACHE_DIR=$cache tofu -chdir="$d" init -backend=false -input=false -lockfile=readonly -no-color 2>&1 \
      && TF_DATA_DIR=$data tofu -chdir="$d" validate -no-color 2>&1); then
      echo "$d: tofu validate failed"
      sed 's/^/  /' <<<"$out"
      bad=1
    fi
    rm -rf -- "$data"
  done
  rm -rf -- "$cache"
  return "$bad"
}
