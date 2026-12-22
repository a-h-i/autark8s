# Public Server Auction replay

Run `go test ./autark8s/cmd/hetzner/auction -run TestRecordedSequence` from cli. This uses only Go and an ephemeral HTTP server on loopback. No account, external request or desktop action is needed.

The source is the public feed in sequence.json. Frames 53–59 come from the minute samples of 21 December 2026 at 02:29:08 through 02:35:08 UTC. Keep every appearance of the five selected IDs in source order. Only the server array and serverCount were reduced. Requests keep their actual microsecond offsets, status and Last-Modified values. Frames 53/54 and 57/58 repeat. The replay clock advances to the next recorded request for every wait. TestCadence separately checks requested sleeps.

The Python watcher at 374e3730 produced python.json with replay.toml in UTC and effects intercepted. The end-of-trace result marks a harness stop. Each sound event includes the repetition count. Hand checks use synthetic PassMark values and include €1.70 IPv4. At €86.70 the i7 scores 100% and 80%. At €85.70 it scores 101% and 81%. The i5 scores 196% and 78% at €132.70 and 197% and 79% at €131.70. The unscored Xeon qualifies under the €140 cap. Ties keep feed order.

| Frame         | Expected new hits in order         |
| ------------- | ---------------------------------- |
| 53            | 3136349, 3132443, 3133473, 3137672 |
| 54, 58        | stale retries                      |
| 55            | 3136349                            |
| 56            | 3132443                            |
| 57            | none                               |
| 59            | 3132539                            |
| restart on 59 | 3136349, 3132539, 3133473          |

Expect seven distinct sightings and no new records on restart. The Xeon disappears after 56. This selection cannot demonstrate a price increase, rejection by filters, deadline exhaustion or ten-row truncation.

To refresh, audit a separate public capture for gaps, valid responses and duplicate IDs. Choose a contiguous window with ties, unchanged responses, drops, disappearance, arrival and an unscored match. Preserve actual gaps and the original filter. Retain only selected rows, update counts and regenerate the manifest. Derive outcomes independently, then compare against the pinned watcher with isolated state, clock, listener and notifications. Review each difference before replacing fixtures. Keep unrelated headers and raw captures out of Git.
