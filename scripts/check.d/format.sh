# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every file git would commit is as `mise run format` leaves it. The pre-commit hook formats only where it is
# installed; this check holds every commit to it in CI and in the pre-push hook, whoever made the commit.
#
# With AUTARK8S_FORMAT_TASKS set (space-separated `format-*` task names), only those formatters run; otherwise
# every `format-*` task runs.
#
# The formatters run on a copy of the files, in a checkout of its own so that their `!@gitignore` holds, and
# nothing in the tree changes. The copy borrows the Ansible collections, which ansible-lint reads: the tree's
# own, else the first folder named collections in ANSIBLE_COLLECTIONS_PATH. --skip-deps keeps the formatters from installing them.
check_format() {
  local tmp status
  tmp=$(mktemp -d) || return 1
  format_compare "$tmp"
  status=$?
  rm -rf -- "$tmp"
  return "$status"
}

# format_compare <tmp>: copies the tree into <tmp>/tree, formats the copy and names each file that changed.
format_compare() {
  local tmp=$1 copy=$1/tree file collections='' dir dirs=() bad=() run=('format-*') need_ansible=1
  if [[ -n ${AUTARK8S_FORMAT_TASKS:-} ]]; then
    local tasks=() task
    read -r -a tasks <<<"$AUTARK8S_FORMAT_TASKS"
    run=()
    need_ansible=0
    for task in "${tasks[@]}"; do
      ((${#run[@]} == 0)) || run+=(:::)
      run+=("$task")
      [[ $task != format-ansible ]] || need_ansible=1
    done
  fi
  mkdir -- "$copy" || return 1
  check_files >"$tmp/files"
  if ! (cd "$REPO_ROOT" && tar -cf - -T "$tmp/files") | tar -xf - -C "$copy"; then
    echo "can't copy the tree"
    return 1
  fi
  if ! git -C "$copy" init -q; then
    echo "can't make the copy a checkout"
    return 1
  fi
  if ((need_ansible)); then
    if [[ -d $REPO_ROOT/ansible/collections/ansible_collections ]]; then
      collections=$REPO_ROOT/ansible/collections
    else
      IFS=: read -r -a dirs <<<"${ANSIBLE_COLLECTIONS_PATH:-}"
      for dir in "${dirs[@]}"; do
        [[ ${dir##*/} == collections && -d $dir ]] && collections=$dir && break
      done
    fi
    if [[ -z $collections && -z ${ANSIBLE_COLLECTIONS_PATH:-} && -e $REPO_ROOT/ansible/requirements.yml ]]; then
      echo "the Ansible collections are not installed: run \`mise run setup\`"
      return 1
    fi
    [[ -z $collections || ! -d $copy/ansible || -e $copy/ansible/collections ]] \
      || ln -s -- "$collections" "$copy/ansible/collections"
  fi
  if ! MISE_TRUSTED_CONFIG_PATHS=$copy mise -C "$copy" run --force --skip-deps "${run[@]}" </dev/null >"$tmp/format.log" 2>&1; then
    echo "the formatters failed:"
    sed 's/^/  /' "$tmp/format.log"
    return 1
  fi
  while IFS= read -r file; do
    cmp -s -- "$REPO_ROOT/$file" "$copy/$file" || bad+=("$file")
  done <"$tmp/files"
  ((${#bad[@]} == 0)) && return 0
  echo "not as \`mise run format\` leaves them; run it and commit the result:"
  printf '  %s\n' "${bad[@]}"
  return 1
}
