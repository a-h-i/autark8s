#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the install step (apply.yml) and host key step (hostkey.yml), run locally with HOME in the test folder and stubs.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  if command -v mise >/dev/null 2>&1; then eval "$(mise -C "$repo" env -s bash 2>/dev/null)" || true; fi
  export HOME=$BATS_TEST_TMPDIR/home TMPDIR=$BATS_TEST_TMPDIR/tmp
  mkdir -p "$HOME/.ssh" "$TMPDIR"
  export ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/ansible-local ANSIBLE_REMOTE_TEMP=$BATS_TEST_TMPDIR/ansible-remote
  export ANSIBLE_ROLES_PATH=$repo/ansible/roles ANSIBLE_PIPELINING=True ANSIBLE_NOCOLOR=1
  export ANSIBLE_LOG_PATH=$BATS_TEST_TMPDIR/ansible.log ANSIBLE_ASYNC_DIR=$HOME/.ansible_async
  unset ANSIBLE_CONFIG
  sentinel=Sentinel-7f3a9c1e-not-a-real-passphrase
  drive=nvme-EXAMPLE_NVME_960GB_S0000001
  host=host-1
  # The account's own home, from the user database (getent has no macOS twin).
  real_home=$(python3 -I -c 'import os, pwd; print(pwd.getpwuid(os.getuid()).pw_dir)')
  [ -d "$real_home" ] || { echo "can't find the account's home folder: '$real_home'"; return 1; }
  real_before=$(home_files "$real_home")
  other=nvme-EXAMPLE_NVME_960GB_S0000002
  # The second drive of a system array, in the tests that install on one.
  second=ata-EXAMPLE_HDD_6TB_S0000002
  export drive other second STUB_OTHER_DEVICE=/dev/nvme0n1 STUB_SECOND_DEVICE=/dev/sda

  stubs=$BATS_TEST_TMPDIR/stubs
  log=$BATS_TEST_TMPDIR/log
  mkdir -p "$stubs" "$log"
  export STUB_LOG=$log STUB_INSTALL=ok STUB_DEVICE=/dev/nvme1n1
  hostkey="ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIN3dGBGfFj4HILPLou26UHsH/13snAQzfi5GJ8skmjCt"
  export STUB_HOSTKEY=$hostkey
  # installimage: prints its config, the passphrase on a line without CRYPTPASSWORD, the marker and the end line.
  cat > "$stubs/installimage" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$STUB_LOG/installimage"
echo installimage >> "$STUB_LOG/order"
conf=${@: -1}
rm -f "$HOME/postinstall_debug.txt"
echo "Found AUTOSETUP file '/autosetup'"
grep -v '^#' "$conf"
pass=$(sed -n 's/^CRYPTPASSWORD //p' "$conf")
printf 'lines %s sha %s\n' "$(grep -c '^CRYPTPASSWORD' "$conf")" "$(printf '%s' "$pass" | sha256sum | cut -d' ' -f1)" >> "$STUB_LOG/installimage-pass"
[ -z "$pass" ] || echo "cryptsetup luksFormat with $pass"
echo "Installing the image: done"
case $STUB_INSTALL in
  fail) echo "Installing the bootloader: failed"; exit 1 ;;
  hang) sleep 60 ;;
  kill) kill -9 $$ ;;
  nomarker) ;;
  twice) printf 'AUTARK8S-HOSTKEY %s\n' "$STUB_HOSTKEY" "$STUB_HOSTKEY" >> "$HOME/postinstall_debug.txt" ;;
  *) printf 'done\nAUTARK8S-HOSTKEY %s\n' "$STUB_HOSTKEY" >> "$HOME/postinstall_debug.txt" ;;
esac
[[ $STUB_INSTALL == noend ]] && exit 0
echo "                  INSTALLATION COMPLETE"
[[ $STUB_INSTALL != failend ]] || exit 2
EOF
  cat > "$stubs/readlink" <<'EOF'
