# Alerting

Who is notified of what, and how fast. The cluster that does it is in [observability.md](observability.md).

## 1. Guidelines

Alert fatigue is real: people who are notified too often stop reading, and then miss the one that matters. The aim is that a notification is rare enough to be read and complete enough to act on.

- **Every alert has a `severity` label,** which sets how often it notifies:

  | `severity` | Meaning                                        | Notification                                       |
  | ---------- | ---------------------------------------------- | -------------------------------------------------- |
  | `critical` | Act now: something is down or about to be lost | Repeated every 30 minutes until it resolves        |
  | `warning`  | Check it today: nothing is lost yet            | Once; again after 24 hours if it still fires       |
  | `none`     | Not for people                                 | `Watchdog` only, which feeds the dead man's switch |
  - Pick by what the reader must do, not by how bad the number looks. If nobody would get up for it, it is a `warning`.
  - A condition nobody would act on is not an alert. It belongs on a dashboard.

- **Every alert has a `summary` and a `description`:**
  - `summary` says what this could mean, in a few words: "Host may be down", "Root filesystem nearly full".
  - `description` gives the specifics of this firing: which host, VM, unit or disk, and the value that tripped it.
- **An alert has a `runbook_url` when a page exists for it:** a runbook, a procedure or a troubleshooting page. The platform's alerts link to its own pages on the website, as `https://autark8s.org/docs/latest/<route>/`; a release's Kubernetes artifact links to that release's docs, `https://autark8s.org/docs/vX.Y/<route>/`, instead. The alerts a starter writes into a project link to `docs/latest/` too, pinned to no release. A project's alerts may link anywhere, such as a wiki. An alert without one is allowed; a link to a page that doesn't help is not.
- **Alerts are written by hand,** a short list. The upstream mixins are a reference: a source of expressions, and a list to check against. They aren't installed.

| Rule                                                                                                                                                        | Enforced by                                           |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------- |
| Every alert has a severity of `critical`, `warning` or `none`, a `summary` and a `description`                                                              | The `alert-rules` check                               |
| A `runbook_url` that names a file of a repository names one that exists                                                                                     | The `alert-rules` check                               |
| A `runbook_url` in the platform's `kubernetes/`, a component's starter or the reference project is a page's route under `https://autark8s.org/docs/latest/` | The `web-docs` check                                  |
| Every rule's expression parses                                                                                                                              | The `alert-rules` check, with the stores' own linters |
| Every tenant's Alertmanager config loads                                                                                                                    | The `alertmanager-config` check                       |

- **The two repeat intervals** are set in each tenant's Alertmanager config, and its message shows all three annotations. One that a person wrote sets its own.
- **A `warning` that resolves and comes back does notify again** within the day: the daily limit covers only an alert that keeps firing. A rule's `for:` is what keeps a flapping condition quiet.

## 2. Where alerts are defined

An alert is a `PrometheusRule` in the repo, in the place that matches who should get it.

| Kind of alert                                                     | Lives in                                                                                                                                                   | Who gets it                                           |
| ----------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------- |
| Platform alerts every cluster needs                               | `kubernetes/configs/platform-monitoring/`, one file per area                                                                                               | Every cluster, by listing the base                    |
| An operator's alerts, for an operator only some clusters run      | A configs base named after the operator, such as `kubernetes/configs/cloudnative-pg/`                                                                      | The clusters that list it, beside the operator itself |
| A cluster's own exceptions: a threshold, an alert it doesn't want | A patch in the cluster's folder                                                                                                                            | That cluster                                          |
| An app's alerts                                                   | With the app, under `kubernetes/apps/`                                                                                                                     | Wherever the app runs                                 |
| Host alerts                                                       | `cli/internal/component/starters/lgtm-monitoring/hosts/` (copied to `examples/reference/kubernetes/observability/configs/platform-monitoring/lgtm/hosts/`) | Every host                                            |
| The observability stack's own, and `Watchdog`                     | `cli/internal/component/starters/lgtm-monitoring/` (copied to `examples/reference/kubernetes/observability/configs/platform-monitoring/lgtm/`)             | The observability cluster alone                       |

