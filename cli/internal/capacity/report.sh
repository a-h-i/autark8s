# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Prints one block per host from capacity.sh's rows, run from the project's root after capacity.sh. CAPACITY_COLOR=1
# shows a line over 100% in orange.
rows=$(host_capacity topology) || exit 1
[[ -n $rows ]] || {
  echo "no host files in topology/hosts/" >&2
  exit 1
}
color=${CAPACITY_COLOR:-0}

awk -F'\t' -v color="$color" '
  BEGIN { split("▏ ▎ ▍ ▌ ▋ ▊ ▉", part, " "); width = 20 }
  # size(<MiB>): in GiB to one decimal from 1 GiB up, else in MiB.
  function size(mib,    gib) {
    if (mib == 0) return 0
    if (mib > -1024 && mib < 1024) return mib " MiB"
    gib = sprintf("%.1f", mib / 1024)
    sub(/\.0$/, "", gib)
    return gib " GiB"
  }
  # bar(<share>): the share as a bar of width cells, in eighths, full from 1 up.
  function bar(f,    eighths, s, i, n) {
    eighths = int((f < 0 ? 0 : f > 1 ? 1 : f) * width * 8 + 0.5)
    for (n = 0; n < int(eighths / 8); n++) s = s "█"
    if (eighths % 8) { s = s part[eighths % 8]; n++ }
    for (; n < width; n++) s = s " "
    return s
  }
  function share(taken, of) { return of > 0 ? taken / of : 0 }
  function line(label, capacity, allocated, left, f,    on, off) {
    if (color && f > 1) { on = "\033[38;5;208m"; off = "\033[0m" }
    printf "%s  %-13s  %10s  %-34s  %15s  %s  %4d%%%s\n", on, label, capacity, allocated, left, bar(f), f * 100 + 0.5, off
  }
  $1 == "memory" { hosts[++n] = $2; mem[$2] = $3 FS $4 FS $5 FS $6 }
  $1 == "cpu" { cpu[$2] = $3 FS $4 FS $5 FS $6 }
  $1 == "pool" { pools[$2] = pools[$2] FS $3; pool[$2 FS $3] = $4 FS $5 FS $6 }
  END {
    for (j = 1; j <= n; j++) {
      h = hosts[j]
      if (j > 1) print ""
      print h
      split(mem[h], m, FS)
      line("memory", size(m[1]), size(m[2]) " allocated, " size(m[3]) " reserved", size(m[4]) " free", share(m[2] + m[3], m[1]))
      if (h in cpu) {
        split(cpu[h], c, FS)
        if (c[1] > 0)
          line("cpu exclusive", c[1] " threads", c[3] " vCPU allocated", c[1] - c[3] " free", share(c[3], c[1]))
        if (c[2] > 0)
          line(c[1] > 0 ? "cpu shared" : "cpu", c[2] " threads", c[4] " vCPU allocated",
            sprintf("%.2f per thread", share(c[4], c[2])), share(c[4], c[2]))
      }
      k = split(substr(pools[h], 2), names, FS)
      for (i = 1; i <= k; i++) {
        split(pool[h FS names[i]], d, FS)
        if (d[1] == "-") printf "  %-13s  %10s  %s\n", "disk " names[i], "unknown", size(d[2] * 1024) " allocated"
        else line("disk " names[i], size(d[1] * 1024), size(d[2] * 1024) " allocated", size(d[3] * 1024) " free", share(d[2], d[1]))
      }
    }
  }' <<<"$rows"
