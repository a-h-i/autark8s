# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Each file autark8s.yaml lists in trust.roots exists, resolves inside the
# project, and holds one or more PEM blocks, every one a CERTIFICATE whose body
# is base64. Text outside the blocks is allowed. It does not parse X.509.
check_trust_roots() {
  local f path root bad=0 out
  check_files | grep -qx autark8s.yaml || return 0
  root=$(pwd -P)
  while IFS= read -r f; do
    [[ -n $f ]] || continue
    if [[ ! -f $f ]]; then
      echo "$f: trust.roots names it, but there is no such file"
      bad=1
      continue
    fi
    path=$(realpath -- "$f")
    if [[ $path != "$root"/* ]]; then
      echo "$f: resolves to $path, outside the project"
      bad=1
      continue
    fi
    if ! out=$(_trust_roots_blocks <"$f"); then
      sed "s|^|$f: |" <<<"$out"
      bad=1
    fi
  done < <(yq '(.trust.roots // []) | select(tag == "!!seq") | .[]' autark8s.yaml 2>/dev/null)
  return "$bad"
}

# _trust_roots_blocks: reads a PEM file, prints each problem, and fails when there is one.
_trust_roots_blocks() {
  awk '
    { sub(/\r$/, "") }
    !open && /^-----BEGIN [^-]+-----$/ {
      open = 1; blocks++; type = substr($0, 12, length($0) - 16); body = ""
      if (type != "CERTIFICATE") { print "block " blocks " is " type ", not a CERTIFICATE"; bad = 1 }
      next
    }
    open && /^-----END [^-]+-----$/ {
      open = 0
      if (substr($0, 10, length($0) - 14) != type) { print "block " blocks " begins as " type " but ends otherwise"; bad = 1 }
      else if (type == "CERTIFICATE" && (body == "" || length(body) % 4 != 0 || body !~ /^[A-Za-z0-9+\/]+(=|==)?$/)) {
        print "block " blocks " is not base64"; bad = 1
      }
      next
    }
    open { gsub(/[ \t]/, ""); body = body $0 }
    END {
      if (open) { print "block " blocks " has no END line"; bad = 1 }
      if (blocks == 0) { print "holds no PEM block"; bad = 1 }
      exit bad
    }
  '
}
