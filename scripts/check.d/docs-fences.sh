# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every fenced code block in docs/ and design/ names its language, so the website
# highlights it instead of rendering plain text.
check_docs_fences() {
  local bad=0 out
  out=$(check_files | grep -E '^(docs|design)/.*\.md$' | {
    unread=0
    while IFS= read -r file; do
      python3 - "$REPO_ROOT/$file" "$file" <<'PY' || unread=1
import re, sys

path, name = sys.argv[1], sys.argv[2]
with open(path) as f:
    lines = f.readlines()
in_fence = False
fence_char = None
fence_len = 0
for i, line in enumerate(lines, 1):
    m = re.match(r'^(\s*)(`{3,}|~{3,})(.*)$', line.rstrip('\n'))
    if not m:
        continue
    ticks = m.group(2)
    rest = m.group(3).strip()
    if not in_fence:
        if rest == '':
            print(f'{name}:{i}: fenced code block has no language tag')
        in_fence = True
        fence_char = ticks[0]
        fence_len = len(ticks)
    elif ticks[0] == fence_char and len(ticks) >= fence_len and rest == '':
        in_fence = False
PY
    done
    exit "$unread"
  }) || bad=1
  if [[ -n $out ]]; then
    printf '%s\n' "$out"
    bad=1
  fi
  return "$bad"
}
