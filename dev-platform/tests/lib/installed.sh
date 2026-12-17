# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The installed dev platform a live proof runs on: the proof installs and removes none of it. Sourced by a run script
# that defines `say` and `die`.
# shellcheck shell=bash

group=autark8s-dev
# shellcheck disable=SC2034 # read by the scripts that source this file
socket=/run/autark8s-dev/net.sock
netd=/usr/bin/autark8s-dev-netd engined=/usr/bin/autark8s-dev-engined cli_bin=/usr/bin/autark8s-dev
engine_paused=false
# Debian keeps root's tools, nft among them, off a user's PATH.
PATH=$PATH:/usr/sbin
# systemd-socket-activate starts the engine at once from systemd 258 on, and before at its first request.
# shellcheck disable=SC2034 # read by the scripts that source this file
activate_now=()
if grep -q -- --now < <(systemd-socket-activate --help 2>/dev/null); then activate_now=(--now); fi

# in_group [user]: whether this session, or a user's next one, has the group.
in_group() {
  [[ " $(id -Gn "$@") " == *" $group "* ]]
}

# as_member <command...>: runs a command as this user with the group, which a session older than the group lacks.
as_member() {
  if in_group; then
    "$@"
  else
    sudo -u "$USER" -- "$@"
  fi
}

# sudo_fresh: asks for sudo once, and keeps it fresh while the run lasts so that the cleanup does not ask again.
# `sudo -v` would ask for a password wherever any sudoers rule needs one, even beside NOPASSWD: ALL.
sudo_fresh() {
  sudo true || return 1
  (
    # The live proofs' lock is not this loop's to hold.
    [[ -z ${live_lock_fd:-} ]] || exec {live_lock_fd}<&-
    while kill -0 $$ 2>/dev/null && sudo -n true 2>/dev/null; do sleep 50; done
  ) </dev/null >/dev/null 2>&1 &
  sudo_keeper=$!
}

# sudo_fresh_stop: stops keeping sudo fresh.
sudo_fresh_stop() {
  if [[ -n ${sudo_keeper:-} ]]; then kill "$sudo_keeper" 2>/dev/null; fi
}

# under_test: the package the installed engine is from.
under_test() {
  local package
  if package=$(rpm -qf "$engined" 2>/dev/null); then
    echo "$package"
  elif package=$(dpkg-query --search "$engined" 2>/dev/null); then
    dpkg-query --show --showformat '${Package}_${Version}_${Architecture}\n' "${package%%:*}"
  else
    echo "programs in ${engined%/*} that no package owns"
  fi
}

# require_installed: ends the run unless the dev platform is installed and this user is in its group; says what runs.
require_installed() {
  local file
  for file in "$netd" "$engined" "$cli_bin"; do
    [[ -x $file ]] || die "the dev platform is not installed ($file): install it as dev-platform/README.md says"
  done
  systemctl is-active --quiet autark8s-dev-netd.socket || die "the network daemon's socket is not on: sudo systemctl enable --now autark8s-dev-netd.socket"
  in_group "$USER" || die "you are not in the group $group: sudo gpasswd -a $USER $group"
  say "this run is on $(under_test)"
}

# pause_engine: stops this user's engine and its socket, for a run that starts an engine of its own there.
pause_engine() {
  if systemctl --user is-active --quiet autark8s-dev-engined.socket; then engine_paused=true; fi
  systemctl --user stop autark8s-dev-engined.socket autark8s-dev-engined.service
}

# resume_engine: has this user's engine socket listen again, if pause_engine stopped it.
resume_engine() {
  if $engine_paused; then systemctl --user start autark8s-dev-engined.socket; fi
}
