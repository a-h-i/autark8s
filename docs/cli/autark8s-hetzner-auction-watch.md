# Watch the Hetzner Server Auction

Use `autark8s hetzner auction` to find [auction servers](https://www.hetzner.com/sb/) that fit your budget and workload. You can start before creating a project or signing in to Robot.

`autark8s hetzner auction watch` takes the flags, config and history of the Python command `autark8s-hetzner-auction-watch`, which releases before v0.2.0 shipped. Run one watcher at a time.

## Get started

Create the sample config offline. This prints the path and stops without starting the watcher. It never replaces an existing file.

```sh
autark8s hetzner auction init
```

Review `~/.config/hetzner-auction-watch/config.toml` or `$XDG_CONFIG_HOME/hetzner-auction-watch/config.toml` if you set `XDG_CONFIG_HOME`. To choose another path, pass the same `--config FILE` to `init`, `list` and `watch`. You can also download the [sample config](https://raw.githubusercontent.com/a-h-i/autark8s/@AUTARK8S_TAG@/cli/internal/hetzner/auction/hetzner-auction-watch.example.toml) directly.

The [auction settings reference](hetzner-auction-config.md) explains every TOML key and both scores. The sample alerts on EPYC or Threadripper servers in Falkenstein or Nuremberg with at least 128 GB of RAM for up to €400 a month. Set `order = "none"` under `[alert]` for CPU search pages and sound without an Order request.

Compare all scored listings without opening tabs, playing sounds or recording history.

```sh
autark8s hetzner auction list
```

## Get alerts

A single check shows the ten best scored listings, records sightings and alerts on every match. **It can open browser tabs and play a sound.** The sample enables the optional userscript, which can press **Order** if installed. You confirm any purchase yourself in Robot.

```sh
autark8s hetzner auction watch --once
```

macOS uses `open` and `afplay`. Linux uses `xdg-open` and the first available player from `pw-play`, `paplay` and `aplay`. If the freedesktop sound file is missing or no player is available, Linux uses the terminal bell.

To keep watching, omit `--once`. Press Ctrl+C to stop.

```sh
autark8s hetzner auction watch
```

The watcher checks every minute. Each `HIT` opens a page filtered by CPU, best value first. During a run, the same listing alerts again only when its price falls below its last alert price. Restarting resets alerts.

## Open Robot’s confirmation page

Install the [userscript](https://github.com/a-h-i/autark8s/blob/@AUTARK8S_TAG@/cli/internal/hetzner/auction/hetzner-auction-watch.user.js) in Tampermonkey, set `order = "userscript"` and keep a Robot tab open. On a hit, the script presses **Order** for that listing. **You still have to confirm the purchase in Robot.**

To try one listing, replace `ID` with its number. **This command ignores the entire config, including `--config FILE` and `order = "none"`.** With the userscript installed, it sends the same request as pressing **Order**. The Go command exits with status 1 if the browser opener fails.

```sh
autark8s hetzner auction watch --open-order ID
```

The script refreshes an idle Robot tab every five minutes and reports only `signed-in` or `signed-out` to `127.0.0.1:47615`. After the first report, the watcher reminds you if you sign out or reports stop for 15 minutes. Reminders repeat every 30 minutes until you sign in again.

## Find your history

Under `${XDG_STATE_HOME:-~/.local/state}/hetzner-auction-watch/`, `sightings.jsonl` records each listing once per price across runs. `watch.log` records polls and errors. `robot-sign-in` holds the last sign-in report.
