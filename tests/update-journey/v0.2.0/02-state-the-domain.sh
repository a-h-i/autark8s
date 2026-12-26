#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The note on DNS_DOMAIN and ACME_EMAIL: state both in autark8s.yaml, and sync every cluster's files.
# shellcheck source=tests/update-journey/inputs.sh
. "$(cd "$(dirname "$0")/.." && pwd)/inputs.sh"

vars=kubernetes/settings/dns-vars.yaml
[[ -e $vars ]] || exit 0
domain=$(yq '.data.DNS_DOMAIN' "$vars") email=$(yq '.data.ACME_EMAIL' "$vars") yq -i '
  .dns.infra.zone = strenv(domain) | .dns.acme_email = strenv(email)' autark8s.yaml
yq -i 'del(.data.DNS_DOMAIN, .data.ACME_EMAIL)' "$vars"
sync_files
