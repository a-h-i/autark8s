# Design

Status: approved 2026-12-26

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iterations 1 to 4 are built and described in the observability design: [a cluster's Alloy and its signals by command](../../observability/observability.md#what-decides-a-clusters-alloy), [a host's Alloy](../../observability/observability.md#7-what-runs-on-a-host), and [the writers' passwords](../../observability/observability.md#who-makes-a-password). This page holds what is still to be built.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- A new writer needs nothing made by hand.

## Iterations

The maintainer approved what follows on 2026-12-29. The order is the fix, then the spike of [#1748](https://github.com/a-h-i/autark8s/issues/1748), then iterations 5 and 6. The spike may change how a tenant proves who it is, not what the ingest keeps for it.

### The fix: the ingest cluster's tenant is its own name

- **Outcome:** an ingest cluster of any name shows its own data in Grafana and delivers its own alerts, `Watchdog` among them ([#1683](https://github.com/a-h-i/autark8s/issues/1683)).
- **Holds:** the local writer takes the cluster's name where it has the word `observability` today. Mimir's retention override for that word goes, as it equals the default. The `full` stage loses its workarounds.
- **Shown by:** the `full` stage, whose ingest cluster is called `small`.
- **Watch:** a cluster called `observability` keeps its tenant. No stored data moves, and the release note says so in a line.
- **Release:** v0.3. Built now; it needs neither the spike nor iteration 5.

### 5. The ingest knows its tenants

- **Outcome:** adding a writer changes nothing by hand in the ingest's cluster. Its alerts have a config and Grafana shows its data after the next sync.
- **Release:** v0.3.

**Which cluster is the ingest, and who writes locally**

| `observability.ingest`           | The ingest                  | What is derived for it                           |
| -------------------------------- | --------------------------- | ------------------------------------------------ |
| `cluster`, with or without `url` | that cluster of the project | everything below, once it runs LGTM              |
| `url` alone                      | outside the project         | nothing: its tenants are kept by whoever runs it |
| not stated                       | none                        | nothing, and no Alloy runs                       |

- **The stated fact stays the one source of where telemetry goes.** LGTM on a cluster does not make it the ingest: a writer may be set up before LGTM is added, and an outside ingest has no cluster to look at.
- **The ingest's cluster runs no Alloy until it runs LGTM.** `cluster component add <ingest> app:lgtm` gives it the local writer in the same run. It never gets a password of its own.

**The tenants**

A tenant is each cluster that sends to this ingest, the ingest's own cluster, `hosts`, and every name with a file of its own in `apps/lgtm/alertmanager/`. That last kind is how a writer from another project is a tenant.

**What is derived**

```text
kubernetes/<ingest>/apps/lgtm/
  kustomization.yaml            the person's; lists generated/ as a component
  alertmanager/<tenant>.yaml    a tenant's config of their own, if they want one
  alertmanager-slack.sops.yaml  one key for each tenant that sends to Slack; only there when one does
  generated/                    derived, never edited
    alertmanager/<tenant>.yaml  every tenant's config: derived, or a copy of their own
    the list of those configs
    Grafana's tenant list and per-tenant data sources, pruned
```

- **`generated/` is a kustomize component of `apps/lgtm`.** A list cannot name a file outside its folder, and listed there a person's own patch still wins over the derived one. Both were tried with `kustomize build`.
- **A tenant's config is built from its destinations.** Slack is the first kind: a tenant sends to Slack when its key is in `alertmanager-slack.sops.yaml` and is not empty. The dead man's switch of the ingest's own tenant stays as it is.
- **A tenant with no destination** gets a config of one receiver that sends nowhere. Its alerts fire, show in Grafana and can be silenced, and nothing errors.
- **A tenant's own file wins,** and sync copies it into `generated/`, so an edit of it needs a sync. The `cluster-files` check names a copy that is behind.
- **Every command that brings a writer into the password list derives the tenants too:** `cluster sync`, `cluster add`, `cluster signal`, `observability set`, `cluster component add app:lgtm`. It needs no age key. Sync names each Slack key that is still empty.
- **A cluster that is removed, or stops sending,** leaves the lists on the next sync. Its stored data and its rules stay in Mimir: the runbook for removing a cluster says how to delete the rules, and `MimirAlertsNotDelivered` catches one that was forgotten.

**For a project of today,** one step in the v0.3.0 update:

- The config list leaves the person's `kustomization.yaml`, and the tenant list and per-tenant data sources leave `grafana-patch.yaml`, for the derived files.
- A tenant's file that still equals what `component add` wrote is removed, so the tenant becomes derived. A file a person changed stays and wins.
- A tenant or data source in the old lists that the new rule would drop is named, and the update stops there.
- The Slack file is no longer listed unless it is there. The update moves no stored data.

- **Shown by:** on the `full` stage: a second writer added later appears in Grafana and has a config after a sync, with nothing edited in the ingest's cluster; with its key filled, its alert reaches the Slack stand-in; a tenant without a destination raises no error; a removed tenant leaves Grafana.
- **Watch:**
  - A tenant with no config at all is an error with our read-only config storage, not the chart's fallback ([findings](findings.md#a-tenant-without-an-alertmanager-config)). Read in Mimir's source, not seen live: the build shows it.
  - `grafana-patch.yaml` and `kustomization.yaml` are the person's files: the update takes only the derived parts and stops on what it cannot read.
  - Grafana's release opts out of Flux's substitution, so the tenant list is written out in the patch.
  - The proof's second writer may be a cluster of files only, with a request sent as it, as in iteration 4.

**Left to the builder:** the derived files' names; the wording of the notes.

### 6. Slack by command

- **Outcome:** nobody types a key name into the Slack secret.
- **Holds:** `autark8s observability slack add|remove|list <tenant>`, shaped like `cluster signal`. `add` writes the tenant's key with an empty value, making the file and its entry in the kustomization if there is none, and says to fill it with `sops edit`.
- **Shown by:** a tenant gets Slack with `slack add`, a filled value and a sync.
- **Watch:**
  - `list` needs no age key and neither does the first `add`; every later `add` or `remove` needs an admin's.
  - `add` is refused until the ingest's cluster runs LGTM, and for a tenant with a file of its own, which it names.
- **Release:** v0.3.

### Later, not designed

- **Sync adds LGTM to the ingest's cluster by itself** (the maintainer's idea, 2026-12-29). After the writers' sign-in is settled.

## Calls made without the maintainer

1. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.
