# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Loaded by the tests that need a host they may change: an AlmaLinux container with systemd and SSH, made for one test.
# It gets no socket, device or namespace of this machine, and Ansible reaches it by SSH alone.

# needs_podman: skips the test where no rootless podman can run the container; on CI's Linux that is a failure.
needs_podman() {
  [ "$(uname -s)" = Linux ] || skip "podman runs a systemd container on Linux only"
  command -v podman >/dev/null && return
  [ -z "${CI:-}" ] || {
    echo "podman is not installed, and CI must run this test"; return 1
  }
  skip "podman is not installed"
}

# test_host_image: builds the image of images/alma-test-host unless it is there, and sets $image to its name. Needs $repo.
test_host_image() {
  # shellcheck disable=SC2154
  local folder=$repo/images/alma-test-host hash
  hash=$(sha256sum <"$folder/Containerfile") || return
  image=localhost/autark8s-alma-test-host:${hash:0:12}
  podman image exists "$image" || podman build -q -t "$image" -f "$folder/Containerfile" "$folder" >/dev/null
}

# start_test_host [podman run options]: starts the host, and writes $inventory with it as host-1. Sets $host_id and $host_port.
# $BATS_TEST_TMPDIR/boot_id is the host's boot ID: the kernel's own is this machine's, and stays when a container restarts.
start_test_host() {
  test_host_image || return
  local slice=() key=$BATS_TEST_TMPDIR/key
  # --cgroups=disabled, which test-slice names, puts the container's systemd in the caller's own cgroup.
  [ -z "$("$repo/scripts/test-slice" --container podman)" ] || slice=(--cgroup-parent "${AUTARK8S_TEST_SLICE-autark8s_tests.slice}")
  new_boot_id
  # --timeout ends the container of a run that was killed before its teardown. The nightly trace follows the container
  # too, and takes many times as long.
  host_id=$(podman run -d --systemd=always --cap-add SYS_CHROOT,AUDIT_WRITE --timeout 3600 "${slice[@]}" \
    -p 127.0.0.1::22 -v "$BATS_TEST_TMPDIR/boot_id:/proc/sys/kernel/random/boot_id:ro,z" "$@" "$image") || return
  host_port=$(podman port "$host_id" 22) && host_port=${host_port##*:}
  ssh-keygen -q -t ed25519 -N '' -f "$key" || return
  podman exec -i "$host_id" sh -c 'mkdir -p -m 700 /root/.ssh && cat >/root/.ssh/authorized_keys' <"$key.pub" || return
  inventory=$BATS_TEST_TMPDIR/inventory.yml
  cat >"$inventory" <<EOF
hosts:
  hosts:
    host-1:
      ansible_connection: ssh
      ansible_host: 127.0.0.1
      ansible_port: $host_port
      ansible_user: root
      ansible_ssh_private_key_file: $key
      ansible_ssh_common_args: -F /dev/null -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o IdentitiesOnly=yes
      ansible_python_interpreter: /usr/bin/python3
EOF
  one_boot_loader || return
  podman exec "$host_id" sh -c 'until systemctl is-active -q sshd; do sleep 0.1; done'
}

# one_boot_loader: the host has a drive under /boot without the BIOS boot partition of a host with both boot loaders.
one_boot_loader() {
  podman exec -i "$host_id" sh -c 'cat >/usr/local/bin/lsblk && chmod +x /usr/local/bin/lsblk' <<'EOF'
#!/bin/sh
case "$*" in
  "-snrpo NAME,TYPE "*) printf '%s\n' '/dev/test-drive2 part' '/dev/test-drive disk' ;;
  "-nrpo NAME,PARTTYPE,START /dev/test-drive") printf '%s\n' '/dev/test-drive  ' '/dev/test-drive1 c12a7328-f81f-11d2-ba4b-00a0c93ec93b 2048' ;;
  *) exec /usr/bin/lsblk "$@" ;;
esac
EOF
}

# assert_in_test_host: fails unless Ansible's tasks on host-1 run in the container, and not on this machine.
assert_in_test_host() {
  local there
  there=$(ansible -i "$inventory" host-1 -m ansible.builtin.command -a 'cat /run/.containerenv /etc/hostname') || return
  [ "$(tail -n 1 <<<"$there")" = "${host_id:0:12}" ] || {
    echo "Ansible is not in the container: $there"; return 1
  }
}

# inside <command>: runs the command in the container, with standard input.
inside() {
  podman exec -i "$host_id" "$@"
}

# new_boot_id: writes a random boot ID in place, as the file is mounted.
new_boot_id() {
  python3 -c 'import uuid; print(uuid.uuid4())' >"$BATS_TEST_TMPDIR/boot_id"
}

# start_again_after <seconds>: starts the host once it has gone down, that long after, as a machine's boot takes time.
start_again_after() {
  { podman wait "$host_id" && new_boot_id && sleep "$1" && podman start "$host_id"; } >/dev/null 2>&1 3>&- 4>&- &
}

# save_container_logs [--systemd] <container> [label]: saves podman logs (and systemd journal with --systemd)
# into $TEST_TASK_LOG_DIR/containers before removal. Never fails its caller; reports problems to stderr.
save_container_logs() {
  local with_systemd=false
  if [ "${1:-}" = --systemd ]; then
    with_systemd=true
    shift
  fi
  local container=${1:-} label=${2:-${1:-}}
  [ -n "${TEST_TASK_LOG_DIR:-}" ] && [ -n "$container" ] || return 0
  podman container exists "$container" >/dev/null 2>&1 3>&- || return 0
  (
    trap '' INT TERM HUP
    local dir=$TEST_TASK_LOG_DIR/containers base target n=1 limit=${CONTAINER_LOG_TIMEOUT:-15} started=$SECONDS
    mkdir -p "$dir" || {
      echo "Could not prepare container log folder $dir" >&2
      exit 0
    }
    if ((${BATS_TEST_NUMBER:-0} > 0)); then
      base=test-${BATS_TEST_NUMBER}-$label
    else
      base=$label
    fi
    target=$dir/$base
    while ! mkdir "$target" 2>/dev/null; do
      n=$((n + 1))
      target=$dir/$base-$n
    done
    if ! timeout -k 2s "${limit}s" podman logs "$container" >"$target/podman.log" 2>&1 3>&-; then
      echo "Could not save podman logs for $label" >&2
    fi
    if $with_systemd; then
      local running
      running=$(podman inspect -f '{{.State.Running}}' "$container" 2>/dev/null 3>&-) || running=
      if [ "$running" = true ]; then
        if ! timeout -k 2s "${limit}s" podman exec "$container" journalctl --no-pager --output=short-iso >"$target/journal.log" 2>&1 3>&-; then
          echo "Could not save systemd journal for $label" >&2
        fi
      fi
    fi
    printf '%s %ds\n' "${target##*/}" "$((SECONDS - started))" >>"$dir/timing.log" 2>/dev/null || true
  ) || true
}

# stop_test_host: saves the host's logs and journal, then removes it. For a test's teardown.
stop_test_host() {
  [ -n "${host_id:-}" ] || return 0
  save_container_logs --systemd "$host_id" test-host
  podman rm -f -t 0 "$host_id" >/dev/null
}
