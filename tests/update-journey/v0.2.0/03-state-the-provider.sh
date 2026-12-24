#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The runbook on moving off dns.tf, sections 1 and 2: state the provider, pin its driver, make its credentials.
# shellcheck source=tests/update-journey/inputs.sh
. "$(cd "$(dirname "$0")/.." && pwd)/inputs.sh"

compgen -G 'tofu/clusters/*/dns.tf' >/dev/null || exit 0
state_dns
