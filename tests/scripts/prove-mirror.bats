#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-prove-mirror against a stub ssh that answers with a scenario:
# the lines the script's one read-only command prints on a mirrored host. Nothing
# touches a host. The scenario is a healthy host that each test then breaks.

h1=ata-EXAMPLE_HDD_6TB_S0000001
h2=ata-EXAMPLE_HDD_6TB_S0000002
# The sha256 of a core image after its first sector, and of another one.
core=336272fe3260a1c5d8b7e4f09a6c2d1b336272fe3260a1c5d8b7e4f09a6c2d1b
stale=6dea27dc6c78f0e1a2b3c4d5e6f708196dea27dc6c78f0e1a2b3c4d5e6f70819

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  bin=$BATS_TEST_TMPDIR/bin
  export SCENARIO=$BATS_TEST_TMPDIR/scenario SSH_LOG=$BATS_TEST_TMPDIR/ssh.log
  mkdir -p "$fx/topology/hosts" "$bin"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  cat >"$fx/topology/hosts/mirror-a.yaml" <<YAML
name: mirror-a
address: 192.0.2.7
storage:
  arrays:
    system: { raid: 1, drives: [$h1, $h2] }
  system: { on: system, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: system, size_gib: 20, encrypted: true }
YAML
  cat >"$fx/topology/hosts/single-a.yaml" <<YAML
name: single-a
address: 192.0.2.8
storage:
  system: { on: $h1, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
YAML
  # The stub ssh logs what it was asked and replays the scenario. An unreachable
  # host fails the way ssh does: exit 255 and a message on stderr.
  cat >"$bin/ssh" <<'STUB'
#!/bin/sh
printf 'CALL %s\n' "$*" >> "$SSH_LOG"
if [ -f "$SCENARIO.unreachable" ]; then
  echo "ssh: connect to host 192.0.2.7 port 22: Connection timed out" >&2
  exit 255
fi
cat "$SCENARIO"
STUB
  chmod +x "$bin/ssh"
  export PATH=$bin:$PATH
  healthy
}

# healthy [<kernel name of $h1> <kernel name of $h2>]: a whole mirrored host. Each drive holds
# 1 the EFI partition, 2 /boot, 3 the root, 4 a BIOS boot partition and 5 vms. md0 is
# /boot/efi, md1 /boot, md2 the root's LUKS volume (dm-0) under the volume group system
# (dm-1, mounted at /), and md127 the LUKS volume of vms (dm-2). The arrays are not found
# by these names in the script: the names are only what the sysfs of the host says.
healthy() {
  local a=${1:-sda} b=${2:-sdb} n id
  {
    echo "firmware bios"
    echo "drive $h1 $a"
    echo "drive $h2 $b"
    for id in "$h1:$a" "$h2:$b"; do
      echo "boot440 ${id%%:*} 1 5000"
      echo "biosboot ${id%%:*} ${id##*:}4 5000 512"
      echo "coreimage ${id%%:*} 161 $core"
    done
    echo "mount / dm-1"
    echo "mount /boot md1"
    echo "mount /boot/efi md0"
    echo "pv system dm-0"
    echo "pv vms dm-2"
    for n in "$a" "$b"; do
      for p in 1 2 3 4 5; do echo "part $n$p $n"; done
    done
    echo "slave dm-0 md2"
    echo "slave dm-1 dm-0"
    echo "slave dm-2 md127"
    local m=0
    for pair in md0:1 md1:2 md2:3 md127:5; do
      for n in "$a" "$b"; do
        echo "slave ${pair%%:*} $n${pair##*:}"
        echo "member ${pair%%:*} $n${pair##*:} in_sync"
      done
      m=$((m + 1))
      echo "md ${pair%%:*} level=raid1 disks=2 degraded=0 state=clean action=idle uuid=00000000:0000000$m:00000000:00000000"
    done
    echo "conf ARRAY /dev/md/0 metadata=1.0 UUID=00000000:00000001:00000000:00000000"
    echo "conf ARRAY /dev/md/1 metadata=1.2 UUID=00000000:00000002:00000000:00000000"
    echo "conf ARRAY /dev/md/2 metadata=1.2 UUID=00000000:00000003:00000000:00000000"
    echo "conf ARRAY /dev/md/vms metadata=1.2 UUID=00000000:00000004:00000000:00000000"
    echo "monitor active"
    echo "end"
  } >"$SCENARIO"
}

# edit <sed expression>...: change the scenario.
edit() { sed -i.bak "$@" "$SCENARIO" && rm -f "$SCENARIO.bak"; }

# without_drive <id> <kernel name>: the drive is gone from the host, and so is each member on it.
without_drive() {
  edit -e "/^slave .* $2[0-9]$/d" -e "/^member .* $2[0-9] /d" -e "/^part $2[0-9] /d" \
    -e "/^boot440 $1 /d" -e "/^biosboot $1 /d" -e "/^coreimage $1 /d" \
    -e "s/degraded=0/degraded=1/" -e "s/^drive $1 .*/drive $1 absent/"
}

