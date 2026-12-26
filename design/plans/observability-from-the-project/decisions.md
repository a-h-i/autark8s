# Decisions

## The approach

### Derive Alloy from a stated fact

- **Decided (maintainer, 2026-12-24):** where telemetry goes is a fact of the project, and `cluster sync` derives each cluster's Alloy from it. It arrives without a breaking change, through `autark8s update`.
- **Why:** storage and DNS are derived this way already. A writer picked by hand in a file the person owns lets them write a cluster that crash-loops.
- **Rejected:** `cluster add` writes `infra:alloy:write-remote` with a generated credential, as [the quickstart plan](../quickstart-first-cluster/decisions.md) had it. A new project then sends to an ingest it does not have, and the writer can still be removed by hand.
- **Rejected:** a base Alloy whose writer has no endpoint, which the writer components replace. It stops the crash loop and leaves the writer a choice made by hand.
- **Rejected:** Alloy arrives with its writer: `cluster add` lists no Alloy, and the writer components add it. It closes #639 with no setting, and leaves the writer a choice made by hand and the hosts' password in place.

## The setting

### A project without the key has no ingest

- **Decided (maintainer, 2026-12-26):** a missing `observability.ingest` means nothing is sent. `autark8s update` writes the key for a project on v0.2, and the commands refuse a project that has not moved. It is the pattern of [certificate issuers](../certificate-issuers/decisions.md).
- **Why:** the key has one meaning, and the setting behaves as its neighbour does.
- **Rejected:** a project without the key stays as in v0.2, and the key turns derivation on. Two ways of running Alloy would live side by side with no end, and a missing key would go on naming a cluster that may not exist.

### What marks a project that has not moved

- **Decided (plan, 2026-12-26, for the maintainer's yes):** no ingest stated, and `base_remote_url`, a cluster that lists `controllers/alloy`, or the hosts' `alloy_ingest_password`.
- **Why:** `kubernetes/settings/observability-vars.yaml` is shared and written by every sync, so a sync of such a project would empty the URL its clusters send to. The password is the only trace of hosts that send.

### One key with two shapes

- **Decided (plan, 2026-12-24, for the maintainer's yes):** `ingest` is a cluster with an optional `url`, or a `url`.
- **Rejected:** `observability.cluster` beside `base_remote_url`: the URL's meaning would depend on the other key.

### The update always writes the key

- **Decided (plan, 2026-12-24, for the maintainer's yes):** the step writes the address the project sends to today, also where nothing answers there.
- **Why:** nothing in the files says whether an ingest exists. The hosts' password is in every project.
