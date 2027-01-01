# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The functions every check may call. `autark8s check` sources this file before a check, in the root of the tree it
# checks, with REPO_ROOT that root, and CHECK_HOME the folder this file is in, under lib/. A check that reads the
# clusters' trees also gets CHECK_TREES, the folder of the trees it laid out, and CHECK_BUILDS, the folder of what it
# built of them.

# die <msg>: print the message to stderr and exit 1.
die() {
  printf '%s\n' "$*" >&2
  exit 1
}

# _missed <why>: tell `autark8s check` what this check could not read: a check that then passes is NOT RUN, also when it
# dropped the error.
_missed() {
  printf '%s\0' "$1" >>"${CHECK_MISSED:-/dev/null}"
}

# _prepared <function>: fail unless `autark8s check` prepared what the function reads, as it does for a check of ours
# whose file names cluster_tree or cluster_build, and for every check of an adopter.
_prepared() {
  [[ -z ${CHECK_TREES:-} ]] || return 0
  _missed "$1 was called, but the check's own file does not name it, so nothing was prepared"
  echo "$1: nothing was prepared for it" >&2
  exit 1
}

# flux_clusters: the clusters of the project in the current folder that Flux runs, one per line:
# those with a kubernetes/<cluster>/<cluster>.autark8s.yaml, but for a <cluster> that is a symbolic link.
flux_clusters() {
  local d c
  for d in kubernetes/*/; do
    c=${d%/}
    c=${c##*/}
    [[ ! -L kubernetes/$c && -f kubernetes/$c/$c.autark8s.yaml ]] && printf '%s\n' "$c"
  done
  return 0
}

# cluster_addresses <cluster>: the cluster's address blocks in the vSwitch files that list it, one JSON object per line, in file order.
cluster_addresses() {
  local f
  for f in topology/vswitches/*.yaml; do
    [[ -e $f ]] || continue
    C=${1:?cluster_addresses: cluster name required} yq -o=json -I=0 '(.clusters // {})[strenv(C)].addresses // [] | .[]' "$f"
  done
}

# check_files: the files of the tree that git would commit (tracked, or
# untracked and not ignored), relative to REPO_ROOT. Outside a git work tree,
# such as a test fixture, every file except .git/. One per line, so a name that holds a line break is left out.
check_files() {
  if git -C "$REPO_ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    # -z: without it git quotes a name that is not plain ASCII. --deduplicate: an unmerged file has up to three entries.
    git -C "$REPO_ROOT" ls-files -z --deduplicate --cached --others --exclude-standard
  else
    (cd "$REPO_ROOT" && find . -path ./.git -prune -o -type f -print0)
  fi | while IFS= read -r -d '' f; do
    f=${f#./}
    [[ ! -f $REPO_ROOT/$f || $f == *$'\n'* ]] || printf '%s\n' "$f"
  done
}

# cluster_tree <cluster>: the folder that holds the cluster's tree as Flux builds it,
# laid out once for this run. When it could not be laid out, prints why and returns 1. A check that then passes is
# reported as NOT RUN.
cluster_tree() {
  local why
  _prepared cluster_tree
  if [[ -d $CHECK_TREES/$1 ]]; then
    printf '%s\n' "$CHECK_TREES/$1"
    return
  fi
  why=$(cat "$CHECK_TREES/$1.err" 2>/dev/null) || why="$1: its tree cannot be laid out"
  # A cluster that is not on Flux has no tree to miss.
  [[ ! -f $REPO_ROOT/kubernetes/$1/$1.autark8s.yaml ]] || _missed "$why"
  printf '%s\n' "$why"
  return 1
}

# cluster_unfetched <cluster>: whether the cluster's tree is missing only because its release could not be fetched,
# which is no fault of the project.
cluster_unfetched() {
  _prepared cluster_tree
  [[ -e $CHECK_TREES/$1.unfetched ]]
}

# cluster_builds: every folder Flux builds for every cluster on Flux whose tree is laid out, as
# "<cluster>\t<the folder in the project>\t<the folder in the tree>": the cluster's own folder and
# its controllers, configs, apps and etcd-backup.
cluster_builds() {
  local c tree layer d
  _prepared cluster_tree
  for c in $(flux_clusters); do
    tree=$(cluster_tree "$c") || continue
    for layer in "" /controllers /configs /apps /etcd-backup; do
      d=kubernetes/$c$layer
      [[ -f $tree/$d/kustomization.yaml ]] && printf '%s\t%s\t%s\n' "$c" "$d" "$tree/$d"
    done
  done
  return 0
}

# cluster_build <folder>: what kustomize builds of a folder in a cluster's tree. `autark8s check` has built the folders
# cluster_builds lists, but for one that fails or warns: that one is built here, and says so again.
cluster_build() {
  _prepared cluster_build
  local folder=${1#"$CHECK_TREES"/} said status=0
  if [[ -f $CHECK_BUILDS/$folder.yaml ]]; then
    cat -- "$CHECK_BUILDS/$folder.yaml"
    return
  fi
  { said=$(kustomize build "$1" 2>&1 >&3) || status=$?; } 3>&1
  [[ -z $said ]] || printf '%s\n' "$said" >&2
  # A folder without a kustomization is not one to build.
  if ((status)) && compgen -G "$1/[Kk]ustomization*" >/dev/null; then
    _missed "${folder#*/} does not build: ${said//"$CHECK_TREES/"/}"
  fi
  return "$status"
}

