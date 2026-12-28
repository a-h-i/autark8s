# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Shared helpers for the repository scripts. Source this file; don't run it.
# It sets no shell options: each script sets its own.

# The scripts need bash 5 or later. macOS's /bin/bash is 3.2; Homebrew's is
# current, and `brew shellenv` puts it first on PATH. This test parses in
# bash 3.2, so it refuses there with a message rather than a syntax error.
if [ -z "${BASH_VERSINFO-}" ] || [ "${BASH_VERSINFO[0]}" -lt 5 ]; then
  printf 'the scripts need bash 5 or later, and this is bash %s: install bash 5: brew install bash, and put it first on PATH\n' "${BASH_VERSION-?}" >&2
  exit 1
fi

# die <msg>: print the message to stderr and exit 1.
die() {
  printf '%s\n' "$*" >&2
  exit 1
}

# project_root: print the project's absolute path: AUTARK8S_PROJECT, else the nearest
# folder from $PWD upward that holds autark8s.yaml, never above $HOME. Failure prints one
# line to stderr and returns 1: call it as root=$(project_root) || exit 1.
project_root() {
  local dir home
  if [[ -n ${AUTARK8S_PROJECT:-} ]]; then
    dir=$(cd -- "$AUTARK8S_PROJECT" 2>/dev/null && pwd -P)
    if [[ -n $dir && -f $dir/autark8s.yaml ]]; then
      printf '%s\n' "$dir"
      return 0
    fi
    printf 'AUTARK8S_PROJECT (%s) holds no autark8s.yaml\n' "$AUTARK8S_PROJECT" >&2
    return 1
  fi
  home=$(cd -- "${HOME:-}" 2>/dev/null && pwd -P) || home=
  if [[ -z ${HOME:-} || -z $home ]]; then
    printf 'HOME is not set to an existing folder: set it, or set AUTARK8S_PROJECT\n' >&2
    return 1
  fi
  dir=$(pwd -P)
  if [[ $dir != "$home" && $dir != "$home"/* ]]; then
    printf '%s is outside $HOME: run from inside your home folder, or set AUTARK8S_PROJECT\n' "$dir" >&2
    return 1
  fi
  while :; do
    if [[ -f $dir/autark8s.yaml ]]; then
      printf '%s\n' "$dir"
      return 0
    fi
    [[ $dir != "$home" && $dir != / ]] || break
    dir=$(dirname -- "$dir")
  done
  printf 'no autark8s.yaml in %s or any folder above it up to $HOME\n' "$(pwd -P)" >&2
  return 1
}

# flux_clusters: the clusters of the project in the current folder that Flux runs, one per line:
# those with a kubernetes/<cluster>/<cluster>.autark8s.yaml.
flux_clusters() {
  local d c
  for d in kubernetes/*/; do
    c=${d%/}
    c=${c##*/}
    [[ -f kubernetes/$c/$c.autark8s.yaml ]] && printf '%s\n' "$c"
  done
  return 0
}

# platform_dir: the folder that holds the platform's Kubernetes files, $AUTARK8S_PLATFORM.
platform_dir() {
  [[ -n ${AUTARK8S_PLATFORM:-} ]] || die "AUTARK8S_PLATFORM is not set: set it to the platform's kubernetes folder"
  [[ -d $AUTARK8S_PLATFORM/cluster ]] || die "AUTARK8S_PLATFORM ($AUTARK8S_PLATFORM) is not the platform's kubernetes folder: it has no cluster/"
  (cd -- "$AUTARK8S_PLATFORM" && pwd -P)
}

# compose_cluster <dir>: lay out in the empty folder <dir> the tree Flux builds the project's clusters
# from: the project's kubernetes/ folder, with the platform's files (platform_dir) as kubernetes/autark8s/.
compose_cluster() {
  local out=${1:?compose_cluster: folder required}
  local root platform
  root=${REPO_ROOT:-$(project_root)} || return 1
  platform=$(platform_dir) || return 1
  mkdir -p -- "$out/kubernetes/autark8s" || return 1
  cp -R -- "$root/kubernetes/." "$out/kubernetes/" || return 1
  cp -R -- "$platform/." "$out/kubernetes/autark8s/"
}

# Version stamped into the checkout-built DNS driver used by check-fixture and script tests.
# shellcheck disable=SC2034
FIXTURE_DNS_DRIVER_VERSION=0.2.0

# Put the project's pinned tools (its mise.toml) first on PATH; with no project, tools come from PATH as they are.
if command -v mise >/dev/null 2>&1 && _project=$(project_root 2>/dev/null) && [[ -f $_project/mise.toml ]]; then
  eval "$(mise -C "$_project" env -s bash 2>/dev/null)" || true
fi
unset _project
