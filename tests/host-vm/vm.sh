# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by the host VM test: starts, unlocks, reaches and stops one QEMU VM.
# The caller sets HOST_VM_STATE, a folder for this VM's disks, key, socket and logs.
#   vm_start <base.qcow2>   boots a copy-on-write overlay of the image with two
#                           blank data drives, answers the passphrase prompt on
#                           the serial console, waits for SSH and sets VM_PORT
#   vm_ssh <command...>     runs a command on the VM as root
#   vm_stop                 stops the VM, if one runs

HOST_VM_NAME=vm-1
HOST_VM_PASSPHRASE=host-vm-test-passphrase
HOST_VM_MAC=52:54:00:00:53:01
HOST_VM_SYSTEM_SERIAL=VMSYS0001
HOST_VM_DATA_SERIALS=(VMDATA0001 VMDATA0002)
HOST_VM_SYSTEM_GIB=14
HOST_VM_DATA_GIB=2
host_vm_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)

vm_die() {
  echo "host-vm: $*" >&2
  exit 1
}

# vm_fail <message>: the message, the end of the console log, and where the rest is.
vm_fail() {
  echo "host-vm: $*" >&2
  if [[ -s $HOST_VM_STATE/console.log ]]; then
    echo "--- the last lines of the console ($HOST_VM_STATE/console.log):" >&2
    tail -n 25 "$HOST_VM_STATE/console.log" >&2
  fi
  exit 1
}

vm_require() {
  local tool
  [[ -r /dev/kvm && -w /dev/kvm ]] \
    || vm_die "/dev/kvm is missing or not usable by $(id -un): the test needs KVM and never falls back to emulation"
  for tool in qemu-system-x86_64 qemu-img ssh ssh-keygen python3; do
    command -v "$tool" > /dev/null || vm_die "$tool is not installed"
  done
}

# The QEMU command and machine of every boot of this VM.
vm_machine=(qemu-system-x86_64 -name "host-vm-$HOST_VM_NAME" -machine q35,accel=kvm -cpu host -smp 2 -m 4096
  -display none -nodefaults -no-user-config)

vm_free_port() {
  python3 -I -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'
}

vm_start() {
  local base=$1 n deadline drives=()
  vm_require
  mkdir -p "$HOST_VM_STATE"
  qemu-img create -q -f qcow2 -b "$base" -F qcow2 "$HOST_VM_STATE/system.qcow2"
  drives+=(-drive "file=$HOST_VM_STATE/system.qcow2,if=none,id=system,format=qcow2"
    -device "nvme,drive=system,serial=$HOST_VM_SYSTEM_SERIAL,bootindex=0")
  for n in "${!HOST_VM_DATA_SERIALS[@]}"; do
    qemu-img create -q -f qcow2 "$HOST_VM_STATE/data$n.qcow2" "${HOST_VM_DATA_GIB}G"
    drives+=(-drive "file=$HOST_VM_STATE/data$n.qcow2,if=none,id=data$n,format=qcow2"
      -device "nvme,drive=data$n,serial=${HOST_VM_DATA_SERIALS[n]}")
  done
  ssh-keygen -q -t ed25519 -N '' -C host-vm-test -f "$HOST_VM_STATE/id_ed25519"
  VM_PORT=$(vm_free_port)
  "${vm_machine[@]}" "${drives[@]}" \
    -netdev "user,id=uplink,hostfwd=tcp:127.0.0.1:$VM_PORT-:22" \
    -device "virtio-net-pci,netdev=uplink,mac=$HOST_VM_MAC" \
    -chardev "socket,id=console,path=$HOST_VM_STATE/console.sock,server=on,wait=off,logfile=$HOST_VM_STATE/console.log" \
    -serial chardev:console \
    -fw_cfg "name=opt/autark8s/authorized_key,file=$HOST_VM_STATE/id_ed25519.pub" \
    -daemonize -pidfile "$HOST_VM_STATE/qemu.pid" \
    || vm_die "QEMU did not start"
  python3 -I "$host_vm_dir/console.py" "$HOST_VM_STATE/console.sock" 'Please enter passphrase' \
    "$HOST_VM_PASSPHRASE" 120 || vm_fail "the VM did not ask for its passphrase within 120 seconds"
  deadline=$((SECONDS + 180))
  until vm_ssh true 2> /dev/null; do
    ((SECONDS < deadline)) || vm_fail "the VM did not answer SSH on port $VM_PORT within 180 seconds"
    sleep 2
  done
}

# vm_ssh_options: the options every SSH connection to the VM uses, one per line.
vm_ssh_options() {
  printf '%s\n' -F /dev/null -i "$HOST_VM_STATE/id_ed25519" -p "$VM_PORT" -o IdentitiesOnly=yes -o IdentityAgent=none \
    -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o BatchMode=yes \
    -o ConnectTimeout=5
}

vm_ssh() {
  local options
  mapfile -t options < <(vm_ssh_options)
  ssh "${options[@]}" root@127.0.0.1 "$@"
}

vm_stop() {
  local pid n
  [[ -n ${HOST_VM_STATE:-} && -s $HOST_VM_STATE/qemu.pid ]] || return 0
  pid=$(< "$HOST_VM_STATE/qemu.pid")
  rm -f "$HOST_VM_STATE/qemu.pid"
  [[ $(tr '\0' ' ' < "/proc/$pid/cmdline" 2> /dev/null) == *"host-vm-$HOST_VM_NAME"* ]] || return 0
  kill "$pid" 2> /dev/null || return 0
  for ((n = 0; n < 50; n++)); do
    kill -0 "$pid" 2> /dev/null || return 0
    sleep 0.2
  done
  kill -9 "$pid" 2> /dev/null || true
}
