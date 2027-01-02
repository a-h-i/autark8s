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

# _recorded <prefix> <function> <argument>: run the function, and when it fails, whatever the reason, record it with what
# it said on stderr: a check that then passes is NOT RUN, also when it dropped the error. A record that can't be written
# is removed, which says the same. Status 141 is a caller that stopped reading, such as grep -q.
_recorded() {
  local said status=0
  { said=$("$2" "$3" 2>&1 >&3) || status=$?; } 3>&1
  [[ -z $said ]] || printf '%s\n' "$said" >&2
  ((status == 0 || status == 141)) || _missed "$1${said:-exit $status}"
  return "$status"
}

_missed() {
  printf '%s\0' "$1" >>"$CHECK_MISSED" || rm -f -- "$CHECK_MISSED"
}

# _not_fetched <what, and why>: record a download that did not arrive: a check that then passes is NOT RUN. Fails where
# nothing keeps a record, outside `autark8s check`.
_not_fetched() {
  [[ -n ${CHECK_MISSED-} ]] || {
    printf '%s\n' "$1" >&2; return 1
  }
  _missed "$1. Check the network, or try again later."
  : >"$CHECK_MISSED.gave-up"
}

# _gave_up: whether a download of this check did not arrive: it then starts no other one.
_gave_up() {
  [[ -n ${CHECK_MISSED-} && -e $CHECK_MISSED.gave-up ]]
}

# For how many seconds a download may bring nothing before it is stopped.
download_silence=60

# _silence: what is said of a download that was stopped.
_silence() { printf 'nothing arrived for %s seconds\n' "$download_silence"; }

# _watched <folder> <command>...: run the command, which downloads into the folder. Once nothing arrived there for
# $download_silence seconds, stop it and all it started, and return 124.
_watched() {
  local folder=$1 silent tool watcher status=0
  shift
  silent=$(mktemp) || return 1
  # A command in the background reads /dev/null, unless it gets its input from another descriptor.
  { "$@" <&3 3<&- & } 3<&0
  tool=$!
  _stop_when_silent "$folder" "$tool" "$silent" </dev/null >/dev/null 2>&1 &
  watcher=$!
  wait "$tool" 2>/dev/null || status=$?
  kill "$watcher" 2>/dev/null
  wait "$watcher" 2>/dev/null
  if ((status != 0)) && [[ -s $silent ]]; then
    status=124
    # What a stopped tool leaves running, as tofu does its git, would write beside the next attempt.
    tail -n +2 "$silent" | xargs kill -KILL 2>/dev/null
  fi
  rm -f -- "$silent"
  return "$status"
}

# _stop_when_silent <folder> <pid> <file>: wait until nothing arrives in the folder, write the process and all it started to
# the file, one per line, and stop the process.
_stop_when_silent() {
  local seen='' now since=$SECONDS
  while sleep 1; do
    now=$(ls -lR -- "$1" 2>&1)
    if [[ $now != "$seen" ]]; then
      seen=$now since=$SECONDS
    elif ((SECONDS - since >= download_silence)); then
      break
    fi
  done
  _process_tree "$2" >"$3"
  kill -TERM "$2"
  sleep 5
  kill -KILL "$2"
}

# _process_tree <pid>: the process, then all it started that still runs, one per line.
_process_tree() {
  local child
  echo "$1"
  for child in $(pgrep -P "$1"); do
    _process_tree "$child"
  done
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
  if [[ ! -f $REPO_ROOT/kubernetes/$1/$1.autark8s.yaml ]]; then
    echo "$1: it has no tree: it is not on Flux"
    return 1
  fi
  _recorded '' _tree "$1" 2>&1
}

_tree() {
  local tree=${CHECK_TREES:?nothing was prepared, because the file of the check does not name cluster_tree}/$1
  [[ -d $tree ]] || {
    cat -- "$tree.err" >&2; return 1
  }
  printf '%s\n' "$tree"
}

# cluster_unfetched <cluster>: whether the cluster's tree is missing only because its release could not be fetched,
# which is no fault of the project.
cluster_unfetched() {
  [[ -e $CHECK_TREES/$1.unfetched ]]
}

# cluster_builds: every folder Flux builds for every cluster on Flux whose tree is laid out, as
# "<cluster>\t<the folder in the project>\t<the folder in the tree>": the cluster's own folder and
# its controllers, configs, apps and etcd-backup.
cluster_builds() {
  local c tree layer d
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
  [[ -f $1/kustomization.yaml || -f $1/kustomization.yml || -f $1/Kustomization ]] || {
    kustomize build "$1"; return
  }
  _recorded "${1#"$CHECK_TREES"/*/} does not build: " _build "$1"
}

