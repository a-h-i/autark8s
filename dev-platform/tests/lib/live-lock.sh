# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The one lock every live proof on a workstation holds, whoever runs it: the daemon, its units and the group are
# system-wide, so two runs at once would install over and remove each other's. Sourced by a run script that defines
# `die`.
# shellcheck shell=bash

# A root-owned file every user can open; a run holds an flock on it until its shell, and every process the shell
# started that is still running, has exited.
live_lock=/run/lock/autark8s-dev-live.lock

# take_live_lock: holds the lock, or ends the run, naming who holds it, before it has touched anything.
take_live_lock() {
  local pid
  command -v flock >/dev/null || die "flock is not installed"
  if [[ ! -e $live_lock ]]; then
    sudo touch "$live_lock" && sudo chmod 0644 "$live_lock" || die "the lock $live_lock could not be made"
  fi
  exec {live_lock_fd}<"$live_lock" || die "the lock $live_lock could not be opened"
  flock --nonblock "$live_lock_fd" && return
  pid=$(lslocks --noheadings --raw --output PID,PATH 2>/dev/null | awk -v path="$live_lock" '$2 == path { print $1; exit }')
  die "another live proof holds $live_lock${pid:+: $(ps -o user= -o pid= -o args= -p "$pid" 2>/dev/null)}; this run changed nothing"
}
