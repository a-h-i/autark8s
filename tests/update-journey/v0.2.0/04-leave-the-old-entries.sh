#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The same runbook, step 5 of section 3: take out v0.1's external-dns and issuer, and give each cluster its writer.
# shellcheck source=tests/update-journey/inputs.sh
. "$(cd "$(dirname "$0")/.." && pwd)/inputs.sh"

settings=kubernetes/settings
[[ -e $settings/dns-vars.yaml ]] || exit 0

# leave FOLDER ENTRY COMPONENT: takes the entries and the components that match out of the kustomization, with the credentials files they name.
leave() {
  local folder=$1 file
  while IFS= read -r file; do rm "$folder/$file"; done < <(entry=$2 yq '.resources[] | select(test(strenv(entry))) | select(test("\.sops\.yaml$"))' "$folder/kustomization.yaml")
  entry=$2 component=$3 yq -i 'del(.resources[] | select(test(strenv(entry)))) | del(.components[] | select(test(strenv(component))))
    | del(.components | select(length == 0))' "$folder/kustomization.yaml"
}

for cluster in "${dns_clusters[@]}"; do
  leave "kubernetes/$cluster/controllers" 'controllers/external-dns$|external-dns-(aws|azure)\.sops' external-dns/provider
  leave "kubernetes/$cluster/configs" 'letsencrypt-dns01$|cert-manager-(route53|azure-dns)\.sops' letsencrypt-dns01/provider
  give_writer "$cluster"
done
rm "$settings/dns-vars.yaml" "$settings/azure-dns-vars.yaml"
yq -i 'del(.resources[] | select(test("^(azure-)?dns-vars")))' "$settings/kustomization.yaml"
sync_files