# cluster_substitute <cluster>: stdin with ${VARS} replaced as the layers' postBuild does, from the
# cluster's cluster-vars.yaml and the settings in kubernetes/settings/{,generated/}*-vars.yaml. Extra arguments go to
# `flux envsubst`, such as --strict. An object that opts out
# (kustomize.toolkit.fluxcd.io/substitute: disabled) comes out as it went in. Returns 1, with nothing
# substituted, on a variables file yq can't read whole.
cluster_substitute() {
  local c=$1 vars=() f built kept opts_out='.metadata.annotations["kustomize.toolkit.fluxcd.io/substitute"] == "disabled"'
  shift
  for f in "kubernetes/$c/cluster-vars.yaml" kubernetes/settings/{,generated/}*-vars.yaml; do
    [[ -f $f ]] || continue
    # The empty entry at the end says yq read the whole file.
    mapfile -d '' -t -O "${#vars[@]}" vars < <(yq -0 '.data | to_entries | .[] | .key + "=" + .value' "$f" && printf '\0')
    [[ ${#vars[@]} -gt 0 && -z ${vars[-1]} ]] || {
      echo "$f: its variables can't be read" >&2; return 1
    }
    unset 'vars[-1]'
  done
  built=$(cat)
  yq "select(($opts_out) | not)" <<<"$built" | env -i -- ${vars[@]+"${vars[@]}"} "$(command -v flux)" envsubst "$@" || return 1
  kept=$(yq "select($opts_out)" <<<"$built")
  [[ -z $kept ]] || printf -- '---\n%s\n' "$kept"
}

# Downloaded schemas are cached in the checked tree's .cache/kubeconform (or $KUBECONFORM_CACHE), so a later
# run needs no network: delete the folder to fetch them again.

# kubeconform_manifests: validate the manifests on stdin with `kubeconform -strict`.
# Kubernetes' own kinds are checked against the Kubernetes schemas and every other
# kind against the CRDs catalog, each in its own run: kubeconform caches only the
# schemas it finds, so trying both sources for every kind would go online on every
# run. No CustomResourceDefinition is checked (the API server validates those). A kind
# without a schema fails.
kubeconform_manifests() {
  local cache=${KUBECONFORM_CACHE:-${REPO_ROOT:?kubeconform_manifests: set KUBECONFORM_CACHE or run it from a check}/.cache/kubeconform}
  local builtin='^(v1|(apps|batch|policy|autoscaling|(admissionregistration|apiextensions|apiregistration|authentication|authorization|certificates|coordination|discovery|events|networking|node|scheduling|storage|rbac.authorization|flowcontrol.apiserver)\.k8s\.io)/.+)$'
  local k8s="https://raw.githubusercontent.com/yannh/kubernetes-json-schema/master/{{.NormalizedKubernetesVersion}}-standalone{{.StrictSuffix}}/{{.ResourceKind}}{{.KindSuffix}}.json"
  local crds="https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json"
  local manifests kubernetes others schemas schema own bad=0
  manifests=$(cat)
  kubernetes=$(B=$builtin yq 'select(.apiVersion | test(strenv(B)))' <<<"$manifests") || return 1
  others=$(B=$builtin yq 'select(.apiVersion | test(strenv(B)) | not)' <<<"$manifests") || return 1
  # kubeconform writes a schema in place, where another run could read half of it: it gets a folder of its own to write to.
  mkdir -p -- "$cache" && cache=$(cd -- "$cache" && pwd) && own=$(mktemp -d "$cache/.new.XXXXXX") || return 1
  schemas=("$cache"/*)
  [[ ! -e ${schemas[0]} ]] || ln -s -- "${schemas[@]}" "$own/" || bad=1
  if [[ -n $kubernetes ]]; then
    kubeconform -strict -summary -skip CustomResourceDefinition -cache "$own" -schema-location "$k8s" - <<<"$kubernetes" || bad=1
  fi
  if [[ -n $others ]]; then
    kubeconform -strict -summary -skip CustomResourceDefinition -cache "$own" -schema-location "$crds" - <<<"$others" || bad=1
  fi
  for schema in "$own"/*; do
    [[ ! -f $schema || -L $schema ]] || mv -f -- "$schema" "$cache/" || bad=1
  done
  rm -rf -- "$own"
  return "$bad"
}
