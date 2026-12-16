# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The packages' public key is the same file for the deb repository and for the hosts' RPMs.
check_package_key() {
  local deb=packaging/autark8s.asc rpm=ansible/ansible_collections/autark8s/host/roles/autark8s_repo/files/RPM-GPG-KEY-autark8s
  [[ -e $REPO_ROOT/$deb || -e $REPO_ROOT/$rpm ]] || return 0
  cmp -s "$REPO_ROOT/$deb" "$REPO_ROOT/$rpm" || {
    echo "$deb and $rpm differ: both are the packages' public key, and must be the same file"
    return 1
  }
}
