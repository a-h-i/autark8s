# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# hadolint passes on every Dockerfile under images/, with its settings from .hadolint.yaml.
check_hadolint() {
  local files
  files=$(check_files)
  files=$(grep -E '^images/[^/]+/Dockerfile$' <<<"$files") || return 0
  (cd "$REPO_ROOT" && xargs hadolint --config .hadolint.yaml --no-color <<<"$files" 2>&1)
}
