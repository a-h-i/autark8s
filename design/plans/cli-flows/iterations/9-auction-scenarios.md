Status: approved 2026-12-22

# Choosing a Hetzner auction server

This is the [auction](../auction.md) part of [#444](https://github.com/a-h-i/autark8s/issues/444). Run every command outside a project, without credentials. Use the existing example configuration unless stated.

## Inspect and watch

1. Given scored listings and ties, when I run `autark8s hetzner auction list`, I see all eligible scored listings by descending big memory value, ties in feed order. Each shows ID, CPU, RAM, DDR, datacenter, monthly EUR and both values. Wanted models without scores get a separate warning. Nothing writes state, plays sound, opens a browser or listens.
2. Given the same feed, when I run `autark8s hetzner auction watch --once`, I see the scored count, best ten and all hits. It records every listing, even outside my filters, opens each hit in order, plays the hit sound five times per batch and exits without listening. With no hits and no sign-in problem it stays quiet apart from the report and warnings.
3. Given the sample, when I check FSN and NBG listings of 64 GB or more, I see scores where known. HEL and smaller servers are excluded. Monthly EUR includes one IPv4 and excludes VAT and setup. At €137 a 128 GB EPYC 7502 scores 100% memory and 256 GB scores 200%. At €99 and 3854 single thread, DDR5 scores 100% fast cores and DDR4 or unspecified scores 80%. A higher price lowers both.
4. Given a wanted family, when a listing meets the RAM floor, price cap and memory threshold exactly, it qualifies. Falling short on RAM or memory, or exceeding the cap, excludes it regardless of disks and fast cores. Family matches ignore case and preserve spaces. With `--config FILE --threshold 0.05` a 90% offer misses, then qualifies with the same file at 0.15. Neither flag edits the file.
5. Given repeated listings without scores, when I watch, I see one warning per wanted model per run. A matching explicit family can alert within the price and RAM limits after scored hits. Omitting the family filter admits all scored CPUs and only warns about unknown ones.
6. Given a qualifying server at €130, €130, €135, absent, €132 and €129, when I run `autark8s hetzner auction watch`, only €130 and €129 alert. Cancelling stops requests, retries and the listener. Restart at €129 alerts again. Four unique ID and price pairs remain across runs.

## Browser and sign-in

The demonstration intercepts every external action.

7. Given `order = "none"`, when a hit arrives, I hear the hit sound and get a CPU search page without an order fragment. No sign-in check or listener runs.
8. Given `order = "userscript"`, when several hits arrive, each CPU page has its own `#auction-watch-order=<id>`, best memory value first. Only the optional userscript can take me to confirmation. I must confirm a purchase myself.
9. Given an explicit positive listing ID, when I run `watch --open-order ID`, only that diagnostic page opens and the message explains manual confirmation. No polling, history or listener. The explicit diagnostic skips config even when `order = "none"`. With the userscript installed it can send the same request as pressing Order. Reject invalid IDs and combinations with polling options before opening anything.
10. Given continuous userscript mode, when the browser reports to 127.0.0.1:47615, only signed-in or signed-out is saved. Invalid input leaves the last report intact. A busy port warns without stopping auction alerts. A one-shot check reads saved status without listening.
11. Given no previous report, when I watch, there is no reminder. After contact, signed-out or 15 minutes of silence triggers a distinct sound and opens Robot. Repeat every 30 minutes until signed in. Allow 15 minutes on startup for an old report. Preserve the userscript's five-minute refresh.

## Failures and upgrades

12. Given missing or invalid TOML, when I list or poll, I get exit 1 and the path, sample guidance or offending key. Use the existing XDG config and state paths and home fallbacks. Existing example, overrides, JSONL fields, log and sign-in status keep working.
13. Given a previous feed, when watching, try at second 03 after the initial poll. A Last-Modified at least 30 seconds beyond the latest accepted stamp is fresh. Retry stale responses each second until second 20, then every five seconds until minute end. On exhaustion process the last valid response once without moving the latest stamp backwards.
14. Given an unreadable or malformed feed, when I list or check once, I get exit 1 and the cause, with no partial alerts. Continuous watch reports failures, calls out ten consecutive failures and reports recovery after that. A valid next feed can alert. Treat malformed rows and missing or invalid timestamps as feed failures.
15. Given unreadable history or failed writes, when a hit arrives, I get a warning and still receive the alert. Leave damaged history untouched and keep deduplicating alerts in memory. An unavailable log cannot stop alerts.

## Acceptance and release

Demonstrate the three commands outside a project on identical recorded inputs and a restart. Compare exact ordered hits, warnings, scores, URLs and persisted records with Python. Use synthetic cases for missing events, timing and failures. Review every difference. Show help, quickstart, guide, sample and userscript access, and breaking notes.

Before retiring Python, prove a fresh public stream with effects intercepted, race and fuzz checks, Linux and macOS sound and browser behavior and the optional userscript in isolation. No live sign-in or order is authorized. Archive retirement belongs to the wider migration.
