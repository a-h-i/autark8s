#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-hetzner-auction-watch, reading a fixture feed and a fixture
# config from files, with stub browser openers and sound players that record
# their calls.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  export XDG_STATE_HOME=$BATS_TEST_TMPDIR/state
  export CALLS=$BATS_TEST_TMPDIR/calls
  : >"$CALLS"
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  for cmd in open xdg-open afplay pw-play paplay aplay; do
    printf '#!/usr/bin/env bash\necho "%s $*" >> "$CALLS"\n' "$cmd" >"$BATS_TEST_TMPDIR/bin/$cmd"
    chmod +x "$BATS_TEST_TMPDIR/bin/$cmd"
  done
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
  feed=$BATS_TEST_TMPDIR/feed.json
  config=$BATS_TEST_TMPDIR/config.toml
  write_config
}

# write_config [alert.cpus line] [alert.order]: an EPYC 7502 with 128 GB at 137 EUR as the big memory baseline.
# Alerts on an EPYC, pressing Order, unless told otherwise. "Test Fast CPU" is a made-up CPU with quick cores.
write_config() {
  local cpus=${1-'cpus = ["epyc"]'}
  cat >"$config" <<EOF
[listings]
datacenters = ["FSN", "NBG"]
min_ram_gb = 64

[alert]
$cpus
min_ram_gb = 128
max_price = 400
threshold = 0.15
order = "${2:-userscript}"

[baseline.big_memory]
cpu_mark = 51121
ram_gb = 128
price = 137

[baseline.fast_cores]
single_thread = 3854
price = 99
ddr5_bonus = 1.25

[passmark]
"AMD EPYC 7401P" = [27407, 1642]
"AMD EPYC 7502P" = [51121, 2050]
"AMD Ryzen Threadripper 2950X" = [29333, 2452]
"Intel Xeon Gold 5412U" = [50314, 2837]
"Intel Xeon W-2295" = [29694, 2537]
"Test Fast CPU" = [30000, 3900]
EOF
}

# server <id> <cpu> <ram GB> <datacenter> <monthly EUR, without the 1.70 IPv4> [DDR generation, 4 by default] [disks: nvme by default, or hdd]
server() {
  local details='{"nvme": [960, 960]}'
  [ "${7:-nvme}" = hdd ] && details='{"hdd": [8000, 8000]}'
  cat <<EOF
{"Id": $1, "Hardware": {"CPU": {"Name": "$2"}, "RAM": {"Size": $3, "ecc": true},
  "Storage": {"Disks": ["2x disk"], "Details": $details}},
 "Prices": {"monthly": {"EUR": $5}}, "IPPrices": {"monthly": {"EUR": 1.7}},
 "Details": {"Datacenter": {"Name": "$4"}, "Description": ["$2", "4x RAM 16384 MB DDR${6:-4}"], "Specials": []}}
EOF
}

write_feed() {
  local IFS=,
  printf '{"server": [%s]}' "$*" >"$feed"
}

watch() {
  run "$repo/autark8s-tools/bin/autark8s-hetzner-auction-watch" --once --feed "file://$feed" --config "$config" "$@"
}

# The opener and the player start in the background, so wait for their calls.
wait_for_call() {
  local i
  for i in $(seq 50); do
    grep -qF -- "$1" "$CALLS" && return 0
    sleep 0.1
  done
  echo "no call with: $1"
  cat "$CALLS"
  return 1
}

@test "alerts on big memory value: an EPYC 7502 with 256 GB in Germany" {
  # 2 x 137 / 181.70 = 151%. The same server in Helsinki doesn't count.
  write_feed "$(server 1 'AMD EPYC 7502P' 256 FSN1-DC5 180)" "$(server 2 'AMD EPYC 7502P' 256 HEL1-DC2 180)"
  watch
  [ "$status" -eq 0 ]
  [[ $output == *"HIT #1 AMD EPYC 7502P 256 GB DDR4"*"FSN1-DC5: 181.70 EUR/month, big memory 151%, fast cores 23%"* ]]
  [[ $output != *"HIT #2"* ]] || {
    echo "alerted on a server in Helsinki"; return 1
  }
  # The auction page, filtered to the CPU, asking the userscript to press Order for #1.
  wait_for_call "open https://www.hetzner.com/sb/?freetext=EPYC%207502P#auction-watch-order=1"
}

