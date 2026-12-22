# Iteration 9 — Hetzner auction

Part of [#444](https://github.com/a-h-i/autark8s/issues/444). The [auction design](../auction.md) and [acceptance scenarios](9-auction-scenarios.md) cover choosing a server before creating a project. Ship the Go commands alongside the Python watcher until the retirement checks below pass.

## Commands and boundaries

| Command under `autark8s hetzner auction` | Behaviour                                                                                                                                                  |
| ---------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `list`                                   | Fetch once. Show all ranked offers and unknown CPU warnings without state, notifications or a listener.                                                    |
| `watch --once`                           | Record every sighting, show the top ten scored listings and alert on every match. Read saved status in userscript mode.                                    |
| `watch`                                  | Keep polling until cancelled. Listen for sign-in hints only in userscript mode.                                                                            |
| `watch --open-order ID`                  | Open one page for a positive decimal ID. Ignore config, including `--config` and `order = "none"`. Reject `--once` and `--threshold`. No polling or state. |

Keep command wiring and presentation in `cli/autark8s/cmd/hetzner/auction`. Put feed validation, ranking, timing, history and notifications in `cli/internal/hetzner/auction`. Reuse the TOML dependency and existing XDG and home paths. The [guide](../../../../docs/cli/autark8s-hetzner-auction-watch.md) links to the [settings reference](../../../../docs/cli/hetzner-auction-config.md), sample and optional userscript.

- Read the fixed public HTTPS feed anonymously with no redirects. Send `Cache-Control: no-cache` and `User-Agent: hetzner-auction-watch`. Bound each request to ten seconds and the body to 16 MiB. Validate the timestamp and complete feed before processing any listing. Reject duplicate or nonpositive IDs, invalid prices and missing required data.
- Preserve descriptive Unicode for matching, history and percent-encoded searches. Escape terminal controls, line breaks and bidi controls on output and in logs. Construct fixed browser targets. Never take a URL or command from the feed.
- Ordinary `none` alerts open CPU searches and play a sound. Only userscript hits and the explicit diagnostic add an order fragment. The optional script can send the same request as pressing Order. The user must confirm any purchase in Robot. A diagnostic opener failure exits 1.
- Open hits in order. Wait for browser and sound processes before returning. Play five sounds per hit batch and two per sign-in reminder. Allow quick failures to retry within one ten-second sound budget. A stalled player can consume that budget. Fall back to terminal bells on Linux when the sound or player is absent.

## Ranking and state

Use monthly EUR including one IPv4 address, excluding VAT and setup. Apply datacenter prefixes and listing RAM first. Rank by unrounded CPU Mark × RAM per euro relative to the baseline. Keep feed order for ties. Compare alert RAM, cap and memory floor inclusively. Disks and the fast cores score do not affect alerts.

PassMark lookup ignores case and whitespace. Alert families ignore case and retain spaces. Warn once per wanted unknown model per run. Only explicitly matched unknowns can alert, after scored hits. Hand checks include EPYC 7502 at €137 with 128 and 256 GB scoring 100% and 200%. At €99 and 3854 single thread, DDR5 scores 100% and DDR4 or absent DDR scores 80% with the sample bonus.

Record each distinct ID and price in feed order before filtering. Keep local timestamps and the existing JSONL fields. Disable appends for the run on corruption, an unterminated record or a write failure. Warn and continue alerting even if the log fails. Run one watcher per state directory.

Keep the minimum alerted price per ID in memory. At €130, €130, €135, absent, €132 and €129 only the first and last alert. Restarting at €129 alerts again without adding to the four distinct sightings.

## Timing and cancellation

Poll immediately and then at second 03. A stamp at least 30 seconds beyond the latest accepted stamp is fresh. Retry stale responses every second while the second is below 20, then every five seconds until minute end. On exhaustion process the valid final response once without moving the latest stamp backwards. Any failed attempt discards that poll. Report the tenth consecutive failure and the next recovery.

Bind only `127.0.0.1:47615`. A busy port warns without stopping alerts. Accept bounded POSTs containing only `signed-in` or `signed-out`. Save status atomically. These reports are unauthenticated hints. A missing file means no contact. A readable invalid word still supplies a modification time for silence, without establishing sign-in status. Warn once per fault. Allow 15 minutes from startup or last contact, whichever is later, before a silence reminder. Repeat reminders every 30 minutes until signed in.

Propagate cancellation through HTTP, waits and desktop commands. Close the listener and join handlers before returning. Check exit codes 0 for success, 1 for invalid input or a failed single check and 130 for interruption.

## Evidence

- The [offline replay](../../../../cli/internal/hetzner/auction/testdata/replay/README.md) serves seven reduced frames over loopback at recorded request offsets. Go matches the Python baseline for continuous watch, restart and individual checks, including seven unique sightings. Hand-derived rows cover list output. Separate clock tests check actual retry intervals and deadlines.
- All 14 acceptance tests and 21 Python Bats cases passed. Race checks and both decoder fuzz runs passed. Mutation checks covered ordering, price drops, freshness, failures and listener shutdown.
- On six fresh updates with 786 listing appearances, both implementations matched with browser and sound effects intercepted. The sample produced 133 distinct sightings and no hits. A narrower filter produced one continuous hit in each ordering mode and one per single check.
- Separately, the Linux CLI completed six live polls, received a signed-in hint and released the listener on interrupt. A native `none` check opened one public search tab and played five sounds. List had no side effects. An unavailable log produced a warning without losing the alert. The isolated userscript simulation passed. No order request was made.

## Remaining gates

Main through #945 is integrated and the CLI reference was regenerated. Check for drift before landing and repeat integration and generation as needed.

The macOS waiver supersedes the earlier requirement to verify native browser and audio behaviour before retiring Python. The integrated CLI cross-built for Darwin on amd64 and arm64. Native testing remains optional and unverified, including whether all five sounds play within the time limit.

Keep the existing watcher, tests and both share files during coexistence. At cutover, change the Added note to Breaking with migration instructions. Archive removal remains separate.
