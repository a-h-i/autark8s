#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

setup() {
  command -v mise >/dev/null || skip "mise is not installed"
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  cd -P "$BATS_TEST_TMPDIR" || return
  unset MISE_TASK_SKIP GIT_DIR GIT_INDEX_FILE GIT_WORK_TREE GIT_PREFIX
  export MISE_AUTO_INSTALL=false MISE_OFFLINE=true
  export MISE_TRUSTED_CONFIG_PATHS="$PWD" MISE_TASK_CACHE_DIR="$PWD/cache" MISE_NO_HOOKS=1
  cp "$repo/mise.toml" "$repo/mise.lock" .
  mkdir -p mise/bin mise-tasks scripts/diagrams ansible/ansible_collections/autark8s/host
  cp "$repo/mise-tasks/ansible-deps" mise-tasks/
  cp "$repo/scripts/run-tests" scripts/
  # `pre-push` takes every file task under test/, and mise fails on a pattern that matches none.
  mkdir -p mise-tasks/tests/a
  printf '#!/bin/sh\ntrue\n' >mise-tasks/tests/a/none
  chmod +x mise-tasks/tests/a/none
  printf '\n[env]\n_.path = ["{{config_root}}/mise/bin"]\n' >>mise.toml
  touch ansible/requirements.yml scripts/diagrams/package{,-lock}.json
  cat >mise/bin/ansible-galaxy <<'STUB'
#!/bin/sh
mkdir -p ansible/collections/new/ansible_collections
STUB
  printf '#!/bin/sh\nmkdir node_modules\n' >mise/bin/npm
  printf '#!/bin/sh\nexit 1\n' >mise/bin/claude
  printf '#!/bin/sh\ntest -d node_modules\n' >mise/bin/go
  printf '#!/bin/sh\ntest -d ../../../collections/ansible_collections\n' >mise/bin/ansible-lint
  chmod +x mise/bin/*
}

@test "setup installs both dependencies without invoking Claude" {
  mise run setup
  [ -d ansible/collections/ansible_collections ]
  [ -d scripts/diagrams/node_modules ]
}

@test "diagrams installs only its npm packages" {
  mise run diagrams
  [ ! -e ansible/collections ]
}

@test "format-ansible installs only its collections" {
  touch ansible/example.yml
  mise run format-ansible
  [ ! -e scripts/diagrams/node_modules ]
}

@test "parallel checks and tests share one cold install" {
  export MISE_TASK_SKIP=check-fixture,schema-lint,lint-go,lint-shell,lint-workflows,test-go,test-python
  printf '#!/bin/sh\nsleep 0.2\nmkdir node_modules\n' >mise/bin/npm
  for tool in go bats; do
    cat >"mise/bin/$tool" <<'STUB'
#!/bin/sh
test -d ansible/collections/ansible_collections && test -d scripts/diagrams/node_modules && touch "${0##*/}.ran"
STUB
    chmod +x "mise/bin/$tool"
  done
  mise run pre-push
  [ -f go.ran ]
  [ -f bats.ran ]
}
