# Design

Status: approved 2026-12-26

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iterations 1 to 4 and the fix that made the ingest cluster's tenant its own name are built and described in the observability design: [a cluster's Alloy and its signals by command](../../observability/observability.md#what-decides-a-clusters-alloy), [a host's Alloy](../../observability/observability.md#7-what-runs-on-a-host), and [the writers' passwords](../../observability/observability.md#who-makes-a-password). This page holds what is still to be built.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- A new writer needs nothing made by hand.
- A writer of the project proves who it is with a token it renews itself. The project's own ingest keeps public keys only.
- How long telemetry is kept is a fact of the project, not a patch on each store.

## Iterations

The maintainer approved what follows on 2026-12-29. The order is 5, 10, 7, 8, 9, 11, then 6 and 12. Retention and the token sign-in build on the derived folder of iteration 5. Iterations 10 and 11 would break a project after v0.3, so v0.3 may wait for them. Iterations 6 and 12 only add a command and hold nothing back.

Passwords and tokens work side by side from iteration 7 until iteration 9, so the project works after each. What the spike of [#1748](https://github.com/a-h-i/autark8s/issues/1748) showed is in [the findings](findings.md#signing-in-with-tokens).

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

### 10. Retention stated in the project

- **Outcome:** a person states how long a signal is kept, in the project, and edits no store's patch.
- **Release:** v0.3, built after iteration 5.
- **A spike showed the approach offline** ([findings](findings.md#the-periods-through-a-resourceset)). What only a cluster shows is under "Shown by".

**What is stated**

```yaml
# autark8s.yaml
observability:
  retention:
    clusters: { metrics: 30d, logs: 30d, traces: 14d, audit: 365d }
    hosts: { metrics: 365d, logs: 365d, audit: 365d }

# topology/clusters/<name>.yaml
telemetry:
  signals: [metrics, logs]
  retention: { metrics: 14d, traces: 3d }
```

- **Every key is optional.** A signal that is not stated keeps the period above, which is today's. A cluster's signal that is not stated takes the project's.
- **A cluster's `telemetry` may hold `retention` without `signals`.** Its signals are then not stated, as with no `telemetry` at all.
- **A period is whole days, `1d` or more.** Nothing states forever.
- **Audit is a period of its own.** A shorter period for logs never shortens it.
- **The hosts are one tenant** and have no traces. No host has a period of its own.
- **Retention does not depend on the signals.** A cluster may state a period for a signal it does not send. At most `autark8s check` and sync note it, and neither fails.
- **A writer from another project** keeps what `clusters` states.

**What is derived**

Sync writes data only, as it does for the load-balancer pools: the stated periods, as a patch of one input the platform ships. A ResourceSet in the platform renders from that input a values ConfigMap for each store, which the store's HelmRelease reads.

- **The platform's input holds every default,** the hosts' year among them, and sync writes only what the project states. So a stack sync has written nothing for keeps today's periods. Sync writes into `apps/lgtm/generated/` of every cluster of the project that runs LGTM; for the ingest's cluster that is the folder of iteration 5.
- **The platform owns the shape of the values,** so it changes with the platform and not with files in the project.
- **The periods leave the HelmReleases' own values.** Flux lays those over the values it reads from a ConfigMap, so they would win. A person's patch of a HelmRelease's values still applies, and wins.
- **A HelmRelease waits for its ConfigMap** and never falls back to the chart's own periods, which are a day for Tempo and forever for Mimir and Loki.
- **A cluster's own period is read from its topology file,** whatever it sends.

What the values say:

| Stated                        | Mimir              | Loki                                  | Tempo                |
| ----------------------------- | ------------------ | ------------------------------------- | -------------------- |
| `clusters`                    | the default limit  | the default period and the audit rule | the default period   |
| `hosts`                       | the tenant `hosts` | the tenant `hosts`                    | nothing              |
| a cluster's own `metrics`     | that tenant        |                                       |                      |
| a cluster's own `logs`        |                    | that tenant's period                  |                      |
| an `audit` unlike `clusters`' |                    | that tenant's audit rule              |                      |
| a cluster's own `traces`      |                    |                                       | that tenant's period |

- **The platform names no cluster:** the `ci` override goes. `hosts` is a tenant like any other, whose default is a year.
- **A tenant gets an audit rule of its own only when its audit period differs from `clusters`'.** With the same period it reads the default rule, and so does a person's patch of that rule.
- **A period that becomes shorter is named by sync** before anything is written: the tenant, the signal, the old and the new period, and that data older than the new one is deleted for good once the change reaches the cluster. A cluster whose topology file is gone falls to `clusters`' periods, and is named the same way.
- **An ingest outside the project:** nothing is derived. The commands warn that the stated retention has no effect here and refuse nothing, as a project may apply it elsewhere itself.

**For a project of today,** in the v0.3.0 update:

- A cluster named `ci` gets `retention: { metrics: 14d, logs: 14d }` in its topology file when the project has an ingest of its own, which is what the platform gave it ([#1905](https://github.com/a-h-i/autark8s/issues/1905)). That holds for a cluster whose Alloy is kept by hand too.
- A person's own patch of a period is named, with the key that now states it. It is left in place.
- The periods are derived in the same step, for every cluster that runs LGTM, so the hosts' year is never missing between the release and the first sync.

- **Shown by:** on the `full` stage, a HelmRelease waits for its ConfigMap and then upgrades, a changed period reaches the store without waiting for the interval, and each store reports the stated periods for the default, for `hosts` and for a cluster with its own, traces among them, with no pod restarted by hand. Sync names a shorter period before it writes. The reference project and the fixtures state nothing and keep today's periods.
- **Watch:**
  - **Loki:** a tenant with an audit rule of its own no longer reads the default rules. When one is needed and a person patched the default rules, sync and the update name the patch and stop. A rule's period is a day or more ([findings](findings.md#retention-in-the-three-stores)).
  - **Tempo:** a tenant's override does not merge with the defaults, so the template repeats the platform's defaults for it. A person's own patch of those defaults would not reach a cluster that states `traces`: sync names it. This path has no call site or test in the repo today.
  - **A ResourceSet with no input deletes what it made** ([research](../../research/flux-operator.md)). Here that is three ConfigMaps, never a store, and the platform's input is always there.
  - **A patch that sets a HelmRelease's `valuesFrom` replaces the list,** and the store would lose its periods. No starter or runbook does that today.
  - **The `helm-values-refs` check wants every such ConfigMap in the Kustomize build,** where a rendered one is not.
  - **The ConfigMaps carry Flux's watch label,** or a changed period waits for the HelmRelease's next interval.
  - The checks can render the ConfigMaps offline as the pools' check does, and have to compare the values with what is stated: a schema sees only a ConfigMap.
  - **Zero is refused,** by the schema and the commands: it means forever in Mimir and Loki, and in Tempo it deletes every finished block.
  - **Restarts:** a changed default restarts the store's pods, and so does any tenant's period in Tempo; a tenant's period in Mimir and Loki does not. The derived defaults are spelled as the platform spells them (`30d`, `720h`, `336h`), so a project that states nothing restarts nothing. Tempo's default takes hours, not days.
  - **A cluster's `telemetry` allows only `signals` today, and requires it:** the schema, the reader, the signal editor and the v0.2.4 update step all assume it. The editor's check that nothing else changed leaves all of `telemetry` out.
  - A cluster named `hosts` is refused by `cluster add` alone, and would share the hosts' tenant.
  - Nothing on the `full` stage is old enough to be deleted. That a shorter period deletes is read in the stores' source, not seen.

**Left to the builder:** the input's name; the wording of the notes; how the derivation learns the old period.

### 7. Clusters sign in with tokens

- **Outcome:** a cluster of the project sends to the project's own ingest with no credential kept for it.
- **Holds:**
  - **At the ingest,** a token route beside the password route. Each tenant has its own public keys, derived into `apps/lgtm/generated/` with the rest of iteration 5. A request passes only when the token's keys and the tenant it names belong together.
  - **A cluster's key** is the public half of its service account key, which is in the project before the cluster is up. `cluster add` writes it out; a cluster of today needs an admin's age key once, in an update step.
  - **A cluster's Alloy** sends its service account token, made for the ingest's address and good for 48 hours, and names its own tenant.
  - **A refused token answers 503,** so a writer buffers and retries where a 401 would make it drop. An alert names a writer that retries for good.
  - **Sync and `autark8s check` read every key set** before it can reach the gateway.
  - **A command that leaves the ingest without a writer's current key says so:** which cluster to sync, that the change has to be committed and pushed, and what holds until then. A new writer is refused and loses logs after minutes; a removed one's key still opens the ingest. Here that is a cluster added, a cluster removed, and a changed service account key. `autark8s check` repeats it while the derived keys are behind, as it already fails for the derived folder since iteration 5.
- **Shown by:** on the `full` stage, the platform's own Alloy release sends every signal and syncs its rules with a token, across a renewal and with no restart. A second cluster does the same. A token that names another tenant is refused.
- **Watch:**
  - A key set that is not valid stops the whole listener, and after a restart of the gateway nobody can write, password writers included.
  - The token route repeats the password route's paths exactly. With a shorter prefix the password route wins.
  - One policy takes 16 tenants. A project with more needs a second route, which the derivation has to make.
  - The ingest's cluster has to take the keys before a writer switches. The 503 softens a wrong order, within the writers' buffers.
  - Traces take the token another way than the other signals. The spike's writer was a plain Deployment, not the platform's release.
  - The ingest's own cluster writes beside its stores and needs no token.
  - No command rotates a cluster's service account key today. One that does has to list the new key at the ingest first.

### 8. Hosts sign in with their own key

- **Outcome:** a host sends to the project's own ingest with a key that never leaves it, and the hosts share no password.
- **Holds:**
  - **On the host,** a timer signs a token of an hour every few minutes with the host's own key. Alloy reads each new one without a restart.
  - **`host configure` makes the key on the host and brings its public half into the project.** The next sync of the ingest's cluster lists it. All hosts stay the tenant `hosts`, with a key each.
  - **`autark8s-host` depends on `openssl`,** which signs the token.
  - **Taking a host out of the project** takes its key out, and shuts out that host alone.
  - **The same message as for a cluster** when a host is configured for the first time, reinstalled with a new key, or taken out.
- **Shown by:** on the `full` stage, the host's logs and metrics arrive with a token, across a reboot. A second host's key passes, and a removed host's is refused.
- **Watch:**
  - Each new host changes the ingest's cluster: a commit, a push, a sync. `host configure` says so, as `observability set` reminds of `host configure` today.
  - Until the ingest lists its key a new host buffers, within Alloy's limits. Loki's writer gives up after minutes.
  - A host's token carries no "not before" time, so a clock that is a little off still passes.
  - Not tried in the spike: a reboot with the timer, and a clock that is really off.
  - **Open for its scenarios** ([asked on the plan's issue](https://github.com/a-h-i/autark8s/issues/1466#issuecomment-8196280940)): whether a new host's first logs, the audit log among them, may be lost while its key is on the way; who names a host whose key never arrives, as the ingest's alert can only say `hosts`; and that a reinstalled host's new key replaces the old one.

### 9. Passwords leave the project's own ingest

- **Outcome:** the project keeps no password and no SHA-1 line for a writer of its own.
- **Holds:**
  - The password route and its list go from the ingest, and the credential files go from the clusters and the hosts, in one update step that needs an admin's age key.
  - The step refuses to run while a writer of the project still signs in with a password.
  - An ingest outside the project, stated by `url` alone, keeps its password, kept by hand as today.
  - The commands stop making passwords. Most of what iteration 4 built goes.
- **Shown by:** on the `full` stage after the update, every writer still sends, a request with a password is refused, and the project has no credential file for its own ingest. The code scanning alert for SHA-1 has nothing left to name.
- **Watch:**
  - A writer from another project that sends with a password has to hand over a public key first. The update names each one and stops.
  - A running stack going through the update can only be shown at the release candidate.

### 11. LGTM comes with the ingest

- **Outcome:** stating the ingest brings its stack. Nobody adds `app:lgtm` by hand.
- **Holds:**
  - `app:lgtm` leaves the components a person adds. The stated ingest brings it, as it brings Alloy.
  - Sync adds it once what it needs is there (volumes, DNS, the buckets and their key), and until then names what is missing.
  - Nothing removes it by itself. When the ingest moves to another cluster or outside the project the old stack keeps running, and `autark8s check` warns about it without failing.
  - **Decided in its design:** whether the whole app becomes a ResourceSet rendered from settings, as iteration 10 does for the periods. It decides how a person changes the stack's sizes and limits, which are Kustomize patches today and would not reach objects the operator makes.
- **Release:** v0.3, built after iteration 9. Designed when it is reached.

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
