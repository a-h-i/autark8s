#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the install role's follow-logs.sh, with a stub in place of ssh: each call of the stub
# is one stream, which prints its number and ends, fails, or stays open.

setup() {
  script=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)/ansible/ansible_collections/autark8s/host/roles/install/files/follow-logs.sh
  out=$BATS_TEST_TMPDIR/out
  calls=$BATS_TEST_TMPDIR/calls
  : >"$out"
  cat >"$BATS_TEST_TMPDIR/ssh" <<STUB
#!/bin/sh
echo call >> "$calls"
n=\$(wc -l < "$calls" | tr -d ' ')
case \${STUB_MODE:-ends} in
  ends) echo "stream \$n: \$*" ;;
  fails) exit 255 ;;
  fails-once) [ "\$n" -gt 1 ] || exit 255; echo "stream \$n"; exec sleep 60 ;;
  stays) echo "stream \$n"; echo \$\$ > "$out.stream"; exec sleep 60 ;;
  secrets)
    echo "stream \$n"
    echo "logvol / --passphrase=anything"
    echo "the key is hunter2 here"
    echo "quoted 'it'\"'\"'s' here"
    echo "a plain line"
    exec sleep 60
    ;;
esac
STUB
  chmod +x "$BATS_TEST_TMPDIR/ssh"
}

teardown() {
  [[ ! -s $out.pid ]] || kill "$(cat "$out.pid")" 2>/dev/null || true
}

# follow [texts to drop]: starts the stream, as the role does.
follow() { printf '%s' "${1:-}" | "$script" "$out" "$BATS_TEST_TMPDIR/ssh" -o Some=option host; }

# until_true <seconds> <command...>: waits until the command succeeds.
until_true() {
  local end=$((SECONDS + $1))
  shift
  until "$@"; do
    ((SECONDS < end)) || return 1
    sleep 0.2
  done
}

streams() { [[ $(grep -c '^stream' "$out") -ge $1 ]]; }
called() { [[ -e $calls && $(wc -l <"$calls") -ge $1 ]]; }

@test "streams the logs over the given ssh command into the output file" {
  STUB_MODE=stays follow
  until_true 5 streams 1
  [ "$(cat "$out")" = "stream 1" ]
  grep -q '^stream' "$out"
}

@test "asks the installer to follow its logs by name, so a log that appears later is followed" {
  follow
  until_true 5 streams 1
  grep -q -- '-o Some=option host tail -n 200 -F .*/tmp/anaconda.log.*/mnt/sysroot/tmp/autark8s-post.log' "$out"
}

@test "a stream that ends is started again, and what it printed stays" {
  follow
  until_true 10 streams 3
  grep -q '^stream 1' "$out"
  grep -q '^stream 3' "$out"
}

@test "a stream that can't start is tried again until one does" {
  STUB_MODE=fails-once follow
  until_true 10 streams 1
  [ "$(cat "$out")" = "stream 2" ]
}

@test "keeps trying while every stream fails" {
  STUB_MODE=fails follow
  until_true 10 called 3
  [ ! -s "$out" ]
}

@test "killed by the process ID it wrote, it stops and takes its open stream with it" {
  STUB_MODE=stays follow
  until_true 5 streams 1
  pid=$(cat "$out.pid")
  stream=$(cat "$out.stream")
  kill "$pid"
  until_true 5 bash -c "! kill -0 $pid 2>/dev/null"
  n=$(wc -l <"$calls")
  sleep 3
  [ "$(wc -l <"$calls")" -eq "$n" ]
  if kill -0 "$stream" 2>/dev/null; then
    echo "the stream is still running"; return 1
  fi
}

@test "never writes a line that holds --passphrase or one of the texts to drop" {
  STUB_MODE=secrets follow $'hunter2\n\'it\'"\'"\'s\''
  until_true 5 grep -q '^a plain line' "$out"
  [ "$(cat "$out")" = $'stream 1\na plain line' ]
}

@test "with nothing to drop, only the --passphrase lines are left out" {
  STUB_MODE=secrets follow
  until_true 5 grep -q '^a plain line' "$out"
  [ "$(grep -c . "$out")" -eq 4 ]
  if grep -q -- '--passphrase' "$out"; then
    echo "unexpected match in $out"; return 1
  fi
}
