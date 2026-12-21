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

# A repository with a fixture that has no cluster, the bridge, and the drivers in DRIVERS; oras lists the tags in $TAGS_<driver>.
listing_repo() {
  local d
  fake=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fake/scripts" "$fake/cli" "$fake/autark8s-tools/lib" "$fake/fixture-projects/forgejo/kubernetes" \
    "$fake/kubernetes/controllers/adi-bridge" "$fake/kubernetes/controllers/external-dns/provider/adi"
  cp "$repo/scripts/scan-cluster-images" "$fake/scripts/"
  echo '{}' >"$fake/renovate.json"
  echo 'flux_clusters() { :; }' >"$fake/autark8s-tools/lib/lib.sh"
  # The fixture takes external-dns, a part the bridge's patch sits in, and an app.
  mkdir -p "$fake/kubernetes/apps/demo"
  printf '%s\n' '- ../autark8s/controllers/external-dns' '- ../autark8s/apps/demo' >"$fake/fixture-projects/forgejo/kubernetes/kustomization.yaml"
  cp "$repo/kubernetes/controllers/adi-bridge/deployment.yaml" "$fake/kubernetes/controllers/adi-bridge/"
  cp "$repo/kubernetes/controllers/external-dns/provider/adi/helmrelease-patch.yaml" "$fake/kubernetes/controllers/external-dns/provider/adi/"
  for d in "$@"; do mkdir -p "$fake/adi/drivers/$d"; done
  # go builds nothing; curl answers as Envoy Gateway's source does.
  cat >"$BATS_TEST_TMPDIR/bin/go" <<'STUB'
#!/usr/bin/env bash
mkdir -p "$(dirname "${*: -2:1}")"
STUB
  cat >"$BATS_TEST_TMPDIR/bin/curl" <<'STUB'
#!/usr/bin/env bash
echo 'DefaultEnvoyProxyImage = "docker.io/envoyproxy/envoy:distroless-v1.0.0"'
STUB
  cat >"$BATS_TEST_TMPDIR/bin/oras" <<'STUB'
#!/usr/bin/env bash
last=${*: -1}
cat "$TAGS_DIR/${last##*/}" 2>/dev/null || { echo "name unknown" >&2; exit 1; }
STUB
  chmod +x "$BATS_TEST_TMPDIR"/bin/*
  export TAGS_DIR=$BATS_TEST_TMPDIR/driver-tags
  mkdir -p "$TAGS_DIR"
}

@test "the listing names the bridge's image and the newest released image of each driver" {
  listing_repo azure route53
  printf '%s\n' 0.1.0 sha256-abc 0.2.0 0.10.0 latest >"$TAGS_DIR/adi-driver-azure"
  printf '%s\n' 0.2.0 >"$TAGS_DIR/adi-driver-route53"
  run "$fake/scripts/scan-cluster-images" --list
  [ "$status" -eq 0 ]
  [[ $output == *"ghcr.io/a-h-i/autark8s/adi-bridge:"* ]]
  [[ $output == *"ghcr.io/a-h-i/autark8s/adi-driver-azure:0.10.0"* ]]
  [[ $output == *"ghcr.io/a-h-i/autark8s/adi-driver-route53:0.2.0"* ]]
  [[ $output != *"adi-driver-azure:0.2.0"* ]]
}

@test "a driver whose images can't be listed fails the listing" {
  listing_repo azure
  run "$fake/scripts/scan-cluster-images" --list
  [ "$status" -eq 1 ]
  [[ $output == *"adi-driver-azure"*"can't be listed"* ]]
}

@test "a driver with no released image fails the listing" {
  listing_repo azure
  printf '%s\n' sha256-abc latest >"$TAGS_DIR/adi-driver-azure"
  run "$fake/scripts/scan-cluster-images" --list
  [ "$status" -eq 1 ]
  [[ $output == *"adi-driver-azure"*"no released image"* ]]
}

@test "a platform part that no fixture cluster takes still fails the listing" {
  listing_repo
  mkdir -p "$fake/kubernetes/apps/orphan"
  run "$fake/scripts/scan-cluster-images" --list
  [ "$status" -eq 1 ]
  [[ $output == *"the fixture takes no apps/orphan"* ]]
}

@test "a bridge whose image can't be read fails the listing" {
  listing_repo
  echo 'kind: Deployment' >"$fake/kubernetes/controllers/adi-bridge/deployment.yaml"
  run "$fake/scripts/scan-cluster-images" --list
  [ "$status" -eq 1 ]
  [[ $output == *"the ADI bridge names no image"* ]]
}

@test "a listing that prints nothing fails the scan, which scans nothing" {
  listing_repo
  printf '#!/usr/bin/env bash\nexit 0\n' >"$BATS_TEST_TMPDIR/bin/sort"
  chmod +x "$BATS_TEST_TMPDIR/bin/sort"
  run "$fake/scripts/scan-cluster-images"
  [ "$status" -eq 1 ]
  [[ $output == *"names no image"* ]]
}
