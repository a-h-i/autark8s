# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# kubernetes/ holds no symbolic link: Flux's source-controller leaves every link out of the repository it fetches.
check_kubernetes_links() {
  local path bad=0
  while IFS= read -r -d '' path; do
    [[ -L $path ]] || continue
    printf '%s: a symbolic link, which Flux does not deploy: put the files there, or name their folder in a kustomization.yaml\n' "$path"
    bad=1
  done < <(git ls-files -z --deduplicate --cached --others --exclude-standard -- kubernetes 2>/dev/null || find kubernetes -type l -print0 2>/dev/null)
  return "$bad"
}
