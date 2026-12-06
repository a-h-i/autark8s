# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.
# docs/cli/autark8s-tools.md is what scripts/tools-docs writes from the tools' headers.
# Passes when the tree has no scripts/tools-docs.
check_tools_docs() {
  local gen=$REPO_ROOT/scripts/tools-docs out tmp
  [[ -f $gen ]] || return 0
  tmp=$(mktemp -d)
  # shellcheck disable=SC2064
  trap "rm -rf '$tmp'" RETURN
  if ! out=$("$gen" 2>&1 >"$tmp/autark8s-tools.md"); then
    echo "scripts/tools-docs: the generator failed"
    sed 's/^/  /' <<<"$out"
    return 1
  fi
  if ! cmp -s "$tmp/autark8s-tools.md" "$REPO_ROOT/docs/cli/autark8s-tools.md"; then
    echo "docs/cli/autark8s-tools.md: not what scripts/tools-docs writes; run 'mise run tools-docs'"
    return 1
  fi
}
