#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for packaging/publish-deb and the scripts it runs, in a fixture repository whose one unit
# (fixtures/deb-unit) has a deb, signed with a key made for the run. The target is a local folder, or a stub `aws` over one.

setup_file() {
  local repo fixture
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  command -v podman >/dev/null || command -v docker >/dev/null || return 0
  # Under the checkout, as the image mounts nothing else that every runtime can read.
  mkdir -p "$repo/packaging/build"
  fixture=$(mktemp -d "$repo/packaging/build/publish-deb-test.XXXXXX")
  echo "$fixture" >"$BATS_FILE_TMPDIR/fixture"
  # v1 and v2 are two versions of the unit's deb, other has another deb under v1's file name, and changed is v1 with a
  # script that changes the installed file.
  for version in v1 v2 other; do
    mkdir -p "$fixture/$version/packaging"
    cp -R "$BATS_TEST_DIRNAME/fixtures/deb-unit" "$fixture/$version/packaging/unit"
    cp "$repo/LICENSE" "$fixture/$version/"
  done
  echo 'Other contents.' >"$fixture/other/packaging/unit/greeting"
  sed 's/^publish-test (1)/publish-test (2)/' "$BATS_TEST_DIRNAME/fixtures/deb-unit/debian/changelog" \
    >"$fixture/v2/packaging/unit/debian/changelog"
  # shellcheck disable=SC2016
  "$repo/images/debian-build-tools/run" bash -c '
    set -euo pipefail
    cd "$1"
    export GNUPGHOME=$(mktemp -d)
    for key in key stranger; do
      gpg --batch --quiet --passphrase "" --quick-generate-key "$key" ed25519 cert never
      primary=$(gpg --list-keys --with-colons "$key" | awk -F: "\$1 == \"fpr\" { print \$10; exit }")
      gpg --batch --quiet --passphrase "" --quick-add-key "$primary" ed25519 sign never
      gpg --armor --export "$primary" >"$key.asc"
      gpg --armor --export-secret-subkeys "$primary" >"$key.sec"
    done
    for version in v1 v2 other; do
      (cd "$version" && /src/packaging/build-deb unit out)
    done
    mkdir -p changed/out
    dpkg-deb --raw-extract v1/out/publish-test_1_all.deb changed/deb
    printf "#!/bin/sh\necho changed >/usr/share/publish-test/greeting\n" >changed/deb/DEBIAN/postinst
    chmod 755 changed/deb/DEBIAN/postinst
    dpkg-deb --root-owner-group --build changed/deb changed/out/publish-test_1_all.deb
  ' bash "/src/${fixture#"$repo"/}" >"$BATS_FILE_TMPDIR/fixture.log" 2>&1 || {
    cat "$BATS_FILE_TMPDIR/fixture.log" >&2
    return 1
  }
}

teardown_file() {
  [[ -f $BATS_FILE_TMPDIR/fixture ]] || return 0
  rm -rf "$(cat "$BATS_FILE_TMPDIR/fixture")"
}

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  [[ -f $BATS_FILE_TMPDIR/fixture ]] || skip "podman or docker is not installed"
  fixture=$(cat "$BATS_FILE_TMPDIR/fixture")
  tree=$fixture/tree-$BATS_TEST_NUMBER
  mkdir -p "$tree/packaging/unit" "$tree/images/debian-build-tools" "$tree/bucket"
  cp "$repo"/packaging/{lib.sh,releases,publish-deb,sign-suite,test-install,verify-suite} "$tree/packaging/"
  cp "$BATS_TEST_DIRNAME/fixtures/deb-unit/unit.yaml" "$tree/packaging/unit/"
  key=ansible/ansible_collections/autark8s/host/roles/autark8s_repo/files/RPM-GPG-KEY-autark8s
  mkdir -p "$tree/$(dirname "$key")"
  cp "$fixture/key.asc" "$tree/$key"
  echo 'debian: [trixie]' >"$tree/packaging/distributions.yaml"
  # The image of the one release this repo builds for signs and checks the suite of every release.
  cat >"$tree/images/debian-build-tools/run" <<RUN
#!/usr/bin/env bash
[[ \$1 == --release ]] && shift 2
options=()
while [[ \$1 == --base || \$1 == --root ]]; do options+=("\$1") && shift; done
exec "$repo/images/debian-build-tools/run" "\${options[@]}" bash -c 'cd "\$1" && shift && exec "\$@"' bash "/src/${tree#"$repo"/}" "\$@"
RUN
  chmod +x "$tree/images/debian-build-tools/run"
  PACKAGE_SIGNING_KEY=$(cat "$fixture/key.sec")
  export PACKAGE_SIGNING_KEY PUBLISH_TARGET=$tree/bucket
  cd "$tree" || return
  suite=bucket/debian/dists/trixie
  index=$suite/main/binary-amd64
  pool=bucket/debian/pool/trixie/main/publish-test
}

