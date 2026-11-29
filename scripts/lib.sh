# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Shared helpers for the scripts in scripts/. Source this file; don't run it.
# It sets no shell options: each script sets its own.

# The scripts need bash 5 or later. macOS's /bin/bash is 3.2; Homebrew's is
# current, and `brew shellenv` puts it first on PATH. This test parses in
# bash 3.2, so it refuses there with a message rather than a syntax error.
if [ -z "${BASH_VERSINFO-}" ] || [ "${BASH_VERSINFO[0]}" -lt 5 ]; then
  printf 'the scripts need bash 5 or later, and this is bash %s: install bash 5: brew install bash, and put it first on PATH\n' "${BASH_VERSION-?}" >&2
  exit 1
fi

# die <msg>: print the message to stderr and exit 1.
die() {
  printf '%s\n' "$*" >&2
  exit 1
}

# repo_root: print the absolute path of the repo (the directory above scripts/).
repo_root() {
  (cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
}

# Put this repo's pinned tools (mise.toml) first on PATH. mise shims pick a
# version from the current directory, and scripts may run from elsewhere, such
# as a test fixture. Where mise or mise.toml is absent (a fixture copy of
# scripts/), tools come from PATH as they are: there, `mise env` would remove
# the tool directories that a parent `mise exec` or bats put on PATH.
if command -v mise >/dev/null 2>&1 && [[ -f $(repo_root)/mise.toml ]]; then
  eval "$(mise -C "$(repo_root)" env -s bash 2>/dev/null)" || true
fi
