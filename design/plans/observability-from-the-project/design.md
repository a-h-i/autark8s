# Design

Status: approved 2026-12-26

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iterations 1 to 3 are built and described in the observability design: [a cluster's Alloy and its signals by command](../../observability/observability.md#what-decides-a-clusters-alloy), and [a host's Alloy](../../observability/observability.md#7-what-runs-on-a-host). This page holds what is still to be built.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- A new writer needs nothing made by hand.

## Iterations

### 4. A new writer needs nothing made by hand

Designed when it is reached: `cluster sync` makes a writer's credential when the ingest is the project's own, and the ingest learns its hash, its Alertmanager route and its place in Grafana.

- **Release:** v0.3.

## Calls made without the maintainer

1. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.