# blank_drive <id> <kernel name>: the drive is on the host and holds nothing.
blank_drive() {
  without_drive "$1" "$2"
  edit -e "s/^drive $1 absent/drive $1 $2/"
  echo "boot440 $1 0 0" >>"$SCENARIO"
  echo "biosboot $1 none" >>"$SCENARIO"
}

@test "prints PASS alone when every array is whole and the boot loader is on both drives" {
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$output" = "PASS" ]
}

@test "prints PASS when the drives' kernel names are swapped, since nothing finds a drive by its name" {
  healthy sdb sda
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$output" = "PASS" ]
}

@test "prints PASS on a host with a third array under some other name" {
  edit -e 's/md127/md5/g'
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$output" = "PASS" ]
}

@test "--degraded passes when the second drive is gone from the host" {
  without_drive "$h2" sdb
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a --degraded "$h2"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$output" = "PASS" ]
}

@test "--degraded passes when the drive is on the host and blank" {
  blank_drive "$h2" sdb
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a --degraded "$h2"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$output" = "PASS" ]
}

@test "--degraded checks the boot loader of the other drive only" {
  without_drive "$h2" sdb
  edit "s/^boot440 $h1 1 5000/boot440 $h1 0 5000/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a --degraded "$h2"
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: no boot loader in the first 440 bytes of $h1" ]
}

@test "--degraded fails when the drive still has a member in an array" {
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a --degraded "$h2"
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: array md0 still has the member sdb1 on $h2" ]
}

@test "--degraded fails when the member on the other drive is down too" {
  without_drive "$h2" sdb
  edit 's/^member md1 sda2 in_sync/member md1 sda2 faulty/'
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a --degraded "$h2"
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: member sda2 of md1 on $h1 is faulty, not in_sync" ]
}

@test "without --degraded, a drive gone from the host is named" {
  without_drive "$h2" sdb
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: the drive $h2 is not on the host" ]
}

@test "names the member that is down" {
  edit "s/^member md2 sdb3 in_sync/member md2 sdb3 faulty/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: member sdb3 of md2 on $h2 is faulty, not in_sync" ]
}

@test "names the array that is missing a member" {
  edit -e '/^slave md127 sdb5$/d' -e '/^member md127 sdb5 /d' -e 's/^\(md md127 .*\)degraded=0/\1degraded=1/'
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: array md127 has no member on $h2" ]
}

@test "names an array that is rebuilding" {
  edit "s/^\(md md127 .*\)action=idle/\1action=recover/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: array md127 is busy with recover: wait for it to end" ]
}

@test "names an array that is not RAID1" {
  edit "s/^\(md md1 \)level=raid1/\1level=raid0/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: array md1 is raid0, not raid1" ]
}

@test "names an array that is not running" {
  edit "s/^\(md md2 .*\)state=clean/\1state=inactive/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: array md2 is inactive, not running" ]
}

@test "names a root that is not on a mirror" {
  edit -e 's/^slave dm-0 md2$/slave dm-0 sda3/'
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: / does not sit on a mirror: it sits on sda3" ]
}

@test "names a /boot that sits on another array" {
  edit 's/^mount \/boot md1/mount \/boot md9/'
  {
    echo "md md9 level=raid1 disks=2 degraded=0 state=clean action=idle uuid=x"
    echo "slave md9 sdc1"
    echo "part sdc1 sdc"
  } >>"$SCENARIO"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: /boot sits on md9, which is not an array of the system drives" ]
}

@test "names a volume group that is not on the arrays" {
  edit 's/^pv vms dm-2/pv vms sda5/'
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: the volume group vms does not sit on a mirror: it sits on sda5" ]
}

@test "names a volume group that has no physical volume" {
  edit '/^pv vms /d'
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: the volume group vms has no physical volume" ]
}

@test "names the drive that has no boot loader in its first sector" {
  edit "s/^boot440 $h2 1 5000/boot440 $h2 0 5000/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: no boot loader in the first 440 bytes of $h2" ]
}

@test "names the drive whose BIOS boot partition is empty" {
  edit "s/^biosboot $h2 sdb4 5000 512/biosboot $h2 sdb4 5000 0/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: the BIOS boot partition of $h2 holds no GRUB core image" ]
}

@test "names the drive that has no BIOS boot partition" {
  edit "s/^biosboot $h2 .*/biosboot $h2 none/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: the drive $h2 has no BIOS boot partition" ]
}

@test "names the drive whose core image is not the one on the first drive" {
  edit "s/^coreimage $h2 161 .*/coreimage $h2 161 $stale/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: the core image of $h2 differs from the one on $h1" ]
}

@test "names the drive whose core image names no sectors after its first" {
  edit "s/^coreimage $h2 161 /coreimage $h2 0 /"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: the BIOS boot partition of $h2 holds no GRUB core image" ]
}

@test "names the drive whose core image could not be read" {
  edit "s/^coreimage $h2 161 .*/coreimage $h2 ? /"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: cannot read the core image of $h2" ]
}