teardown() {
  local pid
  for pid in ${client-} ${server-}; do
    kill "$pid" 2>/dev/null || true
  done
}

# built VERSION [SUITE]: what packaging/build-unit leaves on a commit that has VERSION of the unit.
built() {
  local out=packaging/unit/build/debian${2:-trixie}/deb
  rm -rf "$out"
  mkdir -p "$out"
  cp "$fixture/$1"/out/*.deb "$out/"
}
publish() { # [SUITE]
  run packaging/publish-deb debian "${1:-trixie}"
}
sums() { # FOLDER
  (cd "$1" && find . -type f | sort | xargs sha256sum)
}
versions() { # SUITE
  sed -n 's/^Version: //p' "bucket/debian/dists/$1/main/binary-amd64/Packages" | paste -sd' ' -
}
verify() { # TREE [KEY]
  run images/debian-build-tools/run --base packaging/verify-suite "$1" trixie "${2:-$key}"
}

# bucket: makes the target s3://deb, the folder bucket/ behind a stub `aws`, which writes each upload to the file
# uploads. STOP_AT makes the upload of that number fail, and UNREADABLE every read.
bucket() {
  mkdir -p bin
  cat >bin/aws <<'AWS'
#!/usr/bin/env bash
[[ $1 == s3 && -n $AWS_DEFAULT_REGION && "$*" == *"--endpoint-url https://r2.example"* ]] || exit 2
case $2 in
  sync)
    [[ -z ${UNREADABLE-} ]] || { echo "fatal error: Could not connect to the endpoint URL" >&2; exit 1; }
    from=bucket/${3#s3://deb/}
    [[ ! -d $from ]] || (cd "$from" && find . -type f) | sed 's|^\./||' | while read -r file; do
      [[ $5 != --exclude || $file == "$8" ]] || continue
      mkdir -p "$(dirname "$4/$file")"
      cp "$from/$file" "$4/$file"
    done
    ;;
  cp)
    [[ $(($(wc -l <uploads) + 1)) != "${STOP_AT-}" ]] || exit 1
    echo "${4#s3://deb/}" >>uploads
    mkdir -p "$(dirname "bucket/${4#s3://deb/}")"
    cp "$3" "bucket/${4#s3://deb/}"
    ;;
esac
AWS
  chmod +x bin/aws
  : >uploads
  PATH=$tree/bin:$PATH
  export R2_ENDPOINT=https://r2.example
  unset PUBLISH_TARGET
}

@test "with no package built, the key and an empty suite are published, and a second run changes nothing" {
  publish
  [ "$status" -eq 0 ]
  cmp "$key" bucket/autark8s.asc
  [[ -f $index/Packages && ! -s $index/Packages ]]
  grep -qx 'Codename: trixie' "$suite/InRelease"
  before=$(sums bucket)
  publish
  [ "$status" -eq 0 ]
  [[ $(sums bucket) == "$before" ]]
}

@test "the published key is replaced when it differs from the hosts' key, and only then" {
  bucket
  publish
  [ "$status" -eq 0 ]
  cp "$fixture/stranger.asc" bucket/autark8s.asc
  : >uploads
  publish
  [ "$status" -eq 0 ]
  [[ $(cat uploads) == autark8s.asc ]]
  cmp "$key" bucket/autark8s.asc
  : >uploads
  publish
  [ "$status" -eq 0 ]
  [[ ! -s uploads ]]
}

@test "a release taken out of the file gets no new package, and its suite stays as it was" {
  echo 'debian: [forky, trixie]' >packaging/distributions.yaml
  for release in forky trixie; do
    built v1 "$release"
    publish "$release"
    [ "$status" -eq 0 ]
  done
  forky() { sums bucket/debian/dists/forky && sums bucket/debian/pool/forky; }
  before=$(forky)

  echo 'debian: [trixie]' >packaging/distributions.yaml
  built v2
  publish
  [ "$status" -eq 0 ]
  [[ $(versions trixie) == "1 2" ]]
  [[ $(versions forky) == 1 ]]
  [[ $(forky) == "$before" ]]
  publish forky
  [ "$status" -eq 1 ]
  [[ $output == *"packaging/distributions.yaml lists no release forky of debian"* ]]
  [[ $(forky) == "$before" ]]
}

@test "a package whose file name is published is never replaced" {
  built v1
  publish
  before=$(sums bucket)
  publish
  [ "$status" -eq 0 ]
  [[ $output == *"publish-test_1_all.deb is published; skipped"* ]]
  [[ $(sums bucket) == "$before" ]]
  built other
  for actions in '' true; do
    GITHUB_ACTIONS=$actions publish
    [ "$status" -eq 0 ]
    grep -qx "${actions:+::warning::}trixie: publish-test_1_all.deb is published with other contents; the published one stays" <<<"$output"
    [[ $(sums bucket) == "$before" ]]
  done
}

@test "a suite whose InRelease is gone is not started again without the packages it listed" {
  built v1
  publish
  built v2
  publish
  rm "$suite/InRelease"
  before=$(sums bucket)
  publish
  [ "$status" -eq 1 ]
  [[ $output == *"debian/dists/trixie/InRelease is missing"*"publish-test_1_all.deb"* ]]
  [[ $(sums bucket) == "$before" ]]
}

@test "a new suite's first publish that stops before InRelease is completed by the next run" {
  built v1
  bucket
  publish
  total=$(wc -l <uploads)
  rm -rf bucket && mkdir bucket
  : >uploads
  STOP_AT=$total publish
  [ "$status" -ne 0 ]
  [[ -f $pool/publish-test_1_all.deb && ! -f $suite/InRelease ]]
  publish
  [ "$status" -eq 0 ]
  [[ $(versions trixie) == 1 ]]
}

@test "test-install passes a package that installs and purges, and fails one whose installed file is not the package's" {
  built v1
  run images/debian-build-tools/run --root packaging/test-install unit debian trixie
  [ "$status" -eq 0 ]
  built changed
  run images/debian-build-tools/run --root packaging/test-install unit debian trixie
  [ "$status" -eq 1 ]
  [[ $output == *"FAIL unit, debian trixie: "*"/usr/share/publish-test/greeting"* ]]
}

@test "a run that stops at any upload leaves a suite apt takes, and the next one completes it" {
  built v1
  publish
  cp -R bucket first
  built v2
  bucket
  publish
  [ "$status" -eq 0 ]
  total=$(wc -l <uploads)
  [[ $(tail -1 uploads) == debian/dists/trixie/InRelease ]]
  for ((stop = 1; stop <= total; stop++)); do
    rm -rf bucket uploads
    cp -R first bucket
    : >uploads
    STOP_AT=$stop publish
    [ "$status" -ne 0 ]
    cp "$pool/publish-test_1_all.deb" listed.deb
    verify bucket/debian
    # Version 2 may be in the pool with no index that lists it: apt is asked for version 1 alone.
    [[ $status -eq 0 || $output == *"apt refuses publish-test_2_all.deb"* ]]
    publish
    [ "$status" -eq 0 ]
    [[ $(versions trixie) == "1 2" ]]
    cmp listed.deb "$pool/publish-test_1_all.deb"
    verify bucket/debian
    [ "$status" -eq 0 ]
  done
}

@test "a target that can't be read stops the run before any upload" {
  built v1
  bucket
  UNREADABLE=1 publish
  [ "$status" -ne 0 ]
  [[ $output == *"Could not connect"* ]]
  [[ ! -s uploads ]]
}

@test "a file in the pool that no index lists is never signed for" {
  built v1
  publish
  # Another package, and another version 2 than the one built next.
  mkdir -p bucket/debian/pool/trixie/main/planted
  cp "$fixture/other/out/publish-test_1_all.deb" bucket/debian/pool/trixie/main/planted/planted_1_all.deb
  cp "$fixture/other/out/publish-test_1_all.deb" "$pool/publish-test_2_all.deb"
  before=$(sums bucket)
  built v2
  publish
  [ "$status" -eq 1 ]
  [[ $output == *"publish-test_2_all.deb is there with other contents and no index lists it"* ]]
  [[ $(sums bucket) == "$before" ]]
  rm "$pool/publish-test_2_all.deb"
  publish
  [ "$status" -eq 0 ]
  if grep -r planted "$suite"; then return 1; fi
}

@test "a published suite whose signature or index was changed is not built on" {
  built v1
  publish
  cp -R bucket good
  built v2
  sed -i.bak 's/^Label: .*/Label: other/' "$suite/InRelease" && rm "$suite/InRelease.bak"
  publish
  [ "$status" -eq 1 ]
  [[ $output == *"the published InRelease is not signed by "*"BAD signature"* ]]
  rm -rf bucket && cp -R good bucket
  for file in "$index"/by-hash/SHA256/*; do echo x >>"$file"; done
  before=$(sums bucket)
  publish
  [ "$status" -eq 1 ]
  [[ $output == *"the published index is not the one its InRelease names"* ]]
  [[ $(sums bucket) == "$before" ]]
}

@test "nothing is uploaded when the signature is not the published key's" {
  cp "$fixture/stranger.asc" "$key"
  built v1
  publish
  [ "$status" -eq 1 ]
  [[ $output == *"verify-suite: "*": trixie: apt refuses the index: "* ]]
  [[ -z $(ls -A bucket) ]]
}

@test "verify-suite refuses a changed signature, index or package, and leaves nothing in the tree" {
  built v1
  publish
  before=$(find bucket | sort)
  verify bucket/debian
  [ "$status" -eq 0 ]
  [[ $(find bucket | sort) == "$before" ]]
  cp -R bucket good
  echo x >>"$pool/publish-test_1_all.deb"
  verify bucket/debian
  [ "$status" -eq 1 ]
  [[ $output == *"apt refuses publish-test_1_all.deb"* ]]
  rm -rf bucket && cp -R good bucket
  find "$index" -type f | while read -r file; do echo x >>"$file"; done
  verify bucket/debian
  [ "$status" -eq 1 ]
  [[ $output == *"apt refuses the index"* ]]
  rm -rf bucket && cp -R good bucket
  sed -i.bak 's/^Label: .*/Label: other/' "$suite/InRelease"
  verify bucket/debian
  [ "$status" -eq 1 ]
  [[ $output == *"apt refuses the index"* ]]
}

