# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# No text file holds a merge conflict marker: a line that starts with seven
# '<' or '>' and a space. A '=======' line alone is not counted, since
# Markdown underlines a heading with one.

check_conflict_markers() {
  local files hits
  files=$(check_files) || return 1
  [[ -n $files ]] || return 0
  # NUL-separated: BSD xargs, on macOS, has no -d.
  hits=$(tr '\n' '\0' <<<"$files" | xargs -0 grep -HInE '^(<<<<<<<|>>>>>>>) ' --) || true
  [[ -n $hits ]] || return 0
  awk '
    match($0, /:[0-9]+:(<<<<<<<|>>>>>>>) /) {
      file = substr($0, 1, RSTART - 1)
      rest = substr($0, RSTART + 1)
      line = substr(rest, 1, index(rest, ":") - 1)
      if (!(file in lines)) {
        order[++n] = file
        lines[file] = line
      } else {
        lines[file] = lines[file] "," line
      }
    }
    END {
      for (i = 1; i <= n; i++) {
        f = order[i]
        print f ": conflict marker on line " lines[f]
      }
      exit (n > 0 ? 1 : 0)
    }
  ' <<<"$hits"
}
