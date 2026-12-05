# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# No encrypted file under kubernetes/**/base/** or kubernetes/clusters/**
# (design/secrets.md §2). A file counts as encrypted when it has top-level SOPS
# metadata: a `sops:` key in YAML, or `sops_` keys in dotenv files.
check_sops_placement() {
  local f bad=0
  while IFS= read -r f; do
    if grep -qE '^sops(:|_)' "$f" 2>/dev/null; then
      echo "$f: encrypted files may not sit under a base or kubernetes/clusters"
      bad=1
    fi
  done < <(check_files | grep -E '^kubernetes/((.+/)?base/|clusters/)')
  return "$bad"
}
