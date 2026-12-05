#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-ansible, with a stub ansible-playbook that prints its
# working directory and each argument on its own line.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  # The script resolves its repo with pwd -P; on macOS the temp dir sits
  # behind the /var -> /private/var symlink, so compare against the real path.
  fx=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/repo
  mkdir -p "$fx/ansible/playbooks" "$fx/topology/hosts"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx"
  : >"$fx/ansible/playbooks/storage.yml"
  printf 'name: host-a\n' >"$fx/topology/hosts/host-a.yaml"
  printf 'name: host-b\n' >"$fx/topology/hosts/host-b.yaml"

  mkdir -p "$BATS_TEST_TMPDIR/bin"
  cat >"$BATS_TEST_TMPDIR/bin/ansible-playbook" <<'EOF'
#!/usr/bin/env bash
echo "cwd=$PWD"
printf 'arg=%s\n' "$@"
EOF
  chmod +x "$BATS_TEST_TMPDIR/bin/ansible-playbook"
  export PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

@test "runs the playbook for one host as a dry run by default" {
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" storage host-a 2>"$BATS_TEST_TMPDIR/err")
  expected=$(printf '%s\n' "cwd=$fx/ansible" arg=playbooks/storage.yml arg=--limit arg=host-a arg=--check)
  [ "$output" = "$expected" ]
  grep -q -- "--apply" "$BATS_TEST_TMPDIR/err"
}

@test "--apply runs it without --check" {
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" storage host-a --apply 2>"$BATS_TEST_TMPDIR/err")
  expected=$(printf '%s\n' "cwd=$fx/ansible" arg=playbooks/storage.yml arg=--limit arg=host-a)
  [ "$output" = "$expected" ]
}

@test "arguments after -- reach ansible-playbook" {
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" storage host-a -- --diff -e "a=b c" 2>"$BATS_TEST_TMPDIR/err")
  expected=$(printf '%s\n' "cwd=$fx/ansible" arg=playbooks/storage.yml arg=--limit arg=host-a arg=--check arg=--diff arg=-e "arg=a=b c")
  [ "$output" = "$expected" ]
}

@test "works from another directory" {
  cd "$fx/topology"
  output=$("$repo/autark8s-tools/bin/autark8s-ansible" storage host-a 2>"$BATS_TEST_TMPDIR/err")
  grep -qx "cwd=$fx/ansible" <<<"$output"
}

@test "refuses a playbook that doesn't exist" {
  run "$repo/autark8s-tools/bin/autark8s-ansible" nope host-a
  [ "$status" -eq 1 ]
  [[ "$output" == *"no playbook nope"* ]]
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
