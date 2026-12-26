#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-cluster-bootstrap, with stub kubectl, helm and sops that
# record their arguments and what they're asked to apply.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  [[ $(findmnt -no FSTYPE --target /dev/shm 2>/dev/null) == tmpfs ]] || skip "/dev/shm is not tmpfs"
  shm_dir=$(mktemp -d /dev/shm/autark8s-test.XXXXXX)
  export XDG_RUNTIME_DIR=$shm_dir
  export CALLS=$BATS_TEST_TMPDIR/calls APPLIED=$BATS_TEST_TMPDIR/applied READYZ=$BATS_TEST_TMPDIR/readyz CRDS=$BATS_TEST_TMPDIR/crds NODES=$BATS_TEST_TMPDIR/nodes
  : >"$CALLS"
  mkdir -p "$APPLIED"

  # The project is a copy of the reference; the platform's files are a copy of this repo's kubernetes/.
  fx=$BATS_TEST_TMPDIR/repo
  platform=$BATS_TEST_TMPDIR/platform
  mkdir "$fx"
  cp -R "$repo/fixture-projects/forgejo/autark8s.yaml" "$repo/fixture-projects/forgejo/topology" "$repo/fixture-projects/forgejo/kubernetes" "$fx/"
  cp -R "$repo/kubernetes" "$platform"
  export AUTARK8S_PLATFORM=$platform HOME=$BATS_TEST_TMPDIR
  cd "$fx" || return
  mkdir -p "$fx/kubernetes/ci/configs/security" "$fx/talos/ci"
  printf 'apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - ../../../autark8s/configs/security\n' >"$fx/kubernetes/ci/configs/security/kustomization.yaml"
  printf 'flux_deploy_key: ENC[x]\ncluster_age_key: ENC[x]\n' >"$fx/talos/ci/bootstrap.sops.yaml"

  mkdir -p "$BATS_TEST_TMPDIR/bin"
  printf '#!/usr/bin/env bash\necho "export KUBECONFIG=$XDG_RUNTIME_DIR/autark8s/ci/kubeconfig"\n' >"$BATS_TEST_TMPDIR/bin/autark8s-kubeconfig"
  cat >"$BATS_TEST_TMPDIR/bin/kubectl" <<'EOF'
#!/usr/bin/env bash
echo "kubectl $*" >> "$CALLS"
# The API answers /readyz after failing the first API_FAILS times.
if [[ " $* " == *" get --raw=/readyz "* ]]; then
  n=$(($(cat "$READYZ" 2>/dev/null || echo 0) + 1))
  echo "$n" > "$READYZ"
  ((n > ${API_FAILS:-0})) && exit 0 || exit 1
fi
# Cilium's policy CRDs are established after failing the first CRD_FAILS waits.
if [[ " $* " == *" wait --for=condition=Established "* ]]; then
  n=$(($(cat "$CRDS" 2>/dev/null || echo 0) + 1))
  echo "$n" > "$CRDS"
  ((n > ${CRD_FAILS:-0})) && exit 0 || exit 1
fi
# Every node is registered after the first NODE_FAILS listings show none.
if [[ " $* " == *" get nodes -o name "* ]]; then
  n=$(($(cat "$NODES" 2>/dev/null || echo 0) + 1))
  echo "$n" > "$NODES"
  ((n > ${NODE_FAILS:-0})) && seq -f 'node/n%g' 50
  exit 0
