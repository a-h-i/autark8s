# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every file under dashboards/ is a JSON dashboard with a uid and a title, in
# Grafana's classic form (uid, title) or as a resource (metadata.name,
# spec.title), and no two dashboards share a uid.
check_dashboards() {
  local files f uid bad=0
  files=$(check_files | grep '^dashboards/' | sort) || true
  [[ -n $files ]] || return 0
  declare -A seen=()
  while IFS= read -r f; do
    if [[ $f != *.json ]]; then
      echo "$f: only dashboards, as .json files, go under dashboards/"
      bad=1
      continue
    fi
    if ! uid=$(yq -p json -o yaml -e '[.uid // .metadata.name, .title // .spec.title] |
        select((.[0] | type) == "!!str" and .[0] != "" and (.[1] | type) == "!!str" and .[1] != "") | .[0]' \
        "$REPO_ROOT/$f" 2>/dev/null); then
      echo "$f: not a JSON dashboard with a uid and a title"
      bad=1
      continue
    fi
    if [[ -n ${seen[$uid]:-} ]]; then
      echo "$f: uid $uid is also the uid of ${seen[$uid]}"
      bad=1
    fi
    seen[$uid]=$f
  done <<<"$files"
  return "$bad"
}