@test "alerts on an EPYC with 128 GB, and on nothing but an EPYC with 128 GB or more" {
  # An EPYC 7502P with 128 GB at 87% big memory alerts. Good deals of other kinds don't: a CPU with quick cores at 118% fast cores,
  # a Xeon Gold 5412U with 128 GB at 87% big memory, and an EPYC 7502P with 64 GB at 87%.
  write_feed "$(server 1 'Test Fast CPU' 64 FSN1-DC13 66)" "$(server 2 'Intel Xeon Gold 5412U' 128 FSN1-DC5 153.3)" \
    "$(server 3 'AMD EPYC 7502P' 128 FSN1-DC5 155)" "$(server 4 'AMD EPYC 7502P' 64 FSN1-DC5 76.8)"
  watch
  [ "$status" -eq 0 ]
  [[ $output == *"#1 Test Fast CPU 64 GB DDR4, 67.70 EUR: big memory 59%, fast cores 118%"* ]]
  [[ $output == *"HIT #3 AMD EPYC 7502P 128 GB DDR4"*"156.70 EUR/month, big memory 87%"* ]]
  [ "$(grep -c HIT <<<"$output")" -eq 1 ] || {
    echo "alerted on more than the EPYC with 128 GB: $output"; return 1
  }
  wait_for_call "auction-watch-order=3"
  sleep 1
  [ "$(grep -c open "$CALLS")" -eq 1 ] || {
    echo "opened more than one page:"
    cat "$CALLS"; return 1
  }
}

@test "does not alert when nothing qualifies" {
  # A Xeon W-2295 with 512 GB at 103% big memory, and an EPYC 7502P with 128 GB at 70%.
  write_feed "$(server 1 'Intel Xeon W-2295' 512 FSN1-DC18 306)" "$(server 2 'AMD EPYC 7502P' 128 FSN1-DC5 194)"
  watch
  [ "$status" -eq 0 ]
  [[ $output != *HIT* ]] || {
    echo "alerted: $output"; return 1
  }
  sleep 1
  [ ! -s "$CALLS" ] || {
    echo "alert ran:"
    cat "$CALLS"; return 1
  }
}

@test "presses Order for the best value first" {
  # 2 x 137 / 251.70 = 109%, then 2 x 137 / 181.70 = 151%: the second opens first.
  write_feed "$(server 1 'AMD EPYC 7502P' 256 FSN1-DC5 250)" "$(server 2 'AMD EPYC 7502P' 256 FSN1-DC5 180)"
  watch
  wait_for_call "auction-watch-order=1"
  [ "$(grep -o 'order=[0-9]*' "$CALLS" | tr '\n' ' ')" = "order=2 order=1 " ] || {
    echo "wrong order:"
    cat "$CALLS"; return 1
  }
}

@test "alerts on a big EPYC at a good value with any disks, or with no scores, but not when overpriced" {
  # An EPYC 7502P at 97% with hard disks only, an unknown EPYC, and an EPYC 7401P at 58%.
  write_feed "$(server 1 'AMD EPYC 7502P' 256 FSN1-DC5 280 4 hdd)" "$(server 2 'AMD EPYC 7443P' 256 NBG1-DC3 200)" \
    "$(server 3 'AMD EPYC 7401P' 256 FSN1-DC5 250)"
  watch
  [[ $output == *"HIT #1 AMD EPYC 7502P 256 GB DDR4"*"281.70 EUR/month, big memory 97%"* ]]
  [[ $output == *"HIT #2 AMD EPYC 7443P 256 GB DDR4"*"no PassMark scores yet"* ]]
  [[ $output != *"HIT #3"* ]] || {
    echo "alerted on an overpriced EPYC: $output"; return 1
  }
  wait_for_call "open https://www.hetzner.com/sb/?freetext=EPYC%207502P#auction-watch-order=1"
  wait_for_call "open https://www.hetzner.com/sb/?freetext=EPYC%207443P#auction-watch-order=2"
}

