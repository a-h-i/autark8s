# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by the scripts that run a step on the VM's host, with how to connect to it in the environment:
#   SSH_HOST       the host libvirt runs on; empty for this machine
#   SSH_USER, SSH_PORT, SSH_KEY_FILE, SSH_KNOWN_HOSTS   an empty one is left to ssh, which reads no ssh_config

if [ "${BASH_VERSINFO[0]}" -lt 5 ]; then
  echo "${0##*/} needs bash 5 or later, and this is bash $BASH_VERSION: install bash 5: brew install bash, and put it first on PATH" >&2
  exit 1
fi

# quote <word>: the word quoted for any POSIX shell.
quote() {
  printf "'%s'" "${1//\'/\'\\\'\'}"
}

# in_home <path>: the path with a leading ~/ made $HOME/, as the libvirt provider has it. ssh takes ~ from the password file.
in_home() {
  # shellcheck disable=SC2088 # a ~ from the URI, as text
  if [[ $1 == '~/'* ]]; then printf '%s\n' "$HOME/${1:2}"; else printf '%s\n' "$1"; fi
}

# on_host <script> <name> <arguments>: runs the script in a bash on the host, with standard input. 255 is ssh's own failure.
on_host() {
  # --norc: bash reads its rc files when sshd starts it.
  local words=(bash --norc -euo pipefail -c "$@") word command=
  if [[ -z $SSH_HOST ]]; then
    "${words[@]}"
    return
  fi

  # -F: the libvirt provider reads no ssh_config, and one could send ssh to another host or into the background.
  local options=(-o ControlMaster=no -o ControlPath=none -F /dev/null -T -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=30 -o ServerAliveInterval=15)
  [[ -z $SSH_USER ]] || options+=(-l "$SSH_USER")
  [[ -z $SSH_PORT ]] || options+=(-p "$SSH_PORT")
  [[ -z $SSH_KEY_FILE ]] || options+=(-o IdentitiesOnly=yes -o "IdentityFile=$(in_home "$SSH_KEY_FILE")")
  [[ -z $SSH_KNOWN_HOSTS ]] || options+=(-o "UserKnownHostsFile=$(in_home "$SSH_KNOWN_HOSTS")")
  for word in "${words[@]}"; do command+="$(quote "$word") "; done
  ssh "${options[@]}" -- "$SSH_HOST" "$command"
}
