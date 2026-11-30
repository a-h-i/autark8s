#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the install playbook's guard: each renders and edits a scenario from fixtures/install-guard/, then judges it.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$repo/tests/scripts/fixtures/install-guard
  guard=$repo/ansible/roles/install/filter_plugins/install_guard.py
  drive_a=nvme-EXAMPLE_NVME_960GB_S0000001
  drive_b=nvme-EXAMPLE_NVME_960GB_S0000002
  export drive_a drive_b
}

# use <scenario>: copies a scenario and host-1's declaration; sc, obs and decl edit the scenario, the rendered observation or the declaration with yq.
use() { cp "$fx/$1.json" "$BATS_TEST_TMPDIR/sc.json"; cp "$fx/host-1.declared.json" "$BATS_TEST_TMPDIR/decl.json"; }
sc() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/sc.json"; }
obs() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/obs.json"; }
decl() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/decl.json"; }

# render: the scenario's raw observation into obs.json.
render() { python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" > "$BATS_TEST_TMPDIR/obs.json"; }

# judge: runs the guard on obs.json; $output holds its result. Every result must pass the invariant.
judge() {
  run python3 -I "$guard" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json"
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  printf '%s' "$output" > "$BATS_TEST_TMPDIR/result.json"
  python3 -I "$fx/invariant.py" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json" "$BATS_TEST_TMPDIR/result.json"
}

# The probes are the rescue system's commands (/proc, GNU pgrep -a, ip): a test that runs them here needs its GNU userland.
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
  linux_only "the probes run on the Linux rescue system, and this test runs them here"
  run python3 -I "$guard" --commands "$fx/host-1.declared.json"
  [ "$status" -eq 0 ]
  printf '%s' "$output" > "$BATS_TEST_TMPDIR/commands.json"
  for key in hostname cmdline root lsblk nics addr; do
    cmd=$(K=$key yq -p json '.[] | select(.key == strenv(K)) | .cmd' "$BATS_TEST_TMPDIR/commands.json")
    [ -n "$cmd" ] || { echo "no command for $key"; return 1; }
    # A CI runner's image lacks some of the tools a server has, such as ip.
    command -v "${cmd%% *}" >/dev/null || continue
    run sh -c "$cmd" 2>/dev/null
    [ "$status" -eq 0 ] || { echo "$key exited $status: $cmd"; return 1; }
    # A container has no physical NIC, so nics may print nothing there.
    [[ $key == nics || -n $output ]] || { echo "$key printed nothing: $cmd"; return 1; }
  done
}

@test "the running-process probe finds an installimage running on this machine" {
  linux_only "the probes run on the Linux rescue system, and this test runs them here"
  cmd=$(python3 -I "$guard" --commands "$fx/host-1.declared.json" | yq -p json '.[] | select(.key == "processes") | .cmd')
  # A script, so the process is named installimage: a copied multi-call
  # binary, such as uutils' sleep, refuses to run under another name. No
  # `exec sleep`, or the name becomes sleep.
  printf '#!/bin/sh\nsleep "$1"\n' > "$BATS_TEST_TMPDIR/installimage"
  chmod +x "$BATS_TEST_TMPDIR/installimage"
  "$BATS_TEST_TMPDIR/installimage" 30 &
  pid=$!
  run sh -c "$cmd"
  pkill -P "$pid" || true
  kill "$pid" || true
  [ "$status" -eq 0 ]
  # pgrep -a shows the interpreter first: "<pid> /bin/sh <script> 30".
  [[ "$output" == *"$pid "*"$BATS_TEST_TMPDIR/installimage 30"* ]]
}

@test "a nonzero exit captured in a scenario refuses, naming the command and the first line of its stderr" {
  use host-1-rescue; sc '.rc = {"nics": 1}'; render; judge
  refused "observation nics failed with exit code 1"
  use host-1-rescue; sc '.rc = {"pvs": 5} | .stderr = {"pvs": "  Cannot find device\nmore\n"}'; render; judge
  refused "observation pvs failed with exit code 5: pvs --reportformat json -o pv_name,vg_name (stderr: Cannot find device)"
}

@test "host-1 in the rescue system with blank drives holds: the target is its system drive, and only that drive is destroyed" {
  use host-1-rescue; render; judge
  allowed
  [ "$(yq -p json '.target.id' <<<"$output")" = "$drive_a" ]
  [ "$(yq -p json '.target.device' <<<"$output")" = /dev/nvme1n1 ]
  [ "$(yq -p json '.destroys | join(",")' <<<"$output")" = /dev/nvme1n1 ]
  [[ "$(notes)" == *"listed by no cluster"* ]]
}