@test "--degraded compares no core image when one drive is left" {
  without_drive "$h2" sdb
  edit "s/^coreimage $h1 161 .*/coreimage $h1 161 $stale/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a --degraded "$h2"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$output" = "PASS" ]
}

@test "prints PASS when the drives' boot code and BIOS boot partitions sit at different sectors, each being valid on its own" {
  edit -e "s/^boot440 $h2 1 5000/boot440 $h2 3 7777/" -e "s/^biosboot $h2 sdb4 5000 512/biosboot $h2 sdb4 7777 99/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$output" = "PASS" ]
}

@test "names a boot code whose core image is not at the start of its own BIOS boot partition" {
  edit "s/^boot440 $h2 1 5000/boot440 $h2 1 5000000/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: the boot code of $h2 looks for its core image at sector 5000000, and its BIOS boot partition sdb4 starts at sector 5000" ]
}

@test "names a boot code that has no GRUB marker even when its bytes are not zero" {
  edit "s/^boot440 $h1 1 5000/boot440 $h1 0 5000/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: no boot loader in the first 440 bytes of $h1" ]
}

@test "a boot code count that is not a number fails, naming it, and is never evaluated" {
  value="id[\$(date>$BATS_TEST_TMPDIR/evaluated)]"
  edit "s|^boot440 $h2 1 5000|boot440 $h2 $value 5000|"
  grep -qF "boot440 $h2 $value 5000" "$SCENARIO"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: cannot read the boot code of $h2: $value is not a number" ]
  [ ! -e "$BATS_TEST_TMPDIR/evaluated" ]
}

@test "a core image count that is not a number fails, naming it, and is never evaluated" {
  value="id[\$(date>$BATS_TEST_TMPDIR/evaluated)]"
  edit "s|^biosboot $h2 sdb4 5000 512|biosboot $h2 sdb4 5000 $value|"
  grep -qF "biosboot $h2 sdb4 5000 $value" "$SCENARIO"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: cannot read the BIOS boot partition of $h2: $value is not a number" ]
  [ ! -e "$BATS_TEST_TMPDIR/evaluated" ]
}

@test "an unreadable value that is a glob character is shown as it is" {
  cd "$fx"
  touch x
  edit "s/^member md2 sdb3 in_sync/member md2 sdb3 ?/"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: member sdb3 of md2 on $h2 is ?, not in_sync" ]
}

@test "names an array that mdadm.conf does not hold" {
  edit '/UUID=00000000:00000004/d'
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: /etc/mdadm.conf does not name the array md127 (UUID 00000000:00000004:00000000:00000000)" ]
}

@test "names a missing mdadm.conf" {
  edit '/^conf /d'
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: /etc/mdadm.conf names no array" ]
}

@test "names mdmonitor when it is not active" {
  edit 's/^monitor active/monitor inactive/'
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: mdmonitor is inactive, not active" ]
}

@test "refuses a host that boots in UEFI mode, which it does not prove" {
  edit 's/^firmware bios/firmware uefi/'
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: mirror-a boots in UEFI mode, and autark8s-prove-mirror proves only a BIOS boot loader" ]
}

@test "fails the way ssh fails when the host is unreachable" {
  touch "$SCENARIO.unreachable"
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: cannot read mirror-a over SSH: ssh: connect to host 192.0.2.7 port 22: Connection timed out" ]
}

@test "fails when the answer is cut short" {
  edit '/^end$/d'
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: the answer of mirror-a was cut short" ]
}

@test "refuses a host whose system is on one drive" {
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" single-a
  [ "$status" -eq 1 ]
  [ "$output" = "single-a's system is not on an array: autark8s-prove-mirror is for a mirrored host" ]
}

@test "refuses a host with no host file" {
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" nope
  [ "$status" -eq 1 ]
  [ "$output" = "no host file for nope: topology/hosts/nope.yaml" ]
}

@test "--degraded takes only a drive of the system array" {
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a --degraded ata-OTHER_123
  [ "$status" -eq 1 ]
  [ "$output" = "ata-OTHER_123 is not a drive of mirror-a's system array system: $h1 $h2" ]
}

@test "--degraded without a drive is a usage error" {
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a --degraded
  [ "$status" -eq 1 ]
  [ "$output" = "usage: autark8s-prove-mirror <host> [--degraded <drive id>]" ]
}

@test "sends one ssh with read commands only" {
  run "$repo/autark8s-tools/bin/autark8s-prove-mirror" mirror-a
  [ "$status" -eq 0 ]
  [ "$(grep -c '^CALL ' "$SSH_LOG")" -eq 1 ]
  grep -q 'root@192.0.2.7' "$SSH_LOG"
  if grep -Eq 'mdadm +(--add|--fail|--remove|--create|--assemble|--stop|--zero|-[afrCAS]( |$))|of=|wipefs|sgdisk|grub2-install|mkfs|rm |tee|cryptsetup (open|luks)|pvcreate|vgchange' "$SSH_LOG"; then
    echo "unexpected match in $SSH_LOG"; return 1
  fi
}
