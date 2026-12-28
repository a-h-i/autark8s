# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Each file autark8s.yaml lists in trust.roots or certificates.issuers.*.acme.ca_roots exists, resolves inside the
# project, symlinks followed, is UTF-8 text, and holds one or more PEM blocks, every one a
# CERTIFICATE whose body is base64. Text outside the blocks is allowed, but not a
# BEGIN line that is not whole. It does not parse X.509. The topology module
# holds trust.roots to the same rules, except that it cannot resolve a symlink.
check_trust_roots() {
  local field f path root bad=0 out line
  local -A checked=()
  # No -q: grep must read the whole list, or pipefail turns the lister's SIGPIPE into a pass.
  check_files | grep -x autark8s.yaml >/dev/null || return 0
  root=$(pwd -P)
  while IFS= read -r field && IFS= read -r f; do
    [[ -n $f ]] || continue
    if [[ ! -f $f ]]; then
      echo "$f: $field names it, but there is no such file"
      bad=1
      continue
    fi
    [[ -n ${checked[$f]+x} ]] && continue
    checked["$f"]=1
    path=$(realpath -- "$f")
    if [[ $path != "$root"/* ]]; then
      echo "$f: resolves to $path, outside the project"
      bad=1
      continue
    fi
    # Not UTF-8, as file() in the topology module refuses it; macOS awk cannot read it either.
    if ! iconv -f UTF-8 -t UTF-8 <"$f" >/dev/null 2>&1; then
      echo "$f is not a text file"
      bad=1
      continue
    fi
    if ! out=$(_trust_roots_pem_problems <"$f"); then
      while IFS= read -r line; do echo "$f: $line"; done <<<"$out"
      bad=1
    fi
  done < <(yq '
    explode(.) as $doc |
    (
      ($doc | select(tag == "!!map") | .trust | select(tag == "!!map") | .roots | select(tag == "!!seq") | .[] | select(tag == "!!str") | ["trust.roots", .]),
      ($doc | select(tag == "!!map") | .certificates | select(tag == "!!map") | .issuers | select(tag == "!!map") | to_entries[] |
        .key as $name |
        (.value | select(tag == "!!map") | .acme | select(tag == "!!map") | .ca_roots | select(tag == "!!seq") | .[] | select(tag == "!!str") | ["certificates.issuers." + $name + ".acme.ca_roots", .])
      )
    ) | .[]
  ' autark8s.yaml 2>/dev/null)
  return "$bad"
}

# _trust_roots_pem_problems: reads a PEM file, prints each problem, and fails when there is one.
_trust_roots_pem_problems() {
  awk '
    { sub(/\r$/, "") }
    /-----BEGIN/ && !/^-----BEGIN [^-]+-----$/ { print "line " NR " is a BEGIN line that is not whole"; bad = 1; next }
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
