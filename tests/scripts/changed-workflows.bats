#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/changed-workflows, in a fixture repository whose workflows are this repo's own or made by the test.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  command -v yq >/dev/null || skip "yq is not installed"
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GITHUB_ACTIONS
  export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.org GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.org
  mkdir "$BATS_TEST_TMPDIR/repo"
  cd "$BATS_TEST_TMPDIR/repo" || return
  git init -q
  mkdir -p .github
  cp -R "$repo/.github/workflows" .github/
  git add -A
  git commit -qm base
}

# change FILE...: commits a change to each.
change() {
  local file
  for file in "$@"; do
    mkdir -p "$(dirname "$file")"
    echo x >>"$file"
  done
  git add -A
  git commit -qm change
}

# checks: the packages' checks that a change since the last commit runs.
checks() {
  "$repo/scripts/changed-workflows" HEAD^ selinux-pkg-check host-pkg-check libvirt-exporter-pkg-check smartctl-exporter-pkg-check \
    autark8s-dev-pkg-check \
    | sed -n 's/-pkg-check=true$//p' | paste -sd' ' -
}

# workflow PATTERN...: .github/workflows/w.yaml with these on.push.paths.
workflow() {
  P=$(printf '%s\n' "$@") yq -n '.on.push.paths = (strenv(P) | split("\n"))' >.github/workflows/w.yaml
  change .keep
}
runs() {
  run "$repo/scripts/changed-workflows" "${@:-HEAD^}" w
  [ "$status" -eq 0 ]
}

@test "a change to the host's folder runs the host's check alone" {
  change packaging/host/autark8s-host.spec
  [[ $(checks) == "host" ]]
}

@test "a change to a unit the host's package requires runs that unit's check and the host's, and no other" {
  change packaging/libvirt-exporter/autark8s-libvirt-exporter.spec
  [[ $(checks) == "host libvirt-exporter" ]]
  change packaging/smartctl-exporter/autark8s-smartctl-exporter.spec
  [[ $(checks) == "host smartctl-exporter" ]]
  change packaging/selinux/autark8s.te
  [[ $(checks) == "selinux host" ]]
}

@test "a change to what the dev platform's package is built from runs its check alone" {
  for file in packaging/autark8s-dev/autark8s-dev.spec mise.toml LICENSE dev-platform/cmd/autark8s-dev/main.go dev-platform/go.sum \
    dev-platform/systemd/autark8s-dev-netd.service dev-platform/new-folder/new.go; do
    change "$file"
    [[ $(checks) == "autark8s-dev" ]]
  done
}

@test "a change to the dev platform's live proofs or its README runs no package's check" {
  change dev-platform/tests/net-live/run dev-platform/tests/ca-live/cahelper/main.go dev-platform/README.md
  [[ -z $(checks) ]]
}

@test "a change to a file or an image every unit is built with runs every check" {
  for file in packaging/distributions.yaml packaging/publish images/fedora-build-tools/Dockerfile .github/workflows/pkg-check.yaml; do
    change "$file"
    [[ $(checks) == "selinux host libvirt-exporter smartctl-exporter autark8s-dev" ]]
  done
}

@test "a change outside packaging/ runs no check" {
  change docs/a.md images/another-image/Dockerfile
  [[ -z $(checks) ]]
}

@test "a change to the ADI schema, the SDK or one driver runs the live test, and another driver's does not" {
  for driver in azure google rfc2136 route53; do
    for file in adi/proto/autark8s/adi/v1/adi.proto adi/sdk/client/client.go "adi/drivers/$driver/go.mod" adi/go.mod adi/go.sum; do
      change "$file"
      [[ $("$repo/scripts/changed-workflows" HEAD^ "adi-live-$driver") == "adi-live-$driver=true" ]]
    done
    echo "# changed" >>".github/workflows/adi-live-$driver.yaml"
    change .keep
    [[ $("$repo/scripts/changed-workflows" HEAD^ "adi-live-$driver") == "adi-live-$driver=true" ]]
    change adi/drivers/other/driver.go adi/README.md docs/a.md
    [[ $("$repo/scripts/changed-workflows" HEAD^ "adi-live-$driver") == "adi-live-$driver=false" ]]
  done
}

