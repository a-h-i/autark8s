# Decisions

## The approach

### Derive Alloy from a stated fact

- **Decided (maintainer, 2026-12-24):** where telemetry goes is a fact of the project, and `cluster sync` derives each cluster's Alloy from it. It arrives without a breaking change, through `autark8s update`.
- **Why:** storage and DNS are derived this way already. A writer picked by hand in a file the person owns lets them write a cluster that crash-loops.
- **Rejected:** `cluster add` writes `infra:alloy:write-remote` with a generated credential, as [the quickstart plan](../quickstart-first-cluster/decisions.md) had it. A new project then sends to an ingest it does not have, and the writer can still be removed by hand.
- **Rejected:** a base Alloy whose writer has no endpoint, which the writer components replace. It stops the crash loop and leaves the writer a choice made by hand.
- **Rejected:** Alloy arrives with its writer: `cluster add` lists no Alloy, and the writer components add it. It closes #639 with no setting, and leaves the writer a choice made by hand and the hosts' password in place.

## The setting

### A project without the key is as today

- **Decided (plan, 2026-12-24, for the maintainer's yes):** `observability.ingest` turns derivation on. Without it every command does what it does in v0.2.
- **Why:** `kubernetes/settings/observability-vars.yaml` is shared and written by every sync, so a new meaning for a missing key would take the URL from a project that has not moved.
- **Rejected:** a missing key means no ingest, and the update writes the key. A project that takes the CLI before the update, or whose update left a cluster as it was, loses its URL; hosts that send with no cluster writer are skipped.

### One key with three shapes

- **Decided (plan, 2026-12-24, for the maintainer's yes):** `ingest` is `none`, a cluster with an optional `url`, or a `url`.
- **Rejected:** `observability.cluster` beside `base_remote_url`: the URL's meaning would depend on the other key, and "none" would have no word.

### The update never states `none`

- **Decided (plan, 2026-12-24, for the maintainer's yes):** the step writes the address the project sends to today, also where nothing answers there.
- **Why:** nothing in the files says whether an ingest exists. The hosts' password is in every project.
