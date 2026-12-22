# Hetzner auction settings

`autark8s hetzner auction list` and `watch` read the same `config.toml`. Follow the [auction guide](autark8s-hetzner-auction-watch.md) for setup or start with the [sample TOML](https://raw.githubusercontent.com/a-h-i/autark8s/@AUTARK8S_TAG@/cli/internal/hetzner/auction/hetzner-auction-watch.example.toml).

Run `autark8s hetzner auction init` offline to create the sample without overwriting an existing file. Review it at `~/.config/hetzner-auction-watch/config.toml`. If you set `XDG_CONFIG_HOME`, use `$XDG_CONFIG_HOME/hetzner-auction-watch/config.toml` instead. Use the same `--config FILE` for `init`, `list` and `watch` to choose another path.

All five sections are required. Only `alert.cpus` is optional. Numbers can be integers or decimals. Prices are monthly amounts in euros, including one IPv4 address and excluding VAT and setup fees.

## Choose which servers to compare

```toml
[listings]
# Match at least one datacenter prefix. Case matters.
datacenters = ["FSN", "NBG"]

# Minimum RAM in GB to appear in the rankings.
min_ram_gb = 64
```

`FSN` matches Falkenstein, `NBG` Nuremberg and `HEL` Helsinki. Use a longer prefix such as `"FSN1-DC8"` to narrow the search. The watcher records sightings even outside these filters.

## Choose when to alert

A scored server must pass both the listing filters and the alert conditions. Here, 64 GB is enough for the rankings. An alert requires at least 128 GB.

```toml
[alert]
# Match any part of the CPU name, ignoring case. Spaces matter.
# Omit this key to allow all scored CPUs. An empty list is invalid.
cpus = ["epyc", "threadripper"]

# Minimum RAM in GB for an alert.
min_ram_gb = 128

# Maximum monthly price in EUR, inclusive. Must be positive.
max_price = 400

# Accept scores up to 15% below the big memory baseline.
threshold = 0.15

# "none" opens a CPU search page and plays a sound.
# "userscript" also asks the browser script to press Order.
order = "userscript"
```

A `threshold` of `0.15` accepts scores of 85% or higher. Set it to `0` to require 100%, or use `watch --threshold 0` for one run. During a run, the same listing alerts again only below its last alert price.

`"userscript"` also enables sign-in reminders. **`watch --open-order ID` ignores the entire config**, even `order = "none"`. With the userscript installed, it sends the same request as pressing **Order**. You still confirm the purchase yourself in Robot.

## Set the big memory baseline

Choose a server you would rent as your 100% reference. All three values must be positive.

```toml
[baseline.big_memory]
# PassMark CPU Mark score of the reference CPU.
cpu_mark = 51121

# RAM in GB on the reference server.
ram_gb = 128

# Monthly price of the reference server in EUR.
price = 137
```

This score determines ranking and alerts. It compares CPU Mark × RAM per euro. With the same CPU and price, a server with 256 GB scores 200% against this baseline.

## Compare single-thread performance

The fast cores score compares single-thread performance per euro. It does not affect ranking or alerts. You can use a different reference server here. All three values must be positive.

```toml
[baseline.fast_cores]
# PassMark Single Thread Rating of the reference CPU.
single_thread = 3854

# Monthly price of this reference server in EUR.
price = 99

# Divide the score by this factor for non-DDR5 or unknown memory.
ddr5_bonus = 1.25
```

DDR5 gets the full score. At `1.25`, a server with DDR4 that would score 100% gets 80%. Set `ddr5_bonus = 1` to ignore memory generation.

## Add CPU scores

Add one line per model using the full auction name in quotes and its [PassMark](https://www.cpubenchmark.net/) scores. Model lookup ignores case and whitespace. If several spellings match, the last entry wins.

```toml
[passmark]
# "CPU name" = [CPU Mark, Single Thread Rating]
"AMD EPYC 7502" = [51121, 2050]
```

A model that passes the listing and CPU filters but lacks scores triggers a `NEW CPU` warning once per run. It can still alert if it matches an explicit `alert.cpus` entry and meets the location, RAM and price limits. Without `alert.cpus`, unscored models only produce a warning.
