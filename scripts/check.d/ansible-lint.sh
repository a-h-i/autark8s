# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# ansible-lint passes on ansible/, with its settings from ansible/.ansible-lint.
# --offline stops it installing ansible/requirements.yml; `mise run
# ansible-deps` installs those collections.
check_ansible_lint() {
  local files
  files=$(check_files)
  grep -qE '^ansible/.*\.ya?ml$' <<<"$files" || return 0
  (cd "$REPO_ROOT/ansible" && ansible-lint --offline --nocolor -q . 2>&1)
}
