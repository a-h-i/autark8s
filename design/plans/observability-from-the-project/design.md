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

Approved by the maintainer on 2027-01-01.

- **Outcome:** nobody edits YAML to change a period, and one command shows every tenant's periods and where each comes from.
- **Holds:** three commands beside the other observability commands, shaped like `cluster signal`:

  ```
  autark8s observability retention set   <scope> <signal>=<period>...
  autark8s observability retention unset <scope> <signal>...
  autark8s observability retention list  [scope]
  ```

  - **Scope:** `clusters` or `hosts` is `observability.retention` in `autark8s.yaml`; a cluster's name is `telemetry.retention` in its topology file.
  - **`set` and `unset`** write the setting, and then the derived retention files of every cluster that runs LGTM, as `cluster sync --files-only` does. In a terminal they ask before they write; elsewhere they write nothing without `--apply`.
  - **`unset`** takes the stated period out, so the signal has the project's or the platform's again.
  - **`list`** shows each tenant's period for each signal, and whether the cluster, the project or the platform states it.
  - **The rules of [retention](../../observability/observability.md#10-retention) hold:** a Prometheus duration of `24h` or more, no traces for `hosts`, and a line, never a refusal, for a period that becomes shorter.

- **Choices:**
  - One command with a scope, not a second one under `cluster`. So no cluster is named `clusters`; `hosts` is refused already.
  - A cluster's period equal to the one it would have anyway is still written: it holds when the project's changes.
  - In a project where no cluster runs LGTM the setting is written, and the command says it has no effect yet.
- **Not in it:** a flag for every tenant at once, and anything that touches a person's own patch of a `HelmRelease`.
- **Shown by:** a period changed by command on the `full` stage, and the store reporting it.
- **Watch:** a shorter period deletes data once Flux applies it; the command's own line is the only warning. `autark8s.yaml` keeps its comments and layout where the topology file's may change.

## Calls made without the maintainer

1. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.