- **A cluster's rules reach Mimir by themselves:** its Alloy syncs every `PrometheusRule` in the cluster to its own tenant. A rule added to the base needs no other wiring.
- **Rules and monitors written as manifests go in the configs layer,** never beside an operator in the controllers layer. Their kinds are installed by a chart in that layer, and Flux checks every object of a layer before it applies any, so one there would stop a new cluster's first sync. A monitor that an operator's own chart creates is fine where the chart is.
- **An operator's alerts name nothing.** They select by label, so they cover every certificate or every Postgres cluster in any namespace, and each alert carries the namespace and name of what it is about.
- **A log rule carries the label `autark8s.org/ruler: loki`.** Its expression is LogQL, which Mimir would reject, so the rule sync sends it to Loki's ruler, in the same tenant. Its alerts reach the same Alertmanager as a metric rule's.
  - Every evaluation scans the rule's whole window of the streams it selects, every minute. Keep the window short and the stream selector narrow.
  - Recorded series count against the tenant's series limit. A label that names something short-lived, such as `pod`, makes new series each time; keep it out of the rule's `by` unless a query joins on it.
- **Hosts have no cluster to hold their rules,** so the observability cluster holds them.
  - A host rule carries the label `autark8s.org/tenant: hosts`, which the folder's `kustomization.yaml` puts on every file in it.
  - The observability cluster's Alloy runs two rule syncs: one writes the rules without that label to the tenant named after the cluster, the other writes the rules with it to `hosts`. Without the label, a host rule would be evaluated against the cluster's data.
- **`Watchdog` belongs to the observability cluster alone.** It is the one tenant whose config routes it to the dead man's switch; in any other it would notify people for ever.

### What is covered

**Alerts every cluster gets,** from the platform base:

| Area                      | Alerts                                                                                                                                               | Reads                                                   |
| ------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------- |
| The cluster still reports | `ClusterSilent`                                                                                                                                      | `up`                                                    |
| Alloy                     | Config not loaded, a component unhealthy, data dropped, logs stopped, the rule sync failing                                                          | Alloy's own metrics                                     |
| Flux                      | A resource not ready for 30 minutes, a resource suspended for a day, the operator not reporting                                                      | The Flux Operator's metrics                             |
| Nodes                     | Not ready (`critical`), under memory, disk or PID pressure, its own disk more than 85% full, its clock not synchronised                              | kube-state-metrics and the node exporter                |
| Workloads                 | No pod serving (`critical`); fewer ready pods than asked for, or a rollout past its deadline; a container in a crash loop; a failed Job              | kube-state-metrics                                      |
| Pods short of resources   | Not scheduled, evicted, a container OOM-killed                                                                                                       | kube-state-metrics and the kubelet                      |
| etcd                      | No leader (`critical`); the 99th percentile of its log fsyncs over 0.5 s, or of its database commits over 0.25 s; its database over 80% of its quota | etcd on each control plane, scraped by the node's Alloy |
| Volumes                   | A mounted claim more than 75% full                                                                                                                   | The kubelet                                             |
| Certificates              | Expiring within 14 days, or not ready for an hour                                                                                                    | cert-manager, scraped through its chart's monitor       |

**Alerts for optional operators and systems,** which a cluster gets when it lists them:

| Area              | Alerts                                                                                                                                                                                                                        | Reads                                                                |
| ----------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| OpenBao           | No active replica (`critical`); a replica sealed, no snapshot in 26 hours                                                                                                                                                     | Every replica's metrics, through one monitor, and kube-state-metrics |
| Postgres clusters | No primary, WAL archiving failing (both `critical`); an instance not ready, the last backup older than 36 hours or none yet, a replica lagging or not streaming, connections near the limit, transaction IDs not being frozen | Every instance's exporter, through one monitor for all namespaces    |

**Alerts on the observability cluster alone:**

| Area             | Alerts                                                                                                                                                                                                                                                                                                                                 | Reads                              |
| ---------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------- |
| Hosts            | Silent, out of memory, a file system filling, a unit failed, the clock not synced; a VM or storage pool not running; a drive failing, wearing out or gone, a drive saturated, a mirror degraded; the libvirt, smartctl or API proxy exporter not answering; security updates waiting, a reboot due, or the daily look for them failing | The hosts' Alloy and its exporters |
| The stack itself | A tenant without an Alertmanager, so none of its alerts are delivered (`critical`); samples dropped, a tenant near its series limit, rules failing, alerts not delivered, blocks not uploaded, the compactor not running                                                                                                               | Mimir's own metrics                |

