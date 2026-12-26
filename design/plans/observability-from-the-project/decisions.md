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

- **Decided (maintainer, 2026-12-26):** no ingest stated, and `base_remote_url`, a cluster that lists `controllers/alloy`, or the hosts' `alloy_ingest_password`.
- **Why:** `kubernetes/settings/observability-vars.yaml` is shared and written by every sync, so a sync of such a project would empty the URL its clusters send to. The password is the only trace of hosts that send.

### One key with two shapes

- **Decided (maintainer, 2026-12-26):** `ingest` is a cluster with an optional `url`, or a `url`.
- **Rejected:** `observability.cluster` beside `base_remote_url`: the URL's meaning would depend on the other key.

### The update always writes the key

- **Decided (maintainer, 2026-12-26):** the step writes the address the project sends to today, also where nothing answers there.
- **Why:** nothing in the files says whether an ingest exists. The hosts' password is in every project.

## The commands and the signals

### A cluster's signals are a list in its topology file

- **Decided (maintainer, 2026-12-26):** `telemetry.signals` in `topology/clusters/<cluster>.yaml`, and commands that add, remove and list.
- **Why:** a writer does not mean every signal. With a list, stating an ingest is one edit for the whole project, and dropping it leaves nothing to take out of each cluster.
- **Rejected:** signals stay components a person adds to the cluster's kustomization. Adding an ingest later would mean adding them on every cluster, and they would break the build when the ingest goes.

### A cluster's signals are opt-in: without the key it sends nothing

- **Decided (maintainer, 2026-12-26):** a cluster without `telemetry.signals` sends nothing, as with `[]`. `autark8s cluster add` writes `[metrics, logs, audit]` into a new cluster's file, and the update writes each moved cluster's signals, always.
- **Why:** no absent key switches something on, as with the ingest. A cluster's file shows what it sends. The update writes what each cluster has today, so a cluster that ran no Alloy needs nothing written to stay as it is.
- **Rejected:** `metrics`, `logs` and `audit` when the key is missing. A cluster whose Alloy entries a person had taken out would have been given Alloy by the next sync after the update.
- **Rejected:** a required key. A project that has not run the update would fail its schema in every cluster file, and the hosts' inventory checks topology files against the schemas, so it could stop a host command such as `host unlock`. Which files the inventory reads was not checked.

### One command states the ingest

- **Decided (maintainer, 2026-12-26):** `autark8s observability set` and `unset`, after `autark8s repo set`. A hand edit and a sync do the same.
- **Rejected:** the fact follows from `cluster component add <cluster> app:lgtm`. It would hide a setting of the whole project in one cluster's component, and an ingest outside the project has no component.

### The clusters whole, then the hosts

- **Decided (maintainer, 2026-12-26):** the first iteration brings the key, the derivation, the commands and the update together. The hosts follow in a later one.
- **Why:** a release with the key and no derivation leaves "add an ingest later" as work by hand on every cluster.
- **Rejected:** the key first and the derivation in a second release, as certificate issuers split it. It ships sooner, and the scenarios showed a cluster made in between has no command that gives it Alloy.

### The ingest's cluster need not exist

- **Decided (maintainer, 2026-12-26):** `check` notes a named cluster that is missing and refuses nothing.
- **Why:** the address is stated, and hosts are set up, before the cluster behind it exists.
