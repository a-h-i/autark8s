# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Downloaded providers are cached in $TF_PLUGIN_CACHE_DIR, or else the checked tree's .cache/tofu-providers, so a
# later run downloads none: delete the folder to fetch them again. OpenTofu locks the cache, so runs may share it.

# Every root module in tofu/clusters/ passes `tofu validate`. Passes when there are none. It catches a root that
# passes a module an input it doesn't take, not a provider wired to the wrong host.
check_tofu_validate() {
  local d out data cache=${TF_PLUGIN_CACHE_DIR:-$REPO_ROOT/.cache/tofu-providers} bad=0
  mkdir -p -- "$cache" || return 1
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
  return "$bad"
}