- **Flux's "not ready" and the workload alerts overlap on purpose.** Flux waits for the two infrastructure layers and for each `HelmRelease`'s own workloads, but not for the `apps` layer, so a Deployment written as a plain manifest there can fail to roll out with Flux content. `WorkloadNotRolledOut` reads the workloads themselves and covers it.
- **A crash loop caused by an OOM kill raises one alert,** the OOM one.
- **A failed Job stops alerting** when its CronJob next succeeds, or a day after it was made.
- **A backup's age is read from the backup plugin's own figure,** not from the operator's error count, which rises every night as old backups are pruned.
- **The base has no alerts for the kubelet's own health, the CNI or the API server.** A node that stops being ready and a DaemonSet short of pods cover the worst of each.
- **etcd's alerts need etcd's metrics,** which a control plane serves only after a reboot on the config that turns them on. An etcd that stops entirely leaves no series behind, and raises none of them; `NodeNotReady` and the API's own failures cover that.
- **A log rule that fails to evaluate raises nothing:** the alert on failing rules reads Mimir's ruler only.
- **The kubelet reports only mounted claims,** so a claim no pod mounts raises nothing.

## 3. Knowing that a cluster or host still reports

Rules are evaluated by Mimir's ruler in the observability cluster, not where they come from. So an always-firing alert in a cluster's tenant proves nothing about that cluster: the check has to read data the cluster or host sends.

- **The check-in is `up`.** Every scrape writes one `up` sample per target each minute. The alert is "no `up` from here lately".
  - A cluster has a tenant to itself, so its alert needs no list of clusters.
  - Every host writes to the one tenant `hosts`, so the alert has to name the host that went quiet: it compares who reported within the last day with who reports now.
- **A rule outlives its sender.** Once synced, a tenant's rules stay in Mimir, so they keep being evaluated after the cluster that sent them is gone. That is what lets a silent cluster raise an alert at all.
  - A cluster that has never synced its rules has no alert.
- **Logs and metrics leave Alloy through different writers,** so logs can stop while metrics flow. Alloy reports on itself for that, and an alert on those figures is a metric alert like any other.
- **No log canary.** A heartbeat log line would need something to write it on every cluster and host, and a rule to notice it missing, to learn what `up` and Alloy's own counters already say.
- **The observability cluster can't be watched this way:** when it is down, nothing evaluates anything. That is the dead man's switch's job.

## 4. Routing

- **Each tenant has its own Alertmanager config and its own webhook,** so alerts can go to a different channel per cluster and for the hosts.
- **Each config is a file in the observability cluster's folder,** one per tenant, which Mimir's Alertmanager loads. It is derived ([observability.md](observability.md#the-ingests-tenants)), unless the person wrote one. The derived one sends to Slack once the tenant's key in a Secret has a webhook, and nowhere before. Pointing a tenant at another channel is a new webhook in its Secret.
  - Mimir's Alertmanager config API is off: it would return a tenant's config with its secrets rendered in, and nothing writes through it.
  - `/multitenant_alertmanager/configs`, which lists every tenant's config with no tenant needed, is refused by `mimir-gateway`, and only Mimir's and Loki's rulers and the gateway reach `mimir-alertmanager`'s HTTP port.
- **A dead man's switch watches the observability cluster itself.** `Watchdog` always fires, and that cluster's own tenant sends it every minute to a check-in service outside, through a webhook whose URL is a secret. The service notifies when the pings stop.
  - Give the check a period and a grace of a couple of minutes each: a lost ping or two then raises nothing, and silence is noticed within about four minutes.
  - It also notifies during a planned restart that leaves alerting down for longer than that.

## 5. How fast a metric alert can be

A series has one sample a minute ([observability.md](observability.md#8-one-sample-a-minute)), and that bounds how soon an alert notifies. A notification follows the fault by the sum of these:

| Step                                     | Delay                           |
| ---------------------------------------- | ------------------------------- |
| The next scrape sees it                  | up to 60 s                      |
| The next rule evaluation sees the sample | up to 60 s, the ruler's default |
| The rule's `for:`                        | as written                      |
| Alertmanager's `group_wait`              | 30 s, its default               |

- **An alert with `for: 2m` notifies about 3 to 4.5 minutes after the fault starts.** `for: 0` still takes up to 2.5 minutes.
- **`for:` counts evaluations, not samples.** With one sample a minute, `for: 2m` rests on two or three samples: one bad scrape is enough to start it, and one good one resets it.
- **A faster alert needs a faster scrape** for the metrics it reads. Halving the interval doubles those series' samples. Do it per scrape block, and keep Grafana's interval at the longest one dashboards rely on.
