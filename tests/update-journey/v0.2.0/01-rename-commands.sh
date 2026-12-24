#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The notes on the commands' new names: rename them in the adopter's own scripts.
# shellcheck source=tests/update-journey/inputs.sh
. "$(cd "$(dirname "$0")/.." && pwd)/inputs.sh"

[[ -e scripts/look.sh ]] || exit 0
sed -e 's/autark8s-check --only cluster-vars --only storage-classes/autark8s check --only cluster-files/' \
  -e 's/autark8s-tofu "$1" plan/autark8s cluster tofu "$1" -- plan/' scripts/look.sh >scripts/look.sh.new
cat scripts/look.sh.new >scripts/look.sh
rm scripts/look.sh.new