_build() {
  local built=${CHECK_BUILDS:?nothing was prepared, because the file of the check does not name cluster_build}/${1#"$CHECK_TREES"/}.yaml
  if [[ -f $built ]]; then
    cat -- "$built"
  else
    kustomize build "$1"
  fi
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

# cluster_applied <cluster> <folder in the project>: stdin, which is the folder's build, as Flux applies it: a layer with its
# variables filled in, the cluster's own folder as it is. Returns 1 when that fails, or when a value leaves no valid YAML.
cluster_applied() {
  local built out
  [[ $2 != "kubernetes/$1" ]] || {
    cat; return
  }
  built=$(cluster_substitute "$1") || return 1
  out=$(yq . <<<"$built" 2>&1 >/dev/null) || {
    echo "$2: not valid YAML once its variables are filled in: $out" >&2; return 1
  }
  printf '%s\n' "$built"
}

# Downloaded schemas are cached in the checked tree's .cache/kubeconform (or $KUBECONFORM_CACHE), so a later
# run needs no network: delete the folder to fetch them again.

# kubeconform_manifests: validate the manifests on stdin with `kubeconform -strict`.
# Kubernetes' own kinds are checked against the Kubernetes schemas and every other
# kind against the CRDs catalog, each in its own run: kubeconform caches only the
# schemas it finds, so trying both sources for every kind would go online on every
# run. No CustomResourceDefinition is checked (the API server validates those). A kind
# without a schema fails. A schema that does not arrive is no fault of a manifest: the check is then NOT RUN, unless it
# found a fault, and its later manifests are not validated.
kubeconform_manifests() {
  local cache=${KUBECONFORM_CACHE:-${REPO_ROOT:?kubeconform_manifests: set KUBECONFORM_CACHE or run it from a check}/.cache/kubeconform}
  local builtin='^(v1|(apps|batch|policy|autoscaling|(admissionregistration|apiextensions|apiregistration|authentication|authorization|certificates|coordination|discovery|events|networking|node|scheduling|storage|rbac.authorization|flowcontrol.apiserver)\.k8s\.io)/.+)$'
  local k8s="https://raw.githubusercontent.com/yannh/kubernetes-json-schema/master/{{.NormalizedKubernetesVersion}}-standalone{{.StrictSuffix}}/{{.ResourceKind}}{{.KindSuffix}}.json"
  local crds="https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json"
  local manifests kubernetes others schemas schema own bad=0
  manifests=$(cat)
  ! _gave_up || return 0
  kubernetes=$(B=$builtin yq 'select(.apiVersion | test(strenv(B)))' <<<"$manifests") || return 1
  others=$(B=$builtin yq 'select(.apiVersion | test(strenv(B)) | not)' <<<"$manifests") || return 1
  # kubeconform writes a schema in place, where another run could read half of it: it gets a folder of its own to write to.
  mkdir -p -- "$cache" && cache=$(cd -- "$cache" && pwd) && own=$(mktemp -d "$cache/.new.XXXXXX") || return 1
  schemas=("$cache"/*)
  [[ ! -e ${schemas[0]} ]] || ln -s -- "${schemas[@]}" "$own/" || bad=1
  if [[ -n $kubernetes ]]; then
    _kubeconform "$own" "$k8s" <<<"$kubernetes" || bad=1
  fi
  if [[ -n $others ]] && ! _gave_up; then
    _kubeconform "$own" "$crds" <<<"$others" || bad=1
  fi
  for schema in "$own"/*; do
    [[ ! -f $schema || -L $schema ]] || mv -f -- "$schema" "$cache/" || bad=1
  done
  rm -rf -- "$own"
  return "$bad"
}

# _kubeconform <folder for schemas> <where they are>: validate stdin; print what kubeconform says, and fail, for a fault in a manifest.
_kubeconform() {
  local out line status=0 missing='' fault=''
  out=$(_watched "$1" kubeconform -strict -summary -skip CustomResourceDefinition -cache "$1" -schema-location "$2" - 2>&1) || status=$?
  ((status != 124)) || missing=$(_silence)
  while IFS= read -r line; do
    if [[ $line =~ failed\ downloading\ schema\ at\ ([^ ]+):\ .*(giving\ up\ after\ .*) ]]; then
      missing=${missing:-"${BASH_REMATCH[1]}: ${BASH_REMATCH[2]}"}
    elif [[ -n $line && $line != Summary:* ]]; then
      fault=1
    fi
  done <<<"$out"
  if [[ -n $missing ]]; then
    _not_fetched "schemas could not be fetched from raw.githubusercontent.com: $missing" || return 1
    [[ -n $fault ]] || return 0
  fi
  printf '%s\n' "$out"
  return "$((status != 0))"
}
