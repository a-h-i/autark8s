# Design

Status: approved 2026-12-26

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing.
- What a cluster's Alloy needs follows from that fact, in files a command writes. A person can no longer write a cluster whose Alloy has nowhere to send.
- A project on v0.2 moves over with `autark8s update`, and its clusters apply the same manifests.
- A project that has not moved is stopped and pointed to the update, never changed silently. It is the pattern of [certificate issuers](../certificate-issuers/design.md).

## Architecture

### The fact

`autark8s.yaml` gains `observability.ingest`. A project without it has no ingest.

```yaml
observability:
  # the ingest is a cluster of this project; url is https://<cluster>.<dns.infra.zone> unless given
  ingest: { cluster: observability }
  ingest: { cluster: mon, url: https://observability.infra.example.com }
  # or the ingest is outside the project
  ingest: { url: https://telemetry.example.com }
```

- **`observability.base_remote_url` goes.** The update folds it into `ingest.url`.
- **A cluster the key names must exist:** `cluster sync` and the checks refuse one that doesn't, as the schema can't.
- **`autark8s init` writes no key,** and the file's header describes it.

### What follows

```text
autark8s.yaml: observability.ingest ──┬─> cluster sync ─> kubernetes/<cluster>/controllers/generated/: Alloy, signals, writer
                                      │                   kubernetes/settings/observability-vars.yaml
                                      └─> the host inventory ─> the host's Alloy role runs, or is skipped
```

| The project      | A cluster's `controllers/generated/` holds                                                                                             | A host                     |
| ---------------- | -------------------------------------------------------------------------------------------------------------------------------------- | -------------------------- |
| states no ingest | no Alloy                                                                                                                               | skips the Alloy role       |
| states one       | `alloy`, the signals `metrics`, `logs` and `audit`, and the writer: `write/local` on the ingest's cluster, `write/remote` on any other | runs the role, to that URL |

- **The platform's paths stay.** `kubernetes/controllers/alloy/` and its components are listed from `generated/` in place of the cluster's own kustomization, and nothing under them moves.
- **A cluster that lists `controllers/alloy` itself is left alone** in a project with an ingest: `cluster sync` derives no Alloy for it and says so. It is the way out for a cluster the fact can't describe, such as one with a writer of its own.
- **The cluster's own additions stay in its own kustomization:** `signals/traces`, a `metrics-drop.alloy` of its own, a patch. They apply over `generated/` ([tried](findings.md#tried)), and need an Alloy to add to: with no ingest the build fails, and `component add infra:alloy:traces` refuses.
- **The writer's credential stays a file a person makes,** at `controllers/alloy/alloy-ingest.sops.yaml` as today. `cluster sync` names a writer that has none.
- **`observability-vars.yaml` keeps both keys,** empty with no ingest: both Flux layers require the ConfigMap.
- **The fact is the project's, a sync is one cluster's.** After the fact changes, the `cluster-files` check names each cluster whose files are behind, as it does for the trusted roots.

### A project that has not moved

`autark8s check`, `cluster sync`, `cluster add` and the `host` commands refuse it and name `autark8s update`. A project has not moved when it states no ingest and one of these holds:

- it still has `observability.base_remote_url`;
- a cluster's own kustomization lists `controllers/alloy`;
- `ansible/inventory/group_vars/hosts.sops.yaml` has the key `alloy_ingest_password`. sops leaves key names in clear, so no secret is read.

The same refusals tell a person who drops the ingest what is left over.

### The update

It states what the project does today, in two steps of two releases:

1. **The fact.** A cluster with `write/local` gives `ingest: { cluster }`, with the `url` the project sends to today when that differs from the cluster's own name. Without one, `ingest: { url }` at today's address. `base_remote_url` is removed. No other file changes.
2. **The entries.** For each cluster whose Alloy entries are exactly the platform's (the base, the three signals, one writer), the entries leave the cluster's kustomization and `generated/` gains them, in the bytes `cluster sync` would write. Any other cluster keeps its entries, and the step says what it found.

A project with two `write/local` clusters is stopped at the first step, as nothing says which is the ingest. A person whose project has no ingest removes the key and the password afterwards; the release note says so.

## Iterations

### 1. A project states its ingest, or has none

- **Outcome:** a project made by `init` runs no Alloy: `cluster add` writes a cluster that needs no Alloy edit to sync, and a host is set up without a monitoring password. A v0.2 project is given the key by `autark8s update` and builds the same manifests. Closes #416 and #1040, and #639 for a project without an ingest.
- **Holds:** the key, its schema and its reader, for clusters and hosts; the first update step; the refusals; `cluster add` and `cluster sync` with no Alloy for a project without an ingest; the host role and its install skipped for one; the writer components refusing in one; the quickstart without its two monitoring steps.
- **Shown by:** the update journey, whose ingest cluster is named `obs`, with the clusters' manifests unchanged. On the dev platform, a project from `init`, `host add` and `cluster add`, with the worker the quickstart still adds by hand: `host configure` passes with no password, and every Flux layer is Ready.
- **Watch:** in a project with an ingest, `cluster add` still writes Alloy without a writer, as today, until iteration 2. `project.IngestURL` is called by `cluster add` twice and by `cluster sync`, and each must take "none". A host set up earlier keeps its Alloy when the project drops its ingest: taking it off is out of scope, and the page says so. The end-to-end stage copies a fixture that has a writer, so this needs a run that starts from `init`.

### 2. A stated ingest gives each cluster its Alloy

- **Outcome:** a new cluster's Alloy and writer come from `cluster sync`, in a project with an ingest. A project is moved by the second update step and builds the same manifests. Closes #639.
- **Holds:** the derivation; the second update step; the writer components refusing in every project; the fixtures moved by the step; the capability page and the tenant runbook.
- **Shown by:** a test that runs the step on the fixtures and compares `kustomize build` of every cluster before and after, and the update journey. On the dev platform, once a release candidate lists the step, a project with an ingest keeps its Alloy pods through the update.
- **Watch:** the step is frozen with its release, so it adds entries and does not call the rendering `cluster sync` uses. The order of resources changes, so the comparison sorts. The reference project moves after the release is out, as every release has it.

### 3. A new writer needs nothing made by hand

Designed when it is reached: `cluster sync` makes a writer's credential when the ingest is the project's own, and the ingest learns its hash, its Alertmanager route and its place in Grafana. Tracked as an issue of its own once iteration 2 is in.

## Calls made without the maintainer

1. **With no ingest, no Alloy runs,** on clusters or on hosts. The alternative is an Alloy that collects and sends nothing, which costs memory on every node for nothing a person can look at.
2. **The key first, the derivation second,** as certificate issuers split it. The first changes no manifest of a project that has an ingest.
3. **The hosts' password marks a project that has not moved.** Without it, a project where only hosts send would lose their telemetry with no word, on a CLI that ran before the update.
4. **The update always writes the key,** also where nothing answers at today's address: nothing in the files says whether an ingest exists.
5. **The writer components refuse** once Alloy is derived. They are not kept as commands that set the key.
6. **Credentials stay by hand until iteration 3,** and an existing credential file does not move.
7. **No per-cluster "sends nothing".** If someone needs it, it is a field of the cluster's topology file.
8. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.

## Left to the builder

- How the second step and `cluster sync` share the bytes of `generated/kustomization.yaml` while the step stays frozen.
- The words of each refusal, and of `cluster sync` for a cluster it leaves alone and for a writer with no credential.
- The release each iteration lands in: a step is registered under the release that is open when it merges.
