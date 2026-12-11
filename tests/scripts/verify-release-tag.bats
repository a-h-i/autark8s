#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/verify-release-tag, on a throwaway repo with tags signed by
# two throwaway keys, of which only the listed ones count.

setup_file() {
  command -v gpg >/dev/null || skip "gpg is not installed"
  export SIGNER_HOME=$BATS_FILE_TMPDIR/signer
  mkdir -m 700 "$SIGNER_HOME"
  for who in one two; do
    GNUPGHOME=$SIGNER_HOME gpg --batch --quiet --passphrase '' \
      --quick-gen-key "Release $who <$who@example.invalid>" ed25519 sign never
  done
}

teardown_file() {
  GNUPGHOME=$SIGNER_HOME gpgconf --kill all 2>/dev/null || true
}

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  keys=$BATS_TEST_TMPDIR/keys
  mkdir "$keys"
  cd "$BATS_TEST_TMPDIR" || return
  git init -q work
  cd work || return
  git -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m one
}

# list <who>: puts <who>'s public key in the keys folder.
list() {
  GNUPGHOME=$SIGNER_HOME gpg --armor --export "$1@example.invalid" >"$keys/$1.asc"
}

# sign <who> <tag> [<name in the tag object>]: tags HEAD, signed by <who>.
sign() {
  GNUPGHOME=$SIGNER_HOME git -c user.name=t -c user.email=t@example.invalid -c gpg.format=openpgp \
    -c user.signingkey="$1@example.invalid" tag -s "${3:-$2}" -m "$2"
  if [[ -n ${3:-} ]]; then
    git update-ref "refs/tags/$2" "refs/tags/$3"
    git tag -d "$3" >/dev/null
  fi
}

@test "a tag signed by a listed key passes" {
  list one
  sign one v0.1.0
  run "$repo/scripts/verify-release-tag" v0.1.0 "$keys"
  [ "$status" -eq 0 ]
}

@test "any listed key counts, not only the first" {
  list one
  list two
  sign two v0.1.0
  run "$repo/scripts/verify-release-tag" v0.1.0 "$keys"
  [ "$status" -eq 0 ]
}

@test "a key that is no longer listed no longer counts" {
  list one
  list two
  sign two v0.1.0
  rm "$keys/two.asc"
  run "$repo/scripts/verify-release-tag" v0.1.0 "$keys"
  [ "$status" -eq 1 ]
  [[ $output == *"v0.1.0 has no good signature by a key in $keys"* ]]
}

@test "a tag signed by a key that is not listed is refused" {
  list one
  sign two v0.1.0
  run "$repo/scripts/verify-release-tag" v0.1.0 "$keys"
  [ "$status" -eq 1 ]
  [[ $output == *"has no good signature"* ]]
}

@test "an annotated tag without a signature is refused" {
  list one
  git -c user.name=t -c user.email=t@example.invalid tag -a v0.1.0 -m v0.1.0
  run "$repo/scripts/verify-release-tag" v0.1.0 "$keys"
  [ "$status" -eq 1 ]
  [[ $output == *"has no good signature"* ]]
}

@test "a lightweight tag is refused" {
  list one
  git tag v0.1.0
  run "$repo/scripts/verify-release-tag" v0.1.0 "$keys"
  [ "$status" -eq 1 ]
  [[ $output == *"v0.1.0 is not an annotated tag"* ]]
}

@test "a signed tag moved to another name is refused" {
  list one
  sign one v0.2.0 v0.1.0
  run "$repo/scripts/verify-release-tag" v0.2.0 "$keys"
  [ "$status" -eq 1 ]
  [[ $output == *"the tag object v0.2.0 points to is named v0.1.0"* ]]
}

@test "an empty keys folder refuses every tag" {
  sign one v0.1.0
  run "$repo/scripts/verify-release-tag" v0.1.0 "$keys"
  [ "$status" -eq 1 ]
  [[ $output == *"no *.asc key in $keys"* ]]
}

@test "the caller's own keyring plays no part" {
  sign two v0.1.0
  list one
  GNUPGHOME=$SIGNER_HOME run "$repo/scripts/verify-release-tag" v0.1.0 "$keys"
  [ "$status" -eq 1 ]
}
