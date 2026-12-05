# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# No secret in the tree, by gitleaks' default rules (the project's .gitleaks.toml, else the tree's).
check_gitleaks() {
  local report rc config=$CHECK_HOME/share/.gitleaks.toml
  [[ ! -f $REPO_ROOT/.gitleaks.toml ]] || config=$REPO_ROOT/.gitleaks.toml
  report=$(mktemp) || return 1
  gitleaks dir . --config "$config" --no-banner --redact \
    --log-level error --report-format json --report-path "$report"
  rc=$?
  if ((rc != 0)) && [[ -s $report ]]; then
    yq -p json -o tsv '.[] | [.File, .StartLine, .RuleID]' "$report" 2>/dev/null
  fi
  rm -f -- "$report"
  return "$rc"
}
