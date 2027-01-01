# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Downloaded providers are cached in $TF_PLUGIN_CACHE_DIR, or else the checked tree's .cache/tofu-providers, so a
# later run downloads none: delete the folder to fetch them again. OpenTofu locks the cache, so runs may share it.
# Modules are not cached: a root that takes them from a registry fetches them on every run.

# Every root module in tofu/clusters/ passes `tofu validate`. Passes when there are none. It catches a root that
# passes a module an input it doesn't take, not a provider wired to the wrong host. A download that does not arrive is no
# fault of a root: the check is then NOT RUN, unless it found a fault, and the roots after that one are left out.
check_tofu_validate() {
  local d out data cache=${TF_PLUGIN_CACHE_DIR:-$REPO_ROOT/.cache/tofu-providers} bad=0
  mkdir -p -- "$cache" || return 1
  for d in tofu/clusters/*/; do
    d=${d%/}
    [[ -d $d ]] || continue
    ! _gave_up || break
    data=$(mktemp -d) || return 1
    if ! out=$(TF_DATA_DIR=$data TF_PLUGIN_CACHE_DIR=$cache _tofu_root "$d" 2>&1); then
      echo "$d: tofu validate failed"
      sed 's/^/  /' <<<"$out"
      bad=1
    fi
    rm -rf -- "$data"
  done
  return "$bad"
}

# _tofu_root <root>: fetch what the root needs, and validate it. Only the modules are fetched by us again: `tofu init`
# tries again by itself for the providers.
_tofu_root() {
  _tofu_fetch modules 3 "$1" get || return 1
  ! _gave_up || return 0
  _tofu_fetch providers 1 "$1" init -backend=false -input=false -lockfile=readonly || return 1
  ! _gave_up || return 0
  tofu -chdir="$1" validate -no-color
}

# _tofu_fetch <what> <attempts> <root> <arguments of tofu>...: run tofu, which downloads into TMPDIR. Prints what it says, and
# fails, for a fault in the root; a download that does not arrive is recorded.
_tofu_fetch() {
  local what=$1 attempts=$2 root=$3 attempt out status why
  shift 3
  for ((attempt = 1; ; attempt++)); do
    status=0
    out=$(_watched "$TMPDIR" tofu -chdir="$root" "$@" -no-color 2>&1) || status=$?
    ((status != 0)) || return 0
    if ! why=$(_tofu_outage "$out") && [[ $status -ne 124 || $out == *'Error: '* ]]; then
      printf '%s\n' "$out"
      return 1
    fi
    ((status != 124)) || why="$(_silence) after \"$(sed '/^Error: /,$d' <<<"$out" | sed '/^ *$/d' | tail -n 1)\""
    ((attempt < attempts)) || break
    sleep "$(_retry_wait "$attempt" "$RANDOM")"
  done
  _not_fetched "the OpenTofu $what of $root could not be fetched, attempts made: $attempts. $why"
}

# _retry_wait <attempt> <random number>: the seconds to wait after the attempt: 1, then 2, and up to half as much again.
_retry_wait() {
  local ms=$(($1 * 1000 + $2 % ($1 * 500 + 1)))
  printf '%d.%03d\n' "$((ms / 1000))" "$((ms % 1000))"
}

# _tofu_outage <what tofu said>: the first error, when each one is a server that gave no answer, or a download that was
# stopped; fails otherwise.
_tofu_outage() {
  local errors error first=''
  local stopped='context canceled|download was interrupted|error running [^ ]+: *$'
  local silent='dial tcp|Could not connect to server|Could not resolve host|connection reset|[Tt]imeout|deadline exceeded|unexpected EOF|giving up after|code:? (429|5[0-9][0-9])|(429|5[0-9][0-9]) (Too Many|Internal Server|Bad Gateway|Service Unavailable|Gateway Timeout)'
  errors=$(tr -s ' \n' ' ' <<<"$1")
  [[ $errors == *'Error: '* ]] || return 1
  errors=${errors#*Error: }
  while [[ -n $errors ]]; do
    error=${errors%%Error: *}
    [[ $error == 'Module installation canceled '* || $error == 'Failed to '* && $error =~ $silent|$stopped ]] || return 1
    first=${first:-$error}
    errors=${errors:${#error}}
    errors=${errors#Error: }
  done
  printf '%s\n' "${first% }"
}