@test "a part's release notes run its live test, and another part's do not" {
  for part in bridge drivers/azure drivers/google drivers/rfc2136 drivers/route53; do
    workflow=adi-live-${part#drivers/}
    change "docs/releases/adi/$part/v0.2.0.md"
    [[ $("$repo/scripts/changed-workflows" HEAD^ "$workflow") == "$workflow=true" ]]
    change "docs/releases/adi/$part/unreleased/a.yaml" docs/releases/adi/drivers/other/v0.2.0.md
    [[ $("$repo/scripts/changed-workflows" HEAD^ "$workflow") == "$workflow=false" ]]
  done
}

@test "a change to only Go tests, test data, docs or mise.toml runs neither VM workflow" {
  for file in cli/internal/project/a_test.go cli/internal/project/testdata/a.yaml cli/internal/project/testdata/x/b \
    cli/README.md packaging/selinux/README.md ansible/ansible_collections/autark8s/host/roles/install/README.md \
    tests/host-vm/README.md images/alma-build-tools/README.md mise.toml; do
    change "$file"
    run "$repo/scripts/changed-workflows" HEAD^ install-vm host-vm
    [[ $output == $'install-vm=false\nhost-vm=false' ]]
  done
}

@test "a change to the CLI's code, an embedded file or mise.lock runs both VM workflows, beside a test or not" {
  for file in cli/internal/project/a.go cli/internal/project/starter/AGENTS.md.tmpl mise.lock; do
    change "$file"
    run "$repo/scripts/changed-workflows" HEAD^ install-vm host-vm
    [[ $output == $'install-vm=true\nhost-vm=true' ]]
    change "$file" cli/internal/project/a_test.go docs/a.md
    run "$repo/scripts/changed-workflows" HEAD^ install-vm host-vm
    [[ $output == $'install-vm=true\nhost-vm=true' ]]
  done
}

@test "a single star stops at a slash and a double star does not" {
  workflow 'a/*.go' 'b/**' '**/c.md'
  change a/x/y.go
  runs
  [[ $output == "w=false" ]]
  for file in a/y.go b/x/y c.md x/y/c.md; do
    change "$file"
    runs
    [[ $output == "w=true" ]]
  done
  change b.md axgo
  runs
  [[ $output == "w=false" ]]
}

@test "the last pattern that matches a file decides" {
  workflow 'a/**' '!a/skip/**' 'a/skip/not-this'
  change a/skip/x
  runs
  [[ $output == "w=false" ]]
  change a/skip/not-this
  runs
  [[ $output == "w=true" ]]
  change a/skip/x a/y
  runs
  [[ $output == "w=true" ]]
}

@test "a file moved out of a workflow's paths runs it" {
  workflow 'a/**'
  mkdir a b
  seq 100 >a/moved
  change a/moved
  git mv a/moved b/moved
  git commit -qm move
  runs
  [[ $output == "w=true" ]]
}

@test "--all-on, a missing base and a base that is no ancestor run every workflow" {
  workflow 'a/**'
  change shared
  runs --all-on 'other/**' --all-on shared HEAD^
  [[ $output == "w=true" ]]
  runs --all-on 'other/**' HEAD^
  [[ $output == "w=false" ]]
  run "$repo/scripts/changed-workflows" "" w
  [[ $output == "w=true" ]]
  runs "$(git commit-tree -m stray 'HEAD^{tree}')"
  [[ $output == "w=true" ]]
}

@test "a pattern it can't match and a workflow with no paths are refused" {
  workflow 'a/[bc]'
  run "$repo/scripts/changed-workflows" HEAD^ w
  [ "$status" -eq 1 ]
  [[ $output == *"can't match the pattern a/[bc]"* ]]
  run "$repo/scripts/changed-workflows" HEAD^ pkg-check
  [ "$status" -eq 1 ]
  [[ $output == *"pkg-check.yaml has no on.push.paths and no PKG_CHECK_TRIGGER_PATHS"* ]]
}