@test "does not alert on a server over 400 EUR a month, however good its value" {
  # An EPYC 7502P with 1 TB at 401.70 EUR scores 273%; the same at 398.30 EUR, 400 with IPv4, alerts.
  # An unknown EPYC over the cap doesn't alert either.
  write_feed "$(server 1 'AMD EPYC 7502P' 1024 FSN1-DC5 400)" "$(server 2 'AMD EPYC 7502P' 1024 FSN1-DC5 398.3)" \
    "$(server 3 'AMD EPYC 9354P' 512 FSN1-DC5 500)"
  watch
  [[ $output == *"HIT #2 AMD EPYC 7502P 1024 GB"*"400.00 EUR/month"* ]]
  [[ $output != *"HIT #1"* ]] || {
    echo "alerted over the cap: $output"; return 1
  }
  [[ $output != *"HIT #3"* ]] || {
    echo "alerted on an unknown EPYC over the cap: $output"; return 1
  }
}

@test "the threshold sets how far below 100% it alerts" {
  # 2 x 137 / 314.90 = 87%: inside the default 15%, outside a 10% threshold.
  write_feed "$(server 1 'AMD EPYC 7502P' 256 FSN1-DC5 313.2)"
  watch
  [[ $output == *"HIT #1"*"big memory 87%"* ]]
  watch --threshold 0.1
  [[ $output == *"up to 400 EUR alerts at 90% big memory"* ]]
  [[ $output != *HIT* ]] || {
    echo "alerted below the threshold: $output"; return 1
  }
}

@test "names each EPYC it has no scores for once, and alerts on it only with 128 GB or more" {
  # Two listings of one unknown EPYC, one with 64 GB; and an unknown Xeon with 256 GB, which doesn't count.
  write_feed "$(server 1 'AMD EPYC 9354P' 64 FSN1-DC5 150)" "$(server 2 'AMD EPYC 9354P' 128 NBG1-DC3 200)" \
    "$(server 3 'Intel Xeon Gold 6338' 256 FSN1-DC5 150)"
  watch
  [ "$status" -eq 0 ]
  [[ $output == *"NEW CPU AMD EPYC 9354P, no PassMark scores (add them to [passmark] in the config): #1 64 GB, FSN1-DC5, 151.70 EUR/month"* ]]
  [ "$(grep -c "NEW CPU AMD EPYC 9354P" <<<"$output")" -eq 1 ] || {
    echo "not once per model: $output"; return 1
  }
  [[ $output == *"HIT #2 AMD EPYC 9354P 128 GB"* ]]
  [[ $output != *"HIT #1"* ]] || {
    echo "alerted on an EPYC with 64 GB: $output"; return 1
  }
  [[ $output != *"Xeon Gold 6338"* ]] || {
    echo "named a CPU other than an EPYC: $output"; return 1
  }
  wait_for_call "auction-watch-order=2"
  sleep 1
  [ "$(grep -c open "$CALLS")" -eq 1 ] || {
    echo "opened more than one page:"
    cat "$CALLS"; return 1
  }
  grep -q "NEW CPU AMD EPYC 9354P" "$XDG_STATE_HOME/hetzner-auction-watch/watch.log"
}

@test "--open-order presses Order for one listing" {
  run "$repo/autark8s-tools/bin/autark8s-hetzner-auction-watch" --open-order 3114532
  [ "$status" -eq 0 ]
  [[ $output == *"nothing is bought until you confirm it on Robot"* ]]
  wait_for_call "open https://www.hetzner.com/sb/?freetext=#auction-watch-order=3114532"
}

@test "alerts with its own sound and opens Robot when the userscript says signed out" {
  write_feed "$(server 1 'AMD EPYC 7502P' 128 FSN1-DC5 175)"
  mkdir -p "$XDG_STATE_HOME/hetzner-auction-watch"
  echo signed-out >"$XDG_STATE_HOME/hetzner-auction-watch/robot-sign-in"
  watch
  [[ $output == *"SIGNED OUT: Robot signed you out. Opening Robot to sign in."* ]]
  wait_for_call "open https://robot.hetzner.com/server"
  [[ $(uname) != Darwin ]] || wait_for_call "afplay /System/Library/Sounds/Sosumi.aiff"
  grep -q "SIGNED OUT" "$XDG_STATE_HOME/hetzner-auction-watch/watch.log"
}

