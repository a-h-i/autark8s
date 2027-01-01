# Design

Status: approved 2026-12-31

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iterations 1 to 5, 10 and 11, and the fix that made the ingest cluster's tenant its own name are built and described in the observability design: [a cluster's Alloy and its signals by command](../../observability/observability.md#what-decides-a-clusters-alloy), [a host's Alloy](../../observability/observability.md#7-what-runs-on-a-host), [the writers' passwords](../../observability/observability.md#who-makes-a-password), [the ingest's tenants](../../observability/observability.md#the-ingests-tenants), [LGTM with the ingest](../../observability/observability.md#how-lgtm-comes-to-its-cluster), and [retention](../../observability/observability.md#10-retention). This page holds what is still to be built.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- A new writer needs nothing made by hand.

## Iterations

The order is 6, then 12. Both only add a command and hold no release back.

Iterations 7 to 9, the sign-in with tokens, are [not built](../../not-doing.md): writers keep their passwords ([the decision](decisions.md#how-writers-sign-in)).

### 6. Slack by command

- **Outcome:** nobody types a key name into the Slack secret.
- **Holds:** `autark8s observability slack add|remove <tenant>...` and `slack list [tenant]`, shaped like `cluster signal`. What each does is in [the scenarios](iterations/6-slack-by-command-scenarios.md).
  - `add` writes each tenant's key with an empty value, making the file and its entry in the kustomization if there is none, and says to fill it with `sops edit`.
  - `remove` takes the keys out and brings the derived configs in line in the same run. The last one deletes the file and its entry.
  - `list` shows every tenant, or the one named.
- **Shown by:** a tenant gets Slack with `slack add`, a filled value and a sync.
- **Watch:**
  - `list`, the first `add` and the `remove` that deletes the file need no age key. Every other `add` or `remove` needs an admin's.
  - `add` is refused until the ingest's cluster runs LGTM, and where that cluster takes in the stack without an `apps/lgtm/` of its own, as no tenant config is derived there.
  - `add` and `remove` are refused for a tenant with a file of its own, which they name.
- **Release:** v0.3.

### 12. Retention by command

- **Outcome:** nobody edits YAML to change a period.
- **Holds:** `autark8s observability retention set`, beside the other observability commands. Designed when it is reached.

## Calls made without the maintainer

1. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.
