#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The runbook on moving off dns.tf, steps 1 to 4 of section 3: what v0.2.1's takeover does to the files. The rest of it needs the provider.
# shellcheck source=tests/update-journey/inputs.sh
. "$(cd "$(dirname "$0")/.." && pwd)/inputs.sh"

for dns in tofu/clusters/*/dns.tf; do
  [[ -e $dns ]] || continue
  root=${dns%/*}
  rm -f "$dns" "$root/dns.sops.yaml"
  # At the versions v0.1 ships: the takeover leaves a changed block.
  for provider in aws:6.74.0 azurerm:5.15.0; do
    name=${provider%:*}
    block="    $name = {"$'\n'"      source  = \"hashicorp/$name\""$'\n'"      version = \"${provider#*:}\""$'\n    }\n'
    versions=$(<"$root/versions.tf")
    [[ $versions == *"$block"* ]] || continue
    printf '%s\n' "${versions/"$block"/}" >"$root/versions.tf"
    lock=$(sed "/^provider \"registry\.opentofu\.org\/hashicorp\/$name\" {\$/,/^}\$/d" "$root/.terraform.lock.hcl" | cat -s)
    printf '%s\n' "$lock" >"$root/.terraform.lock.hcl"
  done
done
