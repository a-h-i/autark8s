#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the install playbook's guard on realistic scenarios from fixtures/install-guard/, and its probes on this machine.
# Each rule's cases are in the collection's unit tests (tests/unit/plugins/filter/test_install_guard.py).

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$repo/tests/scripts/fixtures/install-guard
  guard=$repo/ansible/ansible_collections/autark8s/host/plugins/filter/install_guard.py
  drive_a=nvme-EXAMPLE_NVME_960GB_S0000001
  drive_b=nvme-EXAMPLE_NVME_960GB_S0000002
  hdd1=ata-EXAMPLE_HDD_6TB_S0000001
  hdd2=ata-EXAMPLE_HDD_6TB_S0000002
  export drive_a drive_b hdd1 hdd2
}

# use <scenario>: copies a scenario and host-1's declaration; sc and decl edit the scenario or the declaration with yq.
use() {
  cp "$fx/$1.json" "$BATS_TEST_TMPDIR/sc.json"
  cp "$fx/host-1.declared.json" "$BATS_TEST_TMPDIR/decl.json"
}
# use_mirror: the same for host-2, whose system is the array of its two HDDs (/dev/sdb is the first, /dev/sda the second).
use_mirror() {
  cp "$fx/host-2-rescue.json" "$BATS_TEST_TMPDIR/sc.json"
  cp "$fx/host-2.declared.json" "$BATS_TEST_TMPDIR/decl.json"
}
sc() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/sc.json"; }
decl() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/decl.json"; }

