#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the setting the CI runners read: the GitHub organisation
# (ci-vars.yaml) reaches every runner scale set.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx"
  cp -r "$repo/kubernetes" "$fx/"
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
}

# scale_sets: the name and GitHub URL of every runner scale set the ci apps layer builds, after Flux's substitution.
scale_sets() {
  local vars
  mapfile -t vars < <(yq -N '.data | to_entries | .[] | .key + "=" + .value' "$fx/kubernetes/clusters/ci/cluster-vars.yaml" "$fx"/kubernetes/clusters/base/*-vars.yaml)
  kustomize build "$fx/kubernetes/apps/ci" | env -i "${vars[@]}" "$(command -v flux)" envsubst --strict |
    yq -N 'select(.kind == "HelmRelease" and .metadata.namespace == "arc-runners") | .spec.values.runnerScaleSetName + " " + .spec.values.githubConfigUrl'
}

@test "the GitHub URL reaches both runner scale sets" {
  yq -i '.data.GITHUB_CONFIG_URL = "https://github.com/sentinel-org"' "$fx/kubernetes/clusters/base/ci-vars.yaml"
  run scale_sets
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf '%s\n' 'autark8s-ci-heavy https://github.com/sentinel-org' 'autark8s-ci-lite https://github.com/sentinel-org')" ]
}

@test "the shipped GitHub URL is a placeholder" {
  run scale_sets
  [ "$status" -eq 0 ]
  [[ "$output" == *"https://github.com/example-org"* ]]
}
