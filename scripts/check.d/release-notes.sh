# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Each note file in docs/releases/unreleased/ and docs/releases/vX.Y.Z/ has a component and a kind that .changie.yaml lists, a one-line
# custom.Title, an Action when the component is Breaking, and a body that does not open with a table.
# Passes when the tree has no .changie.yaml or no note file.
check_release_notes() {
  local config=$REPO_ROOT/.changie.yaml file path component kind title action first bad=0
  [[ -f $config ]] || return 0
  local components kinds
  components=$(yq '.components[]' "$config")
  kinds=$(yq '.kinds[].key' "$config")
  while IFS= read -r file; do
    path=$REPO_ROOT/$file
    component=$(yq '.component // ""' "$path")
    kind=$(yq '.kind // ""' "$path")
    title=$(yq '.custom.Title // ""' "$path")
    action=$(yq '.custom.Action // ""' "$path")
    first=$(yq '.body // ""' "$path" | sed -n '/[^[:space:]]/{p;q}')
    if ! grep -qxF -- "$component" <<<"$components"; then
      echo "$file: component \"$component\" is not one of: $(paste -sd' ' - <<<"$components")"
      bad=1
    fi
    if ! grep -qxF -- "$kind" <<<"$kinds"; then
      echo "$file: kind \"$kind\" is not one of: $(paste -sd' ' - <<<"$kinds")"
      bad=1
    fi
    if [[ -z ${title//[[:space:]]/} ]]; then
      echo "$file: custom.Title is missing"
      bad=1
    elif [[ $title == *$'\n'* ]]; then
      echo "$file: custom.Title is more than one line"
      bad=1
    fi
    if [[ $component == Breaking && -z ${action//[[:space:]]/} ]]; then
      echo "$file: a Breaking note needs custom.Action, what the adopter must do"
      bad=1
    fi
    if [[ $first =~ ^[[:space:]]*\| ]]; then
      echo "$file: the body opens with a table; a sentence comes first"
      bad=1
    fi
  done < <(check_files | grep -E '^docs/releases/(unreleased|v[0-9]+\.[0-9]+\.[0-9]+)/[^/]+\.yaml$' || true)
  return "$bad"
}