# render: the scenario's raw observation into obs.json.
render() { python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" >"$BATS_TEST_TMPDIR/obs.json"; }

# judge: runs the guard on obs.json; $output holds its result. Every result must pass the invariant.
judge() {
  run python3 -I "$guard" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  printf '%s' "$output" >"$BATS_TEST_TMPDIR/result.json"
  python3 -I "$fx/invariant.py" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json" "$BATS_TEST_TMPDIR/result.json"
}

# The probes are a Linux server's commands (/proc, ip): a test that runs them here needs its GNU userland.
load linux-only

errors() { yq -p json '.errors | join("\n")' <<<"$output"; }
notes() { yq -p json '.notes | join("\n")' <<<"$output"; }

# allowed: the guard holds and refuses nothing.
allowed() {
  if [ "$(yq -p json '.ok' <<<"$output")" != true ] || [ -n "$(errors)" ]; then
    echo "expected ok, got: $output"
    return 1
  fi
}

# refused <text>...: the guard isn't ok, and each text is in one of its errors.
refused() {
  if [ "$(yq -p json '.ok' <<<"$output")" != false ]; then
    echo "expected a refusal, got: $output"
    return 1
  fi
  local e t
  e=$(errors)
  for t in "$@"; do
    if [[ $e != *"$t"* ]]; then
      echo "expected an error containing: $t"
      echo "got: $e"
      return 1
    fi
  done
}

@test "the probes any healthy Linux can answer exit 0 where their tool is installed, and print something where every machine has an answer" {
  linux_only "the probes run on the server's Linux, and this test runs them here"
  run python3 -I "$guard" --commands "$fx/host-1.declared.json"
  [ "$status" -eq 0 ]
  printf '%s' "$output" >"$BATS_TEST_TMPDIR/commands.json"
  for key in root tools firmware bootorder lsblk nics addr route resolv; do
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

@test "the running-process probe finds a process named for QEMU on this machine, and none otherwise exits 1" {
  linux_only "the probes run on the server's Linux, and this test runs them here"
  cmd=$(python3 -I "$guard" --commands "$fx/host-1.declared.json" | yq -p json '.[] | select(.key == "processes") | .cmd')
  # A script, so the process is named after it: a copied multi-call binary,
  # such as uutils' sleep, refuses to run under another name. No `exec sleep`,
  # or the name becomes sleep.
  printf '#!/bin/sh\nsleep "$1"\n' >"$BATS_TEST_TMPDIR/qemu-probe-test"
  chmod +x "$BATS_TEST_TMPDIR/qemu-probe-test"
  "$BATS_TEST_TMPDIR/qemu-probe-test" 30 &
  pid=$!
  run sh -c "$cmd"
  pkill -P "$pid" || true
  kill "$pid" || true
  [ "$status" -eq 0 ]
  [[ "$output" == *qemu-probe-test* ]]
}

@test "host-1 in the rescue system with blank drives holds: the target is its system drive, and only that drive is destroyed" {
  use host-1-rescue
  render
  judge
  allowed
  [ "$(yq -p json '.targets | length' <<<"$output")" = 1 ]
  [ "$(yq -p json '.targets[0].id' <<<"$output")" = "$drive_a" ]
  [ "$(yq -p json '.targets[0].device' <<<"$output")" = /dev/nvme1n1 ]
  [ "$(yq -p json '.destroys | join(",")' <<<"$output")" = /dev/nvme1n1 ]
  [[ "$(notes)" == *"listed by no cluster"* ]]
}

@test "a mirrored host in rescue passes, with both drives as targets and nothing erased" {
  use_mirror
  render
  judge
  allowed
  [ "$(yq -p json -o json -I0 '.targets' <<<"$output")" = "[{\"id\":\"$hdd1\",\"device\":\"/dev/sdb\"},{\"id\":\"$hdd2\",\"device\":\"/dev/sda\"}]" ]
  [ "$(yq -p json '.erases | length' <<<"$output")" = 0 ]
  [ "$(yq -p json '.destroys | join(",")' <<<"$output")" = /dev/sdb,/dev/sda ]
  [[ "$(notes)" != *"erased:"* ]]
}

@test "a mirrored host's signatures and volume groups on both system drives are listed, and vms on the array is destroyed" {
  use_mirror
  sc '.drives[strenv(hdd1)].signatures = [{"type": "gpt", "offset": "0x200"}] | .drives[strenv(hdd2)].signatures = [{"type": "PMBR", "offset": "0x1fe"}]'
  render
  judge
  allowed
  n=$(notes)
  [[ "$n" == *"signature on the system drive: gpt on /dev/sdb at 0x200"* ]]
  [[ "$n" == *"signature on the system drive: PMBR on /dev/sda at 0x1fe"* ]]
  [[ "$n" == *"vms is declared on these drives: what they hold now is erased, and the storage role makes vms after the install"* ]]
  [[ "$n" != *": destroyed"* ]]
}

@test "the installed server, named twice by mistake, refuses: it runs from its drive, and it runs VMs" {
  use host-1-installed
  render
  judge
  refused "G2 running system: / is /dev/mapper/system-root, a block device: the server must run from memory" \
    "G5 running: /dev/nvme1n1p2 is mounted at /boot" \
    "G5 running: /dev/mapper/system-root is mounted at /" \
    "G5 running: qemu-system-x86, virtqemud run"
}

@test "the dry run's information: signatures on the system drive, volume groups lost, the other drives erased, the clusters that list the host" {
  use host-1-rescue-with-signatures
  render
  decl '.clusters = ["ci", "observability"]'
  judge
  allowed
  n=$(notes)
  [[ "$n" == *"listed by the clusters: ci, observability"* ]]
  [[ "$n" == *"signature on the system drive: gpt on /dev/nvme1n1 at 0x200"* ]]
  [[ "$n" == *"signature on the system drive: PMBR on /dev/nvme1n1 at 0x1fe"* ]]
  [[ "$n" == *"signature on the system drive: ext4 on /dev/nvme1n1p2"* ]]
  [[ "$n" == *"signature on the system drive: LVM2_member on /dev/nvme1n1p3"* ]]
  [[ "$n" == *"signature on the system drive: xfs on /dev/mapper/system-root"* ]]
  [[ "$n" == *"volume group system on /dev/nvme1n1p3: destroyed"* ]]
  [[ "$n" == *"vms is declared on this drive: what it holds now is erased, and the storage role makes vms after the install"* ]]
  [[ "$n" == *"erased: $drive_b (/dev/nvme0n1): gpt, crypto_LUKS on /dev/nvme0n1p1"* ]]
  [ "$(yq -p json -o json -I0 '.erases' <<<"$output")" = "[{\"id\":\"$drive_b\",\"device\":\"/dev/nvme0n1\"}]" ]
  [[ "$n" != *"data on this drive"* ]]
  [ "$(yq -p json '.destroys | join(",")' <<<"$output")" = "/dev/nvme1n1,/dev/nvme1n1p1,/dev/nvme1n1p2,/dev/nvme1n1p3,/dev/mapper/system-root" ]
}

# passphrase <value>: the guard's passphrase rules on a value written as-is; $output holds the error names as JSON.
passphrase() {
  printf '%s' "$1" >"$BATS_TEST_TMPDIR/value"
  run python3 -I "$guard" --passphrase-errors "$BATS_TEST_TMPDIR/value"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  if [[ $output == *"$1"* ]]; then
    echo "the value is in the output"; return 1
  fi
}

@test "the passphrase check reads the file's bytes as they are, line breaks and NUL included, and never prints the value" {
  passphrase "correct-horse-battery"
  [ "$output" = "[]" ]
  passphrase $'correct-horse-battery\n'
  [ "$output" = '["has a line break"]' ]
  printf 'correct-horse\0battery-x' >"$BATS_TEST_TMPDIR/value"
  run python3 -I "$guard" --passphrase-errors "$BATS_TEST_TMPDIR/value"
  [ "$output" = '["has a NUL"]' ]
}

@test "the invariant rejects hand-written bad results" {
  use host-1-rescue-with-signatures
  render
  bad() {
    printf '%s' "$1" >"$BATS_TEST_TMPDIR/result.json"
    if python3 -I "$fx/invariant.py" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json" "$BATS_TEST_TMPDIR/result.json" 2>/dev/null; then
      echo "the invariant passed: $1"
      return 1
    fi
  }
  bad '{"ok": true, "targets": [{"device": "/dev/nvme0n1"}], "destroys": ["/dev/nvme0n1"]}'
  bad '{"ok": false, "targets": [{"device": "/dev/nvme1n1"}], "destroys": ["/dev/nvme1n1", "/dev/nvme0n1p1"]}'
  bad '{"ok": true, "targets": [{"device": "/dev/nvme1n1"}], "destroys": ["/dev/nvme1n1p2"]}'
  bad '{"ok": true, "targets": [{"device": "/dev/nvme1n1"}], "destroys": ["/dev/nvme1n1"]}'
  bad '{"ok": true, "targets": [{"device": "/dev/nvme1n1"}], "destroys": ["/dev/nvme1n1"], "erases": [{"device": "/dev/nvme1n1"}]}'
  bad '{"ok": true, "targets": [{"device": "/dev/nvme1n1"}], "destroys": ["/dev/nvme1n1"], "erases": [{"device": "/dev/nvme1n1p2"}]}'
}

@test "the invariant rejects hand-written bad results for a mirrored system" {
  use_mirror
  render
  bad() {
    printf '%s' "$1" >"$BATS_TEST_TMPDIR/result.json"
    if python3 -I "$fx/invariant.py" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json" "$BATS_TEST_TMPDIR/result.json" 2>/dev/null; then
      echo "the invariant passed: $1"
      return 1
    fi
  }
  good() {
    printf '%s' "$1" >"$BATS_TEST_TMPDIR/result.json"
    python3 -I "$fx/invariant.py" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json" "$BATS_TEST_TMPDIR/result.json"
  }
  good '{"ok": true, "targets": [{"device": "/dev/sdb"}, {"device": "/dev/sda"}], "destroys": ["/dev/sdb", "/dev/sda"], "erases": []}'
  # One system drive missing from the destroys, or one not a target.
  bad '{"ok": true, "targets": [{"device": "/dev/sdb"}, {"device": "/dev/sda"}], "destroys": ["/dev/sdb"], "erases": []}'
  bad '{"ok": true, "targets": [{"device": "/dev/sdb"}], "destroys": ["/dev/sdb", "/dev/sda"], "erases": []}'
  # An erase naming either system drive, and a destroy naming a drive that isn't one.
  bad '{"ok": true, "targets": [{"device": "/dev/sdb"}, {"device": "/dev/sda"}], "destroys": ["/dev/sdb", "/dev/sda"], "erases": [{"device": "/dev/sda"}]}'
  bad '{"ok": true, "targets": [{"device": "/dev/sdb"}, {"device": "/dev/sda"}], "destroys": ["/dev/sdb", "/dev/sda"], "erases": [{"device": "/dev/sdb"}]}'
  bad '{"ok": false, "targets": [{"device": "/dev/sdb"}, {"device": "/dev/sda"}], "destroys": ["/dev/sdb", "/dev/sda", "/dev/sdc"], "erases": []}'
  # The targets in the wrong order.
  bad '{"ok": true, "targets": [{"device": "/dev/sda"}, {"device": "/dev/sdb"}], "destroys": ["/dev/sdb", "/dev/sda"], "erases": []}'
}
