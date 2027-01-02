#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/host-vm/image, tests/host-vm/install, tests/host-vm/jump and tests/host-vm/wipe after vm.sh, tree.sh and repo.sh: installs the fixture's
# host on the VM with the install playbook, as a person installs a server.
# The caller sets root, here, cache and HOST_VM_STATE, and picks the VM's shape with vm_variant.
#   install_tree_info           sets installer_tree (AlmaLinux's BaseOS tree, or $HOST_VM_TREE) and treeinfo (its .treeinfo)
#   install_setup               the run's key pair and known_hosts, the VM's blank drives and the tree the playbook runs from
#   install_packages            that tree's packages, built and served to the VM (repo.sh)
#   install_standin <alma|debian>  starts the VM in that system, run from memory as a rescue system is, and waits for its SSH:
#                               alma is AlmaLinux's installer, debian the system tests/host-vm/standin-debian builds
#   install_host <alma|debian>  starts the VM in that system, runs the install playbook against it with
#                               --accept-changed-host-key, and opens the installed system's root with `autark8s host unlock`
#   install_play <log> [switches...] [-- variables...]  the install playbook through `autark8s host install`,
#                               with those switches and lines of host variables, against whatever system the VM runs now
#   install_wipe <log> [switches...]  the wipe playbook through `autark8s host wipe`, in the same way
#   install_evidence <log>      keeps, beside that log of the install playbook and named after it, what tells how a mirror lost a
#                               member: <log>-arrays.log (/proc/mdstat and each member's record) and Anaconda's own
#                               <log>-program.log and <log>-storage.log, without the lines that hold the passphrase;
#                               and warns, in GitHub's log too, when the install added back a member that
#                               install_lose_member didn't take out
#   install_lose_member         run in the background beside install_host: once the installer has mounted the new /boot, takes the
#                               first drive's member out of its array, as an array that starts without it leaves it.
#                               The first, as GRUB and the firmware start from that drive. A member the installer lost
#                               by itself (#766) serves too, with a warning. Fails when it could not, and else
#                               leaves $HOST_VM_STATE/member-lost, the words the install must use for that member
#   install_guest               starts a VM on the installed host, through libvirt
#   install_check               tests/host-vm/check-install, on the VM, with the passphrase the tree's SOPS file holds
#   install_power_off           shuts the installed system down and waits for QEMU to end
# The install's log is $HOST_VM_STATE/install.log. Meanwhile a login as root with an empty password is tried
# every few seconds, and the install fails if one is ever taken.

