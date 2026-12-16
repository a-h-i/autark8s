# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# docs/releases/unreleased/ holds only note files, `*.yaml`. Each note file there and in docs/releases/vX.Y.Z/ has
# only the keys component, kind, body, time and custom (Title, Action); a component and a kind that .changie.yaml
# lists, the kind general only under Notes; a custom.Title of one line; an Action exactly when the component is
# Breaking; and a body whose first line opens no table, code fence, heading, list or quote.
# Passes when the tree has no .changie.yaml.
check_release_notes() {
  local config=$REPO_ROOT/.changie.yaml file path component kind title_lines action first extra bad=0
  [[ -f $config ]] || return 0
  local components kinds
  components=$(yq '.components[]' "$config")
  kinds=$(yq '.kinds[].key' "$config")
  while IFS= read -r file; do
    echo "$file: only note files, *.yaml, belong in docs/releases/unreleased/"
    bad=1
  done < <(check_files | grep -E '^docs/releases/unreleased/' | grep -vE '^docs/releases/unreleased/[^/]+\.yaml$' || true)
  while IFS= read -r file; do
    path=$REPO_ROOT/$file
    component=$(yq '.component // ""' "$path")
    kind=$(yq '.kind // ""' "$path")
    title_lines=$(yq '(.custom.Title // "") | contains("\n")' "$path")
    action=$(yq '.custom.Action // ""' "$path")
    first=$(yq '.body // ""' "$path" | sed -n '/[^[:space:]]/{p;q;}')
    extra=$(yq '(keys | .[] | select(. != "component" and . != "kind" and . != "body" and . != "time" and . != "custom")), ((.custom // {}) | keys | .[] | select(. != "Title" and . != "Action") | "custom." + .)' "$path")
    if ! grep -qxF -- "$component" <<<"$components"; then
      echo "$file: component \"$component\" is not one of: $(paste -sd' ' - <<<"$components")"
      bad=1
    fi
    if ! grep -qxF -- "$kind" <<<"$kinds"; then
      echo "$file: kind \"$kind\" is not one of: $(paste -sd' ' - <<<"$kinds")"
      bad=1
    elif [[ $kind == general && $component != Notes ]]; then
      echo "$file: the kind general is only for a Notes note"
      bad=1
    fi
    if [[ -z $(yq '(.custom.Title // "") | select(test("[^\\s]"))' "$path") ]]; then
      echo "$file: custom.Title is missing"
      bad=1
    elif [[ $title_lines == true ]]; then
      echo "$file: custom.Title is more than one line"
      bad=1
    fi
    if [[ $component == Breaking && -z ${action//[[:space:]]/} ]]; then
      echo "$file: a Breaking note needs custom.Action, what the adopter must do"
      bad=1
    elif [[ $component != Breaking && -n ${action//[[:space:]]/} ]]; then
      echo "$file: only a Breaking note has custom.Action"
      bad=1
    fi
    if [[ $first =~ ^[[:space:]]*(\||\`\`\`|~~~|\#|\>|[-*+][[:space:]]|[0-9]+[.\)][[:space:]]) ]]; then
      echo "$file: the body opens with a table, code fence, heading, list or quote; a sentence comes first"
      bad=1
    fi
    while IFS= read -r key; do
      [[ -z $key ]] || {
        echo "$file: the key $key is not allowed"
        bad=1
      }
    done <<<"$extra"
  done < <(check_files | grep -E '^docs/releases/(unreleased|v[0-9]+\.[0-9]+\.[0-9]+)/[^/]+\.yaml$' || true)
  return "$bad"
}
