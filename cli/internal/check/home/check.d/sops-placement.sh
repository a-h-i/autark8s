# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Under kubernetes/, an encrypted file sits only in a cluster's controllers, configs, apps or etcd-backup: not in
# the settings, not directly in a cluster's folder, and not in the platform's own folders
# (design/secrets.md §2). A file counts as encrypted when it has top-level SOPS
# metadata: a `sops:` key in YAML, or `sops_` keys in dotenv files.
check_sops_placement() {
  local f bad=0
  while IFS= read -r f; do
    if grep -qE '^sops(:|_)' "$f" 2>/dev/null; then
      echo "$f: an encrypted file under kubernetes/ belongs in a cluster's controllers, configs, apps or etcd-backup"
      bad=1
    fi
  done < <(check_files | grep -E '^kubernetes/' \
    | grep -E -v '^kubernetes/[^/]+/(controllers|configs|apps|etcd-backup)/.|^$' \
    | cat - <(check_files | grep -E '^kubernetes/(cluster|controllers|configs|apps|settings)/') | sort -u)
  return "$bad"
}
