#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/scan-cluster-images on images named by the test, with stubs of trivy and oras.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  command -v jq >/dev/null || skip "jq is not installed"
  export FOUND=$BATS_TEST_TMPDIR/found TAGS=$BATS_TEST_TMPDIR/tags RETRY_DELAY=0
  mkdir "$BATS_TEST_TMPDIR/bin" "$FOUND" "$BATS_TEST_TMPDIR/scripts"
  # The script reads the renovate.json beside its folder.
  scan=$BATS_TEST_TMPDIR/scripts/scan-cluster-images
  cp "$repo/scripts/scan-cluster-images" "$scan"
  echo '{}' >"$BATS_TEST_TMPDIR/renovate.json"
  # Prints the findings file of the image, its last argument; fails as trivy does for an image it can't read.
  cat >"$BATS_TEST_TMPDIR/bin/trivy" <<'STUB'
#!/usr/bin/env bash
[[ $* != *--download-* ]] || exit 0
image=${*: -1} image=${image%%@*}
cat "$FOUND/${image##*/}" 2>/dev/null || { echo "FATAL unable to find the specified image" >&2; exit 1; }
STUB
  cat >"$BATS_TEST_TMPDIR/bin/oras" <<'STUB'
#!/usr/bin/env bash
cat "$TAGS"
STUB
  chmod +x "$BATS_TEST_TMPDIR"/bin/*
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

# findings IMAGE [ID:SEVERITY:FIXED]...: what trivy finds in the image.
findings() {
  local image=$1
  shift
  printf '%s\n' "$@" | jq -Rn '{Results: [{Vulnerabilities: [inputs | select(. != "") | split(":")
    | {VulnerabilityID: .[0], PkgName: "p", Severity: .[1], FixedVersion: .[2]}]}]}' >"$FOUND/$image"
}

@test "a newer image that clears a critical finding fails, and names both" {
  findings app:1.2.0 CVE-1:CRITICAL:9 CVE-2:HIGH:9
  findings app:1.10.0 CVE-2:HIGH:9
  printf '%s\n' 1.2.0 1.9.0 1.10.0 1.11.0-rc.1 2.0.0 latest >"$TAGS"
  run "$scan" example.org/app:1.2.0
  [ "$status" -eq 1 ]
  [[ $output == *"example.org/app:1.2.0: 1.10.0 clears CVE-1"* ]]
}

@test "a critical finding the newest image still has passes, and is listed" {
  findings app:v1.2.0-alpine CVE-1:CRITICAL:9
  findings app:v1.3.0-alpine CVE-1:CRITICAL:9
  printf '%s\n' v1.2.0-alpine v1.3.0-alpine v1.4.0 >"$TAGS"
  run "$scan" example.org/app:v1.2.0-alpine@sha256:0
  [ "$status" -eq 0 ]
  [[ $output == *"| \`example.org/app:v1.2.0-alpine\` | 1 | 0 | v1.3.0-alpine |"* ]]
}

@test "a critical finding in the newest image of its major version passes" {
  findings app:1.2.0 CVE-1:CRITICAL:9
  printf '%s\n' 1.2.0 2.0.0 >"$TAGS"
  run "$scan" example.org/app:1.2.0
  [ "$status" -eq 0 ]
  [[ $output == *"| \`example.org/app:1.2.0\` | 1 | 0 | none |"* ]]
}

@test "an image that can't be scanned fails, and the others are still reported" {
  findings other:1.0.0 CVE-1:HIGH:9
  run "$scan" example.org/app:1.2.0 example.org/other:1.0.0
  [ "$status" -eq 1 ]
  [[ $output == *"example.org/app:1.2.0: not scanned: FATAL unable to find the specified image"* ]]
  [[ $output == *"| \`example.org/other:1.0.0\` | 0 | 1 |"* ]]
}

@test "an image whose findings trivy wrote unreadably fails as not scanned" {
  echo 'not json' >"$FOUND/app:1.2.0"
  run "$scan" example.org/app:1.2.0
  [ "$status" -eq 1 ]
  [[ $output == *"example.org/app:1.2.0: not scanned: "* ]]
  [[ $output != *"| \`example.org/app:1.2.0\` | 0 | 0 |"* ]]
}

@test "a newer image whose findings trivy wrote unreadably is not said to clear a finding" {
  findings app:1.2.0 CVE-1:CRITICAL:9
  echo 'not json' >"$FOUND/app:1.3.0"
  printf '%s\n' 1.2.0 1.3.0 >"$TAGS"
  run "$scan" example.org/app:1.2.0
  [ "$status" -eq 1 ]
  [[ $output == *"example.org/app:1.3.0: not scanned: "* ]]
  [[ $output != *"clears"* ]]
}

@test "a newer image renovate.json does not allow is passed over" {
  findings app:1.2.0 CVE-1:CRITICAL:9
  findings app:1.4.1 CVE-1:CRITICAL:9
  findings app:1.5.0
  printf '%s\n' 1.2.0 1.4.1 1.5.0 >"$TAGS"
  printf '%s\n' '{"packageRules": [{"matchDepNames": ["example.org/app"], "allowedVersions": "/^1\\.\\d*[02468]\\./"}]}' >"$BATS_TEST_TMPDIR/renovate.json"
  run "$scan" example.org/app:1.2.0
  [ "$status" -eq 0 ]
  [[ $output == *"| \`example.org/app:1.2.0\` | 1 | 0 | 1.4.1 |"* ]]
}
