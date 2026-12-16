#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by the scripts of this folder, which run from the repository's root. It ends the script when
# packaging/distributions.yaml or a unit.yaml is in a form yaml_list does not read, or a unit.yaml names no distribution.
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

# check_lists FILE: ends the script unless every line of FILE is blank, a comment or a list yaml_list reads.
check_lists() {
  local item='("[A-Za-z0-9._-]+"|[A-Za-z0-9._-]+)' bad
  bad=$(grep -nvE "^[[:space:]]*(#.*)?\$|^[a-z0-9-]+:[[:space:]]*\[ *($item( *, *$item)*)? *\][[:space:]]*(#.*)?\$" "$1") || [[ $? -eq 1 ]] || exit 1
  [[ -z $bad ]] || {
    echo "$1: every line must be \`key: [item, ...]\` or a comment, not:"$'\n'"$bad" >&2
    exit 1
  }
}

check_lists packaging/distributions.yaml
for file in packaging/*/unit.yaml; do
  check_lists "$file"
  [[ -n $(yaml_list "$file" distributions) ]] || {
    echo "$file: no distributions: [<distribution>, ...]" >&2
    exit 1
  }
done
unset file
