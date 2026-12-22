# Hetzner auction in Go

The auction work is complete. [List and watch](https://github.com/a-h-i/autark8s/pull/952) and [offline configuration](https://github.com/a-h-i/autark8s/pull/967) have merged.

The [auction decision](decisions.md#hetzner-auction-support) keeps the Go commands in the CLI. The Go commands use the same config and history. The sample and userscript live together in `cli/internal/hetzner/auction/` in tagged source.

## Commands and compatibility

Run all three commands outside a project. The [acceptance scenarios](iterations/9-auction-scenarios.md) cover configuration, alerts, failures and the browser boundary.

- `autark8s hetzner auction init` writes a sample configuration offline.
- `autark8s hetzner auction list` reads one feed and prints ranked results without writing history, playing sounds, opening pages or starting a listener.
- `autark8s hetzner auction watch --once` replaces the Python command's `--once`, including alerts and recording sightings.
- `autark8s hetzner auction watch` follows the feed until cancelled. Keep the optional userscript, its loopback sign-in protocol and the single-listing order-page diagnostic. Purchase confirmation remains manual.

The explicit `watch --open-order ID` diagnostic skips configuration, including `order = "none"`, as in Python. Explain before the example that the userscript can send an order request. Ordinary alerts with ordering disabled open only the CPU search.

Keep the existing TOML keys, config and state paths, JSONL history, configuration overrides and sample configuration. Link the sample and userscript at the documentation release tag. Update the existing guide, quickstart and breaking changes with the new commands.

## Implementation

Keep command parsing and output in the CLI. In `cli/internal/hetzner/auction`, separate feed decoding, scoring, filtering and stable ranking from the polling loop. Use the existing Go TOML dependency. Calculate the monthly EUR price including IPv4 and excluding VAT.

The loop owns feed freshness, retry timing, alerts and sign-in reminders. Supply a clock, HTTP client, history location and notification handlers so tests can advance time and intercept effects. Persist sightings across runs. Keep the lowest price alerted per server and unknown CPU warnings scoped to one run, as in Python.

## Recorded feed and refresh procedure

The [replay fixture](../../../cli/internal/hetzner/auction/testdata/replay/README.md) covers seven frames and five listings. The Go replay matched the Python baseline in [#952](https://github.com/a-h-i/autark8s/pull/952). To refresh the fixture, follow the original capture procedure.

1. Sample the watcher's public Hetzner auction feed once per minute for an initial 24 hours. Capture once for both implementations. Save UTC request times, HTTP status, original `Last-Modified` values and response bodies outside Git. Record gaps and respect server backoff. Use no Robot session, credentials or browser automation.
2. Select a small set of real listing IDs across consecutive snapshots showing arrivals, repeated listings, a price drop and disappearances. Extend the capture if needed. Keep all appearances of those IDs within the selected windows, their order, original prices and JSON structure. Preserve repeated responses and timing gaps. Never invent missing events in the recorded fixture.
3. Commit the reduced sequence under Go `testdata` with a manifest of source, capture window, offsets, headers needed for replay, selection rules and refresh instructions. Include a fixed test configuration and independently reviewed expected outcomes. Keep raw captures and unrelated headers out of the repository.

## Prove the port

- **Before implementation**, map the 21 scenarios in `tests/scripts/hetzner-auction-watch.bats` to behaviour tests. Run Python against the recorded sequence and save its observable results. Demonstrate that the new tests catch a broken implementation.
- **Offline integration test.** Serve the sequence from a local HTTP server with the recorded headers. Advance a fake clock through the original intervals in one continuous watcher session. Use temporary state and intercept sound and browser actions. Check exact ordered hits, target URLs, unknown CPU warnings and JSONL records. A qualifying server alerts on first sight, stays quiet at the same price and alerts again below its previous alert price. Restart against the same history and check that sightings stay unique. CI needs neither Hetzner access nor wall-clock waits.
- **Compare implementations.** Replay identical inputs through Python and Go before removing Python. Compare IDs, scores, tie order, notifications, persisted records and failures. Normalise incidental timestamps and paths. Review every discrepancy. Keep the replay and expected outcomes runnable in Go alone.
- **Independent checks.** Calculate both baseline scores by hand. Test DDR adjustments, IPv4 pricing, exact thresholds, price caps, RAM floors and unknown CPUs with and without a family filter. Increasing price lowers both scores. Increasing RAM raises the memory score.
- **Separate synthetic cases.** Check price increases, previously alerted prices after a rise, local timestamps outside UTC and sightings outside the listing filters. Exercise stale timestamps around the 30-second freshness boundary, malformed feeds, outages and recovery, failed history writes, cancellation, sign-in expiry and disabled ordering. Check that history failures leave alerts working. Fuzz feed and config decoding and run Go's race detector.
- **Live proof.** Compare both implementations on the same fresh feed stream with notifications intercepted. Separately verify sound, browser and optional userscript behaviour on Linux. Native macOS testing is optional and remains unverified. The integrated CLI cross-built for Darwin on amd64 and arm64. Never confirm an order.

Keep the Go replay and compatibility tests when [the archive is removed](migration.md#3-switch-new-and-existing-projects-together). The [implementation PR](https://github.com/a-h-i/autark8s/pull/952) records the comparison and live checks.
