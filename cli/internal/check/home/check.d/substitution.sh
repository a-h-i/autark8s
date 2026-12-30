# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# No object a cluster's folders build holds a ${...} that Flux's postBuild substitution would
# rewrite: each is a key that cluster's cluster-vars.yaml or a
# ConfigMap of kubernetes/settings/ or its generated/ sets, or NAME with a
# default (${NAME:-x}, ${NAME:=x}), unless the object carries
# kustomize.toolkit.fluxcd.io/substitute: disabled. Flux blanks the operator
# forms too (${X%/}, ${1}); it leaves the unbraced $labels and $value alone.
check_substitution() {
  local shared known c previous='' d dir built found bad=0
  shared=$(substitution_keys kubernetes/settings/{,generated/}*-vars.yaml) || return 1
  while IFS=$'\t' read -r c d dir; do
    if [[ $c != "$previous" ]]; then
      known=$(substitution_keys "kubernetes/$c/cluster-vars.yaml") || return 1
      known+=$'\n'"$shared"
      previous=$c
    fi
    built=$(cluster_build "$dir" 2>/dev/null) || continue # the kustomize check reports it
    # \047 is a single quote.
    found=$(
      set -o pipefail
      yq -N 'select(.metadata.annotations["kustomize.toolkit.fluxcd.io/substitute"] != "disabled")
      | .kind + " " + (.metadata.namespace // "") + "/" + .metadata.name + "\t" + (. | @json)' <<<"$built" \
        | FOLDER=$d awk -F '\t' '
        NR == FNR { known[$0]; next }
        {
          split("", seen)
          rest = $2
          while (match(rest, /[$][{][^}]*[}]/)) {
            ref = substr(rest, RSTART, RLENGTH)
            rest = substr(rest, RSTART + RLENGTH)
            name = substr(ref, 3, length(ref) - 3)
            if (ref in seen || name in known || name ~ /^[A-Za-z_][A-Za-z0-9_]*:?[-=]/) continue
            seen[ref]
            print ENVIRON["FOLDER"] ": " $1 ": " ref " isn\047t a cluster-vars key; Flux would rewrite it"
          }
        }' <(printf '%s\n' "$known") -
    ) || {
      echo "$d: its variables can't be read"
      bad=1
    }
    [[ -z $found ]] || {
      printf '%s\n' "$found"
      bad=1
    }
  done < <(cluster_builds)
  return "$bad"
}

substitution_keys() {
  local f keys
  for f in "$@"; do
    [[ -f $f ]] || continue
    keys=$(yq '(.data // {}) | keys | .[]' "$f") || {
      echo "$f: its variables can't be read" >&2
      return 1
    }
    printf '%s\n' "$keys"
  done
}
