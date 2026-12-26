# Design

Status: approved 2026-12-26

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing.
- Each cluster states which signals it sends, and Alloy, those signals and the writer follow in files a command writes. A person can no longer write a cluster whose Alloy has nowhere to send.
- Stating, changing and dropping the ingest are one command each, and so is changing a cluster's signals. A hand edit does the same.
- A project on v0.2 moves over with `autark8s update`, and its clusters apply the same manifests. One that has not moved is stopped and pointed to the update, as [certificate issuers](../certificate-issuers/design.md) has it.

## Architecture

### What a project states

**The ingest,** in `autark8s.yaml`. A project without the key has none.

```yaml
observability:
  # the ingest is a cluster of this project; url is https://<cluster>.<dns.infra.zone> unless given
  ingest: { cluster: observability }
  ingest: { cluster: mon, url: https://observability.infra.example.com }
  # or the ingest is outside the project
  ingest: { url: https://telemetry.example.com }
```

- **The named cluster need not exist yet.** The others send to an address that is not up, and `observability set` and `cluster sync` say so. `autark8s check` passes.
- **`observability.base_remote_url` goes.** The update folds it into `ingest.url`, and a project with both is refused.
- **`alloy_ingest_url_unencrypted` stays** the hosts' own override, in their `group_vars`.

**A cluster's signals,** in its topology file. Without the key a cluster sends nothing, as with `[]`. `autark8s cluster add` writes `[metrics, logs, audit]` into a new cluster's file, also where the project has no ingest yet.

```yaml
telemetry:
  signals: [metrics, logs] # of metrics, logs, audit, traces; [] sends nothing, and the cluster runs no Alloy
```

### What follows

```text
autark8s.yaml: observability.ingest ──┬─> cluster sync ─> kubernetes/<cluster>/controllers/generated/: Alloy, signals, writer
topology/clusters/<cluster>.yaml ─────┘                   kubernetes/settings/generated/observability-vars.yaml
autark8s.yaml: observability.ingest ────> the host inventory ─> the host's Alloy role runs, or is skipped
```

| The cluster                                   | Its `controllers/generated/` lists          |
| --------------------------------------------- | ------------------------------------------- |
| is in a project with no ingest, or lists none | no Alloy                                    |
| is the ingest's                               | `alloy`, its signals, `write/local`         |
| is any other, and has its credential file     | `alloy`, its signals, `write/remote`        |
| is any other, and has no credential file      | no Alloy, and `cluster sync` names the file |