#!/usr/bin/env bash
if [[ ${@: -1} == /dev/disk/by-id/$other ]]; then echo "$STUB_OTHER_DEVICE"; exit; fi
if [[ ${@: -1} == /dev/disk/by-id/$second ]]; then echo "$STUB_SECOND_DEVICE"; exit; fi
if [[ ${@: -1} == /dev/disk/by-id/* ]]; then echo "$STUB_DEVICE"; exit; fi
exec /usr/bin/readlink "$@"
EOF
  # timeout: installimage's 1800 s becomes STUB_TIMEOUT, 60 s unless a test that hangs it sets less.
  cat > "$stubs/timeout" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$STUB_LOG/timeout"
[[ $1 == 1800 ]] && shift && set -- "${STUB_TIMEOUT:-60}" "$@"
exec /usr/bin/timeout "$@"
EOF
  # The erase's tools log each call in order; lsblk lists the drive and one partition.
  for t in mdadm vgchange wipefs sgdisk; do
    printf '#!/usr/bin/env bash\nprintf "%%s %%s\\n" %s "$*" >> "$STUB_LOG/order"\n' "$t" > "$stubs/$t"
  done
  printf '#!/usr/bin/env bash\necho "${@: -1}"; echo "${@: -1}p1"\n' > "$stubs/lsblk"
  for t in reboot shutdown systemctl; do
    printf '#!/usr/bin/env bash\nprintf "%%s\\n" "$*" >> "$STUB_LOG/%s"\nexit 1\n' "$t" > "$stubs/$t"
  done
  cat > "$stubs/ssh-keyscan" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$STUB_LOG/ssh-keyscan"
echo "${@: -1} $STUB_SCANNED_KEY"
EOF
  chmod +x "$stubs"/*
  export PATH=$stubs:$PATH

  inv=$BATS_TEST_TMPDIR/inventory
  mkdir -p "$inv/host_vars"
  printf '%s ansible_connection=local ansible_host=192.0.2.11 ansible_python_interpreter=%s\n' "$host" "$(command -v python3)" > "$inv/hosts"
  encrypted true
  cat > "$BATS_TEST_TMPDIR/vars.yml" <<EOF
install_host: $host
erase_confirmed: $host
install_verdict: { ok: true, errors: [], targets: [{ id: $drive, device: /dev/nvme1n1 }], erases: [] }
install_config:
  stdout: |-
    # installimage config for $host
    # DRIVE1 is /dev/disk/by-id/$drive
    DRIVE1 /dev/nvme1n1
    HOSTNAME $host
    PART lvm system 40G crypt
    IMAGE /root/.oldroot/nfs/images/Alma-1002-amd64-base.tar.zst
EOF
  cat > "$BATS_TEST_TMPDIR/play.yml" <<'EOF'
- name: Install
  hosts: all
  gather_facts: false
  tasks:
    - name: Run the install step
      ansible.builtin.include_role:
        name: install
        tasks_from: apply
EOF
}

# encrypted <true|false>: the host's storage block and, when encrypted, the sentinel passphrase as a host variable.
encrypted() {
  if [ "$1" = true ]; then
    printf 'storage: { system: { on: %s, encrypted: true } }\nluks_passphrase: %s\n' "$drive" "$sentinel" > "$inv/host_vars/$host.yml"
  else
    printf 'storage: { system: { on: %s, encrypted: false } }\n' "$drive" > "$inv/host_vars/$host.yml"
  fi
}

# install [args]: runs the install step; $output is Ansible's.
install() {
  run ansible-playbook -i "$inv/hosts" "$BATS_TEST_TMPDIR/play.yml" -e "@$BATS_TEST_TMPDIR/vars.yml" -e install_poll=1 "$@"
}

# no_secret_left: the sentinel is in no Ansible output, log or file this test made, except its own host_vars.
no_secret_left() {
  if [[ $output == *"$sentinel"* ]]; then echo "the passphrase is in Ansible's output"; return 1; fi
  local hits
  hits=$(grep -rlF -- "$sentinel" "$BATS_TEST_TMPDIR" | grep -v "^$inv/host_vars/" || true)
  if [ -n "$hits" ]; then echo "the passphrase is in: $hits"; return 1; fi
}

# home_files <dir>: what the install step writes to a home folder, with its size and time, as ls prints it.
# GNU ls shows the full time with --full-time, BSD ls with -T.
home_files() {
  local full=--full-time
  ls --full-time -d / >/dev/null 2>&1 || full=-T
  (cd "$1" && ls -lA "$full" -- "$host".* admins.pub post-install .ansible_async 2>/dev/null) || true
}

# The install step runs on the Linux rescue system (GNU sed -i, rm --one-file-system, timeout,
# readlink -e): a test that runs a whole install here needs that GNU userland.
load linux-only

# no_files_left: HOME holds none of the step's files, and the account's own home holds what it held before.
no_files_left() {
  local left
  left=$(cd "$HOME" && ls -A "$host".* .ansible_async/* 2>/dev/null || true)
  if [ -n "$left" ]; then echo "left behind: $left"; return 1; fi
  left=$(home_files "$real_home")
  if [ "$left" != "$real_before" ]; then echo "written to $real_home: $left"; return 1; fi
}

@test "secret never in output: at -vvvv --diff, the passphrase is in no output, log, async file, temp dir or leftover" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  install -vvvv --diff
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [ -s "$ANSIBLE_LOG_PATH" ]
  # The stub saw the passphrase in its config, and its other lines show.
  [[ "$output" == *"Installing the image: done"* ]]
  [[ "$output" == *"INSTALLATION COMPLETE"* ]]
  [[ "$output" == *"HOSTNAME $host"* ]]
  [[ "$output" != *"cryptsetup luksFormat with"* ]]
  [[ "$output" != *"CRYPTPASSWORD "*"$sentinel"* ]]
  no_secret_left
  no_files_left
  grep -q -- "-a -c $HOME/$host.conf" "$log/installimage"
  grep -q "^1800 installimage" "$log/timeout"
  [ ! -s "$log/reboot" ]
}

# failed_install <how>: an install that ends that way fails the run, and its secrets and log are removed.
failed_install() {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  STUB_INSTALL=$1 install -vvvv
  [ "$status" -ne 0 ]
  [[ "$output" == *"installimage failed"* ]] || { echo "$output"; return 1; }
  no_secret_left
  no_files_left
}

@test "secret never in output: a failed install fails the run, and the secrets and the log are removed" {
  failed_install fail
}

@test "secret never in output: an install that prints its end line and exits non-zero fails the same way" {
  failed_install failend
}

@test "secret never in output: an install that exits 0 without its end line fails the same way" {
  failed_install noend
}

@test "secret never in output: a timed-out install fails the same way" {
  export STUB_TIMEOUT=2
  failed_install hang
}

@test "secret never in output: a killed install fails the same way" {
  failed_install kill
}

@test "the passphrase reaches the config whole, on one line, and installimage's copy of it is filtered" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  STUB_INSTALL=ok install
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [[ "$output" == *"PART lvm system 40G crypt"* ]]
  [[ "$output" != *"$sentinel"* ]]
  # The stub printed the passphrase line it read; the filtered log has every other line.
  [[ "$output" == *"Found AUTOSETUP file"* ]]
  [ "$(cat "$log/installimage-pass")" = "lines 1 sha $(printf '%s' "$sentinel" | sha256sum | cut -d' ' -f1)" ]
}

@test "admins.pub and post-install are copied for an encrypted root" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  install
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  cmp "$HOME/admins.pub" "$repo/ansible/files/admins.pub"
  cmp "$HOME/post-install" "$repo/ansible/installimage/post-install.sh"
  [ -x "$HOME/post-install" ]
}

@test "an unencrypted root gets admins.pub, no passphrase, and a stale post-install is removed" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  encrypted false
  sed 's/ crypt$//' "$BATS_TEST_TMPDIR/vars.yml" > "$BATS_TEST_TMPDIR/vars.yml.new"
  mv "$BATS_TEST_TMPDIR/vars.yml.new" "$BATS_TEST_TMPDIR/vars.yml"
  printf 'stale\n' > "$HOME/post-install"
  chmod +x "$HOME/post-install"
  STUB_INSTALL=nomarker install
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  cmp "$HOME/admins.pub" "$repo/ansible/files/admins.pub"
  [ ! -e "$HOME/post-install" ]
  [[ "$output" != *"CRYPTPASSWORD"* ]]
  no_files_left
}

@test "a missing marker on an encrypted root fails before the reboot" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  STUB_INSTALL=nomarker install
  [ "$status" -ne 0 ]
  [[ "$output" == *"post-install didn't finish: no AUTARK8S-HOSTKEY line"* ]]
  [ ! -s "$log/reboot" ]
  no_files_left
}

@test "a doubled marker on an encrypted root fails before the reboot" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  STUB_INSTALL=twice install
  [ "$status" -ne 0 ]
  [[ "$output" == *"AUTARK8S-HOSTKEY 2 times"* ]]
  [ ! -s "$log/reboot" ]
  no_files_left
}

@test "a system drive that resolves to another device than DRIVE1 refuses before installimage runs" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  STUB_DEVICE=/dev/nvme0n1 install
  [ "$status" -ne 0 ]
  [[ "$output" == *"the system drive is /dev/nvme0n1 now, not DRIVE1 /dev/nvme1n1"* ]]
  [ ! -s "$log/installimage" ]
  no_secret_left
  no_files_left
}

# mirrored: the verdict and config of a system on two drives, as -e arguments.
mirrored() {
  cat > "$BATS_TEST_TMPDIR/mirror.yml" <<EOF2
install_verdict: { ok: true, errors: [], targets: [{ id: $drive, device: /dev/nvme1n1 }, { id: $second, device: /dev/sda }], erases: [] }
install_config:
  stdout: |-
    # installimage config for $host
    DRIVE1 /dev/nvme1n1
    DRIVE2 /dev/sda
    SWRAID 1
    SWRAIDLEVEL 1
    HOSTNAME $host
    PART lvm system 40G crypt
    IMAGE /root/.oldroot/nfs/images/Alma-1002-amd64-base.tar.zst
EOF2
}

@test "a system on two drives installs when each drive still resolves to its DRIVE line" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  mirrored
  install -e "@$BATS_TEST_TMPDIR/mirror.yml"
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [[ "$output" == *"SWRAID 1"* ]]
  [ "$(cat "$log/order")" = installimage ]
  no_secret_left
  no_files_left
}

@test "the install refuses when a system drive's device changed since the guard, for the second drive" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  mirrored
  STUB_SECOND_DEVICE=/dev/sdc install -e "@$BATS_TEST_TMPDIR/mirror.yml"
  [ "$status" -ne 0 ]
  [[ "$output" == *"the system drive is /dev/sdc now, not DRIVE2 /dev/sda"* ]]
  [ ! -s "$log/installimage" ]
  no_secret_left
  no_files_left
}

@test "the install refuses when the config's second DRIVE line isn't the second target" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  mirrored
  sed 's|DRIVE2 /dev/sda|DRIVE2 /dev/sdc|' "$BATS_TEST_TMPDIR/mirror.yml" > "$BATS_TEST_TMPDIR/mirror2.yml"
  install -e "@$BATS_TEST_TMPDIR/mirror2.yml"
  [ "$status" -ne 0 ]
  [[ "$output" == *"the system drive is /dev/sda now, not DRIVE2 /dev/sda"* ]]
  [ ! -s "$log/installimage" ]
  no_secret_left
  no_files_left
}

@test "the install refuses a config with a DRIVE line more than the targets" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  mirrored
  sed 's|^    DRIVE2 /dev/sda|    DRIVE2 /dev/sda\n    DRIVE3 /dev/sdc|' "$BATS_TEST_TMPDIR/mirror.yml" > "$BATS_TEST_TMPDIR/mirror3.yml"
  grep -q 'DRIVE3 /dev/sdc' "$BATS_TEST_TMPDIR/mirror3.yml"
  install -e "@$BATS_TEST_TMPDIR/mirror3.yml"
  [ "$status" -ne 0 ]
  [[ "$output" == *"the config has 3 DRIVE lines, not the 2 system drives"* ]]
  [ ! -s "$log/installimage" ]
  [ ! -s "$log/order" ]
  no_secret_left
  no_files_left
}

@test "the install step refuses a verdict with no targets" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  install -e "{\"install_verdict\": {\"ok\": true, \"errors\": [], \"targets\": [], \"erases\": [{\"id\": \"$other\", \"device\": \"/dev/nvme0n1\"}]}}"
  [ "$status" -ne 0 ]
  [[ "$output" == *"The names check or the guard didn't hold in this run"* ]]
  [ ! -s "$log/installimage" ]
  [ ! -s "$log/order" ]
  no_secret_left
  no_files_left
}

@test "the other drives are erased before installimage runs: arrays stopped, each partition and the table wiped" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  install -e "{\"install_verdict\": {\"ok\": true, \"errors\": [], \"targets\": [{\"id\": \"$drive\", \"device\": \"/dev/nvme1n1\"}], \"erases\": [{\"id\": \"$other\", \"device\": \"/dev/nvme0n1\"}]}}"
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [ "$(cat "$log/order")" = "mdadm --stop --scan
vgchange -an
wipefs -a /dev/nvme0n1p1
sgdisk --zap-all /dev/nvme0n1
wipefs -a /dev/nvme0n1
installimage" ]
  no_secret_left
  no_files_left
}

@test "a drive to erase that resolves to another device refuses before anything is erased or installed" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  STUB_OTHER_DEVICE=/dev/nvme1n1 install -e "{\"install_verdict\": {\"ok\": true, \"errors\": [], \"targets\": [{\"id\": \"$drive\", \"device\": \"/dev/nvme1n1\"}], \"erases\": [{\"id\": \"$other\", \"device\": \"/dev/nvme0n1\"}]}}"
  [ "$status" -ne 0 ]
  [[ "$output" == *"the drive $other is /dev/nvme1n1 now, not /dev/nvme0n1"* ]]
  [ ! -s "$log/order" ]
  no_secret_left
  no_files_left
}

@test "no other drive: nothing is erased" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  install
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [ "$(cat "$log/order")" = installimage ]
}

@test "the install step refuses without this run's guard verdict and both names" {
  install -e '{"install_verdict": {"ok": false, "errors": ["G2 rescue: x"]}}'
  [ "$status" -ne 0 ]
  [[ "$output" == *"The names check or the guard didn't hold in this run"* ]]
  [ ! -s "$log/installimage" ]
  install -e erase_confirmed=host-2
  [ "$status" -ne 0 ]
  [[ "$output" == *"The names check or the guard didn't hold in this run"* ]]
  [ ! -e "$HOME/admins.pub" ]
}

@test "marker: post-install's host key line is read once; none and two are errors" {
  guard=$repo/ansible/roles/install/filter_plugins/install_guard.py
  printf 'Executing post installation script: done\nAUTARK8S-HOSTKEY %s\n  INSTALLATION COMPLETE\n' "$hostkey" > "$BATS_TEST_TMPDIR/log.txt"
  run python3 -I "$guard" --marker "$BATS_TEST_TMPDIR/log.txt"
  [ "$(yq -p json '.key' <<<"$output")" = "$hostkey" ]
  [ "$(yq -p json '.errors | length' <<<"$output")" = 0 ]
  printf 'AUTARK8S-HOSTKEY %s root@new\n' "$hostkey" > "$BATS_TEST_TMPDIR/log.txt"
  run python3 -I "$guard" --marker "$BATS_TEST_TMPDIR/log.txt"
  [ "$(yq -p json '.key' <<<"$output")" = "$hostkey" ]
  printf 'Executing post installation script: done\n' > "$BATS_TEST_TMPDIR/log.txt"
  run python3 -I "$guard" --marker "$BATS_TEST_TMPDIR/log.txt"
  [ "$(yq -p json '.errors[0]' <<<"$output")" = "no AUTARK8S-HOSTKEY line" ]
  printf 'AUTARK8S-HOSTKEY %s\nAUTARK8S-HOSTKEY %s\n' "$hostkey" "$hostkey" > "$BATS_TEST_TMPDIR/log.txt"
  run python3 -I "$guard" --marker "$BATS_TEST_TMPDIR/log.txt"
  [ "$(yq -p json '.errors[0]' <<<"$output")" = "post-install printed AUTARK8S-HOSTKEY 2 times" ]
  printf 'AUTARK8S-HOSTKEY ssh-rsa AAAAB3NzaC1yc2E\n' > "$BATS_TEST_TMPDIR/log.txt"
  run python3 -I "$guard" --marker "$BATS_TEST_TMPDIR/log.txt"
  [ "$(yq -p json '.errors[0]' <<<"$output")" = "no AUTARK8S-HOSTKEY line" ]
}

# hostkey_play [marker key]: runs the host key step with this marker (none without one); $output is Ansible's.
hostkey_play() {
  local m=null
  [ -z "${1:-}" ] || m="{\"key\": \"$1\", \"errors\": []}"
  cat > "$BATS_TEST_TMPDIR/hostkey.yml" <<'PLAY'
- name: Host key
  hosts: all
  gather_facts: false
  tasks:
    - name: Run the host key step
      ansible.builtin.include_role:
        name: install
        tasks_from: hostkey
PLAY
  run ansible-playbook -i "$inv/hosts" "$BATS_TEST_TMPDIR/hostkey.yml" -e "{\"install_marker_found\": $m}"
}

# newkey <name>: a fresh ed25519 public key, as "ssh-ed25519 <blob>".
newkey() {
  ssh-keygen -q -t ed25519 -N '' -C '' -f "$BATS_TEST_TMPDIR/$1" >/dev/null
  cut -d' ' -f1,2 "$BATS_TEST_TMPDIR/$1.pub"
}

@test "known_hosts: a key that matches post-install's replaces that address's ed25519 line, and nothing else" {
  new=$(newkey new); old=$(newkey old); other=$(newkey other)
  printf '%s\n' "192.0.2.11 $old" "192.0.2.11 ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQC7" "192.0.2.110 $other" "example.org $other" > "$HOME/.ssh/known_hosts"
  STUB_SCANNED_KEY=$new hostkey_play "$new"
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [ "$(grep -c '^192.0.2.11 ssh-ed25519 ' "$HOME/.ssh/known_hosts")" -eq 1 ]
  grep -qxF "192.0.2.11 $new" "$HOME/.ssh/known_hosts"
  grep -qxF "192.0.2.11 ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQC7" "$HOME/.ssh/known_hosts"
  grep -qxF "192.0.2.110 $other" "$HOME/.ssh/known_hosts"
  grep -qxF "example.org $other" "$HOME/.ssh/known_hosts"
  grep -q -- "-t ed25519 192.0.2.11" "$log/ssh-keyscan"
  [[ "$output" == *"ssh-keygen -F 192.0.2.11"* ]]
}

@test "known_hosts: a line naming the address with an alias goes whole, as ansible.builtin.known_hosts does" {
  new=$(newkey new); old=$(newkey old)
  printf '%s\n' "192.0.2.11,host-1 $old" > "$HOME/.ssh/known_hosts"
  STUB_SCANNED_KEY=$new hostkey_play "$new"
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [ "$(cat "$HOME/.ssh/known_hosts")" = "192.0.2.11 $new" ]
}

@test "known_hosts: a key that isn't post-install's refuses and writes nothing" {
  new=$(newkey new); rescue=$(newkey rescue)
  printf '192.0.2.11 %s\n' "$rescue" > "$HOME/.ssh/known_hosts"
  cp "$HOME/.ssh/known_hosts" "$BATS_TEST_TMPDIR/before"
  STUB_SCANNED_KEY=$rescue hostkey_play "$new"
  [ "$status" -ne 0 ]
  [[ "$output" == *"isn't the one post-install printed"* ]]
  cmp "$HOME/.ssh/known_hosts" "$BATS_TEST_TMPDIR/before"
  STUB_SCANNED_KEY= hostkey_play "$new"
  [ "$status" -ne 0 ]
  cmp "$HOME/.ssh/known_hosts" "$BATS_TEST_TMPDIR/before"
}

@test "known_hosts: without a marker it prints ssh-keygen -R and the fingerprint, and writes nothing" {
  new=$(newkey new)
  printf '192.0.2.11 %s\n' "$(newkey old)" > "$HOME/.ssh/known_hosts"
  cp "$HOME/.ssh/known_hosts" "$BATS_TEST_TMPDIR/before"
  STUB_SCANNED_KEY=$new hostkey_play
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [[ "$output" == *"ssh-keygen -R 192.0.2.11"* ]]
  [[ "$output" == *"$(ssh-keygen -lf "$BATS_TEST_TMPDIR/new.pub" | cut -d' ' -f2)"* ]]
  cmp "$HOME/.ssh/known_hosts" "$BATS_TEST_TMPDIR/before"
}

# post_install <with key>: runs post-install.sh in a namespace with the test's /etc and /boot; $output is its output.
post_install() {
  unshare -rm true 2>/dev/null || skip "no user namespaces here"
  local root=$BATS_TEST_TMPDIR/root
  mkdir -p "$root/etc/NetworkManager/system-connections" "$root/etc/NetworkManager/conf.d" "$root/etc/dracut.conf.d" \
    "$root/etc/default" "$root/etc/ssh" "$root/boot" "$root/stubs"
  printf '[connection]\ninterface-name=enp0s31f6\n' > "$root/etc/NetworkManager/system-connections/uplink.nmconnection"
  printf 'GRUB_CMDLINE_LINUX="crashkernel=1G-4G:192M rhgb"\n' > "$root/etc/default/grub"
  printf '%s' "${CRYPTTAB-luks-1111 UUID=1111-aa none luks
}" > "$root/etc/crypttab"
  rm -f "$root/etc/ssh/ssh_host_ed25519_key.pub"
  [ "$1" != true ] || printf '%s root@rescue\n' "$hostkey" > "$root/etc/ssh/ssh_host_ed25519_key.pub"
  local t
  for t in dnf systemctl grubby dracut grub2-mkconfig; do printf '#!/bin/sh\nexit 0\n' > "$root/stubs/$t"; done
  cat > "$root/stubs/ip" <<'IP'
#!/bin/sh
case "$*" in
  *"addr show dev eth0"*) echo "2: eth0    inet 198.51.100.70/26 brd 198.51.100.127 scope global eth0" ;;
  *"route show default"*) echo "default via 198.51.100.65 dev eth0" ;;
esac
IP
  chmod +x "$root/stubs"/*
  run unshare -rm bash -c 'mount --bind "$1/etc" /etc && mount --bind "$1/boot" /boot && PATH="$1/stubs:$PATH" exec bash "$2"' \
    _ "$root" "$repo/ansible/installimage/post-install.sh"
}

@test "post-install limits the initramfs to the root's LUKS volume, and fails without exactly one" {
  post_install true
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  grep -q 'GRUB_CMDLINE_LINUX=".* rd.luks.uuid=1111-aa"' "$BATS_TEST_TMPDIR/root/etc/default/grub"
  CRYPTTAB="" post_install true
  [ "$status" -ne 0 ]
  [[ "$output" != *"AUTARK8S-HOSTKEY"* ]]
  CRYPTTAB=$'luks-1 UUID=1 none luks\nluks-2 UUID=2 none luks\n' post_install true
  [ "$status" -ne 0 ]
  [[ "$output" != *"AUTARK8S-HOSTKEY"* ]]
}

@test "post-install prints the host key line last, only when the ed25519 key exists" {
  post_install true
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [ "$(tail -1 <<<"$output")" = "AUTARK8S-HOSTKEY $hostkey" ]
  post_install false
  [ "$status" -eq 0 ] || { echo "$output"; return 1; }
  [[ "$output" != *"AUTARK8S-HOSTKEY"* ]]
}

@test "a play stopped on the control node leaves no passphrase on the server: the job removes its copies when it ends" {
  linux_only "the install step runs on the Linux rescue system's GNU userland, and this test runs it here"
  STUB_INSTALL=hang STUB_TIMEOUT=2 setsid ansible-playbook -i "$inv/hosts" "$BATS_TEST_TMPDIR/play.yml" -e "@$BATS_TEST_TMPDIR/vars.yml" -e install_poll=1 \
    > "$BATS_TEST_TMPDIR/stopped.out" 2>&1 &
  local pid=$! i
  for i in $(seq 1 60); do [ -s "$log/installimage" ] && break; sleep 0.5; done
  [ -s "$log/installimage" ] || { echo "installimage never started"; cat "$BATS_TEST_TMPDIR/stopped.out"; kill -9 -- "-$pid"; return 1; }
  [ -e "$HOME/$host.luks" ]
  kill -9 -- "-$pid"
  for i in $(seq 1 40); do [ -e "$HOME/$host.luks" ] || [ -e "$HOME/$host.conf" ] || break; sleep 0.5; done
  if [ -e "$HOME/$host.luks" ] || [ -e "$HOME/$host.conf" ]; then echo "left on the server:" $(ls "$HOME"); return 1; fi
  output=$(cat "$BATS_TEST_TMPDIR/stopped.out")
  no_secret_left
}