# shellcheck disable=SC2154 # set by the script that sources this file
install_tree_info() {
  installer_tree=${HOST_VM_TREE:-https://repo.almalinux.org/almalinux/10/BaseOS/x86_64/os}
  treeinfo=$(curl -fsS --retry 3 "$installer_tree/.treeinfo") || vm_die "can't download $installer_tree/.treeinfo"
}

# installer_files: prints the folder with the tree's installer kernel and initrd, downloaded once and checked against .treeinfo.
installer_files() {
  local dir name want
  dir=$cache/installer/$(sha256sum <<<"$installer_tree $treeinfo" | cut -c1-16)
  mkdir -p "$dir"
  for name in vmlinuz initrd.img; do
    want=$(sed -n "s|^images/pxeboot/$name = sha256:||p" <<<"$treeinfo")
    [[ -n $want ]] || vm_die "$installer_tree/.treeinfo has no sha256 for images/pxeboot/$name"
    # Some builds of sha256sum print a missing file's failure on stdout even with --status.
    echo "$want  $dir/$name" | sha256sum --check --status >/dev/null 2>&1 && continue
    curl -fsS --retry 3 -o "$dir/$name.$$" "$installer_tree/images/pxeboot/$name" \
      || vm_die "can't download $installer_tree/images/pxeboot/$name"
    mv "$dir/$name.$$" "$dir/$name"
    echo "$want  $dir/$name" | sha256sum --check --status >/dev/null 2>&1 \
      || vm_die "images/pxeboot/$name does not match its checksum in $installer_tree/.treeinfo"
  done
  find "$cache/installer" -mindepth 1 -maxdepth 1 ! -path "$dir" -mmin +60 -exec rm -rf {} +
  echo "$dir"
}

install_setup() {
  local n files=()
  for tool in curl cpio gzip sha256sum setsid; do
    command -v "$tool" >/dev/null || vm_die "$tool is not installed"
  done
  ssh-keygen -q -t ed25519 -N '' -C host-vm-test -f "$HOST_VM_STATE/id_ed25519"
  : >"$HOST_VM_STATE/known_hosts"
  printf '#!/bin/sh\necho\n' >"$HOST_VM_STATE/askpass"
  chmod +x "$HOST_VM_STATE/askpass"
  for n in "${!HOST_VM_SYSTEM_SERIALS[@]}"; do
    qemu-img create -q -f qcow2 "$HOST_VM_STATE/system$((n + 1)).qcow2" "${HOST_VM_SYSTEM_GIB}G"
    files+=("$HOST_VM_STATE/system$((n + 1)).qcow2")
  done
  vm_prepare "${files[@]}"
  make_tree head WORKTREE
}

install_packages() {
  repo_serve
  repo_build head
}

# standin_alma: the installer's own kernel and initrd, with a kickstart that only waits and takes the run's key.
standin_alma() {
  local dir
  dir=$(installer_files)
  cat >"$HOST_VM_STATE/ks.cfg" <<STANDIN
text
sshpw --username=root --sshkey "$(<"$HOST_VM_STATE/id_ed25519.pub")"
url --url=$installer_tree
%pre
sleep infinity
%end
STANDIN
  # Compressed, because the kernel reads an uncompressed archive only at an offset that is a multiple of four.
  (cd "$HOST_VM_STATE" && echo ks.cfg | cpio --quiet -o -H newc | gzip -1 >ks.cpio.gz && cat "$dir/initrd.img" ks.cpio.gz >standin.img && rm -f ks.cfg ks.cpio.gz)
  standin_kernel=$dir/vmlinuz
  standin_append="inst.ks=file:/ks.cfg inst.repo=$installer_tree inst.sshd inst.text ip=dhcp console=ttyS0,115200"
}

# standin_debian: Debian run from an initramfs, with the run's key and QEMU's resolver added to it, and with its
# address on the bridge vmbr0, which its card is in, when standin_bridge is true.
standin_debian() {
  local dir extra=$HOST_VM_STATE/standin-extra
  dir=$("$here/standin-debian")
  rm -rf "$extra"
  mkdir -p "$extra/root/.ssh" "$extra/etc/systemd/network"
  chmod 700 "$extra/root" "$extra/root/.ssh"
  cp "$HOST_VM_STATE/id_ed25519.pub" "$extra/root/.ssh/authorized_keys"
  chmod 600 "$extra/root/.ssh/authorized_keys"
  echo "nameserver 10.0.2.3" >"$extra/etc/resolv.conf"
  if ${standin_bridge:-false}; then
    printf '[NetDev]\nName=vmbr0\nKind=bridge\n' >"$extra/etc/systemd/network/10-bridge.netdev"
    printf '[Match]\nName=vmbr0\n\n[Network]\nDHCP=yes\n' >"$extra/etc/systemd/network/10-bridge.network"
    printf '[Match]\nName=en* eth*\n\n[Network]\nBridge=vmbr0\n' >"$extra/etc/systemd/network/20-card.network"
  fi
  # Compressed, as in standin_alma: the Debian initramfs has whatever length gzip gave it.
  (cd "$extra" && find root etc/resolv.conf etc/systemd/network/* | cpio --quiet -o -H newc -R 0:0 | gzip -1 >"$HOST_VM_STATE/extra.cpio.gz")
  cat "$dir/initrd.img" "$HOST_VM_STATE/extra.cpio.gz" >"$HOST_VM_STATE/standin.img"
  rm -rf "$extra" "$HOST_VM_STATE/extra.cpio.gz"
  standin_kernel=$dir/vmlinuz
  standin_append="console=ttyS0,115200"
}

# standin_ssh <command...>: runs a command on the system the VM first boots, which makes a new host key at every boot.
standin_ssh() {
  ssh -F /dev/null -i "$HOST_VM_STATE/id_ed25519" -p "$VM_PORT" -o IdentitiesOnly=yes -o IdentityAgent=none \
    -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o BatchMode=yes \
    -o ConnectTimeout=5 root@127.0.0.1 "$@"
}

# empty_password_login: returns 0 for acceptance, 1 for rejection and 2 with the SSH diagnostic otherwise.
empty_password_login() {
  local answer raw status=0
  answer=$(LC_ALL=C SSH_ASKPASS=$HOST_VM_STATE/askpass SSH_ASKPASS_REQUIRE=force DISPLAY=none setsid -w ssh -F /dev/null -p "$VM_PORT" \
    -o PubkeyAuthentication=no -o PreferredAuthentications=none,password,keyboard-interactive \
    -o NumberOfPasswordPrompts=1 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null \
    -o IdentityAgent=none -o ConnectTimeout=5 -o LogLevel=ERROR root@127.0.0.1 true 2>&1 </dev/null) || status=$?
  ((status == 0)) && return 0
  raw=$answer
  answer=${answer%$'\r'}
  if ((status == 255)) && [[ $answer =~ ^root@127\.0\.0\.1:\ Permission\ denied\ \([[:alnum:],-]*\)\.$ ]]; then
    return 1
  fi
  printf 'empty-password SSH exited %s with %q\n' "$status" "$raw"
  return 2
}

install_play() { install_run_playbook install "$@"; }

install_wipe() { install_run_playbook wipe "$@"; }

install_run_playbook() {
  local playbook=$1 log=$2 state=$HOST_VM_STATE tree=$HOST_VM_STATE/tree-head switches=()
  shift 2
  while (($#)) && [[ $1 != -- ]]; do
    switches+=("$1")
    shift
  done
  (($# == 0)) || shift
  printf '%s\n' "$@" | tree_give_vars "$tree" run_own
  {
    tree_vars "$tree"
    repo_use head
    cat <<VARS
ansible_port: $VM_PORT
ansible_ssh_private_key_file: $state/id_ed25519
install_ssh_args: -F /dev/null -o HostName=127.0.0.1 -o IdentitiesOnly=yes -o IdentityAgent=none
install_known_hosts_file: $state/known_hosts
install_known_hosts_name: $HOST_VM_NAME
install_tree: $installer_tree
install_installer_args: console=ttyS0,115200
install_system_args: console=ttyS0,115200 plymouth.enable=0
VARS
  } | tree_give_vars "$tree"
  tree_exec "$tree" ansible "$playbook" "$HOST_VM_NAME" "${switches[@]}" >"$log" 2>&1
}

install_standin() {
  local standin=$1 state=$HOST_VM_STATE deadline
  rm -f "$state/stopping" "$state/install.ended"
  "standin_$standin"
  vm_say "starting the VM in $standin, run from memory, which stands in for a rescue system"
  vm_launch -no-reboot -kernel "$standin_kernel" -initrd "$state/standin.img" -append "$standin_append"
  deadline=$((SECONDS + 300))
  until standin_ssh true 2>"$state/standin-ssh.err"; do
    ((SECONDS < deadline)) \
      || vm_fail "the VM's first system did not answer SSH on port $VM_PORT within 300 seconds: $(tail -n 1 "$state/standin-ssh.err")"
    sleep 3
  done
}

install_host() {
  local standin=$1 state=$HOST_VM_STATE started watcher
  install_standin "$standin"
  # QEMU would start that kernel again at a reset, so it exits at the install's reboot, and this starts the VM from its drives.
  (
    pid=$(<"$state/qemu.pid")
    while kill -0 "$pid" 2>/dev/null; do sleep 1; done
    [[ ! -d $state || -e $state/stopping ]] || vm_launch
  ) &
  (
    why=
    while [[ -d $state && ! -e $state/install.ended ]]; do
      boot=
      if [[ ! -e $state/empty-password-rejected ]]; then
        boot=$(standin_ssh 'test -e /sys/class/net/inst0 && cat /proc/sys/kernel/random/boot_id' 2>/dev/null) || boot=
      fi
      status=0
      probe=$(empty_password_login) || status=$?
      if ((status == 0)); then
        touch "$state/empty-password-accepted"
        break
      fi
      if [[ ! -e $state/empty-password-rejected ]]; then
        if [[ -z $boot ]]; then
          why=${why:-${probe:-"could not read the installer's boot ID before the empty-password probe"}}
        elif ((status != 1)); then
          why=$probe
        elif ! after=$(standin_ssh cat /proc/sys/kernel/random/boot_id 2>/dev/null) || [[ -z $after ]]; then
          why="could not read the installer's boot ID after the empty-password probe"
        elif [[ $after != "$boot" ]]; then
          why="the installer's boot ID changed during the empty-password probe"
        else
          touch "$state/empty-password-rejected"
        fi
      fi
      # sshd's PerSourcePenalties refuse the host's one address once failed logins add up to 15 s, 5 s each: each must lapse first.
      sleep 10
    done
    [[ -e $state/empty-password-accepted || -e $state/empty-password-rejected ]] \
      || vm_die "${why:-the install ended before the empty-password probe ran}"
  ) &
  watcher=$!
  vm_say "running the install playbook"
  started=$SECONDS
  if ! install_play "$state/install.log" --apply --accept-changed-host-key; then
    touch "$state/install.ended"
    tail -n 60 "$state/install.log" >&2
    install_evidence "$state/install.log"
    vm_fail "the install playbook failed (install.log)"
  fi
  touch "$state/install.ended"
  wait "$watcher" || vm_die "could not observe the installer rejecting an empty root password"
  vm_say "the install playbook: done in $((SECONDS - started)) seconds"
  [[ ! -e $state/empty-password-accepted ]] || vm_die "the installer took a login as root with an empty password"
  vm_say "opening the root with autark8s host unlock"
  vm_unlock "$state/tree-head" 2>"$state/unlock.log" || {
    cat "$state/unlock.log" >&2; exit 1
  }
  install_evidence "$state/install.log"
}

install_evidence() {
  local log=$1 run=vm_ssh passphrase name repaired
  passphrase=$(tree_passphrase "$HOST_VM_STATE/tree-head") || return 0
  vm_ssh true 2>/dev/null || run=standin_ssh
  "$run" 'cat /proc/mdstat; lsblk -nrpo NAME,TYPE | while read -r dev type; do [ "$type" != part ] || mdadm --examine "$dev" 2>&1; done' \
    </dev/null >"${log%.log}-arrays.log" || true
  for name in program storage; do
    # The installer has its logs in /tmp, and copies them to the new system at its end.
    "$run" "cat /tmp/$name.log 2>/dev/null || cat /var/log/anaconda/$name.log" </dev/null \
      | grep -vF -e --passphrase -e "$passphrase" >"${log%.log}-$name.log" || true
  done
  repaired=$(install_repaired "$log" | grep -vF -f <(cat "$HOST_VM_STATE/member-lost" 2>/dev/null) || true)
  [[ -z $repaired ]] || echo "::warning title=The install repaired a mirror::${repaired//$'\n'/; } (${log%.log}-storage.log says when, #766)" >&2
}

# install_repaired <log>: prints what that install said when it added a member of a mirror back.
# The log holds the kickstart too, where the message has a variable in the device's place.
install_repaired() {
  grep -oE 'install: the array of [a-z/ ]+ had lost /dev/[^"]*added back' "$1" || true
}

install_lose_member() {
  local state=$HOST_VM_STATE member array n
  until standin_ssh findmnt /mnt/sysroot/boot >/dev/null 2>&1; do
    [[ -d $state && ! -e $state/install.ended ]] || return 1
    sleep 5
  done
  member=$(standin_ssh readlink -e "/dev/disk/by-id/$(vm_drive_id "${HOST_VM_SYSTEM_SERIALS[0]}")-part2") || return 1
  if ! standin_ssh "mdadm /dev/md/boot --fail $member" >"$state/member-lost.log" 2>&1; then
    # The installer can lose the member by itself (#766): that loss serves the scenario as well.
    array=$(standin_ssh mdadm --detail /dev/md/boot 2>>"$state/member-lost.log") || return 1
    echo "$array" >>"$state/member-lost.log"
    [[ $array != *"$member"* ]] || return 1
    echo "the array of /boot had lost $member," >"$state/member-lost"
    echo "::warning title=The install lost a member of a mirror::$member had left /boot's array before the test took it out ($state/member-lost.log, #766)" >&2
    return 0
  fi
  # A failed member stays busy until its last write has ended.
  for ((n = 0; n < 30; n++)); do
    if standin_ssh "mdadm /dev/md/boot --remove $member && cat /proc/mdstat" >>"$state/member-lost.log" 2>&1; then
      echo "the array of /boot had lost $member," >"$state/member-lost"
      return 0
    fi
    sleep 1
  done
  return 1
}

install_guest() {
  vm_say "starting a VM on the host, through libvirt"
  vm_ssh 'virsh -c qemu:///system create /dev/stdin && sleep 3 && pgrep -x qemu-kvm >/dev/null' >&2 <<'XML' || vm_die "no VM started on the host"
<domain type='qemu'>
  <name>host-vm-guest</name>
  <memory unit='MiB'>64</memory>
  <vcpu>1</vcpu>
  <os><type arch='x86_64' machine='q35'>hvm</type></os>
</domain>
XML
}

install_check() {
  local ids=() serial passphrase
  for serial in "${HOST_VM_SYSTEM_SERIALS[@]}"; do
    ids+=("$(vm_drive_id "$serial")")
  done
  passphrase=$(tree_passphrase "$HOST_VM_STATE/tree-head") || vm_die "can't read the passphrase the install left"
  # The script goes as an argument, not on stdin, where a command it runs would read the rest of it.
  vm_ssh "bash -c $(printf '%q' "$(<"$here/check-install")") check-install $HOST_VM_FIRMWARE $(printf '%q' "$passphrase") ${ids[*]}" </dev/null >&2 \
    || vm_die "the installed system is not what the install must leave"
}

install_power_off() {
  local qemu n
  touch "$HOST_VM_STATE/stopping"
  qemu=$(<"$HOST_VM_STATE/qemu.pid")
  vm_ssh poweroff || true
  for ((n = 0; n < 150; n++)); do
    kill -0 "$qemu" 2>/dev/null || break
    sleep 0.2
  done
  vm_stop
}