- **The platform's paths stay.** `kubernetes/controllers/alloy/` and its components are listed from `generated/`, and nothing under them moves.
- **The writer's credential is a file a person makes,** at `controllers/alloy/alloy-ingest.sops.yaml` as today. A writer without one is not derived, as a DNS provider without its writer file is not served: an Alloy with no credential would keep the layer from becoming Ready. `cluster sync` lists the file in the cluster's own kustomization while it derives the remote writer and takes the entry out otherwise, as it does for the DNS bridge's secrets: `generated/` can't list a file outside its folder. The file itself stays.
- **A cluster that lists `controllers/alloy` itself is left alone** in a project with an ingest: `cluster sync` derives no Alloy for it and says so. It is the way out for a cluster the fact can't describe, such as one with a writer of its own.
- **The cluster's own additions stay in its own kustomization:** a `metrics-drop.alloy`, a patch. They apply over `generated/` ([tried](findings.md#tried)) and need an Alloy to add to. A command that would take a cluster's Alloy away stops before it writes, and names the cluster and what to take out first: such an addition, Alloy listed by hand, or LGTM, whose listener and certificate need the ingest's name.
- **`observability-vars.yaml` moves to `kubernetes/settings/generated/`,** as [the rule for derived files](../../the-project-model.md#what-follows-from-the-model) has it for a part that changes. It keeps both keys, empty with no ingest: both Flux layers require the ConfigMap.
- **The fact is the project's, a sync is one cluster's.** After the fact changes, the `cluster-files` check names each cluster whose files are behind.

### The commands

| To                                | Run                                                                |
| --------------------------------- | ------------------------------------------------------------------ |
| state a cluster of yours          | `autark8s observability set --cluster <name>`                      |
| give it another address           | `autark8s observability set --cluster <name> --url <url>`          |
| move it to another cluster        | `autark8s observability set --cluster <other>`                     |
| use an ingest outside the project | `autark8s observability set --url <url>`                           |
| stop sending                      | `autark8s observability unset`                                     |
| change what a cluster sends       | `autark8s cluster signal add <cluster> <signal>`, `remove`, `list` |

- **`observability set` and `unset`** work as `autark8s repo set` does: they write the key, derive every cluster's files, show what would change, and write on a yes or `--apply`. `set` states the whole ingest, so a `url` it is not given goes, and it shows the old and the new address before the yes. They end with what is left for a person: the hosts to configure after `set`, a writer with no credential, an ingest cluster that is missing or has no LGTM, an LGTM left on a cluster that is no longer the ingest's. Until iteration 3 `unset` says that the hosts go on sending, and asks for nothing.
- **`cluster signal`** writes the list in the cluster's topology file and derives that cluster's files.
- **`cluster add`** derives the new cluster's Alloy with its other files.
- **`cluster component add`:** `infra:alloy:write-local` and `write-remote` refuse and name `observability set`; `traces` refuses and names the list in the cluster's topology file, and from iteration 2 the command. `app:lgtm` refuses on a cluster that is not the ingest's.
- **`alloy-syntax`** keeps refusing what Alloy would refuse.

### A project that has not moved

A command that would change its files refuses, and names both `autark8s update` and what to do by hand, since the update does nothing on a project that pins the release already. By hand: state `observability.ingest` and remove `base_remote_url`, or with no ingest remove each cluster's Alloy entries and its credential's entry, then sync each cluster. A project has not moved when it states no ingest and:

- it still has `observability.base_remote_url`, or a cluster's own kustomization lists `controllers/alloy`: `autark8s check`, `cluster sync`, `cluster add` and the `observability` commands refuse;
- `ansible/inventory/group_vars/hosts.sops.yaml` has the key `alloy_ingest_password`: `host install`, `host configure` and `host update` refuse, from iteration 3. sops leaves key names in clear, so no secret is read. `host unlock` and `host reboot` never refuse.

### The update

One release, and it states what the project does today:

1. **The fact.** A cluster with `write/local` gives `ingest: { cluster }`, with the `url` the project sends to today when that differs from the cluster's own name. Without one, `ingest: { url }` at today's address. `base_remote_url` is removed.
2. **Each cluster whose Alloy entries are all the platform's,** with the writer the fact gives it: the entries leave its kustomization and `generated/` gains them, in the bytes `cluster sync` would write. The signals it has are written to its topology file, always. A cluster with no Alloy entries gets nothing written, and goes on sending nothing.
3. **Any other cluster** keeps its entries, so that its manifests do not change, and the step says what it found and how to let the cluster follow the ingest: a writer of its own, both writers, a remote writer with no credential file, the second of two local writers, or no writer. The last is the cluster of #639: it goes on crash-looping until its Alloy entries are taken out and it is synced.
4. **`observability-vars.yaml`** moves, and the settings kustomization lists `generated`.

A project with two `write/local` clusters is stopped at the first step, as nothing says which is the ingest. A person whose project has no ingest runs `autark8s observability unset` afterwards; the release note says so.

## Iterations

### 1. A cluster's Alloy follows the stated ingest

- **Outcome:** a cluster made by `cluster add` needs no Alloy edit to sync, with an ingest or without. A project states, changes and drops its ingest with one command. A v0.2 project is moved by `autark8s update` and builds the same manifests. Closes #639 and #416.
- **Scenarios:** [approved 2026-12-26](iterations/1-alloy-follows-the-ingest-scenarios.md).
- **Holds:** the ingest key and the signals key, their schemas and readers; the derivation; `observability set` and `unset`; the update; the cluster-side refusals; the component names refusing; the fixtures moved by the update; the quickstart without its writer step; the settings, capability and tenant pages.
- **Shown by:** a test that runs the update on small v0.2 projects of its own and compares `kustomize build` of every cluster before and after, and the update journey, whose ingest cluster is named `obs`. On the dev platform, a project from `init`, `host add` and `cluster add`, with the worker the quickstart still adds by hand: every Flux layer is Ready with no Alloy, and after `observability set --url` and a credential the cluster runs Alloy.
- **Watch:** hosts are as today until iteration 3: they send to the stated address, or to today's default without one, and still need their password. The update's steps are frozen with the release, so they add entries and do not call the rendering `cluster sync` uses. The order of resources changes, so the comparison sorts. A v0.1 project updated in one go states its domain after the steps run. A live update waits for a release candidate, and the reference project moves after the release is out. The end-to-end stage copies a fixture that has a writer, so the dev platform run needs a stage that starts from `init`.

### 2. A cluster's signals by command

- **Outcome:** a person changes what a cluster sends without editing a file.
- **Holds:** `cluster signal add`, `remove` and `list`.
- **Shown by:** `cluster signal remove <cluster> audit` on a fixture, and the cluster's build without that signal.
- **Watch:** removing the last signal takes Alloy away, and with it what the cluster's own additions need.

### 3. A host's Alloy follows the same fact

- **Outcome:** a project with no ingest sets up a host without a monitoring password. Closes #1040.
- **Holds:** the role and its install skipped without an ingest; the host-side refusal; `host add` no longer naming the password for such a project; the quickstart without its password step.
- **Shown by:** `host configure` of a fresh host on the dev platform with no ingest stated, and again after one is stated.
- **Watch:** a host set up before keeps its Alloy when the project drops its ingest: taking it off is out of scope, and the page says so. The role also gives the `alloy` group the audit log, which nothing else needs.

### 4. A new writer needs nothing made by hand

Designed when it is reached: `cluster sync` makes a writer's credential when the ingest is the project's own, and the ingest learns its hash, its Alertmanager route and its place in Grafana.

## Calls made without the maintainer

1. **A writer with no credential file is not derived.** The cluster runs no Alloy until the file is there, and `cluster sync` and `observability set` name it.
2. **The signal commands are an iteration of their own,** after the first, to keep the first reviewable. Until then the list is edited by hand.
3. **`traces` is a signal of the list,** and `infra:alloy:traces` refuses with the others.
4. **`app:lgtm` refuses on a cluster that is not the ingest's,** which is stricter than the gap the scenarios found.
5. **With no ingest, no Alloy runs,** on clusters or on hosts. The alternative is an Alloy that collects and sends nothing, which costs memory on every node for nothing a person can look at.
6. **The update always writes the key,** also where nothing answers at today's address: nothing in the files says whether an ingest exists.
7. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.

## Left to the builder

- How the update's steps and `cluster sync` share the bytes of `generated/kustomization.yaml` while the steps stay frozen.
- Where a v0.1 project's domain is read from when it updates in one go.
- The words of each refusal and of each "left for a person" line.
- The release each iteration lands in: a step is registered under the release that is open when it merges.
