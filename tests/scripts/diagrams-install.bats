#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# scripts/diagrams/install.sh, on a copy of it, with a stub npm.

setup() {
  dir=$BATS_TEST_TMPDIR/diagrams
  mkdir -p "$dir" "$BATS_TEST_TMPDIR/bin"
  cp "$BATS_TEST_DIRNAME/../../scripts/diagrams/install.sh" "$dir/"
  echo '{"lock": 1}' >"$dir/package-lock.json"
  export CALLS=$BATS_TEST_TMPDIR/calls FAIL=$BATS_TEST_TMPDIR/npm-fails
  cat >"$BATS_TEST_TMPDIR/bin/npm" <<'EOF'
#!/usr/bin/env bash
echo "$PWD: $*" >>"$CALLS"
[[ ! -e $FAIL ]] || exit 1
mkdir -p node_modules
EOF
  chmod +x "$BATS_TEST_TMPDIR/bin/npm"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

@test "installs beside itself once, and again when the lockfile changes" {
  "$dir/install.sh"
  "$dir/install.sh"
  [ "$(($(wc -l <"$CALLS")))" -eq 1 ]
  [[ "$(cat "$CALLS")" == *"/diagrams: ci --ignore-scripts"* ]]
  echo '{"lock": 2}' >"$dir/package-lock.json"
  "$dir/install.sh"
  [ "$(($(wc -l <"$CALLS")))" -eq 2 ]
}

@test "an install that failed runs again" {
  touch "$FAIL"
  run "$dir/install.sh"
  [ "$status" -ne 0 ]
  rm "$FAIL"
  "$dir/install.sh"
  [ "$(($(wc -l <"$CALLS")))" -eq 2 ]
}
