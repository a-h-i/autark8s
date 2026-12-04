#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for ansible/playbooks/install.yml in a TEST-NET fixture repo, with a stub ssh answering from scenarios and a stub Robot.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  gfx=$repo/tests/scripts/fixtures/install-guard
  # The repo's pinned tools stay on PATH when HOME moves to the test's folder.
  if command -v mise >/dev/null 2>&1; then eval "$(mise -C "$repo" env -s bash 2>/dev/null)" || true; fi
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx"
  cp -r "$repo/scripts" "$repo/topology" "$fx/"
  mkdir -p "$fx/ansible"
  (cd "$repo/ansible" && tar --exclude=./collections --exclude='*.sops.yaml' -cf - .) | tar -C "$fx/ansible" -xf -
  ln -s "$repo/ansible/collections" "$fx/ansible/collections"
  mkdir -p "$fx/ansible/inventory/host_vars"
  # TEST-NET addresses (RFC 5737): no real server answers, even without the stub.
  local n=10 f
  for f in "$fx"/topology/hosts/*.yaml; do
    A=192.0.2.$n yq -i '.address = strenv(A) | .libvirt_uri = "qemu+ssh://root@" + strenv(A) + "/system"' "$f"
    n=$((n + 1))
  done
  yq -i '.provider_id = 1234567' "$fx/topology/hosts/host-1.yaml"
  addr1=$(yq '.address' "$fx/topology/hosts/host-1.yaml")
  addr2=$(yq '.address' "$fx/topology/hosts/host-2.yaml")

  export HOME=$BATS_TEST_TMPDIR/home TMPDIR=$BATS_TEST_TMPDIR/tmp
  mkdir -p "$HOME/.ssh" "$TMPDIR"
  printf 'operator-known-hosts-line\n' > "$HOME/.ssh/known_hosts"
  export ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/ansible-tmp
  unset ANSIBLE_CONFIG ANSIBLE_INVENTORY ANSIBLE_LOG_PATH
  export ANSIBLE_FORCE_COLOR=0 ANSIBLE_NOCOLOR=1

  stubs=$BATS_TEST_TMPDIR/stubs
  log=$BATS_TEST_TMPDIR/log
  mkdir -p "$stubs" "$log"
  export STUB_LOG=$log STUB_SSH=unreachable
  cat > "$stubs/ssh" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$STUB_LOG/ssh"
case $STUB_SSH in
  local) exec /bin/sh -c "${@: -1}" ;;
  scenario)
    # A pty (-tt) merges the remote's stderr into its stdout, as a real ssh does.
    if [[ " $* " == *" -tt "* ]]; then exec python3 -I "$STUB_ANSWER" "$STUB_OBSERVED" "$STUB_COMMANDS" "${@: -1}" 2>&1; fi
    exec python3 -I "$STUB_ANSWER" "$STUB_OBSERVED" "$STUB_COMMANDS" "${@: -1}" ;;
  *) echo "ssh: connect to host port 22: Network is unreachable" >&2; exit 255 ;;
esac
EOF
  for t in scp sftp installimage; do
    printf '#!/usr/bin/env bash\nprintf "%%s\\n" "$*" >> "$STUB_LOG/%s"\nexit 1\n' "$t" > "$stubs/$t"
  done
  chmod +x "$stubs"/*
  export PATH=$stubs:$PATH

  # scripts/robot: host status answers from a fixture; everything else is the real script.
  mv "$fx/scripts/robot" "$fx/scripts/robot.real"
  cat > "$fx/scripts/robot" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$STUB_LOG/robot"
if [[ "$1 $2" == "host status" ]]; then
  cat "$STUB_ROBOT_STATUS"
  exit "${STUB_ROBOT_RC:-0}"
fi
exec "$(dirname "$0")/robot.real" "$@"
EOF
  chmod +x "$fx/scripts/robot"
  export STUB_ROBOT_STATUS=$BATS_TEST_TMPDIR/robot-status
  printf 'HOST          host-1\n' > "$STUB_ROBOT_STATUS"

  # The scenario stub answers each observation command exactly as the play sends it, and refuses anything else.
  export STUB_ANSWER=$BATS_TEST_TMPDIR/answer.py STUB_OBSERVED=$BATS_TEST_TMPDIR/obs.json STUB_COMMANDS=$BATS_TEST_TMPDIR/commands.json
  cat > "$STUB_ANSWER" <<'EOF'
import json, os, sys
observed, commands, cmd = json.load(open(sys.argv[1]))["commands"], json.load(open(sys.argv[2])), sys.argv[3]
for c in commands:
    if c["cmd"] == cmd:
        out = observed[c["key"]]
        sys.stderr.write(out.get("stderr", ""))
        sys.stderr.flush()
        sys.stdout.write(out["stdout"])
        sys.exit(out["rc"])
with open(os.path.join(os.environ["STUB_LOG"], "ssh-unexpected"), "a") as f:
    f.write(cmd + "\n")
sys.exit(255)
EOF
}

# scenario <name> [yq expression]: the stub ssh and stub Robot answer from this rendered scenario for the fixture host-1.
scenario() {
  cp "$gfx/$1.json" "$BATS_TEST_TMPDIR/sc.json"
  A=$addr1 yq -i -p json -o json '.robot.address = strenv(A) | .nics[0].addrs = [strenv(A) + "/26"]' "$BATS_TEST_TMPDIR/sc.json"
  [ -z "${2:-}" ] || yq -i -p json -o json "$2" "$BATS_TEST_TMPDIR/sc.json"
  python3 -I "$gfx/render.py" "$BATS_TEST_TMPDIR/sc.json" > "$STUB_OBSERVED"
  python3 -I "$repo/ansible/roles/install/filter_plugins/install_guard.py" --commands "$gfx/host-1.declared.json" > "$STUB_COMMANDS"
  yq -p json -o yaml '.commands.robot.stdout' "$STUB_OBSERVED" > "$STUB_ROBOT_STATUS"
  export STUB_SSH=scenario
}

# scenario_mirror: the stub ssh and stub Robot answer from the rendered host-2-rescue scenario, and the fixture repo's host-2
# becomes the mirrored host of host-2.declared.json: its system on an array of two HDDs.
scenario_mirror() {
  local host=host-2 file=$fx/topology/hosts/host-2.yaml
  addr_mirror=192.0.2.50
  cp "$fx/topology/hosts/host-1.yaml" "$file"
  A=$addr_mirror yq -i '.name = "host-2" | .provider_id = 2345678 | .address = strenv(A)
    | .libvirt_uri = "qemu+ssh://root@" + strenv(A) + "/system" | .hardware.uplink.mac = "00:00:5e:00:53:02"
    | .hardware.drives = [] | del(.storage)' "$file"
  yq -p json -o yaml '{"storage": .storage, "hardware": {"drives": [.hardware_drives[] | {"id": ., "capacity_gib": 5589, "type": "hdd", "model": "HDD"}]}}' \
    "$gfx/host-2.declared.json" > "$BATS_TEST_TMPDIR/mirror-parts.yaml"
  P=$BATS_TEST_TMPDIR/mirror-parts.yaml yq -i '. *= load(strenv(P))' "$file"
  cp "$gfx/host-2-rescue.json" "$BATS_TEST_TMPDIR/sc.json"
  A=$addr_mirror yq -i -p json -o json '.robot.address = strenv(A) | .nics[0].addrs = [strenv(A) + "/26"]' "$BATS_TEST_TMPDIR/sc.json"
  python3 -I "$gfx/render.py" "$BATS_TEST_TMPDIR/sc.json" > "$STUB_OBSERVED"
  python3 -I "$repo/ansible/roles/install/filter_plugins/install_guard.py" --commands "$gfx/host-2.declared.json" > "$STUB_COMMANDS"
  yq -p json -o yaml '.commands.robot.stdout' "$STUB_OBSERVED" > "$STUB_ROBOT_STATUS"
  printf 'luks_passphrase: correct-horse-battery-staple\n' > "$fx/ansible/inventory/host_vars/$host.yml"
  export STUB_SSH=scenario
}

# passphrase <value>: the fixture host-1's luks_passphrase, as a plain host variable.
passphrase() {
  V=$1 yq -n -o yaml '.luks_passphrase = strenv(V)' > "$fx/ansible/inventory/host_vars/host-1.yml"
}

# snapshot: every file under HOME except Ansible's own folder, with its checksum.
snapshot() { (cd "$HOME" && find . -path ./.ansible -prune -o -type f -print0 | sort -z | xargs -0 -r sha256sum); }

# play <args>...: runs the real install playbook from the fixture's ansible/.
play() {
  cd "$fx/ansible"
  run ansible-playbook playbooks/install.yml "$@"
  cd - >/dev/null
}

# untouched: no ssh connection was attempted, and Robot was never asked.
untouched() {
  if [ -s "$log/ssh" ]; then echo "ssh was called:"; cat "$log/ssh"; return 1; fi
  if [ -s "$log/robot" ]; then echo "robot was called:"; cat "$log/robot"; return 1; fi
}

# refused_names <text>: the run failed on the names check with this text, before any connection.
refused_names() {
  [ "$status" -ne 0 ] || { echo "the run passed"; echo "$output"; return 1; }
  [[ "$output" == *"$1"* ]] || { echo "expected: $1"; echo "$output"; return 1; }
  [[ "$output" == *"G1 names"* ]] || { echo "not refused by G1"; echo "$output"; return 1; }
  untouched
}

# nothing_destructive: no install task started, and installimage was never called.
nothing_destructive() {
  if [[ $output == *"TASK [install : Refuse unless the names check and the guard held in this run]"* ]]; then
    echo "a task past the guard ran:"; echo "$output"; return 1
  fi
  if [ -s "$log/installimage" ]; then echo "installimage was called"; return 1; fi
}

@test "names: no install_host and no limit refuses before any connection" {
  play
  refused_names "install_host isn't set"
}

@test "limit: --limit alone, without install_host, refuses before any connection" {
  play --limit host-1
  refused_names "install_host isn't set"
}

@test "names: a pattern or a list as install_host refuses before any connection" {
  play -e 'install_host=*' -e 'erase_confirmed=*'
  refused_names "install_host '*' isn't a host name"
  play -e install_host=host-1,host-2 -e erase_confirmed=host-1,host-2
  refused_names "isn't a host name"
  play -e 'install_host=host-*' -e 'erase_confirmed=host-*' --check
  refused_names "isn't a host name"
}

@test "limit: install_host outside the limit refuses before any connection" {
  play -e install_host=host-1 -e erase_confirmed=host-1 --limit host-2
  refused_names "install_host host-1 isn't a host in this play"
}

@test "limit: a limit of more than the named host refuses before any connection" {
  play -e install_host=host-1 -e erase_confirmed=host-1 --limit host-1,host-2
  refused_names "--limit host-1,host-2 isn't the host's name"
  play -e install_host=host-1 -e erase_confirmed=host-1 --limit hosts
  refused_names "--limit hosts isn't the host's name"
}

@test "names: a host not in the inventory refuses before any connection" {
  play -e install_host=host-nope-1 -e erase_confirmed=host-nope-1
  refused_names "install_host host-nope-1 isn't a host in this play"
}

@test "names: a real run needs erase_confirmed, and it must be install_host" {
  play -e install_host=host-1
  refused_names "add -e erase_confirmed=host-1"
  play -e install_host=host-1 -e erase_confirmed=host-2
  refused_names "erase_confirmed host-2 isn't install_host host-1"
  play -e install_host=host-1 -e erase_confirmed=host-2 --check
  refused_names "erase_confirmed host-2 isn't install_host host-1"
}

@test "limit: --limit and both names on the one host pass the names check, and an unreachable host goes no further" {
  play --limit host-1 -e install_host=host-1 -e erase_confirmed=host-1
  [ "$status" -ne 0 ]
  [[ "$output" == *"UNREACHABLE"* ]]
  [[ "$output" == *"observation hostname failed with exit code 255: hostname"* ]]
  [[ "$output" == *"Nothing was changed."* ]]
  grep -q "$addr1" "$log/ssh"
  nothing_destructive
}

@test "names: the dry run needs only install_host, and other hosts leave before any connection" {
  play -e install_host=host-1 --check
  [ "$status" -ne 0 ]
  [[ "$output" == *"UNREACHABLE"* ]]
  grep -q "$addr1" "$log/ssh"
  if grep -v "$addr1" "$log/ssh" | grep -q .; then echo "another host was contacted"; cat "$log/ssh"; return 1; fi
  nothing_destructive
}

@test "the observation trusts the rescue system's key for this run only, never the operator's known_hosts" {
  play -e install_host=host-1 --check
  [[ "$(cat "$log/ssh")" == *"GlobalKnownHostsFile=/dev/null"* ]]
  [[ "$(cat "$log/ssh")" == *"StrictHostKeyChecking=accept-new"* ]]
  if grep -q -- "UserKnownHostsFile=$HOME/.ssh/known_hosts" "$log/ssh"; then echo "used the operator's file"; return 1; fi
  [ "$(cat "$HOME/.ssh/known_hosts")" = operator-known-hosts-line ]
  file=$(grep -o 'UserKnownHostsFile=[^ ]*' "$log/ssh" | head -1 | cut -d= -f2)
  [[ $file == "$TMPDIR"/* ]]
  [ ! -e "$file" ]
}

@test "start-at: starting at the include gathers facts on every host first, then runs the names check" {
  play --start-at-task "Install the named host"
  [ "$status" -ne 0 ]
  [[ "$output" == *"TASK [Gathering Facts]"*"UNREACHABLE"* ]]
  nothing_destructive
  # The stub ssh runs fact gathering on this machine.
  : > "$log/ssh"
  STUB_SSH=local play --start-at-task "Install the named host" --limit host-1 -e install_host=host-2 -e erase_confirmed=host-2 -e ansible_python_interpreter="$(command -v python3)"
  [ "$status" -ne 0 ]
  [[ "$output" == *"G1 names: install_host host-2 isn't a host in this play"* ]]
  [ ! -s "$log/robot" ]
  nothing_destructive
}

@test "start-at: naming a task inside the include runs nothing, on any host" {
  for task in "Run installimage" "Copy the passphrase to the rescue system" "Observe the server, read only" "Refuse before any change"; do
    : > "$log/ssh"
    play --start-at-task "$task" -e install_host=host-1 -e erase_confirmed=host-1
    [[ "$output" == *"No matching task \"$task\" found. Note: --start-at-task can only follow static includes."* ]]
    nothing_destructive
    untouched
  done
}

@test "tags: --tags skips the whole include; --skip-tags runs it whole, names check first" {
  play --tags x -e install_host=host-1 -e erase_confirmed=host-1
  untouched
  nothing_destructive
  play --skip-tags always
  refused_names "install_host isn't set"
  play --tags untagged
  refused_names "install_host isn't set"
  play --tags all --skip-tags x
  refused_names "install_host isn't set"
}

@test "check changes nothing: the dry run reads the server, prints the plan, and writes nothing" {
  scenario host-1-rescue-with-signatures
  passphrase correct-horse-battery-staple
  before=$(snapshot)
  play -e install_host=host-1 --check
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [ "$(snapshot)" = "$before" ]
  [ ! -s "$log/ssh-unexpected" ] || { echo "unexpected remote commands:"; cat "$log/ssh-unexpected"; return 1; }
  [ "$(wc -l < "$log/ssh")" -eq "$(yq -p json 'length' "$STUB_COMMANDS")" ]
  for t in installimage scp sftp; do [ ! -s "$log/$t" ] || { echo "$t was called"; return 1; }; done
  [ "$(grep -c 'host status host-1 --no-ssh' "$log/robot")" -eq 1 ]
  grep -q 'host installimage host-1 --device /dev/nvme1n1' "$log/robot"
  [[ "$output" == *'"device": "/dev/nvme1n1"'* ]]
  [[ "$output" == *'"# DRIVE1 is /dev/disk/by-id/nvme-EXAMPLE_NVME_960GB_S0000001"'* ]]
  [[ "$output" == *'"DRIVE1 /dev/nvme1n1"'* ]]
  [[ "$output" == *'"PART lvm system 40G crypt"'* ]]
  [[ "$output" == *'"CRYPTPASSWORD <from luks_passphrase, not shown>"'* ]]
  [[ "$output" == *"listed by the clusters: ci, observability"* ]]
  [[ "$output" == *"signature on the system drive: LVM2_member on /dev/nvme1n1p3"* ]]
  [[ "$output" == *"volume group system on /dev/nvme1n1p3: destroyed"* ]]
  [[ "$output" == *"vms is declared on this drive: what it holds now is erased, and the storage role makes vms after the install"* ]]
  [[ "$output" == *"erased: nvme-EXAMPLE_NVME_960GB_S0000002 (/dev/nvme0n1)"* ]]
  [[ "$output" == *"Dry run: nothing was changed."* ]]
  [[ "$output" != *"correct-horse-battery-staple"* ]]
  nothing_destructive
}

@test "the dry run prints every refusal together, for a running host named twice" {
  scenario host-1-installed
  passphrase correct-horse-battery-staple
  play -e install_host=host-1 --check
  [ "$status" -ne 0 ]
  [[ "$output" == *"G2 rescue: the hostname is host-1, not rescue"*"G6 running: virtqemud, qemu-system-x86 run"* ]]
  [[ "$output" == *"Nothing was changed."* ]]
  [ ! -s "$log/ssh-unexpected" ]
  nothing_destructive
}

@test "the dry run refuses a missing or invalid passphrase as the real run does" {
  scenario host-1-rescue
  play -e install_host=host-1 --check
  [ "$status" -ne 0 ]
  [[ "$output" == *"G5 target: the root is encrypted and luks_passphrase isn't set"* ]]
  passphrase "short-PASSWD"
  play -e install_host=host-1 --check
  [ "$status" -ne 0 ]
  [[ "$output" == *"G5 target: luks_passphrase is shorter than 20 characters"* ]]
  [[ "$output" == *"G5 target: luks_passphrase contains PASSWD"* ]]
  [[ "$output" != *"short-PASSWD"* ]]
  passphrase "correct-horse-battery-staple"
  play -e install_host=host-1 -e erase_confirmed=host-1 -e luks_passphrase=short-PASSWD
  [ "$status" -ne 0 ]
  [[ "$output" == *"G5 target: luks_passphrase is shorter than 20 characters"* ]]
  nothing_destructive
}

@test "the dry run refuses on Robot's answer, and when Robot can't be asked" {
  scenario host-1-rescue '.robot.cancelled = true'
  passphrase correct-horse-battery-staple
  play -e install_host=host-1 --check
  [ "$status" -ne 0 ]
  [[ "$output" == *"G4 Robot: server 1234567 is cancelled"* ]]
  STUB_ROBOT_RC=1 play -e install_host=host-1 --check
  [ "$status" -ne 0 ]
  [[ "$output" == *"observation robot failed with exit code 1"* ]]
}

@test "a tool's warning on stderr doesn't refuse the dry run: the observation runs without a pty" {
  scenario host-1-rescue-with-signatures '.stderr = {"pvs": "  WARNING: File descriptor 3 (pipe:[1]) leaked on pvs invocation.\n", "lsblk": "lsblk: warning\n"}'
  passphrase correct-horse-battery-staple
  play -e install_host=host-1 --check
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [[ "$output" == *"volume group system on /dev/nvme1n1p3: destroyed"* ]]
}

@test "the dry run of a mirrored host shows both target drives" {
  scenario_mirror
  play -e install_host=host-2 --check
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [ ! -s "$log/ssh-unexpected" ] || { echo "unexpected remote commands:"; cat "$log/ssh-unexpected"; return 1; }
  grep -q 'host installimage host-2 --device /dev/sdb --device /dev/sda' "$log/robot"
  [[ "$output" == *'"targets"'* ]]
  [[ "$output" == *'"id": "ata-EXAMPLE_HDD_6TB_S0000001"'* ]]
  [[ "$output" == *'"device": "/dev/sdb"'* ]]
  [[ "$output" == *'"id": "ata-EXAMPLE_HDD_6TB_S0000002"'* ]]
  [[ "$output" == *'"device": "/dev/sda"'* ]]
  [[ "$output" == *'"DRIVE1 /dev/sdb"'* ]]
  [[ "$output" == *'"DRIVE2 /dev/sda"'* ]]
  [[ "$output" == *'"SWRAID 1"'* ]]
  [[ "$output" == *'"SWRAIDLEVEL 1"'* ]]
  [[ "$output" == *"vms is declared on these drives: what they hold now is erased, and the storage role makes vms after the install"* ]]
  [[ "$output" != *"erased:"* ]]
  [[ "$output" == *"Dry run: nothing was changed."* ]]
  nothing_destructive
}