@test "the installed server, named twice by mistake, refuses: not the rescue system, and it runs" {
  use host-1-installed; render; judge
  refused "G2 rescue: the hostname is host-1, not rescue" \
    "G2 rescue: /proc/cmdline has no BOOTIF=" \
    "G2 rescue: / is /dev/mapper/system-root, a block device" \
    "G2 rescue: installimage isn't on the server" \
    "G6 running: /dev/nvme1n1p2 is mounted at /boot" \
    "G6 running: /dev/mapper/system-root is mounted at /" \
    "G6 running: virtqemud, qemu-system-x86 run"
}

@test "G2: each sign of the rescue system missing alone refuses" {
  use host-1-rescue; sc '.hostname = "host-1"'; render; judge
  refused "G2 rescue: the hostname is host-1, not rescue"
  use host-1-rescue; sc '.cmdline = "BOOT_IMAGE=/vmlinuz ip=dhcp"'; render; judge
  refused "G2 rescue: /proc/cmdline has no BOOTIF="
  use host-1-rescue; sc '.cmdline = "BOOT_IMAGE=/vmlinuz XBOOTIF=01-aa"'; render; judge
  refused "G2 rescue: /proc/cmdline has no BOOTIF="
  use host-1-rescue; sc '.root = {"source": "/dev/sda1", "fstype": "ext4"}'; render; judge
  refused "G2 rescue: / is /dev/sda1, a block device"
  use host-1-rescue; sc '.installimage = null'; render; judge
  refused "G2 rescue: installimage isn't on the server (export PATH="
}

@test "G3: the drives must be exactly the host file's, by their by-id names" {
  use host-1-rescue; sc 'del(.drives[strenv(drive_b)])'; render; judge
  refused "G3 hardware: the drive $drive_b isn't on the server"
  use host-1-rescue; sc '.other_disks = [{"name": "/dev/sda", "size": 2000398934016}]'; render; judge
  refused "G3 hardware: the disk /dev/sda isn't in the host file's hardware.drives"
  use host-1-rescue; render; obs '.commands["by-id"].stdout |= sub(strenv(drive_b) + " /dev/nvme0n1", strenv(drive_b) + " /dev/nvme1n1")'; judge
  refused "G3 hardware: the drives $drive_a and $drive_b are both /dev/nvme1n1"
}

@test "G3: exactly one physical NIC has the uplink MAC, and it holds the host's address" {
  use host-1-rescue; sc '.nics[0].mac = "00:00:5e:00:53:0a"'; render; judge
  refused "G3 hardware: no physical NIC has the permanent MAC 00:00:5e:00:53:01"
  use host-1-rescue; sc '.nics += [{"name": "eth1", "mac": "00:00:5e:00:53:01", "addrs": []}]'; render; judge
  refused "G3 hardware: 2 physical NICs have the permanent MAC 00:00:5e:00:53:01: eth0, eth1"
  use host-1-rescue; sc '.nics[0].addrs = ["10.0.0.5/24"]'; render; judge
  refused "G3 hardware: eth0 doesn't hold the host's address 198.51.100.70"
  use host-1-rescue; sc '.nics[0].physical = false | .nics += [{"name": "eth1", "mac": "00:00:5e:00:53:02", "addrs": []}]'; render; judge
  refused "G3 hardware: no physical NIC has the permanent MAC 00:00:5e:00:53:01"
  use host-1-rescue; sc '.nics[0].mac = "02:00:00:00:00:09" | .nics[0].perm_mac = "00:00:5E:00:53:01"'; render; judge
  allowed
}

@test "G4: Robot must know the server by its provider_id, at the host's address, not cancelled" {
  use host-1-rescue; sc '.robot.address = "198.51.100.71"'; render; judge
  refused "G4 Robot: Robot's address for server 1234567 is 198.51.100.71, not 198.51.100.70"
  use host-1-rescue; sc '.robot.cancelled = true'; render; judge
  refused "G4 Robot: server 1234567 is cancelled"
  use host-1-rescue; sc '.robot.server = 4242'; render; judge
  refused "G4 Robot: Robot answered for server 4242, not the host file's provider_id 1234567"
  use host-1-rescue; render; decl 'del(.provider_id)'; judge
  refused "G4 Robot: the host file has no provider_id"
  use host-1-rescue; sc '.robot.rc = 1'; render; judge
  refused "observation robot failed with exit code 1: scripts/robot host status host-1 --no-ssh"
}

