# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The repository's mise.toml has no top-level env, which no cache notices; a task's own env is fine.
check_mise_env() {
  [[ -f $REPO_ROOT/mise.toml ]] || return 0
  python3 - "$REPO_ROOT/mise.toml" <<'PY'
import sys, tomllib

try:
    with open(sys.argv[1], "rb") as f:
        config = tomllib.load(f)
except (OSError, tomllib.TOMLDecodeError) as err:
    sys.exit(f"mise.toml: {err}")
if "env" in config:
    sys.exit("mise.toml: a top-level env is not allowed: no cache notices it, so stored results would be replayed "
             "as if nothing had changed. Set it in the task or script that uses it.")
PY
}
