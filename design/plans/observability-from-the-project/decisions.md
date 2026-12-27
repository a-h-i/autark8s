# Decisions

The decisions behind a cluster's Alloy are in [the observability design](../../observability/observability.md#what-decides-a-clusters-alloy).

### What marks a project whose hosts have not moved

- **Decided (maintainer, 2026-12-26):** no ingest stated, and the hosts' `alloy_ingest_password`.
- **Why:** the password is the only trace of hosts that send.

### The clusters whole, then the hosts

- **Decided (maintainer, 2026-12-26):** the first iteration brings the key, the derivation, the commands and the update together. The hosts follow in a later one.
- **Why:** a release with the key and no derivation leaves "add an ingest later" as work by hand on every cluster.

### A comment on an Alloy line the update removes

- **Decided (maintainer, 2026-12-27):** it goes with the line, and the release note says so. Comments on lines that stay are kept.
- **Why:** the comment describes a line that is no longer in the file.
- **Rejected:** printing the dropped comments; moving them above the neighbouring entry, which would label a line they did not describe.

### The hosts' own ingest address is removed

- **Decided (maintainer, 2026-12-27):** `alloy_ingest_url_unencrypted` in the hosts' `group_vars` is removed completely in v0.3, in one step. `observability.ingest` is the one source of the address.
- **Why:** a second place to say where telemetry goes is what the plan removes, and v0.3 already carries a breaking change.
- **Rejected:** keeping it as an override (two sources); a transition in which a leftover key is named by `check` when it equals the ingest and refused when it differs (the lead's proposal, more machinery than one release note).