@test "G5: the target must be the declared system drive, a whole disk, and the config must name it and an image that exists" {
  use host-1-rescue; render; decl '.storage.system.drive = "nvme-OTHER"'; judge
  refused "G5 target: the system drive nvme-OTHER isn't in hardware.drives"
  use host-1-rescue; render; obs '.commands["by-id"].stdout += strenv(drive_a) + "-part9 /dev/nvme1n1p9\n"'; decl '.storage.system.drive = strenv(drive_a) + "-part9" | .hardware_drives += [strenv(drive_a) + "-part9"]'; judge
  refused "G5 target: the system drive $drive_a-part9 is /dev/nvme1n1p9, not a whole disk"
  use host-1-rescue; sc '.config.drive1 = "/dev/nvme0n1"'; render; judge
  refused "G5 target: the config's DRIVE1 is /dev/nvme0n1, not the system drive /dev/nvme1n1"
  use host-1-rescue; sc '.config.image = "/root/.oldroot/nfs/images/Alma-1003-amd64-base.tar.zst"'; render; judge
  refused "G5 target: the config's IMAGE /root/.oldroot/nfs/images/Alma-1003-amd64-base.tar.zst isn't a file on the server"
}

@test "G5: an encrypted root needs luks_passphrase, valid; an unencrypted one ignores it with a note" {
  use host-1-rescue; render; decl '.has_passphrase = false | .passphrase_errors = []'; judge
  refused "G5 target: the root is encrypted and luks_passphrase isn't set"
  use host-1-rescue; render; decl '.passphrase_errors = ["is shorter than 20 characters", "contains PASSWD"]'; judge
  refused "G5 target: luks_passphrase is shorter than 20 characters" "G5 target: luks_passphrase contains PASSWD"
  use host-1-rescue; sc '.config.crypt = false'; render; decl '.storage.system.encrypted = false | .passphrase_errors = ["contains PASSWD"]'; judge
  allowed
  [[ "$(notes)" == *"luks_passphrase is set and not used: the root isn't encrypted"* ]]
}

@test "G6: a mount from a host drive, a VM process or a running installimage refuses; a mount on another device doesn't" {
  use host-1-rescue-with-signatures; sc '.drives[strenv(drive_b)].children[0].mounts = ["/mnt"]'; render; judge
  refused "G6 running: /dev/nvme0n1p1 is mounted at /mnt"
  use host-1-rescue; sc '.processes = ["4242 qemu-kvm"]'; render; judge
  refused "G6 running: qemu-kvm run"
  use host-1-rescue; sc '.processes = ["5150 installimage"]'; render; judge
  refused "G6 running: installimage run"
  use host-1-rescue; sc '.other_disks = [{"name": "/dev/loop0", "type": "loop", "size": 3145728, "mounts": ["/root/.oldroot/nfs"]}]'; render; judge
  allowed
}

@test "every observation blanked, failed or missing refuses, naming its command" {
  use host-1-rescue; render
  cp "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/good.json"
  keys=$(python3 -I "$guard" --keys)
  [ "$(wc -l <<<"$keys")" -eq 15 ]
  for key in $keys; do
    for edit in blank rc1 rc127 drop; do
      cp "$BATS_TEST_TMPDIR/good.json" "$BATS_TEST_TMPDIR/obs.json"
      case $edit in
        blank) K=$key obs '.commands[strenv(K)] = {"rc": 0, "stdout": ""}' ;;
        rc1) [[ $key == processes ]] && continue; K=$key obs '.commands[strenv(K)] = {"rc": 1, "stdout": ""}' ;;
        rc127) K=$key obs '.commands[strenv(K)] = {"rc": 127, "stdout": ""}' ;;
        drop) K=$key obs 'del(.commands[strenv(K)])' ;;
      esac
      judge
      if [ "$(yq -p json '.ok' <<<"$output")" != false ] || [[ "$(errors)" != *"$key"* ]]; then
        echo "$key $edit: $output"
        return 1
      fi
    done
  done
}

@test "processes that pgrep doesn't find are none, and the guard holds" {
  use host-1-rescue; render
  obs '.commands.processes = {"rc": 1, "stdout": ""}'
  judge
  allowed
}

@test "output in a broken format refuses, naming the command" {
  for key in lsblk addr wipefs pvs; do
    for bad in '{not json' '{}' '[]' '"text"'; do
      [[ $key == addr && $bad == '[]' ]] && continue
      use host-1-rescue; render
      K=$key B=$bad obs '.commands[strenv(K)].stdout = strenv(B)'
      judge
      refused "observation $key isn't in its format"
    done
  done
  use host-1-rescue; render
  obs '.commands.addr.stdout = "[]"'
  judge
  refused "G3 hardware: no physical NIC has the permanent MAC 00:00:5e:00:53:01"
  use host-1-rescue; render
  obs '.commands.robot.stdout = "HOST          host-1\n"'
  judge
  refused "observation robot isn't in its format"
  use host-1-rescue; render
  obs '.commands.config.stdout = "# no DRIVE1\n"'
  judge
  refused "observation config isn't in its format"
}

