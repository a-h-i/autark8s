#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-ansible, with a stub ansible-playbook that prints its
# working directory, the settings it was given and each argument on its own line.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  # The script resolves its repo with pwd -P; on macOS the temp dir sits
  # behind the /var -> /private/var symlink, so compare against the real path.
  fx=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/repo
  mkdir -p "$fx/ansible/inventory/group_vars" "$fx/topology/hosts"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  printf 'name: host-a\n' >"$fx/topology/hosts/host-a.yaml"
  printf 'name: host-b\n' >"$fx/topology/hosts/host-b.yaml"

  unset ANSIBLE_INVENTORY ANSIBLE_COLLECTIONS_PATH ANSIBLE_VARS_ENABLED ANSIBLE_REMOTE_USER ANSIBLE_PIPELINING ANSIBLE_CONFIG
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  cat >"$BATS_TEST_TMPDIR/bin/ansible-playbook" <<'EOF'
#!/usr/bin/env bash
echo "cwd=$PWD"
echo "inventory_hosts=$(readlink "$ANSIBLE_INVENTORY/hosts")"
echo "inventory_group_vars=$(readlink "$ANSIBLE_INVENTORY/group_vars")"
echo "collections=$ANSIBLE_COLLECTIONS_PATH"
echo "vars=$ANSIBLE_VARS_ENABLED user=$ANSIBLE_REMOTE_USER pipelining=$ANSIBLE_PIPELINING"
printf 'arg=%s\n' "$@"
EOF
  chmod +x "$BATS_TEST_TMPDIR/bin/ansible-playbook"
  export PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

# args: the lines the stub printed that are ansible-playbook's arguments.
args() { grep '^arg=' <<<"$output"; }

@test "runs the collection's playbook for one host as a dry run by default" {
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" storage host-a 2>"$BATS_TEST_TMPDIR/err")
  expected=$(printf '%s\n' arg=autark8s.host.storage arg=--limit arg=host-a arg=--check)
  [ "$(args)" = "$expected" ]
  grep -q -- "--apply" "$BATS_TEST_TMPDIR/err"
}

@test "--apply runs it without --check" {
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" storage host-a --apply 2>"$BATS_TEST_TMPDIR/err")
  expected=$(printf '%s\n' arg=autark8s.host.storage arg=--limit arg=host-a)
  [ "$(args)" = "$expected" ]
}

@test "several hosts are one run, limited to all of them" {
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" storage host-a host-b --apply 2>"$BATS_TEST_TMPDIR/err")
  expected=$(printf '%s\n' arg=autark8s.host.storage arg=--limit arg=host-a,host-b)
  [ "$(args)" = "$expected" ]
}

@test "one host without a host file among several refuses the whole run" {
  run "$repo/autark8s-tools/bin/autark8s-ansible" storage host-a host-z --apply
  [ "$status" -eq 1 ]
  [[ "$output" == *"no host file for host-z: topology/hosts/host-z.yaml"* ]]
  [[ "$output" != *"cwd="* ]]
}

@test "--yes reaches the playbook as the variable autark8s_yes, and without it the variable is not set" {
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" install host-a --apply --yes 2>"$BATS_TEST_TMPDIR/err")
  expected=$(printf '%s\n' arg=autark8s.host.install arg=--limit arg=host-a arg=-e 'arg={"autark8s_yes": true}')
  [ "$(args)" = "$expected" ]
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" install host-a --yes 2>"$BATS_TEST_TMPDIR/err")
  expected=$(printf '%s\n' arg=autark8s.host.install arg=--limit arg=host-a arg=-e 'arg={"autark8s_yes": true}' arg=--check)
  [ "$(args)" = "$expected" ]
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" install host-a --apply 2>"$BATS_TEST_TMPDIR/err")
  [[ "$output" != *autark8s_yes* ]]
}

@test "a run with options and no host is refused" {
  run "$repo/autark8s-tools/bin/autark8s-ansible" install --apply --yes
  [ "$status" -eq 1 ]
  [[ "$output" == *"usage:"* ]]
  [[ "$output" != *"cwd="* ]]
}

@test "arguments after -- reach ansible-playbook" {
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" storage host-a -- --diff -e "a=b c" 2>"$BATS_TEST_TMPDIR/err")
  expected=$(printf '%s\n' arg=autark8s.host.storage arg=--limit arg=host-a arg=--check arg=--diff arg=-e "arg=a=b c")
  [ "$(args)" = "$expected" ]
}

@test "works from another directory, and runs there" {
  cd "$fx/topology"
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" storage host-a 2>"$BATS_TEST_TMPDIR/err")
  grep -qx "arg=autark8s.host.storage" <<<"$output"
  grep -qx "cwd=$fx/topology" <<<"$output"
}

@test "the inventory folder holds the tools' inventory script and the project's group_vars" {
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" storage host-a 2>"$BATS_TEST_TMPDIR/err")
  grep -qx "inventory_hosts=$repo/autark8s-tools/lib/inventory" <<<"$output"
  grep -qx "inventory_group_vars=$fx/ansible/inventory/group_vars" <<<"$output"
}

@test "sets the collections path, vars plugins, remote user and pipelining" {
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" storage host-a 2>"$BATS_TEST_TMPDIR/err")
  grep -qx "collections=$fx/ansible:$fx/ansible/collections" <<<"$output"
  grep -qx "vars=host_group_vars,community.sops.sops user=root pipelining=True" <<<"$output"
}

@test "a setting already in the environment is kept" {
  output=$(ANSIBLE_REMOTE_USER=ops ANSIBLE_COLLECTIONS_PATH=/elsewhere "$repo/autark8s-tools/bin/autark8s-ansible" storage host-a 2>"$BATS_TEST_TMPDIR/err")
  grep -qx "collections=/elsewhere" <<<"$output"
  grep -q "user=ops" <<<"$output"
}

@test "refuses a playbook name that is not a plain name" {
  run "$repo/autark8s-tools/bin/autark8s-ansible" ../storage host-a
  [ "$status" -eq 1 ]
  [[ "$output" == *"no playbook ../storage"* ]]
  [[ "$output" != *"cwd="* ]]
}

@test "refuses a host without a host file" {
  run "$repo/autark8s-tools/bin/autark8s-ansible" storage host-z
  [ "$status" -eq 1 ]
  [[ "$output" == *"no host file for host-z"* ]]
  [[ "$output" != *"cwd="* ]]
}

@test "refuses a pattern in place of a host" {
  run "$repo/autark8s-tools/bin/autark8s-ansible" storage 'host-*'
  [ "$status" -eq 1 ]
  [[ "$output" != *"cwd="* ]]
}

@test "refuses a missing host, and an unknown option" {
  run "$repo/autark8s-tools/bin/autark8s-ansible" storage
  [ "$status" -eq 1 ]
  [[ "$output" == *"usage:"* ]]
  run "$repo/autark8s-tools/bin/autark8s-ansible" storage host-a --check
  [ "$status" -eq 1 ]
  [[ "$output" == *"usage:"* ]]
  [[ "$output" != *"cwd="* ]]
}
