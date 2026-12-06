# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.
# docs/cli/autark8s.md is what cli/gendocs writes from the autark8s command's help.
# Passes when the tree has no cli/gendocs.
check_cli_docs() {
  local dir=$REPO_ROOT/cli out tmp
  [[ -d $dir/gendocs ]] || return 0
  tmp=$(mktemp -d)
  # shellcheck disable=SC2064
  trap "rm -rf '$tmp'" RETURN
  if ! out=$(cd "$dir" && go run ./gendocs 2>&1 >"$tmp/autark8s.md"); then
    echo "cli/gendocs: the generator failed"
    sed 's/^/  /' <<<"$out"
    return 1
  fi
  if ! cmp -s "$tmp/autark8s.md" "$REPO_ROOT/docs/cli/autark8s.md"; then
    echo "docs/cli/autark8s.md: not what cli/gendocs writes; run 'mise run cli-docs'"
    return 1
  fi
}
