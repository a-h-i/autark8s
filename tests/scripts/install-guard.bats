#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the install playbook's guard: each renders and edits a scenario from fixtures/install-guard/, then judges it.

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

# use <scenario>: copies a scenario and host-1's declaration; sc, obs and decl edit the scenario, the rendered observation or the declaration with yq.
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
obs() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/obs.json"; }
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

@test "a nonzero exit captured in a scenario refuses, naming the command and the first line of its stderr" {
  use host-1-rescue
  sc '.rc = {"nics": 1}'
  render
  judge
  refused "observation nics failed with exit code 1"
  use host-1-rescue
  sc '.rc = {"pvs": 5} | .stderr = {"pvs": "  Cannot find device\nmore\n"}'
  render
  judge
  refused "observation pvs failed with exit code 5: pvs --reportformat json -o pv_name,vg_name (stderr: Cannot find device)"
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

@test "the probes name every system drive's by-id link to wipefs, in the host file's order" {
  run python3 -I "$guard" --commands "$fx/host-2.declared.json"
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.[] | select(.key == "wipefs") | .cmd' <<<"$output")" = "wipefs --json /dev/disk/by-id/$hdd1 /dev/disk/by-id/$hdd2" ]
}

@test "G4: each system drive of a mirrored host must be on the server as a whole disk" {
  use_mirror
  sc 'del(.drives[strenv(hdd2)])'
  render
  judge
  refused "G4 target: the system drive $hdd2 isn't on the server"
  use_mirror
  sc 'del(.drives[strenv(hdd1)])'
  render
  judge
  refused "G4 target: the system drive $hdd1 isn't on the server"
  use_mirror
  render
  obs '.commands["by-id"].stdout += strenv(hdd2) + "-part9 /dev/sda9\n"'
  decl '.storage.arrays.system.drives[1] = strenv(hdd2) + "-part9" | .hardware_drives[1] = strenv(hdd2) + "-part9"'
  judge
  refused "G4 target: the system drive $hdd2-part9 is /dev/sda9, not a whole disk"
  use_mirror
  render
  decl '.storage.arrays.system.drives[1] = "ata-OTHER"'
  judge
  refused "G4 target: the system drive ata-OTHER isn't in hardware.drives"
}

@test "G4: a system drive too small for the EFI or BIOS boot partition, /boot and the root is refused, on a mirror for each drive" {
  use_mirror
  sc '.drives[strenv(hdd2)].size = 21474836480'
  render
  judge
  refused "G4 target: the system drive $hdd2 holds 20480 MiB, and its partitions need 42242 MiB (boot_gib 1, root_gib 40)"
  [[ "$(errors)" != *"$hdd1 holds"* ]]
  use_mirror
  sc '.firmware = "bios" | .boot_order = null | .drives[strenv(hdd1)].size = 44025511936'
  render
  judge
  refused "G4 target: the system drive $hdd1 holds 41986 MiB, and its partitions need 41987 MiB (boot_gib 1, root_gib 40)"
  use_mirror
  sc '.firmware = "bios" | .boot_order = null | .drives[strenv(hdd1)].size = 44040192000 | .drives[strenv(hdd2)].size = 44040192000'
  render
  judge
  allowed
}

@test "a system array that lists a drive twice is refused" {
  use_mirror
  render
  decl '.storage.arrays.system.drives[1] = strenv(hdd1)'
  judge
  refused "G4 target: the system array system lists the drive $hdd1 twice"
  [ "$(yq -p json '.erases | length' <<<"$output")" = 0 ]
  [ "$(yq -p json '.targets | length' <<<"$output")" = 0 ]
}

@test "a system array with fewer than two drives is refused" {
  use_mirror
  render
  decl '.storage.arrays.system.drives = [strenv(hdd1)]'
  judge
  refused "G4 target: the system array system has 1 drive; a mirror needs two or more"
  [ "$(yq -p json '.erases | length' <<<"$output")" = 0 ]
  use_mirror
  render
  decl '.storage.arrays.system.drives = []'
  judge
  refused "G4 target: the system array system has 0 drives; a mirror needs two or more"
}

@test "a third drive of a mirrored host is erased, and the two system drives are not" {
  use_mirror
  sc '.drives["ata-THIRD"] = {"dev": "/dev/sdc", "size": 5995774345216, "pttype": "gpt", "signatures": [], "children": [{"name": "/dev/sdc1", "fstype": "ext4"}]}'
  render
  decl '.hardware_drives += ["ata-THIRD"]'
  judge
  allowed
  [ "$(yq -p json -o json -I0 '.erases' <<<"$output")" = '[{"id":"ata-THIRD","device":"/dev/sdc"}]' ]
  [ "$(yq -p json '.destroys | join(",")' <<<"$output")" = /dev/sdb,/dev/sda ]
  [[ "$(notes)" == *"erased: ata-THIRD (/dev/sdc): gpt, ext4 on /dev/sdc1"* ]]
  [[ "$(notes)" != *"erased: $hdd1"* && "$(notes)" != *"erased: $hdd2"* ]]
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

@test "G2: the server must run from memory, with the tools the jump needs" {
  use host-1-rescue
  sc '.root = {"source": "/dev/sda1", "fstype": "ext4"}'
  render
  judge
  refused "G2 running system: / is /dev/sda1, a block device: the server must run from memory"
  use host-1-rescue
  sc '.root = {"source": "LiveOS_rootfs", "fstype": "overlay"}'
  render
  judge
  allowed
  use host-1-rescue
  sc '.tools_missing = ["kexec", "cpio"]'
  render
  judge
  refused "G2 running system: kexec isn't on the server" "G2 running system: cpio isn't on the server"
  use host-1-rescue
  sc '.tools_missing = ["kexec"] | .apt = true'
  render
  judge
  allowed
  [[ "$(notes)" == *"kexec isn't on the server: the install adds kexec-tools with apt-get"* ]]
  use host-1-rescue
  sc '.tools_missing = ["kexec", "cpio"] | .apt = true'
  render
  judge
  refused "G2 running system: cpio isn't on the server"
  [[ "$(errors)" != *kexec* ]]
  use host-1-rescue
  render
  obs '.commands.tools.stdout = "kexec\n"'
  judge
  refused "observation tools isn't in its format"
}

@test "facts: the firmware, the uplink's network and the firmware's boot order are read for the kickstart" {
  use host-1-rescue
  render
  judge
  allowed
  [ "$(yq -p json -o json -I0 '.facts' <<<"$output")" = '{"firmware":"uefi","uplink":{"name":"eth0","mac":"00:00:5e:00:53:01","address":"198.51.100.70","prefix":26,"netmask":"255.255.255.192","gateway":"198.51.100.65","dns":["192.0.2.53","192.0.2.54"]},"boot_order":["0004","0002"]}' ]
  use host-1-rescue
  sc '.firmware = "bios" | .boot_order = null'
  render
  judge
  allowed
  [ "$(yq -p json -o json -I0 '.facts | [.firmware, .boot_order]' <<<"$output")" = '["bios",[]]' ]
  use host-1-rescue
  sc '.boot_order = [1, 256, 4660]'
  render
  judge
  [ "$(yq -p json -o json -I0 '.facts.boot_order' <<<"$output")" = '["0001","0100","1234"]' ]
  use host-1-rescue
  sc '.firmware = "openfirmware"'
  render
  judge
  refused "observation firmware isn't in its format"
  use host-1-rescue
  render
  obs '.commands.bootorder.stdout = " 07 00 00 00 04\n"'
  judge
  refused "observation bootorder isn't in its format"
  use host-1-rescue
  render
  obs '.commands.bootorder.stdout = " 07 00 zz 00\n"'
  judge
  refused "observation bootorder isn't in its format"
}

@test "G3: the uplink needs a default route and a resolver the installer can reach" {
  use host-1-rescue
  sc '.gateway = null'
  render
  judge
  refused "G3 hardware: no default route goes through eth0"
  use host-1-rescue
  render
  obs '.commands.route.stdout = "[{\"dst\":\"default\",\"gateway\":\"198.51.100.65\",\"dev\":\"eth9\"}]"'
  judge
  refused "G3 hardware: no default route goes through eth0"
  use host-1-rescue
  sc '.resolvers = ["127.0.0.53"]'
  render
  judge
  refused "G3 hardware: /etc/resolv.conf names no resolver the installer could reach: set install_nameservers"
  use host-1-rescue
  sc '.resolvers = ["127.0.0.53"]'
  render
  decl '.nameservers = ["192.0.2.9"]'
  judge
  allowed
  [ "$(yq -p json -o json -I0 '.facts.uplink.dns' <<<"$output")" = '["192.0.2.9"]' ]
  use host-1-rescue
  sc '.resolvers = ["127.0.0.53"]'
  render
  decl '.project_nameservers = ["192.0.2.53", "192.0.2.54"]'
  judge
  allowed
  [ "$(yq -p json -o json -I0 '.facts.uplink.dns' <<<"$output")" = '["192.0.2.53","192.0.2.54"]' ]
  [[ "$(notes)" == *"the running system names no resolver the installer could reach: it gets the host's own, 192.0.2.53 and 192.0.2.54"* ]]
  use host-1-rescue
  render
  decl '.project_nameservers = ["192.0.2.99"]'
  judge
  allowed
  [ "$(yq -p json -o json -I0 '.facts.uplink.dns' <<<"$output")" = '["192.0.2.53","192.0.2.54"]' ]
}

@test "G3: the drives must be exactly the host file's, by their by-id names" {
  use host-1-rescue
  sc 'del(.drives[strenv(drive_b)])'
  render
  judge
  refused "G3 hardware: the drive $drive_b isn't on the server"
  use host-1-rescue
  sc '.other_disks = [{"name": "/dev/sda", "size": 2000398934016}]'
  render
  judge
  refused "G3 hardware: the disk /dev/sda isn't in the host file's hardware.drives"
  use host-1-rescue
  sc '.other_disks = [{"name": "/dev/zram0", "size": 4294967296, "mounts": ["[SWAP]"]}]'
  render
  judge
  allowed
  use host-1-rescue
  render
  obs '.commands["by-id"].stdout |= sub(strenv(drive_b) + " /dev/nvme0n1", strenv(drive_b) + " /dev/nvme1n1")'
  judge
  refused "G3 hardware: the drives $drive_a and $drive_b are both /dev/nvme1n1"
}

@test "G3: exactly one physical NIC has the uplink MAC, and it holds the host's address" {
  use host-1-rescue
  sc '.nics[0].mac = "00:00:5e:00:53:0a"'
  render
  judge
  refused "G3 hardware: no physical NIC has the permanent MAC 00:00:5e:00:53:01"
  use host-1-rescue
  sc '.nics += [{"name": "eth1", "mac": "00:00:5e:00:53:01", "addrs": []}]'
  render
  judge
  refused "G3 hardware: 2 physical NICs have the permanent MAC 00:00:5e:00:53:01: eth0, eth1"
  use host-1-rescue
  sc '.nics[0].addrs = ["10.0.0.5/24"]'
  render
  judge
  refused "G3 hardware: eth0 doesn't hold the host's address 198.51.100.70"
  use host-1-rescue
  sc '.nics[0].physical = false | .nics += [{"name": "eth1", "mac": "00:00:5e:00:53:02", "addrs": []}]'
  render
  judge
  refused "G3 hardware: no physical NIC has the permanent MAC 00:00:5e:00:53:01"
  use host-1-rescue
  sc '.nics[0].mac = "02:00:00:00:00:09" | .nics[0].perm_mac = "00:00:5E:00:53:01"'
  render
  judge
  allowed
}

@test "G4: the target must be the declared system drive, a whole disk" {
  use host-1-rescue
  render
  decl '.storage.system.on = "nvme-OTHER"'
  judge
  refused "G4 target: the system drive nvme-OTHER isn't in hardware.drives"
  use host-1-rescue
  render
  obs '.commands["by-id"].stdout += strenv(drive_a) + "-part9 /dev/nvme1n1p9\n"'
  decl '.storage.system.on = strenv(drive_a) + "-part9" | .hardware_drives += [strenv(drive_a) + "-part9"]'
  judge
  refused "G4 target: the system drive $drive_a-part9 is /dev/nvme1n1p9, not a whole disk"
}

@test "G4: an encrypted root needs luks_passphrase, valid; an unencrypted one ignores it with a note" {
  use host-1-rescue
  render
  decl '.has_passphrase = false | .passphrase_errors = []'
  judge
  refused "G4 target: the root is encrypted and luks_passphrase isn't set"
  use host-1-rescue
  render
  decl '.passphrase_errors = ["is shorter than 20 characters", "has a line break"]'
  judge
  refused "G4 target: luks_passphrase is shorter than 20 characters" "G4 target: luks_passphrase has a line break"
  use host-1-rescue
  render
  decl '.storage.system.encrypted = false | .passphrase_errors = ["has a line break"]'
  judge
  allowed
  [[ "$(notes)" == *"luks_passphrase is set and not used: the root isn't encrypted"* ]]
}

@test "G5: a mount from a host drive or a VM process refuses; a mount on another device doesn't" {
  use host-1-rescue-with-signatures
  sc '.drives[strenv(drive_b)].children[0].mounts = ["/mnt"]'
  render
  judge
  refused "G5 running: /dev/nvme0n1p1 is mounted at /mnt"
  use host-1-rescue
  sc '.processes = ["qemu-kvm", "qemu-kvm", "libvirtd"]'
  render
  judge
  refused "G5 running: libvirtd, qemu-kvm run"
  use host-1-rescue
  sc '.other_disks = [{"name": "/dev/loop0", "type": "loop", "size": 3145728, "mounts": ["/run/rootfsbase"]}]'
  render
  judge
  allowed
}

@test "every observation blanked, failed or missing refuses, naming its command" {
  use host-1-rescue
  render
  cp "$BATS_TEST_TMPDIR/obs.json" "$BATS_TEST_TMPDIR/good.json"
  keys=$(python3 -I "$guard" --keys)
  [ "$(wc -l <<<"$keys")" -eq 13 ]
  for key in $keys; do
    for edit in blank rc1 rc127 drop; do
      cp "$BATS_TEST_TMPDIR/good.json" "$BATS_TEST_TMPDIR/obs.json"
      case $edit in
        blank) K=$key obs '.commands[strenv(K)] = {"rc": 0, "stdout": ""}' ;;
        rc1)
          [[ $key == processes ]] && continue
          K=$key obs '.commands[strenv(K)] = {"rc": 1, "stdout": ""}'
          ;;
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

@test "processes that the probe doesn't find are none, and the guard holds" {
  use host-1-rescue
  render
  obs '.commands.processes = {"rc": 1, "stdout": ""}'
  judge
  allowed
}

@test "output in a broken format refuses, naming the command" {
  for key in lsblk addr route wipefs pvs; do
    for bad in '{not json' '{}' '[]' '"text"'; do
      [[ ($key == addr || $key == route) && $bad == '[]' ]] && continue
      [[ $key == route && $bad == '{}' ]] && continue
      use host-1-rescue
      render
      K=$key B=$bad obs '.commands[strenv(K)].stdout = strenv(B)'
      judge
      refused "observation $key isn't in its format"
    done
  done
  use host-1-rescue
  render
  obs '.commands.addr.stdout = "[]"'
  judge
  refused "G3 hardware: no physical NIC has the permanent MAC 00:00:5e:00:53:01"
  use host-1-rescue
  render
  obs '.commands.route.stdout = "{}"'
  judge
  refused "observation route isn't in its format"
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

@test "passphrase rules: exactly one line, no CR or NUL, at least 20 characters; the value is never printed" {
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
