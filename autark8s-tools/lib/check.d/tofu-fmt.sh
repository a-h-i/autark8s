# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every .tf file under tofu/ is formatted. Passes when there are none.
check_tofu_fmt() {
  [[ -d tofu ]] || return 0
  tofu fmt -check -recursive -list=true tofu/
}
