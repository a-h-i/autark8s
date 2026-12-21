#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for packaging/publish on a local folder, in a fixture repository with one unit built for two releases of
# AlmaLinux, signed with a key made for the run in the AlmaLinux build-tools image.

setup_file() {
  local repo fixture
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  command -v podman >/dev/null || command -v docker >/dev/null || return 0
  # Under the checkout, as the image mounts nothing else that every runtime can read.
  mkdir -p "$repo/packaging/build"
  fixture=$(mktemp -d "$repo/packaging/build/publish-test.XXXXXX")
  echo "$fixture" >"$BATS_FILE_TMPDIR/fixture"
  # shellcheck disable=SC2016
  "$repo/images/alma-build-tools/run" bash -c '
    set -euo pipefail
    cd "$1"
    # gpg now and then writes a key that rpm refuses and gpg accepts: make it again until rpm takes it.
    for attempt in 1 2 3 4 5 6 7 8; do
      export GNUPGHOME=$(mktemp -d)
      gpg --batch --quiet --passphrase "" --quick-generate-key "publish test" ed25519 cert never
      primary=$(gpg --list-keys --with-colons | awk -F: "\$1 == \"fpr\" { print \$10; exit }")
      gpg --batch --quiet --passphrase "" --quick-add-key "$primary" ed25519 sign never
      gpg --armor --export >"$GNUPGHOME/key.pub"
      rpmkeys --dbpath "$GNUPGHOME/db" --import "$GNUPGHOME/key.pub" 2>/dev/null && break
      gpgconf --kill all
      [[ $attempt -lt 8 ]] || { echo "rpm refused 8 keys in a row" >&2; exit 1; }
    done
    gpg --armor --export >key.pub
    gpg --armor --export-secret-subkeys >key.sec
    for version in 1 2; do
      for release in 9 10; do
        printf "%s\n" "Name: publish-test" "Version: $version" "Release: 1%{?dist}" "Summary: a package for the publish test" \
          "License: MPL-2.0" "BuildArch: noarch" "%description" "A package for the publish test." "%files" >pkg.spec
        rpmbuild -bb --define "_topdir $PWD/v$version-$release" --define "dist .el$release" pkg.spec >/dev/null
      done
    done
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
  mkdir -p "$tree/packaging/unit" "$tree/images/alma-build-tools" "$tree/published"
  cp "$repo"/packaging/{lib.sh,releases,publish,sign-repo,verify-repo} "$tree/packaging/"
  echo 'distributions: [alma]' >"$tree/packaging/unit/unit.yaml"
  # The image of the one release this repo builds for signs and checks the tree of either.
  cat >"$tree/images/alma-build-tools/run" <<RUN
#!/usr/bin/env bash
[[ \$1 == --release ]] && shift 2
exec "$repo/images/alma-build-tools/run" bash -c 'cd "\$1" && shift && exec "\$@"' bash "/src/${tree#"$repo"/}" "\$@"
RUN
  chmod +x "$tree/images/alma-build-tools/run"
  cp "$fixture/key.pub" "$tree/key.pub"
  RPM_SIGNING_KEY=$(cat "$fixture/key.sec")
  export RPM_SIGNING_KEY PUBLISH_KEY=key.pub PUBLISH_TARGET=$tree/published
  cd "$tree"
}

# publish_all VERSION: what the rpm-publish workflow does on a commit that has VERSION in the unit's spec.
publish_all() {
  local dist release
  while read -r dist release; do
    rm -rf "packaging/unit/build/$dist$release"
    mkdir -p "packaging/unit/build/$dist$release"
    cp -a "$fixture/v$1-$release" "packaging/unit/build/$dist$release/rpm"
    packaging/publish "$dist" "$release"
  done < <(packaging/releases)
}

sums() { # FOLDER
  (cd "$1" && find . -type f | sort | xargs sha256sum)
}
packages() { # RELEASE
  (cd "published/almalinux/$1/x86_64" && echo *.rpm)
}

@test "a release taken out of the file gets no new package, and its tree stays as it was" {
  echo 'alma: [9, 10]' >packaging/distributions.yaml
  publish_all 1
  [[ $(packages 9) == publish-test-1-1.el9.noarch.rpm ]]
  [[ $(packages 10) == publish-test-1-1.el10.noarch.rpm ]]
  before=$(sums published/almalinux/9)

  echo 'alma: [10]' >packaging/distributions.yaml
  publish_all 2
  [[ $(packages 10) == "publish-test-1-1.el10.noarch.rpm publish-test-2-1.el10.noarch.rpm" ]]
  [[ $(sums published/almalinux/9) == "$before" ]]
}

@test "a package whose file name is published is never replaced" {
  echo 'alma: [10]' >packaging/distributions.yaml
  publish_all 1
  before=$(sha256sum published/almalinux/10/x86_64/*.rpm)
  # The same file name with other contents.
  rm -rf packaging/unit/build/alma10 && mkdir -p packaging/unit/build/alma10/rpm/RPMS/noarch
  cp "$fixture"/v2-10/RPMS/noarch/*.rpm packaging/unit/build/alma10/rpm/RPMS/noarch/publish-test-1-1.el10.noarch.rpm
  run packaging/publish alma 10
  [ "$status" -eq 0 ]
  [[ $output == *"publish-test-1-1.el10.noarch.rpm is published; skipped"* ]]
  [[ $(sha256sum published/almalinux/10/x86_64/*.rpm) == "$before" ]]
}

@test "publishing for a release the file does not list is refused, and writes nothing" {
  echo 'alma: [10]' >packaging/distributions.yaml
  run packaging/publish alma 9
  [ "$status" -eq 1 ]
  [[ $output == *"packaging/distributions.yaml lists no release 9 of alma"* ]]
  [[ -z $(ls -A published) ]]
}
