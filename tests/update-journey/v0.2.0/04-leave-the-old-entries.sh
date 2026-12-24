#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The same runbook, step 5 of section 3: take out v0.1's external-dns and issuer, and give each cluster its writer.
# shellcheck source=tests/update-journey/inputs.sh
. "$(cd "$(dirname "$0")/.." && pwd)/inputs.sh"

settings=kubernetes/settings
[[ -e $settings/dns-vars.yaml ]] || exit 0
for cluster in "${dns_clusters[@]}"; do
  yq -i 'del(.resources[] | select(test("controllers/external-dns$|external-dns-(aws|azure)\.sops")))
    | del(.components[] | select(test("external-dns/provider"))) | del(.components | select(length == 0))' "kubernetes/$cluster/controllers/kustomization.yaml"
  yq -i 'del(.resources[] | select(test("letsencrypt-dns01$|cert-manager-(route53|azure-dns)\.sops")))
    | del(.components[] | select(test("letsencrypt-dns01/provider"))) | del(.components | select(length == 0))' "kubernetes/$cluster/configs/kustomization.yaml"
  rm -f kubernetes/"$cluster"/controllers/external-dns-*.sops.yaml kubernetes/"$cluster"/configs/cert-manager-*.sops.yaml
  give_writer "$cluster"
done
rm "$settings/dns-vars.yaml" "$settings/azure-dns-vars.yaml"
yq -i 'del(.resources[] | select(test("^(azure-)?dns-vars")))' "$settings/kustomization.yaml"
sync_files
