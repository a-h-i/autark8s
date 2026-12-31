# Design

Status: approved 2026-12-31

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iterations 1 to 5, iteration 10 and the fix that made the ingest cluster's tenant its own name are built and described in the observability design: [a cluster's Alloy and its signals by command](../../observability/observability.md#what-decides-a-clusters-alloy), [a host's Alloy](../../observability/observability.md#7-what-runs-on-a-host), [the writers' passwords](../../observability/observability.md#who-makes-a-password), [the ingest's tenants](../../observability/observability.md#the-ingests-tenants), and [retention](../../observability/observability.md#10-retention). This page holds what is still to be built.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- A new writer needs nothing made by hand.

## Iterations

The order is 11, then 6 and 12. Iteration 11 would break a project after v0.3, so v0.3 may wait for it. Iterations 6 and 12 only add a command and hold nothing back.

Iterations 7 to 9, the sign-in with tokens, are [not built](../../not-doing.md): writers keep their passwords ([the decision](decisions.md#how-writers-sign-in)).

### 11. LGTM comes with the ingest

- **Outcome:** stating the ingest brings its stack. Nobody adds `app:lgtm` by hand.
- **Holds:**
  - `app:lgtm` leaves the components a person adds. The stated ingest brings it, as it brings Alloy.
  - Sync adds it once what it needs is there (volumes, DNS, the buckets and their key), and until then names what is missing.
  - Nothing removes it by itself. When the ingest moves to another cluster or outside the project the old stack keeps running, and `autark8s check` warns about it without failing.
  - **Decided in its design:** whether the whole app becomes a ResourceSet rendered from settings, as [the periods](../../observability/observability.md#10-retention) are. It decides how a person changes the stack's sizes and limits, which are Kustomize patches today and would not reach objects the operator makes.
- **Release:** v0.3. Designed when it is reached.

### 6. Slack by command

- **Outcome:** nobody types a key name into the Slack secret.
- **Holds:** `autark8s observability slack add|remove|list <tenant>`, shaped like `cluster signal`. `add` writes the tenant's key with an empty value, making the file and its entry in the kustomization if there is none, and says to fill it with `sops edit`.
- **Shown by:** a tenant gets Slack with `slack add`, a filled value and a sync.
- **Watch:**
  - `list` needs no age key and neither does the first `add`; every later `add` or `remove` needs an admin's.
  - `add` is refused until the ingest's cluster runs LGTM, and for a tenant with a file of its own, which it names.
- **Release:** v0.3.

### 12. Retention by command

- **Outcome:** nobody edits YAML to change a period.
- **Holds:** `autark8s observability retention set`, beside the other observability commands. Designed when it is reached.

## Calls made without the maintainer

1. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.
