# Design

Status: approved 2026-12-26

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iterations 1 to 4 are built and described in the observability design: [a cluster's Alloy and its signals by command](../../observability/observability.md#what-decides-a-clusters-alloy), [a host's Alloy](../../observability/observability.md#7-what-runs-on-a-host), and [the writers' passwords](../../observability/observability.md#who-makes-a-password). This page holds what is still to be built.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- A new writer needs nothing made by hand.

## Iterations

### 5. The ingest knows its tenants

Approved in outline by the maintainer on 2026-12-29. It is built after the spike of [#1748](https://github.com/a-h-i/autark8s/issues/1748), which may change how a tenant proves who it is, not what the ingest keeps for it.

- **Outcome:** adding a writer changes nothing by hand in the ingest's cluster. Its alerts have a config and Grafana shows its data after the next sync.
- **Release:** v0.3.

**Which cluster is the ingest, and who writes locally**

| `observability.ingest`           | The ingest                  | What is derived for it                           |
| -------------------------------- | --------------------------- | ------------------------------------------------ |
| `cluster`, with or without `url` | that cluster of the project | everything below, once it runs LGTM              |
| `url` alone                      | outside the project         | nothing: its tenants are kept by whoever runs it |
| not stated                       | none                        | nothing, and no Alloy runs                       |

- **The stated fact stays the one source of where telemetry goes.** LGTM on a cluster does not make it the ingest: a writer may be set up before LGTM is added, and an outside ingest has no cluster to look at.
- **Whether the ingest's cluster runs LGTM decides how its own Alloy writes:** locally once it does, and as any other writer before.
- **No cluster name is fixed.** The ingest cluster's tenant is its own name: the local writer takes the cluster's name where it has the word `observability` today ([#1683](https://github.com/a-h-i/autark8s/issues/1683)). Radar's tenant follows the same name.

**The tenants**

A tenant is each cluster that sends to this ingest, the ingest's own cluster, and `hosts`. A cluster that sends nothing is none.

**What is derived, on every sync of the ingest's cluster**

```text
kubernetes/<ingest>/apps/
  lgtm/                         the person's: object storage, sign-in, limits
    alertmanager/<tenant>.yaml  a tenant's config of their own, if they want one
    alertmanager-slack.sops.yaml  one key for each tenant that sends to Slack
  generated/lgtm/               derived, never edited
    alertmanager/<tenant>.yaml  for each tenant without a file of their own
    the list of all configs
    Grafana's tenant list and per-tenant data sources
```

- **A tenant's config is built from its destinations.** Slack is the first kind; the dead man's switch of the ingest's own tenant stays as it is.
- **A tenant with no destination** gets a config of one receiver that sends nowhere. Its alerts fire, show in Grafana and can be silenced, and nothing errors.
- **A tenant's own file wins.** A project of today keeps the files `component add` wrote for it, and a person can still shape one tenant.
- **A cluster that is removed, or stops sending,** leaves the lists on the next sync. Its stored data stays.

**Slack by command**

`autark8s observability slack add|remove|list <tenant>`, shaped like `cluster signal`. `add` writes the tenant's key into `alertmanager-slack.sops.yaml` with an empty value, making the file if there is none, and says to fill it with `sops edit`. The key is what says the tenant sends to Slack: key names are read without an age key.

**For a project of today**

One step in the v0.3.0 update: the tenant list and the per-tenant data sources leave `grafana-patch.yaml` for the derived file. The update moves no stored data.

- **Shown by:** on the dev platform's `full` stage, with its workarounds for #1683 taken out: an ingest cluster not called `observability` shows its own data and delivers `Watchdog`; a second cluster added later appears in Grafana and its alert reaches a Slack stand-in after `slack add`, a filled value and a sync; a tenant without a destination raises no error.
- **Watch:**
  - A tenant with no config at all is an error with our read-only config storage, not the chart's fallback ([findings](findings.md#a-tenant-without-an-alertmanager-config)).
  - A key with an empty value: Alertmanager is expected to refuse that tenant's config until the value is in. The build shows what happens and what tells the person.
  - Grafana's release opts out of Flux's substitution, so its tenant list cannot be a variable.
  - `grafana-patch.yaml` is the person's file: the update step takes only the derived parts and stops on a file it cannot read.

**Left to the builder:** the derived files' names and how the two folders are joined; which commands besides `cluster sync` derive; the wording of the notes.

## Calls made without the maintainer

1. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.
