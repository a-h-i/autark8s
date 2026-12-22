# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# capture_inventory <CLI> <project> prints the public inventory of a fixture.
capture_inventory() (
  local work host hosts
  hosts=("$2"/topology/hosts/*.yaml)
  host=${hosts[0]##*/}
  work=$(mktemp -d) || exit 1
  trap 'rm -rf -- "$work"' EXIT
  cat >"$work/ansible-playbook" <<'PLAYBOOK' || exit 1
#!/bin/sh
set -eu
exec /bin/cat "$ANSIBLE_INVENTORY/hosts.yaml"
PLAYBOOK
  chmod 700 "$work/ansible-playbook" || exit 1
  env -i HOME="$work" TMPDIR="$work" PATH="$work" "$1" --project "$2" host configure "${host%.yaml}" </dev/null 2>"$work/error" || {
    cat "$work/error" >&2; exit 1
  }
)
