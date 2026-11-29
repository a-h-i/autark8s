# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every file follows .editorconfig: UTF-8, LF, a final newline, no trailing
# whitespace, and spaces, not tabs. Indent size isn't checked: Markdown lists,
# continuation lines and vendored CRDs align to other widths.
check_editorconfig() {
  local files
  files=$(check_files) || return 1
  [[ -n $files ]] || return 0
  # NUL-separated: BSD xargs, on macOS, has no -d.
  tr '\n' '\0' <<<"$files" | xargs -0 editorconfig-checker -no-color -disable-indent-size
}
