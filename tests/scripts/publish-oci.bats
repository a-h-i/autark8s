#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/publish-oci, in a small repository with a tag, with stubs for the tools that
# pack and push: `flux` and `oras` record what they were given, `zip` records the files it packs.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  co=$BATS_TEST_TMPDIR/checkout
  seen=$BATS_TEST_TMPDIR/seen
  mkdir -p "$co/scripts" "$co/kubernetes/cluster" "$co/kubernetes/apps/zot" "$co/tofu/modules/cluster/tests/fixtures" \
    "$co/tofu/modules/topology" "$co/docs" "$seen" "$BATS_TEST_TMPDIR/bin"
  cp "$repo/scripts/publish-oci" "$co/scripts/"
  echo flux >"$co/kubernetes/cluster/kustomization.yaml"
  printf 'zot\nrunbook_url: https://autark8s.org/docs/latest/troubleshooting/zot/\n' >"$co/kubernetes/apps/zot/helmrelease.yaml"
  echo main >"$co/tofu/modules/cluster/main.tf"
  echo test >"$co/tofu/modules/cluster/tests/cluster.tftest.hcl"
  echo fixture >"$co/tofu/modules/cluster/tests/fixtures/host.yaml"
  echo topology >"$co/tofu/modules/topology/main.tf"
  echo docs >"$co/docs/quickstart.md"
  git -C "$co" init -q -b main
  git -C "$co" -c user.name=t -c user.email=t@example.com add -A
  git -C "$co" -c user.name=t -c user.email=t@example.com commit -q -m one
  git -C "$co" tag v0.1.0
  sha=$(git -C "$co" rev-parse HEAD)
  # After the tag: none of it belongs to the release.
  echo later >"$co/kubernetes/cluster/later.yaml"
  echo later >"$co/tofu/modules/topology/later.tf"
  git -C "$co" -c user.name=t -c user.email=t@example.com add -A
  git -C "$co" -c user.name=t -c user.email=t@example.com commit -q -m two
  cat >"$BATS_TEST_TMPDIR/bin/flux" <<STUB
#!/bin/sh
echo "\$*" >"$seen/flux-args"
while [ \$# -gt 0 ]; do
  if [ "\$1" = --path ]; then (cd "\$2" && find . -type f | LC_ALL=C sort) >"$seen/flux-files"; rm -rf "$seen/flux-tree"; cp -R "\$2" "$seen/flux-tree"; fi
  shift
done
echo '{"digest": "sha256:aaaa", "repository": "x"}'
STUB
  cat >"$BATS_TEST_TMPDIR/bin/zip" <<STUB
#!/bin/sh
find . -type f | LC_ALL=C sort >"$seen/zip-files"
for a in "\$@"; do case \$a in *.zip) : >"\$a" ;; esac; done
STUB
  cat >"$BATS_TEST_TMPDIR/bin/oras" <<STUB
#!/bin/sh
echo "\$*" >>"$seen/oras-args"
echo sha256:bbbb
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/flux" "$BATS_TEST_TMPDIR/bin/zip" "$BATS_TEST_TMPDIR/bin/oras"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

@test "pushes both artifacts under the commit, not the version, and prints each with its digest" {
  run "$co/scripts/publish-oci" push v0.1.0 registry.example.com/org/autark8s
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf 'registry.example.com/org/autark8s/kubernetes@sha256:aaaa\nregistry.example.com/org/autark8s/tofu@sha256:bbbb')" ]
  [[ $(cat "$seen/flux-args") == *"oci://registry.example.com/org/autark8s/kubernetes:sha-$sha "* ]]
  [[ $(cat "$seen/flux-args") == *"--revision v0.1.0@sha1:$sha"* ]]
  [[ $(cat "$seen/oras-args") == *"registry.example.com/org/autark8s/tofu:sha-$sha "* ]]
  [[ $(cat "$seen/oras-args") == *"--artifact-type application/vnd.opentofu.modulepkg"* ]]
  [[ $(cat "$seen/oras-args") != *"--plain-http"* ]]
  [[ $(cat "$seen/flux-args") != *"--insecure-registry"* ]]
}