@test "the dry run's information: signatures on the system drive, volume groups lost, the other drives erased, the clusters that list the host" {
  use host-1-rescue-with-signatures; render; decl '.clusters = ["ci", "observability"]'; judge
  allowed
  n=$(notes)
  [[ "$n" == *"listed by the clusters: ci, observability"* ]]
  [[ "$n" == *"signature on the system drive: gpt on /dev/nvme1n1 at 0x200"* ]]
  [[ "$n" == *"signature on the system drive: PMBR on /dev/nvme1n1 at 0x1fe"* ]]
  [[ "$n" == *"signature on the system drive: ext4 on /dev/nvme1n1p2"* ]]
  [[ "$n" == *"signature on the system drive: LVM2_member on /dev/nvme1n1p3"* ]]
  [[ "$n" == *"signature on the system drive: xfs on /dev/mapper/system-root"* ]]
  [[ "$n" == *"volume group system on /dev/nvme1n1p3: destroyed"* ]]
  [[ "$n" == *"vms on this drive: destroyed"* ]]
  [[ "$n" == *"erased: $drive_b (/dev/nvme0n1): gpt, crypto_LUKS on /dev/nvme0n1p1"* ]]
  [ "$(yq -p json -o json -I0 '.erases' <<<"$output")" = "[{\"id\":\"$drive_b\",\"device\":\"/dev/nvme0n1\"}]" ]
  [[ "$n" != *"data on this drive"* ]]
  [ "$(yq -p json '.destroys | join(",")' <<<"$output")" = "/dev/nvme1n1,/dev/nvme1n1p1,/dev/nvme1n1p2,/dev/nvme1n1p3,/dev/mapper/system-root" ]
}

# passphrase <value>: the guard's passphrase rules on a value written as-is; $output holds the error names as JSON.
passphrase() {
  printf '%s' "$1" > "$BATS_TEST_TMPDIR/value"
  run python3 -I "$guard" --passphrase-errors "$BATS_TEST_TMPDIR/value"
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  if [[ $output == *"$1"* ]]; then echo "the value is in the output"; return 1; fi
}

@test "passphrase rules: exactly one line, no CR or NUL, at least 20 characters, no PASSWD; the value is never printed" {
  passphrase "correct-horse-battery"
  [ "$output" = "[]" ]
  passphrase "abcdefghijklmnopqrst"
  [ "$output" = "[]" ]
  passphrase "abcdefghijklmnopqrs"
  [ "$output" = '["is shorter than 20 characters"]' ]
  passphrase $'correct-horse-battery\n'
  [ "$output" = '["has a line break"]' ]
  passphrase $'correct-horse-battery\n\n'
  [ "$output" = '["has a line break"]' ]
  passphrase $'correct-horse\nbattery-staple'
  [ "$output" = '["has a line break"]' ]
  passphrase $'correct-horse-battery\r'
  [ "$output" = '["has a carriage return"]' ]
  passphrase "correct-PASSWD-battery"
  [ "$output" = '["contains PASSWD"]' ]
  printf 'correct-horse\0battery-x' > "$BATS_TEST_TMPDIR/value"
  run python3 -I "$guard" --passphrase-errors "$BATS_TEST_TMPDIR/value"
  [ "$output" = '["has a NUL"]' ]
}

@test "the invariant rejects hand-written bad results" {
  use host-1-rescue-with-signatures; render
  bad() {
    printf '%s' "$1" > "$BATS_TEST_TMPDIR/result.json"
    if python3 -I "$fx/invariant.py" "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/decl.json" "$BATS_TEST_TMPDIR/result.json" 2>/dev/null; then
      echo "the invariant passed: $1"
      return 1
    fi
  }
  bad '{"ok": true, "target": {"device": "/dev/nvme0n1"}, "destroys": ["/dev/nvme0n1"]}'
  bad '{"ok": false, "target": {"device": "/dev/nvme1n1"}, "destroys": ["/dev/nvme1n1", "/dev/nvme0n1p1"]}'
  bad '{"ok": true, "target": {"device": "/dev/nvme1n1"}, "destroys": ["/dev/nvme1n1p2"]}'
  bad '{"ok": true, "target": {"device": "/dev/nvme1n1"}, "destroys": ["/dev/nvme1n1"]}'
}
