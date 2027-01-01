# Design

Status: approved 2026-12-31

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iterations 1 to 6, 10 and 11, and the fix that made the ingest cluster's tenant its own name are built and described in the observability design: [a cluster's Alloy and its signals by command](../../observability/observability.md#what-decides-a-clusters-alloy), [a host's Alloy](../../observability/observability.md#7-what-runs-on-a-host), [the writers' passwords](../../observability/observability.md#who-makes-a-password), [the ingest's tenants and Slack by command](../../observability/observability.md#the-ingests-tenants), [LGTM with the ingest](../../observability/observability.md#how-lgtm-comes-to-its-cluster), and [retention](../../observability/observability.md#10-retention). This page holds what is still to be built.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- A new writer needs nothing made by hand.

## Iterations

Iteration 12 is left. It only adds a command and holds no release back.

Iterations 7 to 9, the sign-in with tokens, are [not built](../../not-doing.md): writers keep their passwords ([the decision](decisions.md#how-writers-sign-in)).

### 12. Retention by command

- **Outcome:** nobody edits YAML to change a period.
- **Holds:** `autark8s observability retention set`, beside the other observability commands. Designed when it is reached.

## Calls made without the maintainer

1. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.
