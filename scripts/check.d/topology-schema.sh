# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every topology file matches its JSON Schema in topology/schemas/: hosts/*.yaml
# host.schema.json, clusters/*.yaml cluster.schema.json, vswitches/*.yaml
# vswitch.schema.json. The root autark8s.yaml, when it exists, matches
# project.schema.json. A schema covers one file's shape: required fields,
# types, allowed values, and no unknown keys, so a typo fails. jv checks formats such as ipv4 only with -f. A file's `name`
# must also match its file name.
check_topology_schema() {
  local f schema out name bad=0
  while IFS= read -r f; do
    case $f in
      topology/hosts/*) schema=host ;;
      topology/vswitches/*) schema=vswitch ;;
      autark8s.yaml) schema=project ;;
      *) schema=cluster ;;
    esac
    if ! out=$(jv -f "$CHECK_HOME/topology/schemas/$schema.schema.json" "$f" 2>&1); then
      echo "$f:"
      { grep -E '^ *- at ' <<<"$out" || echo "$out"; } | sed 's/^/  /'
      bad=1
      continue
    fi
    [[ $schema != project ]] || continue
    name=$(yq '.name' "$f")
    if [[ $name != "$(basename "$f" .yaml)" ]]; then
      echo "$f: name is $name, but the file is ${f##*/}"
      bad=1
    fi
  done < <(check_files | grep -E '^(topology/(hosts|clusters|vswitches)/[^/]+|autark8s)\.yaml$')
  return "$bad"
}
