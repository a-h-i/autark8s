#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-unlock, with a stub sops that prints a fake passphrase and a
# stub ssh that plays the initramfs prompt and records what it was sent.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/topology/hosts" "$fx/ansible/inventory/host_vars" "$BATS_TEST_TMPDIR/bin"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  printf 'name: host-a\naddress: 192.0.2.7\n' >"$fx/topology/hosts/host-a.yaml"
  printf 'name: host-b\naddress: 192.0.2.8\n' >"$fx/topology/hosts/host-b.yaml"
  printf 'luks_passphrase: ENC[stub]\n' >"$fx/ansible/inventory/host_vars/host-a.sops.yaml"
  export SENT=$BATS_TEST_TMPDIR/sent ARGS=$BATS_TEST_TMPDIR/args AUTARK8S_UNLOCK_SETTLE=0
  cat >"$BATS_TEST_TMPDIR/bin/sops" <<'STUB'
#!/usr/bin/env bash
echo "fake pass phrase-123"
STUB
  cat >"$BATS_TEST_TMPDIR/bin/ssh" <<'STUB'
#!/usr/bin/env bash
if [[ "$*" == *initrd-release* && "$*" != *ask-password* ]]; then
  # Whether it answers from its initramfs.
  [[ ${SSH_MODE:-ok} == late || ${SSH_MODE:-ok} == silent ]] && exit 0
  exit 255
fi
if [[ "$*" == *initrd-release* ]]; then
  printf '%s\n' "$@" > "$ARGS.after"
  [[ ${SSH_AFTER:-gone} == pending ]] || exit 255
  echo "Message=Please enter passphrase for disk luks-old:"; exit 0
fi
printf '%s\n' "$@" > "$ARGS"
case ${SSH_MODE:-ok} in
  ok) printf 'Please enter passphrase for disk root (luks-1): '; read -rs line; printf '%s' "$line" > "$SENT"; echo ;;
  again) printf 'Please enter passphrase for disk root: '; read -rs line; printf '%s' "$line" > "$SENT"
         printf '\nPlease enter passphrase for disk root: '; read -rs line ;;
  none | silent) echo "nothing to answer" ;;
  # An initramfs that has not found its drives yet: nothing to answer the first time, the prompt the second.
  late) if [[ -e $SENT.asked ]]; then
          printf 'Please enter passphrase for disk root (luks-1): '; read -rs line; printf '%s' "$line" > "$SENT"; echo
        else
          : > "$SENT.asked"; echo "nothing to answer"
        fi ;;
  refused) echo "ssh: connect to host 192.0.2.7 port 22: Connection refused"; exit 255 ;;
  unknown) echo "No ED25519 host key is known for 192.0.2.7 and you have requested strict checking."; echo "Host key verification failed."; exit 255 ;;
esac
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/sops" "$BATS_TEST_TMPDIR/bin/ssh"
  export PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

@test "types the passphrase at the prompt of the host's address" {
  run "$repo/autark8s-tools/bin/autark8s-unlock" host-a
  [ "$status" -eq 0 ]
  [ "$(cat "$SENT")" = "fake pass phrase-123" ]
  grep -qx "root@192.0.2.7" "$ARGS"
  [[ "$output" == *"passphrase accepted"* ]]
}

@test "the passphrase is in no output and no argument" {
  run "$repo/autark8s-tools/bin/autark8s-unlock" host-a
  [[ "$output" != *"phrase-123"* ]]
  if grep -q "phrase-123" "$ARGS"; then
    echo "unexpected match in $ARGS"; return 1
  fi
}

@test "fails when the host asks again" {
  SSH_MODE=again run "$repo/autark8s-tools/bin/autark8s-unlock" host-a
  [ "$status" -eq 1 ]
  [[ "$output" == *"not accepted"* ]]
  [[ "$output" != *"phrase-123"* ]]
}

@test "fails when the initramfs still asks afterwards, and names the volume" {
  SSH_AFTER=pending run "$repo/autark8s-tools/bin/autark8s-unlock" host-a
  [ "$status" -eq 1 ]
  [[ "$output" == *"still asking"* ]]
  [[ "$output" == *"disk luks-old"* ]]
  [[ "$output" != *"passphrase accepted"* ]]
  [[ "$output" != *"phrase-123"* ]]
}

@test "sends nothing when the host asks for no passphrase" {
  SSH_MODE=none run "$repo/autark8s-tools/bin/autark8s-unlock" host-a
  [ "$status" -eq 1 ]
  [[ "$output" == *"nothing was sent"* ]]
  [ ! -e "$SENT" ]
}

@test "an initramfs that answers before it asks is asked again, and gets the passphrase" {
  SSH_MODE=late run "$repo/autark8s-tools/bin/autark8s-unlock" host-a
  [ "$status" -eq 0 ]
  [ "$(cat "$SENT")" = "fake pass phrase-123" ]
  [[ "$output" == *"does not ask for its passphrase yet: waiting up to 4 minutes"* ]]
  [[ "$output" == *"passphrase accepted"* ]]
}

@test "an initramfs that never asks gets nothing, once the wait is over" {
  AUTARK8S_UNLOCK_ASK_WAIT=1 SSH_MODE=silent run "$repo/autark8s-tools/bin/autark8s-unlock" host-a
  [ "$status" -eq 1 ]
  [[ "$output" == *"nothing was sent"* ]]
  [ ! -e "$SENT" ]
}

@test "shows ssh's error when the host is unreachable" {
  SSH_MODE=refused run "$repo/autark8s-tools/bin/autark8s-unlock" host-a
  [ "$status" -eq 1 ]
  [[ "$output" == *"Connection refused"* ]]
}

@test "refuses a host without a host file, or without a passphrase file" {
  run "$repo/autark8s-tools/bin/autark8s-unlock" host-z
  [ "$status" -eq 1 ]
  [[ "$output" == *"no host file for host-z"* ]]
  run "$repo/autark8s-tools/bin/autark8s-unlock" host-b
  [ "$status" -eq 1 ]
  [[ "$output" == *"no passphrase for host-b"* ]]
  [ ! -e "$ARGS" ]
}

@test "both connections check the host's key strictly, ahead of the options given after --" {
  run "$repo/autark8s-tools/bin/autark8s-unlock" host-a -- -p 2222 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null
  [ "$status" -eq 0 ]
  for f in "$ARGS" "$ARGS.after"; do
    args=$(tr '\n' ' ' <"$f")
    [[ $args == *"-o StrictHostKeyChecking=yes -o BatchMode=yes"*"-p 2222 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null root@192.0.2.7 "* ]] || {
      echo "$args"; return 1
    }
  done
}

@test "a host that answers with an unknown key gets no passphrase" {
  SSH_MODE=unknown run "$repo/autark8s-tools/bin/autark8s-unlock" host-a
  [ "$status" -ne 0 ]
  [ ! -e "$SENT" ]
  [[ "$output" == *"Host key verification failed"* ]]
  [[ "$output" == *"nothing was sent"* ]]
}

@test "anything but -- after the host is a usage error" {
  run "$repo/autark8s-tools/bin/autark8s-unlock" host-a -p 2222
  [ "$status" -ne 0 ]
  [[ "$output" == *"usage: autark8s-unlock <host> [-- <ssh options...>]"* ]]
}
