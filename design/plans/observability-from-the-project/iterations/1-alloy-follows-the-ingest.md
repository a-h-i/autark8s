# Build plan: a cluster's Alloy follows the stated ingest

The builder's working file for iteration 1 ([scenarios](1-alloy-follows-the-ingest-scenarios.md), issue #1467). It is removed before the merge.

## Files

- **`cli/internal/project/ingest.go`:** the one reader of `observability.ingest`, its address, the writer of the key, and the refusal of a project that has not moved.
- **`cli/internal/topology/topology.go`:** a cluster's signals.
- **`cli/internal/entail/alloy.go`:** what a cluster runs of Alloy, its credential's entry, the shared settings, and the stops before Alloy or the ingest is taken from what needs it.
- **`cli/autark8s/cmd/observability/`:** `observability set` and `unset`.
- **`cli/internal/component/`, `cli/internal/project/component.go`:** the names that refuse.
- **`cli/internal/update/observability_ingest.go`:** the update's steps, under the release after v0.2.3.
- **Schemas, `substitution` and the check library, starters, the inventory:** follow the two keys and the moved settings file.

## Steps

1. The two keys: schemas, readers, the refusal, the inventory (6, 7, 13).
2. The derivation: `generated/`, the credential's entry, the settings, the stops (4 to 9).
3. `observability set` and `unset`; the component names; `cluster add` (2, 3, 4, 5, 14).
4. The update's steps (10, 11, 12), then the fixtures moved by it and the update journey's script.
5. The end-to-end stage from `init`, and the live run (1, 8).
6. The pages, the release note, and what was built moved out of the plan.

## What could bite

- A malformed `ingest` or `telemetry` read as "none" would take Alloy away: a table of malformed values, each refused.
- A sync of one cluster empties the settings that LGTM of another reads: the stop looks at every cluster.
- The old and the new `observability-vars.yaml` both listed: the ConfigMap twice. One edit replaces the entry.
- A cluster's entries in an order or with comments of its own: the update edits nodes and keeps comments.
- `update --continue` after two local writers: the steps must go on from the ingest the person stated.

## Choices

- An addition is whatever the cluster's own kustomization has in, or aimed at, the namespace `alloy`.
- A cluster with an addition and no Alloy to give it is refused also when it had none before: it does not build.
- Without an ingest, hosts are sent the address they are sent today.
