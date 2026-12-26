# Design

Status: draft

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

## Goals

- One fact says where the project's telemetry goes, and "nowhere" is a value of it.
- What a cluster's Alloy needs follows from that fact, in files a command writes. A person can no longer write a cluster whose Alloy has nowhere to send.
- A project that does not state the fact behaves as it does today, in every command.
- A project on v0.2 moves over with `autark8s update`, and its clusters apply the same manifests.

## Architecture

### The fact

`autark8s.yaml` gains `observability.ingest`. It is one of:

```yaml
observability:
  ingest: none # nothing is sent, and no Alloy runs
  # or the ingest is a cluster of this project; url is https://<cluster>.<dns.infra.zone> unless given
  ingest: { cluster: observability }
  ingest: { cluster: mon, url: https://observability.infra.example.com }
  # or the ingest is outside the project
  ingest: { url: https://telemetry.example.com }
```

- **A project without the key is as today.** `observability.base_remote_url` or its default names the ingest, each cluster lists Alloy and its writer by hand, and no command derives Alloy. The key is what turns derivation on.
- **`base_remote_url` is read only without the key.** The schema refuses a project that has both.
- **A cluster the key names must exist:** `cluster sync` and the checks refuse one that doesn't, as the schema can't.
- **`autark8s init` writes `ingest: none`,** so a new project says what it means.

### What follows

```text
autark8s.yaml: observability.ingest ──┬─> cluster sync ─> kubernetes/<cluster>/controllers/generated/: Alloy, signals, writer
                                      │                   kubernetes/settings/observability-vars.yaml
                                      └─> the host inventory ─> the host's Alloy role runs, or is skipped
```

| The key is         | A cluster's `controllers/generated/` holds                                                                                             | A host                     |
| ------------------ | -------------------------------------------------------------------------------------------------------------------------------------- | -------------------------- |
| absent             | no Alloy: the cluster lists its own, as today                                                                                          | as today                   |
| `none`             | no Alloy                                                                                                                               | skips the Alloy role       |
| a cluster or a URL | `alloy`, the signals `metrics`, `logs` and `audit`, and the writer: `write/local` on the ingest's cluster, `write/remote` on any other | runs the role, to that URL |

- **The platform's paths stay.** `kubernetes/controllers/alloy/` and its components are listed from `generated/` in place of the cluster's own kustomization, and nothing under them moves.
- **A cluster that lists `controllers/alloy` itself is left alone,** whatever the key says: `cluster sync` derives no Alloy for it and says so. It is the way out for a cluster the fact can't describe, such as one with a writer of its own.
- **The cluster's own additions stay in its own kustomization:** `signals/traces`, a `metrics-drop.alloy` of its own, a patch. They apply over `generated/` ([tried](findings.md#tried)), and need an Alloy to add to: with `none` the build fails, and `component add infra:alloy:traces` refuses.
- **The writer's credential stays a file a person makes,** at `controllers/alloy/alloy-ingest.sops.yaml` as today. `cluster sync` names a writer that has none.
- **`observability-vars.yaml` keeps both keys,** empty with `none`: both Flux layers require the ConfigMap.
- **The fact is the project's, a sync is one cluster's.** After the fact changes, the `cluster-files` check names each cluster whose files are behind, as it does for the trusted roots.

### The commands

- **`cluster add`** lists no Alloy in a project with the key. In a project without it, it writes what it writes today.
- **`cluster component add <cluster> infra:alloy:write-local`** and **`write-remote`** work as today in a project without the key. With the key they refuse and name the key, as the DNS components that became a setting do.
- **`alloy-syntax`** keeps refusing what Alloy would refuse.

### The update

One step of a release's snapshot. It states what the project does today and never states `none`:

1. **The fact.** A cluster with `write/local` gives `ingest: { cluster }`, with the `url` the project sends to today when that differs from the cluster's own name. Without one, `ingest: { url }` at today's address. `base_remote_url` is folded in and removed.
2. **Each cluster whose Alloy entries are exactly the platform's** (the base, the three signals, one writer): the entries leave the cluster's kustomization and `generated/` gains them. The step adds to the file `generated/` has, in the bytes `cluster sync` would write.
3. **Any other cluster** keeps its entries, and the step says what it found: a writer of its own, both writers, a signal missing, no writer, or no Alloy. A project with two `write/local` clusters is not moved at all.

A person whose project has no ingest sets `ingest: none` afterwards; the release note says so.

## Iterations

### 1. A project can say it has no ingest

- **Outcome:** a project made by `init` runs no Alloy: `cluster add` writes a cluster that needs no Alloy edit to sync, and a host is set up without a monitoring password. Closes #639 and #416 in what `cluster add` writes, and #1040 for such a project.
- **Holds:** the key with the value `none`, in the schema and in what `init` writes; `cluster add` and `cluster sync` with no Alloy for it; the host role and its install skipped; the quickstart without its two monitoring steps.
- **Shown by:** on the dev platform, a project from `init`, `host add` and `cluster add`, with the worker the quickstart still adds by hand: `host configure` passes with no password, and every Flux layer is Ready.
- **Watch:** nothing changes for a project without the key, and its tests stay as they are. `project.IngestURL` is called by `cluster add` twice and by `cluster sync`, and each must take `none`. A host set up earlier keeps its Alloy: taking it off is out of scope, and the page says so. The end-to-end stage copies a fixture that has a writer, so this needs a run that starts from `init`.

### 2. A stated ingest gives each cluster its Alloy

- **Outcome:** a project names its ingest once and a new cluster's Alloy and writer come from `cluster sync`. A v0.2 project is moved by `autark8s update` and builds the same manifests.
- **Holds:** the key's other values; the derivation; the hosts' URL from the key; the update step; the writer components refusing in a project with the key; the fixtures moved by the step; the capability page and the tenant runbook.
- **Shown by:** a test that runs the step on the fixtures and compares `kustomize build` of every cluster before and after, and the update journey, whose ingest cluster is named `obs`. On the dev platform, once a release candidate lists the step, a project with an ingest keeps its Alloy pods through the update.
- **Watch:** the step is frozen with its release, so it adds entries and does not call the rendering `cluster sync` uses. The order of resources changes, so the comparison sorts. The reference project moves after the release is out, as every release has it.

### 3. A new writer needs nothing made by hand

Designed when it is reached: `cluster sync` makes a writer's credential when the ingest is the project's own, and the ingest learns its hash, its Alertmanager route and its place in Grafana. Tracked as an issue of its own once iteration 2 is in.

## Calls made without the maintainer

1. **The key turns derivation on, and a project without it is as today.** The first draft made "unset" mean no ingest and had the update write the key; three reviews showed a project that has not moved would lose its URL. [Certificate issuers](../certificate-issuers/decisions.md) chose the other way for its key, where no file is shared between clusters.
2. **`init` writes `ingest: none`.**
3. **With no ingest, no Alloy runs,** on clusters or on hosts. The alternative is an Alloy that collects and sends nothing, which costs memory on every node for nothing a person can look at.
4. **"None" comes first, and derivation second.** The first closes the reported bugs with no migration; the second carries the migration.
5. **The writer components refuse in a project with the key.** They are not kept as commands that set it.
6. **Credentials stay by hand until iteration 3,** and an existing credential file does not move.
7. **No per-cluster "sends nothing".** A cluster with no Alloy in a project that has an ingest stays as it is through the update; `cluster sync` would give it one only if a person removed its own listing after the project has the key. If someone needs it, it is a field of the cluster's topology file.
8. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.

## Left to the builder

- How the step and `cluster sync` share the bytes of `generated/kustomization.yaml` while the step stays frozen.
- The words `cluster sync` uses for a cluster it leaves alone, and for a writer with no credential.
- The release each iteration lands in: a step is registered under the release that is open when it merges.
