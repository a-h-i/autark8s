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

## The ingest's tenants

### A destination is optional, and Slack is the first

- **Decided (maintainer, 2026-12-29):** a tenant's config is [built from its destinations](../../observability/observability.md#the-ingests-tenants). `autark8s observability slack add <tenant>` writes the key with an empty value, and comes as an iteration of its own.
- **Why:** a webhook is a secret from outside that no command can make, and not every tenant wants one.
- **Rejected:** a setting in `autark8s.yaml` for Slack: a second place to keep in step with the secret.

### An empty Slack key keeps the check red

- **Decided (maintainer, 2027-01-01):** between `slack add` and `sops edit`, `autark8s check` fails on the empty value, as on any in a secret.
- **Why:** the tenant's alerts go nowhere until it is filled in, and a red check is what reminds someone. A tenant that wants no webhook has no key.
- **Rejected:** an exception for the Slack file, with only the sync naming the tenant: a forgotten webhook would reach the cluster with everything green.

### The Slack commands leave a tenant with its own config alone

- **Decided (maintainer, 2027-01-01):** `slack add` and `slack remove` both refuse a tenant with an Alertmanager config of its own, and name the file. Its key is made and taken out by hand.
- **Why:** the config is the person's, and it alone decides whether the key is read.
- **Rejected:** reading whether the config uses the key, as the command would have to understand a file a person wrote; adding the key all the same, which may do nothing.

## How writers sign in

### Writers keep their passwords

- **Decided (maintainer, 2026-12-31):** every writer signs in to the ingest with its password, made by the commands and followed by the ingest's list, as [built](../../observability/observability.md#who-makes-a-password). Iterations 7 to 9 are not built.
- **Why:** three spikes ([#1748](https://github.com/a-h-i/autark8s/issues/1748), [#2044](https://github.com/a-h-i/autark8s/issues/2044)) showed that each other scheme moves the list of writers or adds a service and a stronger key to guard, while a password already ties a writer to its tenant, has no limit on tenants and is what an ingest outside the project takes.
- **Rejected:** tokens, client certificates and OAuth2, each with its reason and what would reopen it in [what we are not doing](../../not-doing.md). What the spikes showed of the gateway and of Alloy is in the research pages for [Envoy Gateway](../../research/envoy-gateway.md#signing-writers-in-at-a-listener) and [Alloy](../../research/alloy.md#a-writer-that-is-refused).

## Retention

### Retention by command comes after

- **Decided (maintainer, 2026-12-29):** `retention set` is planned as a follow-up, to go with the other observability commands. The first version is an edit and a sync.
