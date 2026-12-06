# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# A cluster whose controllers layer lists the external-dns base lists exactly one of its
# provider Components (../base/external-dns/provider/<name>); one whose configs layer lists the
# letsencrypt-dns01 base lists at least one of that base's provider Components.
check_dns_provider() {
  local d cluster bad=0 n
  for d in kubernetes/infrastructure/controllers/*; do
    cluster=${d##*/}
    [[ $cluster != base && -f $d/kustomization.yaml ]] || continue
    yq -e '(.resources // [])[] | select(. == "../base/external-dns")' "$d/kustomization.yaml" >/dev/null 2>&1 || continue
    n=$(yq '[(.components // [])[] | select(test("^../base/external-dns/provider/[^/]+/?$"))] | length' "$d/kustomization.yaml")
    ((n == 1)) || {
      echo "$cluster: the controllers layer lists the external-dns base and $n of its provider Components, not exactly one"
      bad=1
    }
  done
  for d in kubernetes/infrastructure/configs/*; do
    cluster=${d##*/}
    [[ $cluster != base && -f $d/kustomization.yaml ]] || continue
    yq -e '(.resources // [])[] | select(. == "../base/letsencrypt-dns01")' "$d/kustomization.yaml" >/dev/null 2>&1 || continue
    n=$(yq '[(.components // [])[] | select(test("^../base/letsencrypt-dns01/provider/[^/]+/?$"))] | length' "$d/kustomization.yaml")
    ((n >= 1)) || {
      echo "$cluster: the configs layer lists the letsencrypt-dns01 base and none of its provider Components"
      bad=1
    }
  done
  return "$bad"
}
