#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/tools-docs, against a copy of the real tools.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  bin=$BATS_TEST_TMPDIR/bin
  cp -R "$repo/autark8s-tools/bin" "$bin"
}

tools_docs() {
  "$repo/scripts/tools-docs" --bin "$bin"
}

@test "the page has every tool under Hosts" {
  run tools_docs
  [ "$status" -eq 0 ]
  groups=$(grep '^## ' <<<"$output")
  [ "$groups" = "## Hosts" ]
  # Every tool in bin/ has a heading.
  for f in "$bin"/*; do
    grep -qx "### $(basename "$f")" <<<"$output"
  done
  # A tool's heading follows its group's heading.
  [ "$(awk '/^## /{g=$0} /^### autark8s-hetzner-auction-watch$/{print g}' <<<"$output")" = "## Hosts" ]
}

@test "the auction watcher is its first docstring line and a link to its page" {
  run tools_docs
  section=$(awk '/^### autark8s-hetzner-auction-watch$/{f=1; next} f && /^##/{exit} f' <<<"$output")
  first=$(sed -n '/^"""/{s/^"""//;p;q;}' "$bin/autark8s-hetzner-auction-watch")
  [[ "$section" == *"$first"* ]]
  [[ "$section" == *"](autark8s-hetzner-auction-watch.md)"* ]]
}

@test "fails naming a tool in bin/ that is not in the list" {
  printf '#!/usr/bin/env bash\n# a\n# b\n# c\n\n# Usage: autark8s-new\n#\n# New.\ntrue\n' >"$bin/autark8s-new"
  run tools_docs
  [ "$status" -ne 0 ]
  [[ "$output" == *"autark8s-new"* ]]
}

@test "fails naming a tool the list names that is not in bin/" {
  rm "$bin/autark8s-hetzner-auction-watch"
  run tools_docs
  [ "$status" -ne 0 ]
  [[ "$output" == *"autark8s-hetzner-auction-watch"* ]]
}

@test "two runs give the same bytes" {
  tools_docs >"$BATS_TEST_TMPDIR/a.md"
  tools_docs >"$BATS_TEST_TMPDIR/b.md"
  cmp "$BATS_TEST_TMPDIR/a.md" "$BATS_TEST_TMPDIR/b.md"
}
