#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Usage, on the machine that runs the install: follow-logs.sh <output file> <ssh command and its options, up to the host>
#
# Starts a stream of the installer's logs into <output file> and returns; the stream runs until the
# process whose ID is in <output file>.pid is killed. A stream that ends, or never starts, is started
# again two seconds later, from each log's last 200 lines.
#
# A line that holds --passphrase, or one of the texts given on standard input (one per line), is
# never written to <output file>.
set -uo pipefail
out=$1
shift
logs='/tmp/anaconda.log /tmp/packaging.log /tmp/storage.log /tmp/ks-script-*.log /mnt/sysroot/tmp/autark8s-post.log'
drop=$({
  echo --passphrase
  cat
} | grep -v '^$')
(
  child=
  trap '[[ -z $child ]] || kill "$child" 2>/dev/null' EXIT
  trap 'exit 0' TERM INT
  trap '' HUP
  echo "$BASHPID" >"$out.pid"
  while :; do
    "$@" "tail -n 200 -F $logs 2>/dev/null" </dev/null 2>/dev/null > >(grep --line-buffered -v -F -f <(printf '%s\n' "$drop") >>"$out") &
    child=$!
    wait "$child"
    child=
    sleep 2 &
    wait $!
  done
) </dev/null >/dev/null 2>&1 &
