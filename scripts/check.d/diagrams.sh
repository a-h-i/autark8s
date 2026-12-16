# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The README's diagrams in design/assets/ are what scripts/diagrams generates from
# the example topology and web-docs/components.yaml: each committed SVG equals the generator's output.
# - components.yaml matches web-docs/components.schema.json.
# - Every component the reference clusters deploy has an entry, and every logo file exists.
# - The npm packages the module pins are installed first, when they are not.
# Passes when the tree has no scripts/diagrams module.
check_diagrams() {
  local dir=$REPO_ROOT/scripts/diagrams tmp out bad=0 name
  [[ -f $dir/go.mod ]] || return 0
  if ! out=$(jv -f "$REPO_ROOT/web-docs/components.schema.json" "$REPO_ROOT/web-docs/components.yaml" 2>&1); then
    echo "web-docs/components.yaml: does not match web-docs/components.schema.json"
    { grep -E '^ *- at ' <<<"$out" || echo "$out"; } | sed 's/^/  /'
    return 1
  fi
  if ! out=$("$dir/install.sh" 2>&1); then
    echo "scripts/diagrams: the npm packages did not install"
    sed 's/^/  /' <<<"$out"
    return 1
  fi
  tmp=$(mktemp -d)
  # shellcheck disable=SC2064
  trap "rm -rf '$tmp'" RETURN
  if ! out=$(cd "$dir" && go run . --root "$REPO_ROOT" --out "$tmp" 2>&1); then
    echo "scripts/diagrams: the generator failed"
    sed 's/^/  /' <<<"$out"
    return 1
  fi
  for name in architecture-overview.svg architecture-layers.svg; do
    if ! cmp -s "$tmp/$name" "$REPO_ROOT/design/assets/$name"; then
      echo "design/assets/$name: not what scripts/diagrams generates; run 'mise run diagrams'"
      bad=1
    fi
  done
  return "$bad"
}