fi
if [[ " $* " == *" config view "* ]]; then echo https://api.ci.internal:6443; exit 0; fi
# HELMRELEASES lists the HelmReleases that exist, as "namespace/name".
if [[ " $* " == *" get helmrelease "* ]]; then
  args="$*"
  ns=$(sed -E 's/.* -n ([^ ]+) .*/\1/' <<<" $args ")
  name=${args##* }
  [[ " ${HELMRELEASES:-} " == *" $ns/$name "* ]] && exit 0 || exit 1
fi
# KUSTOMIZATIONS lists the Flux Kustomizations that exist, as "namespace/name".
if [[ " $* " == *" get kustomization "* ]]; then
  args="$*"
  ns=$(sed -E 's/.* -n ([^ ]+) .*/\1/' <<<" $args ")
  name=${args##* }
  [[ " ${KUSTOMIZATIONS:-} " == *" $ns/$name "* ]] && exit 0 || exit 1
fi
# CILIUM_GENERATION is the cilium DaemonSet's metadata.generation.
if [[ " $* " == *" get ds cilium "* ]]; then echo "${CILIUM_GENERATION:-7}"; fi
if [[ " $* " == *" -f - "* ]]; then
  n=$(ls "$APPLIED" | wc -l | tr -d ' ')
  cat > "$APPLIED/$n.yaml"
fi
EOF
  printf '#!/usr/bin/env bash\n' >"$BATS_TEST_TMPDIR/bin/sleep"
  cat >"$BATS_TEST_TMPDIR/bin/helm" <<'EOF'
#!/usr/bin/env bash
echo "helm $*" >> "$CALLS"
EOF
  cat >"$BATS_TEST_TMPDIR/bin/sops" <<'EOF'
#!/usr/bin/env bash
echo "sops $*" >> "$CALLS"
case "$*" in
  *flux_deploy_key*) printf -- '-----BEGIN OPENSSH PRIVATE KEY-----\nstub\n-----END OPENSSH PRIVATE KEY-----\n' ;;
  *cluster_age_key*) printf 'AGE-SECRET-KEY-1STUB\n' ;;
esac
EOF
  chmod +x "$BATS_TEST_TMPDIR/bin/"*
  export PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

teardown() {
  [[ -z ${shm_dir:-} ]] || rm -rf -- "$shm_dir"
}

