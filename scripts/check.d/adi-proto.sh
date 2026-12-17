# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The Go code in adi/proto/ is what buf generates from ADI's schema: each committed file equals
# the generator's output, and no file is missing or left over.
# Passes when the tree has no adi/buf.gen.yaml.
check_adi_proto() {
  local dir=$REPO_ROOT/adi tmp out name bad=0
  [[ -f $dir/buf.gen.yaml ]] || return 0
  tmp=$(mktemp -d)
  # shellcheck disable=SC2064
  trap "rm -rf '$tmp'" RETURN
  if ! out=$(cd "$dir" && BUF_CACHE_DIR=$tmp/cache buf generate --output "$tmp" 2>&1); then
    echo "adi/proto: buf failed"
    sed 's/^/  /' <<<"$out"
    return 1
  fi
  while IFS= read -r name; do
    if ! cmp -s "$tmp/proto/$name" "$dir/proto/$name"; then
      echo "adi/proto/$name: not what buf generates from the schema; run 'mise run adi-proto'"
      bad=1
    fi
  done < <({ (cd "$tmp/proto" && find . -name '*.pb.go') && (cd "$dir/proto" && find . -name '*.pb.go'); } | sed 's|^\./||' | sort -u)
  return "$bad"
}
