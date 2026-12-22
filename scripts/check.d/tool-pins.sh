# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The tools `autark8s init` and `autark8s update` pin in a project, in the starter's mise.toml.tmpl, are pinned alike in
# this repository's mise.toml and in the Forgejo fixture's, which build and test the platform with them; so is mise's
# own minimum version. The CLI's own pin is a project's alone. Passes when the tree has no starter.
check_tool_pins() {
  local starter=cli/internal/project/starter/mise.toml.tmpl file want got tool version bad=0
  [[ -f $REPO_ROOT/$starter ]] || return 0
  want=$(tool_pins "$starter") || return 1
  for file in mise.toml fixture-projects/forgejo/mise.toml; do
    got=$(tool_pins "$file") || return 1
    while IFS=$'\t' read -r tool version; do
      grep -qxF -- "$tool"$'\t'"$version" <<<"$got" || {
        echo "$file: $tool is not $version, as $starter pins it"
        bad=1
      }
    done <<<"$want"
  done
  return "$bad"
}

# tool_pins <file>: a line for mise's minimum version and for each tool of a mise.toml, with its definition as JSON.
tool_pins() {
  python3 - "$REPO_ROOT/$1" "$1" <<'PY'
import json, sys, tomllib

path, name = sys.argv[1], sys.argv[2]
try:
    with open(path, "rb") as f:
        config = tomllib.load(f)
except (OSError, tomllib.TOMLDecodeError) as err:
    sys.exit(f"{name}: {err}")
pins = {"min_version": config.get("min_version"), **config.get("tools", {})}
pins.pop("autark8s", None)
for tool, pin in pins.items():
    print(tool, json.dumps(pin, sort_keys=True), sep="\t")
PY
}
