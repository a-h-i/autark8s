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

### The stated ingest stays; LGTM only decides local or remote

- **Decided (maintainer, 2026-12-29):** no cluster name is fixed in the platform. `observability.ingest` says which cluster is the ingest, and whether that cluster runs LGTM decides whether its Alloy writes locally. Its tenant is its own name.
- **Why:** a tenant called `observability` matched only a cluster of that name (#1683).
- **Rejected:** taking the ingest to be whichever cluster runs LGTM. A writer may come before LGTM, and an outside ingest has no such cluster.

### autark8s points, it does not move data

- **Decided (maintainer, 2026-12-29):** a change of tenant or of ingest moves no stored telemetry. Whoever changes it handles the old data or leaves it.
- **Why:** a generic platform cannot promise a migration between stores it does not own. Adopters known today call their ingest cluster `observability`, so the tenant's new name changes nothing for them.

### The ingest's side is derived, and a person's own file wins

- **Decided (maintainer, 2026-12-29):** the tenants' Alertmanager configs, their list and Grafana's tenant list are derived on every sync into a `generated/` folder. A tenant's own file in `apps/lgtm/alertmanager/` wins over the derived one.
- **Why:** files written once by `component add` go stale with the next cluster.
- **Rejected:** sync adding only what is missing to the person's files. It never corrects a list, and it edits files a person owns.

### A destination is optional, and Slack is the first

- **Decided (maintainer, 2026-12-29):** a tenant's config is built from its destinations. With none it has one receiver that sends nowhere. `autark8s observability slack add <tenant>` writes the tenant's key with an empty value; the key says the tenant sends to Slack.
- **Why:** a webhook is a secret from outside that no command can make, and not every tenant wants one.
- **Rejected:** no config for a tenant without a destination: with read-only storage every notification errors. A setting in `autark8s.yaml` for Slack: a second place to keep in step with the secret.
