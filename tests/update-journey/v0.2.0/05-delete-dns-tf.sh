#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The same runbook, steps 1 to 4 of section 3: what v0.2.0's takeover does to the files. The rest of it needs the provider.
# shellcheck source=tests/update-journey/inputs.sh
. "$(cd "$(dirname "$0")/.." && pwd)/inputs.sh"

rm -f tofu/clusters/*/dns.tf tofu/clusters/*/dns.sops.yaml
