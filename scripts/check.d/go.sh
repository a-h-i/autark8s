# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every Go module, a folder with a go.mod, is formatted with gofmt and passes
# `go vet` and `go test`. Passes when there are none.
check_go() {
  local mod dir out bad=0
  while IFS= read -r mod; do
    dir=$(dirname "$mod")
    if out=$(gofmt -l "$dir") && [[ -n $out ]]; then
      echo "not formatted with gofmt:"
      sed 's/^/  /' <<<"$out"
      bad=1
    fi
    if ! out=$(cd "$dir" && go vet ./... 2>&1 && go test ./... 2>&1); then
      echo "$dir: go vet or go test failed"
      sed 's/^/  /' <<<"$out"
      bad=1
    fi
  done < <(check_files | grep -E '(^|/)go\.mod$')
  return "$bad"
}