@test "stays quiet while the userscript says signed in" {
  write_feed "$(server 1 'Intel Xeon W-2295' 128 FSN1-DC5 120)"
  mkdir -p "$XDG_STATE_HOME/hetzner-auction-watch"
  echo signed-in >"$XDG_STATE_HOME/hetzner-auction-watch/robot-sign-in"
  watch
  [[ $output != *"SIGNED OUT"* ]] || {
    echo "$output"; return 1
  }
  sleep 1
  [ ! -s "$CALLS" ] || {
    echo "alert ran:"
    cat "$CALLS"; return 1
  }
}

@test "hears the userscript on 127.0.0.1, and takes only signed-in or signed-out" {
  write_feed "$(server 1 'AMD EPYC 7502P' 128 FSN1-DC5 175)"
  port=$((47700 + RANDOM % 1000))
  "$repo/autark8s-tools/bin/autark8s-hetzner-auction-watch" --feed "file://$feed" --config "$config" --sign-in-port "$port" 3>&- &
  pid=$!
  for i in $(seq 50); do
    curl -s -o /dev/null "http://127.0.0.1:$port/" && break
    sleep 0.1
  done
  run curl -s -o /dev/null -w '%{http_code}' --data signed-out "http://127.0.0.1:$port/"
  junk=$(curl -s -o /dev/null -w '%{http_code}' --data 'robot=abc123' "http://127.0.0.1:$port/")
  kill "$pid"
  [ "$output" = 204 ]
  [ "$(cat "$XDG_STATE_HOME/hetzner-auction-watch/robot-sign-in")" = signed-out ]
  [ "$junk" = 400 ] || {
    echo "took $junk"; return 1
  }
}

@test "records each listing once per price, with its RAM generation" {
  write_feed "$(server 1 'AMD EPYC 7502P' 128 FSN1-DC5 210)" "$(server 2 'AMD Ryzen 7 7700' 64 NBG1-DC3 130 5)"
  watch
  watch
  write_feed "$(server 1 'AMD EPYC 7502P' 128 FSN1-DC5 205)" "$(server 2 'AMD Ryzen 7 7700' 64 NBG1-DC3 130 5)"
  watch
  sightings=$XDG_STATE_HOME/hetzner-auction-watch/sightings.jsonl
  [ "$(wc -l <"$sightings")" -eq 3 ]
  run grep -c '"ddr": 5' "$sightings"
  [ "$output" -eq 1 ]
  run grep -c '"id": 1, .*"price": 206.7' "$sightings"
  [ "$output" -eq 1 ]
}

@test "exits 1 and says why when the feed can't be read" {
  run "$repo/autark8s-tools/bin/autark8s-hetzner-auction-watch" --once --feed "file://$BATS_TEST_TMPDIR/missing.json" --config "$config"
  [ "$status" -eq 1 ]
  [[ $output == *"fetch failed"* ]]
  grep -q FAILED "$XDG_STATE_HOME/hetzner-auction-watch/watch.log"
}

@test "exits 1 without a config, naming where it looked and the sample to copy" {
  write_feed "$(server 1 'AMD EPYC 7502P' 256 FSN1-DC5 180)"
  XDG_CONFIG_HOME=$BATS_TEST_TMPDIR/empty run "$repo/autark8s-tools/bin/autark8s-hetzner-auction-watch" --once --feed "file://$feed"
  [ "$status" -eq 1 ]
  [[ $output == *"no config at $BATS_TEST_TMPDIR/empty/hetzner-auction-watch/config.toml"* ]]
  [[ $output == *"hetzner-auction-watch.example.toml"* ]]
}

@test "exits 1 for a config with a key missing or of the wrong kind, naming the key" {
  write_feed "$(server 1 'AMD EPYC 7502P' 256 FSN1-DC5 180)"
  grep -v '^max_price' "$config" >"$config.cut" && mv "$config.cut" "$config"
  watch
  [ "$status" -eq 1 ]
  [[ $output == *"alert.max_price is missing"* ]]
  write_config 'cpus = "epyc"'
  watch
  [ "$status" -eq 1 ]
  [[ $output == *"alert.cpus must be a list of CPU name parts"* ]]
  write_config 'cpus = ["epyc"]' robot-api
  watch
  [ "$status" -eq 1 ]
  [[ $output == *'alert.order must be "userscript" or "none"'* ]]
}

