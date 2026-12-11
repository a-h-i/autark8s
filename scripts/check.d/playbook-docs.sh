# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# docs/reference/playbooks/ holds what scripts/playbook-docs generates from the host collection's playbooks and roles:
# each committed page equals the generator's output, and no page is missing or left over.
# Passes when the tree has no scripts/playbook-docs module.
check_playbook_docs() {
  local dir=$REPO_ROOT/scripts/playbook-docs tmp out name bad=0
  [[ -f $dir/go.mod ]] || return 0
  tmp=$(mktemp -d)
  # shellcheck disable=SC2064
  trap "rm -rf '$tmp'" RETURN
  if ! out=$(cd "$dir" && go run . --root "$REPO_ROOT" --out "$tmp" 2>&1); then
    echo "scripts/playbook-docs: the generator failed"
    sed 's/^/  /' <<<"$out"
    return 1
  fi
  while IFS= read -r name; do
    if ! cmp -s "$tmp/$name" "$REPO_ROOT/docs/reference/playbooks/$name"; then
      echo "docs/reference/playbooks/$name: not what scripts/playbook-docs generates; run 'mise run playbook-docs'"
      bad=1
    fi
  done < <({ ls -- "$tmp" && ls -- "$REPO_ROOT/docs/reference/playbooks" 2>/dev/null; } | grep '\.md$' | sort -u)
  return "$bad"
}
