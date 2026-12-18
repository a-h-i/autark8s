# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# A cluster whose controllers list the platform's external-dns lists exactly one of its provider
# Components (../../autark8s/controllers/external-dns/provider/<name>); one whose configs list the
# platform's letsencrypt-dns01 lists at least one of that folder's provider Components. Without one the base
# still builds, but external-dns has no provider and the issuer no solver.
check_dns_provider() {
  local cluster f bad=0 n
  for cluster in $(flux_clusters); do
    f=kubernetes/$cluster/controllers/kustomization.yaml
    if [[ -f $f ]] && yq -e '(.resources // [])[] | select(. == "../../autark8s/controllers/external-dns")' "$f" >/dev/null 2>&1; then
      n=$(yq '[(.components // [])[] | select(test("^../../autark8s/controllers/external-dns/provider/[^/]+/?$"))] | length' "$f")
      ((n == 1)) || {
        echo "$cluster: the controllers list external-dns and $n of its provider Components, not exactly one"
        bad=1
      }
    fi
    f=kubernetes/$cluster/configs/kustomization.yaml
    if [[ -f $f ]] && yq -e '(.resources // [])[] | select(. == "../../autark8s/configs/letsencrypt-dns01")' "$f" >/dev/null 2>&1; then
      n=$(yq '[(.components // [])[] | select(test("^../../autark8s/configs/letsencrypt-dns01/provider/[^/]+/?$"))] | length' "$f")
      ((n >= 1)) || {
        echo "$cluster: the configs list letsencrypt-dns01 and none of its provider Components"
        bad=1
      }
    fi
  done
  return "$bad"
}
