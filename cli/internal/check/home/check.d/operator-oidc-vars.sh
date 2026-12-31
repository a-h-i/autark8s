# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Operators sign in to kubectl, Grafana and Radar through one provider, so
# kubernetes/settings/operator-oidc-vars.yaml agrees with talos/oidc.yaml: the same claims and
# prefix, and, once talos/oidc.yaml names an issuer, the same issuer. OIDC_HOST and OIDC_HOST_PORT
# (443 when absent) are the host and port of OIDC_ISSUER_URL, which the apps' network policies allow.
check_operator_oidc_vars() {
  local v=kubernetes/settings/operator-oidc-vars.yaml t=talos/oidc.yaml bad=0 issuer host port=443 set_port files
  files=$(check_files)
  grep -qxE "$v|$t" <<<"$files" || return 0
  [[ -f $v && -f $t ]] || return 0
  [[ $(yq '.data.OIDC_USERNAME_CLAIM' "$v") == "$(yq '.username_claim' "$t")" ]] || {
    echo "$v: OIDC_USERNAME_CLAIM differs from username_claim in $t"
    bad=1
  }
  [[ $(yq '.data.OIDC_GROUPS_CLAIM' "$v") == "$(yq '.groups_claim' "$t")" ]] || {
    echo "$v: OIDC_GROUPS_CLAIM differs from groups_claim in $t"
    bad=1
  }
  [[ $(yq '.data.OIDC_PREFIX' "$v") == "$(yq '.prefix' "$t")" ]] || {
    echo "$v: OIDC_PREFIX differs from prefix in $t"
    bad=1
  }
  issuer=$(yq '.data.OIDC_ISSUER_URL' "$v")
  host=${issuer#https://}
  host=${host%%/*}
  if [[ $host == *:* ]]; then
    port=${host##*:}
    host=${host%:*}
  fi
  [[ $(yq '.data.OIDC_HOST' "$v") == "$host" ]] || {
    echo "$v: OIDC_HOST isn't the host of OIDC_ISSUER_URL ($host)"
    bad=1
  }
  set_port=$(yq '.data.OIDC_HOST_PORT // ""' "$v")
  [[ ${set_port:-443} == "$port" ]] || {
    echo "$v: OIDC_HOST_PORT isn't the port of OIDC_ISSUER_URL ($port)"
    bad=1
  }
  if [[ -n $(yq '.issuer_url' "$t") && $(yq '.issuer_url' "$t") != "$issuer" ]]; then
    echo "$v: OIDC_ISSUER_URL differs from issuer_url in $t"
    bad=1
  fi
  return "$bad"
}
