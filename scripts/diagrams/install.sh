#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Usage: scripts/diagrams/install.sh
#
# Installs the npm packages package-lock.json pins into node_modules/ beside
# this script, with `npm ci`. Does nothing when they are already installed from
# the same package-lock.json.
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
# A copy of the lockfile the packages were installed from, written after a whole install.
installed=node_modules/.installed-lock.json
if [[ -f $installed ]] && cmp -s package-lock.json "$installed"; then
  exit 0
fi
npm ci --ignore-scripts --no-audit --no-fund
cp package-lock.json "$installed"