# built <kind> <name>: print the object of that kind and name that Flux builds for ci from the
# platform's cluster/ folder: with ci's Components, and cluster-vars and the settings substituted.
built() {
  local w vars rc=0
  w=$(mktemp -d "$BATS_TEST_TMPDIR/built.XXXXXX")
  mkdir -p "$w/kubernetes/build"
  cp -R "$platform" "$w/kubernetes/autark8s"
  printf 'apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - ../autark8s/cluster\ncomponents:\n' >"$w/kubernetes/build/kustomization.yaml"
  yq -N 'select(.kind == "Kustomization") | (.spec.components // [])[] | "  - ../autark8s/cluster/" + .' "$fx/kubernetes/ci/ci.autark8s.yaml" >>"$w/kubernetes/build/kustomization.yaml"
  mapfile -t vars < <(yq -N '.data | to_entries | .[] | .key + "=" + .value' "$fx/kubernetes/ci/cluster-vars.yaml" "$fx"/kubernetes/settings/*-vars.yaml)
  kustomize build "$w/kubernetes/build" | env -i "${vars[@]}" "$(command -v flux)" envsubst --strict | yq "select(.kind == \"$1\" and .metadata.name == \"$2\")" || rc=$?
  rm -rf -- "$w"
  return "$rc"
}

# applied <kind> <name>: print the object of that kind and name that was applied.
applied() {
  yq "select(.kind == \"$1\" and .metadata.name == \"$2\")" "$APPLIED"/*.yaml
}

# cluster_policy <name> <value>: add a cluster-wide policy to ci's security folder,
# with <value> as its description.
cluster_policy() {
  local dir=$fx/kubernetes/ci/configs/security
  printf 'apiVersion: cilium.io/v2\nkind: CiliumClusterwideNetworkPolicy\nmetadata:\n  name: %s\nspec:\n  description: "%s"\n  endpointSelector: {}\n' \
    "$1" "$2" >"$dir/$1.yaml"
  yq -i ".resources += [\"$1.yaml\"]" "$dir/kustomization.yaml"
}

# Under default deny, nothing reaches DNS or the API server until these
# policies exist, Flux included.
@test "security phase applies the cluster's own security folder, the platform's included" {
  cluster_policy ci-only "ci's own"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ "$status" -eq 0 ]
  [ "$(applied CiliumClusterwideNetworkPolicy ci-only | yq '.spec.description')" = "ci's own" ]
  [ "$(applied CiliumClusterwideNetworkPolicy egress-to-dns | yq '.kind')" = CiliumClusterwideNetworkPolicy ]
}

@test "security phase applies the platform's security folder to a cluster without its own" {
  rm -rf "$fx/kubernetes/ci/configs/security"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ "$status" -eq 0 ]
  [ "$(applied CiliumClusterwideNetworkPolicy egress-to-dns | yq '.kind')" = CiliumClusterwideNetworkPolicy ]
}

# Flux substitutes cluster-vars into the same objects; the bootstrap must apply
# what Flux will, and no other variables.
@test "security phase substitutes the cluster's variables" {
  cluster_policy named 'for ${CLUSTER_NAME}'
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ "$status" -eq 0 ]
  [ "$(applied CiliumClusterwideNetworkPolicy named | yq '.spec.description')" = "for ci" ]
}

@test "security phase substitutes the settings of kubernetes/settings, such as the domain" {
  cluster_policy named 'to ${DNS_DOMAIN}'
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ "$status" -eq 0 ]
  [ "$(applied CiliumClusterwideNetworkPolicy named | yq '.spec.description')" = "to $(yq '.data.DNS_DOMAIN' "$fx/kubernetes/settings/dns-vars.yaml")" ]
}

@test "security phase refuses a variable that cluster-vars lacks, even one set in its environment" {
  cluster_policy stray 'uses ${STRAY_VAR}'
  STRAY_VAR=x run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ "$status" -ne 0 ]
  [[ "$output" == *STRAY_VAR* ]]
  if grep -q '^kubectl .*apply' "$CALLS"; then
    echo "something was applied"; return 1
  fi
}

# planted: a program that leaves $BATS_TEST_TMPDIR/ran when something runs it; prints its path.
planted() {
  printf '#!/bin/sh\ntouch "%s"\n' "$BATS_TEST_TMPDIR/ran" >"$BATS_TEST_TMPDIR/planted"
  chmod +x "$BATS_TEST_TMPDIR/planted"
  echo "$BATS_TEST_TMPDIR/planted"
}

@test "security phase runs nothing a value of several lines in the cluster's variables names" {
  PLANTED=$(planted) yq -i '.data.NOTE = "first\n" + strenv(PLANTED)' "$fx/kubernetes/ci/cluster-vars.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ ! -e "$BATS_TEST_TMPDIR/ran" ]
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "security phase runs nothing a value of several lines in a settings file names" {
  PLANTED=$(planted) yq -i '.data.NOTE = "first\n" + strenv(PLANTED)' "$fx/kubernetes/settings/operator-oidc-vars.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ ! -e "$BATS_TEST_TMPDIR/ran" ]
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "security phase takes a key that starts with a dash as a name, never as an option of env" {
  PLANTED=$(planted) yq -i '.data = {"-S" + strenv(PLANTED) + " x": "y"} + .data' "$fx/kubernetes/ci/cluster-vars.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ ! -e "$BATS_TEST_TMPDIR/ran" ]
}

@test "flux phase runs nothing a value of several lines in the cluster's variables names" {
  PLANTED=$(planted) yq -i '.data.NOTE = "first\n" + strenv(PLANTED)' "$fx/kubernetes/ci/cluster-vars.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ ! -e "$BATS_TEST_TMPDIR/ran" ]
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "flux phase runs nothing a value of several lines in a settings file names" {
  PLANTED=$(planted) yq -i '.data.NOTE = "first\n" + strenv(PLANTED)' "$fx/kubernetes/settings/operator-oidc-vars.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ ! -e "$BATS_TEST_TMPDIR/ran" ]
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "flux phase takes a key that starts with a dash as a name, never as an option of env" {
  PLANTED=$(planted) yq -i '.data = {"-S" + strenv(PLANTED) + " x": "y"} + .data' "$fx/kubernetes/ci/cluster-vars.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ ! -e "$BATS_TEST_TMPDIR/ran" ]
}

@test "security phase applies nothing when a variables file has a value yq can't hand on" {
  printf '  NOTE: "a\\0b"\n' >>"$fx/kubernetes/ci/cluster-vars.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ "$status" -ne 0 ]
  [[ "$output" == *"kubernetes/ci/cluster-vars.yaml: "*"can't be read"* ]]
  [ -z "$(ls "$APPLIED")" ]
}

@test "flux phase applies nothing when a variables file has a value yq can't hand on" {
  printf '  NOTE: "a\\0b"\n' >>"$fx/kubernetes/settings/repo-vars.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ "$status" -ne 0 ]
  [[ "$output" == *"kubernetes/settings/repo-vars.yaml: "*"can't be read"* ]]
  [ -z "$(ls "$APPLIED")" ]
}

# Flux owns every field from the start, so a field later removed from git
# leaves the object instead of staying under another manager.
@test "security phase applies under Flux's field manager" {
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ "$status" -eq 0 ]
  grep -q '^kubectl apply --server-side --field-manager=kustomize-controller -f -' "$CALLS"
}

# Once infra-configs exists, Flux applies the policies from git; a re-run from
# another checkout must not overwrite them.
@test "security phase leaves the policies to Flux once infra-configs exists" {
  KUSTOMIZATIONS="flux-system/infra-configs" run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ "$status" -eq 0 ]
  if grep -q '^kubectl .*apply' "$CALLS"; then
    echo "something was applied"; return 1
  fi
}

# Recovery: a cluster whose DNS is cut off can't run Flux to apply the fix.
@test "security phase with --force applies the policies even once infra-configs exists" {
  KUSTOMIZATIONS="flux-system/infra-configs" run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security --force
  [ "$status" -eq 0 ]
  [ "$(applied CiliumClusterwideNetworkPolicy egress-to-dns | yq '.kind')" = CiliumClusterwideNetworkPolicy ]
}

# Cilium registers its CRDs after it starts; an apply before then fails.
@test "security phase waits for Cilium's policy CRDs before applying" {
  CRD_FAILS=2 run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only security
  [ "$status" -eq 0 ]
  [ "$(sed '/^kubectl .*apply/,$d' "$CALLS" | grep -c 'wait --for=condition=Established')" -eq 3 ]
  grep -q 'crd/ciliumclusterwidenetworkpolicies.cilium.io' "$CALLS"
  grep -q 'crd/ciliumnetworkpolicies.cilium.io' "$CALLS"
}

@test "a full run applies the security policies after Cilium and before the Flux Operator" {
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci
  [ "$status" -eq 0 ]
  nodes_line=$(grep -n 'wait --for=condition=Ready nodes' "$CALLS" | cut -d: -f1)
  security_line=$(grep -n '^kubectl .*apply' "$CALLS" | head -1 | cut -d: -f1)
  helm_line=$(grep -n '^helm upgrade --install flux-operator' "$CALLS" | cut -d: -f1)
  [ "$nodes_line" -lt "$security_line" ]
  [ "$security_line" -lt "$helm_line" ]
  [ "$(applied CiliumClusterwideNetworkPolicy egress-to-dns | yq '.kind')" = CiliumClusterwideNetworkPolicy ]
}

@test "flux phase over SSH: the deploy key secret and the age key secret" {
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ "$status" -eq 0 ]
  [ "$(applied Secret flux-system | yq '.stringData | keys | join(",")')" = identity,known_hosts ]
  [ "$(applied Secret sops-age | yq '.stringData."age.agekey"')" = AGE-SECRET-KEY-1STUB ]
}

# Under default deny the operator reaches the API server only through the
# namespace's opt-in label, before Flux's own policies exist.
@test "flux phase creates flux-system with API server access before installing the operator" {
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ "$status" -eq 0 ]
  [ "$(applied Namespace flux-system | yq '.metadata.labels."autark8s.org/api-server-access"')" = true ]
  ns_line=$(grep -n '^kubectl .*apply' "$CALLS" | head -1 | cut -d: -f1)
  helm_line=$(grep -n '^helm upgrade --install flux-operator' "$CALLS" | cut -d: -f1)
  [ "$ns_line" -lt "$helm_line" ]
}

# Flux applies the FluxInstance from git, so the bootstrap applies it unchanged:
# anything it changed, Flux's next sync would undo.
@test "flux phase applies the FluxInstance exactly as the base builds for the cluster" {
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ "$status" -eq 0 ]
  [ "$(applied FluxInstance flux | yq -o json -I0 '.')" = "$(built FluxInstance flux | yq -o json -I0 '.')" ]
  [ "$(applied FluxInstance flux | yq '.spec.sync.path')" = kubernetes/ci ]
}

# The sync URL is whatever the settings hold; the script names none.
@test "flux phase syncs from the settings' REPO_SYNC_URL, and names no URL of its own" {
  yq -i '.data.REPO_SYNC_URL = "ssh://git@github.com/example/fork"' "$fx/kubernetes/settings/repo-vars.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ "$status" -eq 0 ]
  [ "$(applied FluxInstance flux | yq '.spec.sync.url')" = ssh://git@github.com/example/fork ]
  [[ "$output" == *"from ssh://git@github.com/example/fork"* ]]
}

@test "flux phase installs the operator at the version the base builds" {
  yq -i '.spec.inputs[0].version = "9.8.7"' "$platform/cluster/flux-system/flux-operator.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ "$status" -eq 0 ]
  grep -q '^helm upgrade --install flux-operator .* --version 9.8.7 ' "$CALLS"
}

@test "flux phase applies the FluxInstance with the Components the cluster's ci.autark8s.yaml lists" {
  yq -i '(select(.kind == "Kustomization") | .spec.components) = ["flux-system/image-automation"]' "$fx/kubernetes/ci/ci.autark8s.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ "$status" -eq 0 ]
  [ "$(applied FluxInstance flux | yq '.spec.components | join(",")')" = source-controller,kustomize-controller,helm-controller,notification-controller,source-watcher,image-reflector-controller,image-automation-controller ]
}

@test "flux phase stops before touching the cluster when the base builds no FluxInstance" {
  yq -i 'del(.resources[] | select(. == "flux-system/flux-instance.yaml"))' "$platform/cluster/kustomization.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ "$status" -ne 0 ]
  [[ "$output" == *"builds no FluxInstance"* ]]
  if grep -q '^kubectl .*apply' "$CALLS"; then
    echo "something was applied"; return 1
  fi
}

@test "the bootstrap refuses --ref and --url" {
  for flag in --ref --url; do
    run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux "$flag" x
    if [ "$status" -eq 0 ]; then
      echo "$flag was accepted"; return 1
    fi
    [[ "$output" == *"usage: autark8s-cluster-bootstrap <cluster> [--only cni|security|flux] [--force]"* ]]
  done
}

@test "everything is applied server-side" {
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci
  [ "$status" -eq 0 ]
  if grep -E '^kubectl .*apply' "$CALLS" | grep -v -q -- '--server-side'; then
    echo "a kubectl apply without --server-side"; return 1
  fi
}

# Once Flux manages a release, a CLI `helm upgrade` conflicts with
# helm-controller's server-side fields, so the bootstrap must leave it alone.
@test "flux phase installs the operator while no HelmRelease manages it" {
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ "$status" -eq 0 ]
  grep -q '^helm upgrade --install flux-operator' "$CALLS"
}

@test "flux phase leaves the operator to Flux once a HelmRelease manages it" {
  HELMRELEASES="flux-system/flux-operator" run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only flux
  [ "$status" -eq 0 ]
  if grep -q '^helm ' "$CALLS"; then
    echo "helm was called"; return 1
  fi
  [ "$(applied FluxInstance flux | yq '.kind')" = FluxInstance ]
}

# Once the Cilium HelmRelease exists, Flux owns Cilium.
@test "cni phase leaves Cilium to Flux once a HelmRelease manages it" {
  HELMRELEASES="kube-system/cilium" run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only cni
  [ "$status" -eq 0 ]
  if grep -q '^helm ' "$CALLS"; then
    echo "helm was called"; return 1
  fi
  if grep -q 'gateway-api-crds/crds.yaml' "$CALLS"; then
    echo "the CRDs were applied"; return 1
  fi
  grep -q 'wait --for=condition=Ready nodes' "$CALLS"
}

# Nothing needs the Gateway API CRDs before Flux, which applies them in
# infra-controllers.
@test "cni phase installs Cilium, and no Gateway API CRDs, while Flux doesn't manage it" {
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only cni
  [ "$status" -eq 0 ]
  grep -q '^helm upgrade --install cilium' "$CALLS"
  if grep -q 'gateway-api-crds/crds.yaml' "$CALLS"; then
    echo "the CRDs were applied"; return 1
  fi
}

@test "cni phase waits for the Cilium agents and the nodes, not for the chart's other pods" {
  run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only cni
  [ "$status" -eq 0 ]
  if grep '^helm upgrade --install cilium' "$CALLS" | grep -q -- '--wait'; then
    echo "helm waits for the whole chart"; return 1
  fi
  helm_line=$(grep -n '^helm upgrade --install cilium' "$CALLS" | cut -d: -f1)
  agents_line=$(grep -n 'rollout status daemonset/cilium' "$CALLS" | cut -d: -f1)
  nodes_line=$(grep -n 'wait --for=condition=Ready nodes' "$CALLS" | cut -d: -f1)
  [ "$helm_line" -lt "$agents_line" ] && [ "$agents_line" -lt "$nodes_line" ]
}

@test "cni phase waits for the nodes to register before waiting for them to be Ready" {
  NODE_FAILS=2 run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only cni
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(sed '/wait --for=condition=Ready nodes/,$d' "$CALLS" | grep -c 'get nodes -o name')" -eq 3 ]
}

@test "cni phase stops when the nodes never register" {
  NODE_FAILS=1000 run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only cni
  [ "$status" -eq 1 ]
  [[ "$output" == *"nodes registered after 5 minutes"* ]]
  if grep -q 'wait --for=condition=Ready nodes' "$CALLS"; then
    echo "it waited for Ready"; return 1
  fi
}

@test "cni phase records the Cilium DaemonSet's generation when it installs Cilium" {
  CILIUM_GENERATION=3 run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only cni
  [ "$status" -eq 0 ]
  [ "$(cat "$XDG_RUNTIME_DIR/autark8s/ci/cilium-generation")" = 3 ]
}

@test "cni phase keeps the recorded generation once Flux manages Cilium" {
  mkdir -p "$XDG_RUNTIME_DIR/autark8s/ci" && echo 1 >"$XDG_RUNTIME_DIR/autark8s/ci/cilium-generation"
  HELMRELEASES="kube-system/cilium" CILIUM_GENERATION=5 run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only cni
  [ "$status" -eq 0 ]
  [ "$(cat "$XDG_RUNTIME_DIR/autark8s/ci/cilium-generation")" = 1 ]
}

@test "waits for /readyz before the first phase" {
  API_FAILS=2 run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci --only cni
  [ "$status" -eq 0 ]
  [ "$(sed '/^helm /,$d' "$CALLS" | grep -c 'get --raw=/readyz')" -eq 3 ]
  grep -q '^helm upgrade --install cilium' "$CALLS"
  [ "$(sed -n 1p <<<"$output")" = "api: waiting for https://api.ci.internal:6443" ]
  [ "$(sed -n 2p <<<"$output")" = "api: done" ]
}

@test "gives up when the API never answers" {
  API_FAILS=1000 run "$repo/autark8s-tools/bin/autark8s-cluster-bootstrap" ci
  [ "$status" -ne 0 ]
  [[ "$output" == *"API at https://api.ci.internal:6443 is not ready"* ]]
  [[ "$output" == *"api: waiting for https://api.ci.internal:6443"* ]]
  [[ "$output" != *"api: done"* ]]
  if grep -q '^helm ' "$CALLS"; then
    echo "helm was called"; return 1
  fi
}
