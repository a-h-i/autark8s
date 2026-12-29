# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

check_certificate_issuers() {
  local f c bad=0
  for f in kubernetes/settings/*-vars.yaml; do
    [[ -f $f ]] || continue
    if yq -e '.data | has("CLUSTER_ISSUER")' "$f" >/dev/null; then
      echo "$f: remove CLUSTER_ISSUER and choose the issuer under certificates in topology/clusters/<cluster>.yaml"
      bad=1
    fi
  done
  for c in $(flux_clusters); do
    check_cluster_issuers "$c" || bad=1
  done
  return "$bad"
}

check_cluster_issuers() {
  local c=$1 topo=topology/clusters/$1.yaml tree layer dir built generated="" names="" default="" refs="" bad=0
  local issuer id requested uses_default advice available
  local issuers='select(.apiVersion == "cert-manager.io/v1" and .kind == "ClusterIssuer") | .metadata.name'
  tree=$(cluster_tree "$c") || return 0
  if [[ -f $topo ]]; then
    names=$(yq -N '.certificates.issuers[]' "$topo") || return 1
    default=$(yq '.certificates.default_issuer // ""' "$topo") || return 1
    generated=kubernetes/$c/configs/generated/clusterissuers.yaml
    if [[ -f $generated ]]; then
      generated=$(yq -N "$issuers" "$generated") || return 1
    else
      generated=
    fi
  fi
  for layer in "" /controllers /configs /apps; do
    dir=$tree/kubernetes/$c$layer
    [[ -f $dir/kustomization.yaml ]] || continue
    built=$(kustomize build "$dir" 2>/dev/null) || continue
    # Keep the origin of a blank name through Flux substitution.
    built=$(yq 'select(.kind == "ClusterIssuer" or .kind == "Certificate") |
      .usesDefault = (.spec.issuerRef.name == "${CLUSTER_ISSUER}")' <<<"$built") || return 1
    [[ -n $built ]] || continue
    if [[ -n $layer ]]; then
      built=$(cluster_substitute "$c" <<<"$built") || return 1
    fi
    while IFS= read -r issuer; do
      [[ -n $issuer ]] || continue
      if [[ $layer == /configs ]] && grep -Fxq -- "$issuer" <<<"${generated:-}"; then
        continue
      fi
      names+=$'\n'$issuer
    done < <(yq -N "$issuers" <<<"$built")
    refs+=$(yq -N 'select(.apiVersion == "cert-manager.io/v1" and .kind == "Certificate" and
      .spec.issuerRef.kind == "ClusterIssuer" and
      (.spec.issuerRef.group == "cert-manager.io" or (.spec.issuerRef.group // "") == "")) |
      [.metadata.name, .usesDefault, (.spec.issuerRef.name // "")] | @tsv' <<<"$built")$'\n'
  done
  names=$(sed '/^$/d' <<<"$names" | sort -u)
  available=${names//$'\n'/, }
  if [[ -n $default ]] && ! grep -Fxq -- "$default" <<<"$names"; then
    echo "$topo: certificates.default_issuer names $default but $c runs ${available:-no ClusterIssuers}"
    bad=1
  fi
  advice="set certificates.default_issuer"
  [[ -n $names ]] || advice="add an entry to certificates.issuers"
  while IFS=$'\t' read -r id uses_default requested; do
    [[ -n $id ]] || continue
    if [[ $uses_default == true && (-z $requested || $requested == '${CLUSTER_ISSUER}') ]]; then
      echo "kubernetes/$c: Certificate/$id needs CLUSTER_ISSUER: $advice in $topo"
      bad=1
    elif [[ -z $requested ]] || ! grep -Fxq -- "$requested" <<<"$names"; then
      echo "kubernetes/$c: Certificate/$id requests ClusterIssuer/${requested:-<empty>} but $c runs ${available:-no ClusterIssuers}"
      bad=1
    fi
  done <<<"$refs"
  return "$bad"
}
