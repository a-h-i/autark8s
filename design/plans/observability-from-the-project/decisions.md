# Decisions

The decisions behind a cluster's Alloy are in [the observability design](../../observability/observability.md#what-decides-a-clusters-alloy).

### A project with no ingest and a hosts' password is not refused

- **Decided (maintainer, 2026-12-27):** nothing refuses such a project, and no update step moves it. Its password is unused.
- **Why:** v0.2.4's update states an ingest for every project, and an update to v0.3.0 passes through it. What is left without one dropped it on purpose, with `observability unset`.
- **Rejected:** the mark "no ingest stated, and the hosts' `alloy_ingest_password`" with a refusal by the host commands (decided 2026-12-26, before this was seen): it would stop the projects that did what the v0.2.4 note advises.

### Without an ingest, a host's Alloy is installed and off

- **Decided (maintainer, 2026-12-27):** the package is installed and kept at the release's version; the service is neither enabled nor started.
- **Why:** stating an ingest later is then one `host configure`, and `host update` has one path.
- **Rejected:** skipping the install (the lead's proposal).

### Breaking changes in v0.3

- **Decided (maintainer, 2026-12-27):** iterations 3 and 4 may break, as v0.3 does already. The outline's "no breaking change" held for the iterations that went into v0.2.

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