@test "a Debian machine adds the repository over HTTP, installs the package and upgrades it, and refuses a changed index" {
  [[ $(uname) == Linux ]] || skip "the container reaches this machine's loopback only on Linux"
  command -v python3 >/dev/null || skip "python3 is not installed"
  built v1
  publish
  cp -R bucket first
  python3 -u -m http.server --bind 127.0.0.1 --directory first 0 >http.log 2>&1 3>&- &
  server=$!
  for _ in {1..100}; do
    port=$(sed -nE 's/^Serving HTTP on .* port ([0-9]+) .*/\1/p' http.log)
    [[ -z $port ]] || break
    sleep 0.1
  done
  runtime=${IMAGE_RUNTIME:-$(basename "$(command -v podman || command -v docker)")}
  image=$("$repo/images/debian-build-tools/run" --base --build)
  # The repository alone is the machine's source; $1 is its address, and stdin says when the next version is served.
  # shellcheck disable=SC2016
  machine='
    set -e
    rm -f /etc/apt/sources.list.d/*
    apt-get() { command apt-get -o APT::Update::Error-Mode=any -y "$@"; }
    /usr/lib/apt/apt-helper download-file "$1/autark8s.asc" /etc/apt/keyrings/autark8s.asc
    echo "deb [signed-by=/etc/apt/keyrings/autark8s.asc] $1/debian trixie main" >/etc/apt/sources.list.d/autark8s.list
    apt-get update && apt-get install publish-test
    echo "installed: $(dpkg-query --show publish-test) $(cat /usr/share/publish-test/greeting)"
    echo ready && read -r
    apt-get update && apt-get upgrade
    echo "upgraded: $(dpkg-query --show publish-test)"
    echo ready && read -r
    ! apt-get update || echo "took a changed index"
  '
  built v2
  publish
  mkfifo next
  exec 4<>next
  "$runtime" run --rm -i --network host "$image" bash -c "$machine" bash "http://127.0.0.1:$port" <&4 >machine.log 2>&1 3>&- &
  client=$!
  ready() { # COUNT
    for _ in {1..600}; do
      [[ $(grep -cx ready machine.log) -lt $1 ]] || return 0
      kill -0 "$client" 2>/dev/null || break
      sleep 0.1
    done
    cat machine.log
    return 1
  }
  ready 1
  cp -R bucket/. first/
  echo >&4
  ready 2
  sed -i.bak 's/^Label: .*/Label: other/' first/debian/dists/trixie/InRelease
  # Newer by more than the second the server tells a changed file by.
  touch -d '1 minute' first/debian/dists/trixie/InRelease
  echo >&4
  wait "$client"
  cat machine.log http.log
  grep -q "installed: publish-test.1 The file the package installs." machine.log
  grep -q "upgraded: publish-test.2" machine.log
  grep -q "GET /debian/dists/trixie/main/binary-amd64/by-hash/SHA256/.* 200" http.log
  grep -q "OpenPGP signature verification failed" machine.log
  if grep "took a changed index" machine.log; then return 1; fi
}
