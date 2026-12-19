# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.
# web-docs/flows/*.yaml match web-docs/flows.schema.json, and web-docs/flows.json is what cli/genflows writes.
# Passes when the tree has no cli/genflows or web-docs/flows/.
check_landing_flows() {
  local dir=$REPO_ROOT/cli flows_dir=$REPO_ROOT/web-docs/flows schema=$REPO_ROOT/web-docs/flows.schema.json
  local target=$REPO_ROOT/web-docs/flows.json
  [[ -d $dir/genflows && -d $flows_dir ]] || return 0

  local failed=0 f out tmp
  for f in "$flows_dir"/*.yaml "$flows_dir"/*.yml; do
    [[ -f $f ]] || continue
    if ! out=$(jv "$schema" "$f" 2>&1); then
      echo "${f#"$REPO_ROOT"/}: does not match web-docs/flows.schema.json"
      sed 's/^/  /' <<<"$out"
      failed=1
    fi
  done
  [[ $failed -eq 0 ]] || return 1

  tmp=$(mktemp -d)
  # shellcheck disable=SC2064
  trap "rm -rf '$tmp'" RETURN
  if ! out=$(cd "$dir" && go run ./genflows --root "$REPO_ROOT" --out "$tmp/flows.json" 2>&1); then
    echo "cli/genflows: the generator failed"
    sed 's/^/  /' <<<"$out"
    return 1
  fi
  if ! cmp -s "$tmp/flows.json" "$target"; then
    echo "web-docs/flows.json: not what cli/genflows writes; run 'mise run landing-flows'"
    return 1
  fi
}
