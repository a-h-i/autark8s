#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The same runbook, steps 1 to 4 of section 3: what v0.2.1's takeover does to the files. The rest of it needs the provider.
# shellcheck source=tests/update-journey/inputs.sh
. "$(cd "$(dirname "$0")/.." && pwd)/inputs.sh"

rm -f tofu/clusters/*/dns.tf tofu/clusters/*/dns.sops.yaml

# drop START END FILE: takes out the lines from each that matches START to the next that matches END.
drop() {
  sed -E "/$1/,/$2/d" "$3" >"$3.new"
  cat "$3.new" >"$3"
  rm "$3.new"
}

# The providers only dns.tf used.
for cluster in "${dns_clusters[@]}"; do
  drop '^    (aws|azurerm) = \{$' '^    \}$' "tofu/clusters/$cluster/versions.tf"
  drop '^provider "registry\.opentofu\.org\/hashicorp\/(aws|azurerm)" \{$' '^$' "tofu/clusters/$cluster/.terraform.lock.hcl"
done
