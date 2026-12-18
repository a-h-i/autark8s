# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every file follows .editorconfig (the project's, else the default in share/):
# UTF-8, LF, a final newline, no trailing whitespace, and spaces, not tabs.
# Indent size isn't checked: Markdown lists, continuation lines and vendored
# CRDs align to other widths.
check_editorconfig() {
  local files
  files=$(check_files) || return 1
  [[ -n $files ]] || return 0
  [[ -f $REPO_ROOT/.editorconfig ]] || {
    editorconfig_with_default "$files"
    return
  }
  # NUL-separated: BSD xargs, on macOS, has no -d.
  tr '\n' '\0' <<<"$files" | xargs -0 editorconfig-checker -no-color -disable-indent-size
}

# editorconfig-checker reads .editorconfig only above the files, so they are linked into a folder that holds the default.
editorconfig_with_default() {
  (
    local farm f
    farm=$(mktemp -d) || exit 1
    trap 'rm -rf -- "$farm"' EXIT
    trap 'exit 1' INT TERM HUP
    cp -- "$CHECK_HOME/share/.editorconfig" "$farm/.editorconfig" || exit 1
    while IFS= read -r f; do
      mkdir -p -- "$farm/$(dirname -- "$f")" && ln -s -- "$REPO_ROOT/$f" "$farm/$f" || exit 1
    done <<<"$1"
    cd -- "$farm" || exit 1
    tr '\n' '\0' <<<"$1" | xargs -0 editorconfig-checker -no-color -disable-indent-size
  )
}
