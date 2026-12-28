# Decisions

The decisions behind [a cluster's Alloy](../../observability/observability.md#what-decides-a-clusters-alloy) and [a host's](../../observability/observability.md#7-what-runs-on-a-host) are in the observability design, and so are those behind [the writers' passwords](../../observability/observability.md#who-makes-a-password).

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

### A move of the ingest names the passwords and does not refuse

- **Decided (maintainer, 2026-12-28):** when the ingest's address becomes another, or is stated again, every credential is named before the prompt, the clusters' and the hosts'. A move from the project's own ingest to one outside it is not refused.
- **Why:** nothing is sent by the yes itself, and the command can't tell whether the new ingest takes a password.
- **Rejected:** a refusal with a flag to pass it, which breaks the move that needs no edit. Reopen when a move is found where the line was read past.

### Until iteration 5, a new writer is pointed at its alerts

- **Decided (maintainer, 2026-12-28):** a command that makes a cluster's password names the tenant runbook while the ingest has no Alertmanager config for it.
- **Why:** a tenant without one loses its alerts with no word, and the password step no longer leads a person there.
- **Rejected:** releasing iteration 4 only together with 5.