@test "the Kubernetes artifact is the content of kubernetes/ at the tag" {
  run "$co/scripts/publish-oci" push v0.1.0 registry.example.com/org/autark8s
  [ "$status" -eq 0 ]
  [ "$(cat "$seen/flux-files")" = "$(printf './apps/zot/helmrelease.yaml\n./cluster/kustomization.yaml')" ]
}

@test "the Kubernetes artifact links to the docs of the release's minor, not dev" {
  run "$co/scripts/publish-oci" push v0.1.0 registry.example.com/org/autark8s
  [ "$status" -eq 0 ]
  [ "$(sed -n 2p "$seen/flux-tree/apps/zot/helmrelease.yaml")" = "runbook_url: https://autark8s.org/docs/v0.1/troubleshooting/zot/" ]
  git -C "$co" tag v0.2.0-rc.1 v0.1.0
  run "$co/scripts/publish-oci" push v0.2.0-rc.1 registry.example.com/org/autark8s
  [ "$status" -eq 0 ]
  [ "$(sed -n 2p "$seen/flux-tree/apps/zot/helmrelease.yaml")" = "runbook_url: https://autark8s.org/docs/v0.2/troubleshooting/zot/" ]
  [ "$(git -C "$co" show v0.1.0:kubernetes/apps/zot/helmrelease.yaml | sed -n 2p)" = "runbook_url: https://autark8s.org/docs/latest/troubleshooting/zot/" ]
}

@test "the module package is every module at the tag, without its tests" {
  run "$co/scripts/publish-oci" push v0.1.0 registry.example.com/org/autark8s
  [ "$status" -eq 0 ]
  [ "$(cat "$seen/zip-files")" = "$(printf './cluster/main.tf\n./topology/main.tf')" ]
}

@test "--plain-http reaches a registry without TLS" {
  run "$co/scripts/publish-oci" push v0.1.0 localhost:5000/autark8s --plain-http
  [ "$status" -eq 0 ]
  [[ $(cat "$seen/oras-args") == *"--plain-http"* ]]
  [[ $(cat "$seen/flux-args") == *"--insecure-registry"* ]]
}

@test "refuses a tag that is not a version, a tag the repository lacks, and a repository with a scheme" {
  for args in "main registry.example.com/x" "v0.2.0 registry.example.com/x" "v0.1.0 oci://registry.example.com/x" "v0.1.0"; do
    # shellcheck disable=SC2086
    run "$co/scripts/publish-oci" push $args
    [ "$status" -eq 1 ]
    [ ! -e "$seen/flux-args" ]
    [ ! -e "$seen/oras-args" ]
  done
}

@test "stops without pushing the modules when the first push gives no digest" {
  printf '#!/bin/sh\necho "{}"\n' >"$BATS_TEST_TMPDIR/bin/flux"
  run "$co/scripts/publish-oci" push v0.1.0 registry.example.com/org/autark8s
  [ "$status" -eq 1 ]
  [ ! -e "$seen/oras-args" ]
}

@test "tag gives each pushed artifact the version, and nothing else" {
  run "$co/scripts/publish-oci" tag v0.1.0-rc.2 registry.example.com/org/autark8s/kubernetes@sha256:aaaa registry.example.com/org/autark8s/tofu@sha256:bbbb
  [ "$status" -eq 0 ]
  [ "$(cat "$seen/oras-args")" = "$(printf 'tag registry.example.com/org/autark8s/kubernetes@sha256:aaaa v0.1.0-rc.2\ntag registry.example.com/org/autark8s/tofu@sha256:bbbb v0.1.0-rc.2')" ]
  [ ! -e "$seen/flux-args" ]
}

@test "tag refuses a reference without a digest" {
  run "$co/scripts/publish-oci" tag v0.1.0 registry.example.com/org/autark8s/kubernetes:latest
  [ "$status" -eq 1 ]
  [ ! -e "$seen/oras-args" ]
}
