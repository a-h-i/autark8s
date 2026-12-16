#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for which releases and units packaging/releases, packaging/build-unit and packaging/require-checks take, in a fixture repository
# whose build-tools images print what they are asked to run.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  mkdir "$BATS_TEST_TMPDIR/repo"
  cd "$BATS_TEST_TMPDIR/repo" || return
  mkdir -p packaging/{one,two,three}
  cp "$repo"/packaging/{lib.sh,releases,build-unit,require-checks} packaging/
  printf 'alma: [10, 11]\nfedora: [45]\ndebian: [trixie]\n' >packaging/distributions.yaml
  echo 'distributions: [alma, fedora]' >packaging/one/unit.yaml
  printf 'distributions: [alma]\nneeds: [one]\n' >packaging/two/unit.yaml
  echo 'distributions: [fedora, arch]' >packaging/three/unit.yaml
  for dist in alma fedora; do
    mkdir -p "images/$dist-build-tools"
    printf '#!/usr/bin/env bash\necho "%s: $*"\n' "$dist" >"images/$dist-build-tools/run"
    chmod +x "images/$dist-build-tools/run"
  done
}

@test "a unit is built for each listed release of the distributions it names" {
  run packaging/releases one
  [[ $output == $'alma 10\nalma 11\nfedora 45' ]]
  run packaging/releases three
  [[ $output == "fedora 45" ]]
}

@test "with no unit, the releases are those some unit is built for" {
  run packaging/releases --json
  [[ $output == '[{"dist":"alma","release":"10"},{"dist":"alma","release":"11"},{"dist":"fedora","release":"45"}]' ]]
}

@test "with no unit, every unit of the distribution is built, for the release named" {
  run packaging/build-unit alma 11
  [ "$status" -eq 0 ]
  [[ $(grep '^alma:' <<<"$output") == $'alma: --release 11 packaging/build-rpm one packaging/one/build/alma11/rpm\nalma: --release 11 packaging/build-rpm two packaging/two/build/alma11/rpm' ]]
}

@test "a unit is built alone, and --with-needs builds what it needs too" {
  run packaging/build-unit alma 10 two
  [[ $(grep -c '^alma:' <<<"$output") == 1 ]]
  run packaging/build-unit --with-needs alma 10 two
  [[ $(sed -nE 's/^alma: .*build-rpm ([a-z]+) .*/\1/p' <<<"$output") == $'two\none' ]]
}

@test "--local builds a unit alone, where nothing publishes it from" {
  run packaging/build-unit --local alma 10 two
  [ "$status" -eq 0 ]
  [[ $(grep '^alma:' <<<"$output") == 'alma: --release 10 packaging/build-rpm --local two packaging/two/build/local/alma10/rpm' ]]
}

@test "a release the file does not list is refused, and nothing is built" {
  run packaging/build-unit alma 9
  [ "$status" -eq 1 ]
  [[ $output == *"packaging/distributions.yaml lists no release 9 of alma"* ]]
  [[ $output != *"build-rpm"* ]]
}

# refused FILE: packaging/releases, for a unit and for all, and packaging/build-unit fail and name FILE.
refused() {
  local command
  for command in "releases" "releases --json one" "build-unit fedora 45 one"; do
    # shellcheck disable=SC2086 # The command and its arguments.
    run packaging/$command
    [ "$status" -eq 1 ]
    [[ $output == *"$1: "* ]]
    [[ $output != *"build-rpm"* ]]
  done
}

@test "a list in a form the scripts do not read is refused, never skipped" {
  cp packaging/distributions.yaml good
  for text in $'alma:\n  - 10\nfedora: [45]' $'alma: [10,\n  11]\nfedora: [45]' $'alma: 10\nfedora: [45]' $'alma: [\'10\']\nfedora: [45]'; do
    echo "$text" >packaging/distributions.yaml
    refused packaging/distributions.yaml
  done
  cp good packaging/distributions.yaml
  printf 'distributions:\n  - alma\n' >packaging/two/unit.yaml
  refused packaging/two/unit.yaml
  echo 'distribution: [alma]' >packaging/two/unit.yaml
  refused packaging/two/unit.yaml
}

@test "comments, blank lines and quoted items are read" {
  printf '# The releases.\n\nalma: ["10", 11] # two\nfedora: []\n' >packaging/distributions.yaml
  run packaging/releases
  [ "$status" -eq 0 ]
  [[ $output == $'alma 10\nalma 11' ]]
}

# needs FILTER: what `toJSON(needs)` gives the publish job when the check of unit one ran and the others' had nothing
# to check, changed by a jq filter.
needs() {
  NEEDS=$(jq -n '{
    changes: {result: "success", outputs: {one: "true", two: "false", three: "false", releases: "[]"}},
    one: {result: "success", outputs: {}}, two: {result: "skipped", outputs: {}}, three: {result: "skipped", outputs: {}}
  } | '"$1")
  export NEEDS
  run packaging/require-checks
}

@test "units whose checks passed, or had nothing to check, may be published" {
  needs .
  [ "$status" -eq 0 ]
}

@test "a unit with no check the publish job waited for stops the publish" {
  # A new folder nobody wired, a job left out of the needs, and a job whose paths nobody matched.
  mkdir packaging/four
  echo 'distributions: [alma]' >packaging/four/unit.yaml
  needs .
  [ "$status" -eq 1 ]
  [[ $output == *"four: "* ]]
  rm -r packaging/four
  needs 'del(.two)'
  [ "$status" -eq 1 ]
  [[ $output == *"two: "* ]]
  needs 'del(.changes.outputs.two)'
  [ "$status" -eq 1 ]
  [[ $output == *"two: "* ]]
}

@test "a check that had to run and did not pass stops the publish, and so does a run with no needs" {
  for result in skipped failure cancelled; do
    needs ".one.result = \"$result\""
    [ "$status" -eq 1 ]
    [[ $output == *"one: "*"$result"* ]]
  done
  NEEDS='' run packaging/require-checks
  [ "$status" -ne 0 ]
}
