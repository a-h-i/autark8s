# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by mise-tasks/ansible-sanity-deps and mise-tasks/check/ansible-sanity, which must agree on what runs.

# The workstation's Python, pinned in mise.toml: the plugins run on it, and the modules only hold documentation.
sanity_python=3.13
# Left out: shellcheck is lint:shell's; pep8 and pylint add style beyond ruff's, mostly pylint's ban on `_` as a name.
# shellcheck disable=SC2034
sanity_options=(--python "$sanity_python" --color no --skip-test shellcheck --skip-test pep8 --skip-test pylint)
