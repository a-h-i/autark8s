# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# talos/oidc.yaml matches its JSON Schema, share/schemas/oidc.schema.json:
# types, allowed values, and no unknown keys, so a typo fails.
check_oidc_schema() {
  local f=talos/oidc.yaml out
  check_files | grep -x "$f" >/dev/null || return 0
  if ! out=$(jv "$CHECK_HOME/share/schemas/oidc.schema.json" "$f" 2>&1); then
    echo "$f:"
    { grep -E '^ *- at ' <<<"$out" || echo "$out"; } | sed 's/^/  /'
    return 1
  fi
}
