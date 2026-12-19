# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# No secret in the tree, by the tree's .gitleaks.toml, else gitleaks' default rules. It scans the whole working
# tree, git-ignored folders included, so rendered charts and scratch output belong outside it. The starter's
# .gitleaks.toml skips *.sops.yaml but not .sops.yaml, which is safe only while sops-encrypted holds those files.
check_gitleaks() {
  local report rc config=()
  [[ ! -f $REPO_ROOT/.gitleaks.toml ]] || config=(--config "$REPO_ROOT/.gitleaks.toml")
  report=$(mktemp) || return 1
  gitleaks dir . ${config[@]+"${config[@]}"} --no-banner --redact \
    --log-level error --report-format json --report-path "$report"
  rc=$?
  if ((rc != 0)) && [[ -s $report ]]; then
    yq -p json -o tsv '.[] | [.File, .StartLine, .RuleID]' "$report" 2>/dev/null
  fi
  rm -f -- "$report"
  return "$rc"
}
