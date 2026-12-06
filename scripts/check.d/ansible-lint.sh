# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# ansible-lint passes on the host collection, with its settings from the collection's .ansible-lint.
# --offline stops it installing ansible/requirements.yml; `mise run
# ansible-deps` installs those collections.
check_ansible_lint() {
  local files
  files=$(check_files)
  grep -qE '^ansible/ansible_collections/.*\.ya?ml$' <<<"$files" || return 0
  (cd "$REPO_ROOT/ansible/ansible_collections/autark8s/host" \
    && ANSIBLE_COLLECTIONS_PATH=${ANSIBLE_COLLECTIONS_PATH:-$REPO_ROOT/ansible:$REPO_ROOT/ansible/collections} ansible-lint --offline --nocolor -q . 2>&1)
}
