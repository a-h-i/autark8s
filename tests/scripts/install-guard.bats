#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the install guard's probes, run on this machine. The guard's rules are in the collection's unit tests
# (tests/unit/plugins/filter/test_install_guard.py).

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$repo/tests/scripts/fixtures/install-guard
  guard=$repo/ansible/ansible_collections/autark8s/host/plugins/filter/install_guard.py
}

# The probes are a Linux server's commands (/proc, ip): a test that runs them here needs its GNU userland.
load linux-only

@test "the probes any healthy Linux can answer exit 0 where their tool is installed, and print something where every machine has an answer" {
  linux_only "the probes run on the server's Linux, and this test runs them here"
  run python3 -I "$guard" --commands "$fx/host-1.declared.json"
  [ "$status" -eq 0 ]
  printf '%s' "$output" >"$BATS_TEST_TMPDIR/commands.json"
  for key in root tools kexec firmware bootorder lsblk nics addr route resolv; do
    cmd=$(K=$key yq -p json '.[] | select(.key == strenv(K)) | .cmd' "$BATS_TEST_TMPDIR/commands.json")
    [ -n "$cmd" ] || {
      echo "no command for $key"; return 1
    }
    # A CI runner's image lacks some of the tools a server has, such as ip.
    command -v "${cmd%% *}" >/dev/null || continue
    run sh -c "$cmd" 2>/dev/null
    [ "$status" -eq 0 ] || {
      echo "$key exited $status: $cmd"; return 1
    }
    # A container has no physical NIC, so nics may print nothing there.
    [[ $key == nics || -n $output ]] || {
      echo "$key printed nothing: $cmd"; return 1
    }
  done
}

@test "the running-process probe finds the processes named as a VM's on this machine, and no other" {
  linux_only "the probes run on the server's Linux, and this test runs them here"
  cmd=$(python3 -I "$guard" --commands "$fx/host-1.declared.json" | yq -p json '.[] | select(.key == "processes") | .cmd')
  # A script, so the process is named after it: a copied multi-call binary,
  # such as uutils' sleep, refuses to run under another name. No `exec sleep`,
  # or the name becomes sleep.
  pids=()
  for name in qemu-system-zz qemu-kvm kvm libvirtd-zz kvm-zz; do
    printf '#!/bin/sh\nsleep "$1"\n' >"$BATS_TEST_TMPDIR/$name"
    chmod +x "$BATS_TEST_TMPDIR/$name"
    "$BATS_TEST_TMPDIR/$name" 30 &
    pids+=($!)
  done
  run sh -c "$cmd"
  for pid in "${pids[@]}"; do
    pkill -P "$pid" || true
    kill "$pid" || true
  done
  [ "$status" -eq 0 ]
  for name in qemu-system-zz qemu-kvm kvm; do
    grep -qx "$name" <<<"$output" || {
      echo "$name was not found"; return 1
    }
  done
  [[ "$output" != *libvirtd-zz* ]]
  [[ "$output" != *kvm-zz* ]]
}
