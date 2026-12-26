#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The note on DNS_DOMAIN and ACME_EMAIL: state both in autark8s.yaml, and sync every cluster's files.
# shellcheck source=tests/update-journey/inputs.sh
. "$(cd "$(dirname "$0")/.." && pwd)/inputs.sh"

vars=kubernetes/settings/dns-vars.yaml
[[ -e $vars ]] || exit 0
domain=$(yq '.data.DNS_DOMAIN // ""' "$vars")
email=$(yq '.data.ACME_EMAIL // ""' "$vars")
[[ -n $domain || -n $email ]] || exit 0
if [[ -n $domain ]]; then
  domain=$domain yq -i '.dns.infra.zone = strenv(domain)' autark8s.yaml
fi
if [[ -n $email ]]; then
  email=$email yq -i '.certificates.issuers.letsencrypt-dns01.acme = {
    "server": "https://acme-v02.api.letsencrypt.org/directory",
    "email": strenv(email),
    "challenge": "dns01"
  }' autark8s.yaml
fi
yq -i 'del(.data.DNS_DOMAIN, .data.ACME_EMAIL)' "$vars"
sync_files
