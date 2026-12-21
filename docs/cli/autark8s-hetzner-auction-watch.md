# Watching the Hetzner Server Auction

`autark8s-hetzner-auction-watch` polls the [Hetzner Server Auction](https://www.hetzner.com/sb/) and alerts when a listing is good value by your own measure. Cheap listings are gone within a minute or two, so a person watching the page misses them.

It is not affiliated with Hetzner. It never buys anything: a purchase always takes your click on Robot's confirmation page.

## Set it up

1. Copy the sample config and make it yours:

   ```sh
   mkdir -p ~/.config/hetzner-auction-watch
   cp autark8s-tools/share/hetzner-auction-watch.example.toml ~/.config/hetzner-auction-watch/config.toml
   ```

2. See what it makes of the auction right now:

   ```sh
   autark8s-hetzner-auction-watch --once
   ```

3. Leave it running:

   ```sh
   autark8s-hetzner-auction-watch
   ```

It needs Python 3.11 or later and nothing else. `--config FILE` reads another config, and `--threshold` overrides the config's for one run.

## What a hit does

For each hit the watcher prints a `HIT` line, plays a sound and opens the auction page filtered to that server's CPU, the best value first. It alerts once per server, and again only if that server's price drops.

- The browser opens with `open` on macOS and `xdg-open` on Linux.
- The sound plays with `afplay` on macOS. On Linux it uses the first of `pw-play`, `paplay` or `aplay` that is installed, with the freedesktop "complete" sound. Without one, it rings the terminal bell.

## The config

Prices are EUR per month with one IPv4 address, without VAT, as the auction page shows them.

| Key                    | Meaning                                                                                                                    |
| ---------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `listings.datacenters` | Datacenter name prefixes whose listings are scored: `FSN` (Falkenstein), `NBG` (Nuremberg), `HEL` (Helsinki)               |
| `listings.min_ram_gb`  | Listings with less RAM are ignored                                                                                         |
| `alert.cpus`           | Parts of the CPU name, any case. A listing can alert when its CPU name contains one of them. Leave the key out for any CPU |
| `alert.min_ram_gb`     | A hit has at least this much RAM                                                                                           |
| `alert.max_price`      | A hit costs at most this                                                                                                   |
| `alert.threshold`      | A hit's big memory value is at least 100% minus this: `0.15` alerts from 85%                                               |
| `alert.order`          | `"userscript"`: the opened page asks the userscript to press Order. `"none"`: alert only                                   |
| `baseline.big_memory`  | The server that scores 100% on big memory value: `cpu_mark`, `ram_gb`, `price`                                             |
| `baseline.fast_cores`  | The server that scores 100% on fast cores value: `single_thread`, `price`, `ddr5_bonus`                                    |
| `passmark`             | Each CPU's scores: `"CPU name" = [CPU Mark, single thread]`                                                                |

A good baseline is a server you already run, or the new server you would buy if the auction had nothing: an auction server is only worth chasing if it beats it.

### Which CPUs alert

Each entry of `alert.cpus` is a piece of text. A listing's CPU is wanted when its name, as the auction lists it, contains one of the entries. Case doesn't matter; spaces do.

| Entry         | Matches                                                              |
| ------------- | -------------------------------------------------------------------- |
| `"ryzen"`     | Every Ryzen, including Threadripper ("AMD Ryzen Threadripper 2950X") |
| `"ryzen 9"`   | Only Ryzen 9 models                                                  |
| `"epyc"`      | Every EPYC                                                           |
| `"7502"`      | EPYC 7502 and 7502P                                                  |
| `"amd"`       | Every AMD CPU                                                        |
| `"xeon gold"` | Only Xeon Gold models                                                |

- The auction doesn't spell every name the same way: it lists "Intel XEON E-2176G" and "Xeon E3-1270V3". `--once` prints the names as listed.
- A wanted CPU is not yet a hit. The listing must also have `alert.min_ram_gb` or more, cost at most `alert.max_price`, and reach the threshold on big memory value.

### CPU scores

The scores are [PassMark](https://www.cpubenchmark.net/)'s CPU Mark and single thread rating. The sample config holds a few; add the CPUs you care about from PassMark's site.

A listing whose CPU has no scores can't be valued. The watcher prints a `NEW CPU` line once per such model:

- With `alert.cpus` set, a listing of that model also alerts, at any price up to the cap, so that you can check its value by hand.
- Without `alert.cpus`, it only prints the line.

## How the two values are calculated

Each compares a server per euro with its baseline.

- **Big memory value**, for workloads that need lots of RAM and many cores:

  ```text
  (CPU Mark / baseline cpu_mark) x (RAM GB / baseline ram_gb) x (baseline price / price)
  ```

  Twice the baseline's RAM at the same CPU and price is 200%; half its CPU Mark is 50%. RAM speed does not count.

- **Fast cores value**, for workloads that need quick cores and fast RAM, not much of it:

  ```text
  (single thread / baseline single_thread) x RAM factor x (baseline price / price)
  ```

  The RAM factor is 1 for DDR5 and 1 / `ddr5_bonus` for DDR4. RAM size does not count, and neither do setup fees.

Only big memory value alerts. `--once` shows fast cores value next to it, for comparison. The DDR generation comes from the listing's description, and is DDR4 when it doesn't say.

## The userscript

`autark8s-tools/share/hetzner-auction-watch.user.js` does the parts that need your Robot session in the browser. It is only used with `alert.order = "userscript"`. To install it, add Tampermonkey to your browser, open its dashboard and paste the file as a new script. Keep a Robot tab open.

- **Pressing Order.** The watcher opens the auction page with `#auction-watch-order=<id>`, and the userscript sends the same request as the page's Order button to Robot's order confirmation. Robot's confirmation page then waits for your click.
- **Staying signed in.** The userscript reloads an open Robot tab every 5 minutes, and tells the watcher on `127.0.0.1:47615` whether Robot let you in. Only the words `signed-in` or `signed-out` are sent. If Robot signed you out, or the userscript has been quiet for 15 minutes, the watcher plays a different sound and opens Robot, which leads to the sign-in page. It reminds you every 30 minutes until you are back. Until the userscript first reports, the watcher runs without it.

`autark8s-hetzner-auction-watch --open-order ID` opens the page for one listing, to try the userscript.

## When it polls

Hetzner regenerates the auction feed once a minute. Each minute the watcher starts asking at second :03 and retries every second until it gets a feed newer than the last one. Now and then the feed arrives later in the minute, so after second :20 it asks every 5 seconds until the minute ends.

## Files it writes

Under `${XDG_STATE_HOME:-~/.local/state}/hetzner-auction-watch/`:

- `watch.log`: one line per poll.
- `robot-sign-in`: the userscript's last word and, as the file's time, when.
- `sightings.jsonl`: every listing the first time it is seen at a price. [Server Radar](https://radar.iodev.org/) keeps a longer history of the auction.