@test "the sample config scores and alerts as it ships" {
  # 2 x 137 / 181.70 = 151%.
  write_feed "$(server 1 'AMD EPYC 7502P' 256 FSN1-DC5 180)"
  run "$repo/autark8s-tools/bin/autark8s-hetzner-auction-watch" --once --feed "file://$feed" --config "$repo/autark8s-tools/share/hetzner-auction-watch.example.toml"
  [ "$status" -eq 0 ]
  [[ $output == *"HIT #1 AMD EPYC 7502P 256 GB DDR4"*"big memory 151%"* ]]
}

@test "with order none, a hit opens the page without asking for Order, and Robot's sign-in isn't watched" {
  write_config 'cpus = ["epyc"]' none
  write_feed "$(server 1 'AMD EPYC 7502P' 256 FSN1-DC5 180)"
  mkdir -p "$XDG_STATE_HOME/hetzner-auction-watch"
  echo signed-out >"$XDG_STATE_HOME/hetzner-auction-watch/robot-sign-in"
  watch
  [[ $output == *"HIT #1"* ]]
  [[ $output != *"SIGNED OUT"* ]] || {
    echo "$output"; return 1
  }
  wait_for_call "open https://www.hetzner.com/sb/?freetext=EPYC%207502P"
  sleep 1
  ! grep -q "order=" "$CALLS" || {
    echo "asked for Order:"
    cat "$CALLS"; return 1
  }
  ! grep -q "robot.hetzner.com" "$CALLS" || {
    echo "opened Robot:"
    cat "$CALLS"; return 1
  }
}

@test "with order none, nothing listens for the userscript" {
  write_config 'cpus = ["epyc"]' none
  write_feed "$(server 1 'Intel Xeon W-2295' 128 FSN1-DC5 120)"
  port=$((48700 + RANDOM % 1000))
  "$repo/autark8s-tools/bin/autark8s-hetzner-auction-watch" --feed "file://$feed" --config "$config" --sign-in-port "$port" 3>&- &
  pid=$!
  for i in $(seq 50); do
    grep -q "^.* ok " "$XDG_STATE_HOME/hetzner-auction-watch/watch.log" 2>/dev/null && break
    sleep 0.1
  done
  run curl -s -o /dev/null --data signed-in "http://127.0.0.1:$port/"
  kill "$pid"
  [ "$status" -ne 0 ] || {
    echo "something answered on port $port"; return 1
  }
}

@test "alerts on every CPU family the config names, and on no other" {
  # A Threadripper 2950X with 256 GB at 104%, an EPYC 7502P at 151%, and a Xeon W-2295 with 512 GB at 103%.
  write_config 'cpus = ["epyc", "Threadripper"]'
  write_feed "$(server 1 'AMD Ryzen Threadripper 2950X' 256 FSN1-DC5 150)" "$(server 2 'AMD EPYC 7502P' 256 FSN1-DC5 180)" \
    "$(server 3 'Intel Xeon W-2295' 512 FSN1-DC18 306)"
  watch
  [[ $output == *"HIT #1 AMD Ryzen Threadripper 2950X 256 GB"* ]]
  [[ $output == *"HIT #2 AMD EPYC 7502P 256 GB"* ]]
  [[ $output != *"HIT #3"* ]] || {
    echo "alerted on a family the config doesn't name: $output"; return 1
  }
}

@test "without alert.cpus, any CPU with scores alerts, and one without scores is only named" {
  # A Xeon W-2295 with 512 GB at 103%, and an unknown Xeon with 256 GB.
  write_config ''
  write_feed "$(server 1 'Intel Xeon W-2295' 512 FSN1-DC18 306)" "$(server 2 'Intel Xeon Gold 6338' 256 FSN1-DC5 150)"
  watch
  [[ $output == *"HIT #1 Intel Xeon W-2295 512 GB"*"big memory 103%"* ]]
  [[ $output == *"NEW CPU Intel Xeon Gold 6338"* ]]
  [[ $output != *"HIT #2"* ]] || {
    echo "alerted on a CPU without scores: $output"; return 1
  }
}
