# Decisions

The decisions behind [a cluster's Alloy](../../observability/observability.md#what-decides-a-clusters-alloy) and [a host's](../../observability/observability.md#7-what-runs-on-a-host) are in the observability design.

### Breaking changes in v0.3

- **Decided (maintainer, 2026-12-27):** iterations 3 and 4 may break, as v0.3 does already. The outline's "no breaking change" held for the iterations that went into v0.2.

### The clusters whole, then the hosts

- **Decided (maintainer, 2026-12-26):** the first iteration brings the key, the derivation, the commands and the update together. The hosts follow in a later one.
- **Why:** a release with the key and no derivation leaves "add an ingest later" as work by hand on every cluster.

### A comment on an Alloy line the update removes

- **Decided (maintainer, 2026-12-27):** it goes with the line, and the release note says so. Comments on lines that stay are kept.
- **Why:** the comment describes a line that is no longer in the file.
- **Rejected:** printing the dropped comments; moving them above the neighbouring entry, which would label a line they did not describe.

## Passwords

### Sync and the host commands make a tenant's password

- **Decided (maintainer, 2026-12-28):** the commands that set a writer up make its password and bring the ingest's line in line with it, as sync makes the DNS TSIG key. No new command.
- **Why:** a step nobody runs cannot be forgotten, and the password is the only credential whose two sides are both in the project.
- **Rejected:** one command that makes every tenant's password, which is one more thing to run; deriving every password from one project secret, which adds a secret whose rotation rotates every tenant.

### An ingest outside the project keeps its password by hand

- **Decided (maintainer, 2026-12-28):** nothing is generated where the ingest is a URL alone.
- **Why:** the password is issued there, and the project holds no file of the receiver.

### Rotation is left out

- **Decided (maintainer, 2026-12-28):** the first version makes a missing password and keeps one that is there.
- **Why:** a rotation has an order of its own between writer and ingest, and a cluster's Alloy reads the password when it starts.
