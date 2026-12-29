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

- **Decided (maintainer, 2026-12-29):** no cluster name is fixed in the platform. `observability.ingest` says which cluster is the ingest, and its tenant is its own name. That cluster runs no Alloy until it runs LGTM, and writes locally from then on.
- **Why:** a tenant called `observability` matched only a cluster of that name (#1683).
- **Rejected:** taking the ingest to be whichever cluster runs LGTM: a writer may come before LGTM, and an outside ingest has no such cluster. The ingest's cluster as a remote writer before LGTM: a password, a credential and a list line that go unused, sent to an address where nothing listens.

### autark8s points, it does not move data

- **Decided (maintainer, 2026-12-29):** a change of tenant or of ingest moves no stored telemetry. Whoever changes it handles the old data or leaves it.
- **Why:** a generic platform cannot promise a migration between stores it does not own. Adopters known today call their ingest cluster `observability`, so the tenant's new name changes nothing for them.

### The ingest's side is derived, and a person's own file wins

- **Decided (maintainer, 2026-12-29):** the tenants' Alertmanager configs, their list and Grafana's tenant list are derived on every sync into `apps/lgtm/generated/`. A tenant's own file in `apps/lgtm/alertmanager/` wins over the derived one, and a name with such a file is a tenant. At the update, a file that still equals what `component add` wrote becomes derived.
- **Why:** files written once by `component add` go stale with the next cluster.
- **Rejected:** sync adding only what is missing to the person's files. It never corrects a list, and it edits files a person owns.

### A destination is optional, and Slack is the first

- **Decided (maintainer, 2026-12-29):** a tenant's config is built from its destinations. With none it has one receiver that sends nowhere. A tenant sends to Slack when its key is in the Slack secret and filled. `autark8s observability slack add <tenant>` writes the key with an empty value, and comes as an iteration of its own.
- **Why:** a webhook is a secret from outside that no command can make, and not every tenant wants one.
- **Rejected:** no config for a tenant without a destination: with read-only storage every notification errors. A setting in `autark8s.yaml` for Slack: a second place to keep in step with the secret.

### A removed cluster's tenant leaves the lists

- **Decided (maintainer, 2026-12-29):** a cluster that is removed or stops sending leaves the derived lists on the next sync. Its rules are deleted by the runbook, and `MimirAlertsNotDelivered` catches a forgotten one.
- **Why:** it needs nothing that remembers a cluster the project no longer has.
- **Rejected:** keeping a config that sends nowhere for the tenant until a person removes it.

### The fix first, then the spike, then the iterations

- **Decided (maintainer, 2026-12-29):** the fix for #1683 is built now. The spike of #1748 comes before iteration 5 (the derived lists) and iteration 6 (Slack by command).
- **Why:** a fix does not wait behind a spike, and the design of 5 sharpens what the spike has to answer.
