# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The `data` requirement of topology/clusters/*.yaml, from each host file's
# `storage` block.
# - A host with an encrypted volume group has an encrypted system: the system
#   holds the others' keyfiles.
# - Every host a cluster with `requirements.data: customer` lists is fully
#   encrypted: a storage block, an encrypted system, and no volume group with
#   `encrypted: false`.
check_requirement_data() {
  local f host bad=0 open groups name encrypted some system c
  declare -A plain
  for f in topology/hosts/*.yaml; do
    [[ -e $f ]] || continue
    host=$(yq '.name' "$f")
    # What isn't encrypted on the host: "system", volume group names, or "no storage block".
    open=()
    some=false
    system=$(yq '.storage.system.encrypted' "$f")
    if [[ $system == null ]]; then
      open+=("no storage block")
    elif [[ $system != true ]]; then
      open+=("system")
    fi
    groups=$(yq '(.storage.volume_groups // {}) | to_entries | .[] | [.key, .value.encrypted] | join(" ")' "$f")
    while read -r name encrypted; do
      [[ -n $name ]] || continue
      if [[ $encrypted == true ]]; then some=true; else open+=("volume group $name"); fi
    done <<<"$groups"
    plain[$host]=$(
      IFS=,
      echo "${open[*]}"
    )
    if $some && [[ $system == false ]]; then
      echo "$f: the system isn't encrypted, but a volume group is; an encrypted volume group needs an encrypted system"
      bad=1
    fi
  done
  for f in topology/clusters/*.yaml; do
    [[ -e $f && $(yq '.requirements.data' "$f") == customer ]] || continue
    c=$(yq '.name' "$f")
    for host in $(yq '.hosts[]' "$f"); do
      [[ -n ${plain[$host]:-} ]] || continue
      echo "$f: $c requires data: customer, but its host $host isn't fully encrypted: ${plain[$host]//,/, }"
      bad=1
    done
  done
  return "$bad"
}
