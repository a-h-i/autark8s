# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The platform's notes, under .changie.yaml, and each ADI part's, under docs/releases/adi/changie.yaml:
# docs/releases/unreleased/ and docs/releases/adi/<part>/unreleased/ hold only note files, `*.yaml`. Each note file
# there and in the vX.Y.Z/ folder beside it has only the keys component, kind, body, time and custom (Title, Action);
# a component its configuration lists; a kind it lists, the kind general only under Notes, or no kind when it lists
# none; a custom.Title of one line; an Action exactly when the component is Breaking; and a body whose first line
# opens no table, code fence, heading, list or quote; docs/releases/adi/ holds only its configuration and the folders
# of parts that have a module in adi/. A configuration the tree lacks checks nothing.
check_release_notes() {
  local adi='docs/releases/adi/(bridge|drivers/[a-z0-9]+)' file part bad=0
  check_notes_under .changie.yaml 'docs/releases' || bad=1
  check_notes_under docs/releases/adi/changie.yaml "$adi" || bad=1
  while IFS= read -r file; do
    echo "$file: docs/releases/adi/ holds only changie.yaml and the folders bridge/ and drivers/<driver>/"
    bad=1
  done < <(check_files | grep -E '^docs/releases/adi/' \
    | grep -vE "^docs/releases/adi/changie\.yaml\$|^$adi/(unreleased/|v[0-9]+\.[0-9]+\.[0-9]+(/|\.md\$))" || true)
  while IFS= read -r part; do
    [[ -f $REPO_ROOT/adi/$part/go.mod ]] || {
      echo "docs/releases/adi/$part/: there is no adi/$part/go.mod, so no tag releases these notes"
      bad=1
    }
  done < <(check_files | sed -n -E "s#^$adi/.*#\1#p" | sort -u)
  return "$bad"
}

# check_notes_under <configuration> <folder regex>: checks the notes of the folders the regex matches against it.
check_notes_under() {
  local config=$REPO_ROOT/$1 folder=$2 file path component kind title_lines action first extra bad=0
  [[ -f $config ]] || return 0
  local components kinds
  components=$(yq '.components[]' "$config")
  kinds=$(yq '(.kinds // [])[].key' "$config")
  while IFS= read -r file; do
    echo "$file: only note files, *.yaml, belong in ${file%/unreleased/*}/unreleased/"
    bad=1
  done < <(check_files | grep -E "^$folder/unreleased/" | grep -vE "^$folder/unreleased/[^/]+\.yaml\$" || true)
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
    if [[ -z $kinds ]]; then
      [[ -z $kind ]] || {
        echo "$file: kind \"$kind\": a note here has no kind"
        bad=1
      }
    elif ! grep -qxF -- "$kind" <<<"$kinds"; then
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
  done < <(check_files | grep -E "^$folder/(unreleased|v[0-9]+\.[0-9]+\.[0-9]+)/[^/]+\.yaml\$" || true)
  return "$bad"
}
