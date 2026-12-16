#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by the scripts of this folder, which run from the repository's root.
#   units                    every unit: a folder of packaging/ with a unit.yaml
#   yaml_list FILE KEY       the items of the line `KEY: [item, ...]` of FILE, one a line
#   releases [UNIT...]       a line `DIST RELEASE` for each release packaging/distributions.yaml lists for a
#                            distribution one of the units, by default any, is built for
#   require_release DIST RELEASE [UNIT...]  ends the script unless releases has that line

units() {
  local file
  for file in packaging/*/unit.yaml; do
    basename "$(dirname "$file")"
  done
}

yaml_list() {
  sed -nE "s/^$2:[[:space:]]*\[([^]]*)\].*/\1/p" "$1" | tr ',' '\n' | tr -d ' "' | sed '/^$/d'
}

releases() {
  local unit dist release wanted='' from=("$@")
  [[ $# -gt 0 ]] || mapfile -t from < <(units)
  for unit in "${from[@]}"; do
    [[ -f packaging/$unit/unit.yaml ]] || {
      echo "no unit: packaging/$unit/unit.yaml" >&2
      return 1
    }
    wanted+=$(yaml_list "packaging/$unit/unit.yaml" distributions)$'\n'
  done
  while IFS= read -r dist; do
    while IFS= read -r release; do
      echo "$dist $release"
    done < <(yaml_list packaging/distributions.yaml "$dist")
  done < <(sort -u <<<"$wanted" | sed '/^$/d')
}

require_release() {
  local dist=$1 release=$2 listed
  shift 2
  listed=$(releases "$@") || exit 1
  grep -qxF "$dist $release" <<<"$listed" || {
    echo "packaging/distributions.yaml lists no release $release of $dist that ${*:-a unit} is built for" >&2
    exit 1
  }
}
