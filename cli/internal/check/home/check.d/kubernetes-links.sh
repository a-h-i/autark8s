# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# kubernetes/ holds no symbolic link but one git ignores: Flux's source-controller leaves every link out of the repository it fetches.
check_kubernetes_links() {
  local path listed='' bad=0
  [[ -e kubernetes || -L kubernetes ]] || return 0
  # The empty entry at the end says find listed everything.
  while IFS= read -r -d '' path; do
    [[ -n $path ]] || {
      listed=1; continue
    }
    ! git check-ignore -q -- "$path" 2>/dev/null || continue
    printf '%s: a symbolic link, which Flux leaves out: replace it with the files it stands for\n' "$path"
    bad=1
  done < <(find kubernetes -type l -print0 && printf '\0')
  [[ -n $listed ]] || {
    echo "kubernetes/: its files can't all be listed"
    bad=1
  }
  return "$bad"
}
