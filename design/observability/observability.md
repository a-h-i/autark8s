# Observability

How every cluster and host is observed: one observability cluster that all of them write to, with one Grafana. [alerting.md](alerting.md) covers who is notified of what.

## 1. Goals

- **One Grafana** for every cluster and host, with one sign-in, one set of dashboards and one place for saved queries. A Grafana per cluster means a login and a set of dashboards per cluster, and they drift apart.
- **Every signal says where it came from:** `cluster`, plus the node labels of the [labelling convention](../labelling-convention.md): the VM, the host it runs on and the region.
  - Logs and a node's own metrics (node exporter, kubelet, cAdvisor) carry all of them.
  - Metrics about the cluster or its pods, such as kube-state-metrics', carry only `cluster` and the region: the node would be the one that scraped them, which says nothing about them and changes when a pod moves. Their `pod` and `namespace` join to `kube_pod_info` for the node.
- **Retention per writer and per signal,** so a CI cluster's logs can go after two weeks while the hosts' stay a year.
- **Data lives in object storage,** so the observability cluster needs no replicated disks ([why](../storage/topolvm.md#1-why-local-volumes-and-what-they-cost)).
- **Instrumentation follows USE and RED:** utilisation, saturation and errors for hardware; rate, errors and duration for services, as their users see them.

## 2. The choices

- **One cluster for observability, apart from what it watches.** A cluster that is down can't report on itself, and one that is short of memory shouldn't lose its monitoring first.
  - The cost: a cluster to run, and the one thing that can't be watched from inside ([the dead man's switch](alerting.md#4-routing)).
- **Grafana, Mimir, Loki and Tempo.** Mimir speaks PromQL and accepts Prometheus remote write, so queries, dashboards and apps need nothing special. All three stores keep their data in object storage and separate their writers by tenant.
- **Each writer is a tenant:** one per cluster, plus `hosts` for every host. Retention, limits, rules and alert routing are all per tenant, so one writer can't use up another's limits or read its alerts.
- **Writers push; nothing is scraped from outside.** A cluster or a host opens no port for monitoring, and the observability cluster needs no way into them.
- **Alloy is the one agent,** in clusters and on hosts. Its built-in node exporter and cAdvisor replace separate ones, and one config language covers logs, metrics and traces. A host adds two small exporters for what Alloy can't read ([§7](#7-what-runs-on-a-host)).
- **One process each for Loki and Tempo, one workload per component for Mimir.** Metrics are the heaviest signal and the one alerts depend on.
- **One host, and no local redundancy,** in the example. What the stores have uploaded is in the buckets; the rest is lost with a drive. Whether that fits is the operator's call, and [§11](#11-what-a-lost-host-costs) has the alternatives.

## 3. The observability cluster

- **Mimir** stores metrics. It runs from its chart with the chart's default write path, through the chart's single-node Kafka.
  - Its ruler and Alertmanager serve the alerts.
  - Its store-gateways and compactor keep only a cache and scratch space, on ephemeral volumes made on the pod's node and deleted with the pod, so they aren't tied to a worker.
  - Its rollout operator runs on the control plane: its webhook approves every eviction in the namespace, so it must not be on a worker that a drain empties.
  - Its Alertmanager keeps silences and its notification log on its own disk only.
- **Loki** stores logs and **Tempo** traces.
- **Tempo's metrics generator** turns the spans it receives into span metrics (rate, errors and duration per service) and service graphs, and writes them to Mimir in the tenant the traces came from. It runs inside Tempo, so no other cluster runs anything for it.
- **Loki's ruler evaluates log rules,** in each rule's tenant. Their recorded series go to Mimir and their alerts to Mimir's Alertmanager, in the same tenant, so a log rule is used like a metric rule.
- **Recent data comes from the ingesters,** in memory and in their write-ahead logs on local volumes. Older data comes from the buckets through caches in memory.
- **Mimir's own metrics aren't kept,** except the few its alerts read. With this write path a writer gets no error for a sample the ingesters reject, so an alert says when they drop a tenant's samples, and another when a tenant nears its series limit, one of the reasons they drop them.
- **Loki's own metrics aren't kept** either, except each tenant's active streams and its limit of them, for the alert on a tenant that nears it. Loki publishes the limits only with its overrides exporter, which runs inside the same process.
- **Grafana keeps its own state in SQLite,** on a local volume, with no backups. Data sources come from the repo and users from the sign-in provider, so a dead drive loses only saved queries and what was made by hand.
  - **Dashboards follow the project's pinned platform release.** Root `dashboards/` is canonical and remains the source for maintainer Grafana. A generator copies it into the CLI's embedded starter tree, and `mise-tasks/check/dashboard-assets` checks that generated tree for drift. `init` writes the assets embedded in its CLI release and preserves files already present. The CLI pins its own release.
    - Why root stays canonical: it is what maintainers already sync and review, and the drift check keeps the starter equal to it. Rejected: moving the canonical tree into the CLI's internals, which would make maintainer sync read a generated copy.
    - Why the assets are embedded: init then needs no network and gives the release's dashboards like the rest of the project. Rejected: a runtime fetch from the platform repository, a dashboard-specific release flag and embedding multiple dashboard sets.
  - **`autark8s update` delivers v0.2.0's dashboard tree.** v0.2.0's snapshot carries one copy of the tree. It adds each file of it the project lacks, and three-way merges one file, `dashboards/hosts/capacity.json`, when the project has it, against the one base it carries: the file as v0.0.1 to v0.1.1 ship it in the platform repository. No other dashboard is merged, and files the project has at other paths, `dashboards/project/` included, are left alone. Until v0.2.0 is tagged, a Go test fails when the snapshot's tree and root `dashboards/` differ in either direction; a later release that changes a dashboard adds its own snapshot steps.
  - **Grafana syncs the adopter repository's `dashboards/` tree.** The base enables GitHub, and a project can enable Pure Git for another compatible HTTPS Git host. GitHub saves open pull requests through its integration; Pure Git pushes a branch for the adopter to review on the host ([Project dashboards](../../docs/project/dashboards.md)).
    - Why the adopter's repository: the dashboards must match the release's metrics, the adopter owns their edits, and an air-gapped Grafana can sync from a Git host inside the environment. Rejected: syncing from the platform repository's `main` or a tag, which ties sync to where the platform is hosted and can run ahead of the project's release.
    - Why GitHub stays the default: existing installations keep working. Rejected: making every adopter use GitHub, or changing the base for all of them.
    - Why Pure Git reviews happen on the host: Pure Git uses no provider API, so Grafana cannot open the pull request ([research](../research/grafana.md#git-sync)). Rejected: requiring automated pull requests on every Git host.
  - **Platform dashboards keep their paths, and `dashboards/project/` is the adopter's.** Grafana's platform folders stay as they are, and no shipped file moves in an existing project. Rejected: `dashboards/autark8s/` for platform files, which marks ownership but moves every platform folder and every shipped file.
  - **Plugins are listed in the chart's values,** never installed from the UI, and usage reporting is off.
- **It watches itself.** It runs Alloy like every cluster, which writes straight to the stores inside the cluster, in the tenant named after it.
- **Buckets and their credential are the admin's to create:** one bucket each for Mimir, Loki and Tempo, named in the cluster's folder, and one credential for all three.

### Data sources

- **Mimir and Loki each have two:** `(clusters)` queries the clusters' tenants and `(hosts)` the tenant `hosts`. None queries both. Pick the scope with the data source, then narrow with the `cluster` or `host` label.
  - Why two: a `host` label alone doesn't mean a host, since the kubelet's metrics carry one too, and the tenant can't be used as a filter in a query.
- **Tempo has one,** for the clusters' tenants: hosts send no traces.
- **Each tenant's Alertmanager is its own data source,** to see what fires and what is silenced. Routing can't be changed or read from Grafana, because Mimir loads it from the repo and its config API is off; an admin can still add a silence.
- **Each cluster tenant's rules have their own data source,** which Grafana's alert rules page lists. A ruler answers for one tenant a request.

## 4. Access

- **Grafana:** `grafana.<cluster>.<zone>`. People sign in through the OpenID Connect provider, whose roles set their Grafana role ([sign-in and roles](../sign-in-and-roles.md)).
- **Ingest:** writers push to the ingest's host, on only the paths they use:
  - Loki's push and rules paths, passed on as they are;
  - Mimir's push and rules paths, and Tempo's traces path, each under a prefix that is removed.
- **Both hostnames are served like all ingress** ([ingress.md](../ingress.md)).

## 5. Authentication of writers

- **Every writer has a username and a password.** The username is its tenant. Each cluster has its own; every host shares the one for `hosts`.
- **The gateway checks the password,** then sets the tenant header from the username, replacing whatever the writer sent. A writer can only write to its own tenant.
- **The observability cluster stores only password hashes.** Envoy Gateway reads only unsalted SHA-1 entries, so every password is long and random.
- **Each writer keeps its password in its own encrypted secret:** a cluster's in its own folder, the hosts' shared one in Ansible's group variables.
- **Adding a writer** is the [observability tenant runbook](../../docs/runbooks/add-an-observability-tenant.md).

### Who makes a password

Where the ingest is a cluster of the project, both sides of a password are files of the project, so the commands that set a writer up make it and bring the ingest's list in line, as a sync makes the DNS TSIG key. There is no command of its own: a step nobody runs can't be forgotten.

- **A missing password is made, one that is there is kept.** The list follows the writer's file, so changing a password by hand is one edit and a sync. Only a sync of the ingest's cluster looks at every writer.
- **The sync of the ingest's cluster makes the hosts' password too,** so that one push carries it with the ingest's list and the hosts can be configured after it. The host commands make it as well, for a project whose ingest's cluster does not exist yet. Left to them alone, it would come after the push: the ingest would refuse the hosts until a second one, and LGTM would wait for a first password where only hosts send.
- **A password that is missing and a line that is missing are asked apart,** so a run that stopped between the two files is finished by the next one. `autark8s cluster sync --check` does not name a missing password of the hosts.
- **A credential with empty values holds no password.** sops leaves an empty value in clear, so this is seen without a key.
- **Creating a missing credential file needs no key, while filling in an existing file that holds no password or updating the ingest's list needs a key that opens it.** A new file is encrypted to its recipients with their public keys; the ingest's list can only be changed by someone who opens it. Without an admin's key the writer gets its password and the list waits for the ingest's sync. A run that made nothing says nothing of a list it can't open, so that a sync in the `repo` role stays quiet; the full sync, which needs an admin anyway, says it.
- **The list goes in place before the writer's file,** and both only once both are ready. A run that ends between the two leaves the password missing, so the next command makes it anew with its line. In the other order the hosts would be refused, and no host command would say so, as none looks at the list once the password is there.
- **Both are read again at the write,** which can come minutes after the plan. A password that another run made since stops this one, and a line added since stays.
- **Two commands at once take turns.** The write holds a lock on the project's folder, from the reading of the list to the last file. An editor or git takes no lock, so a file that changed since it was read stops the command. Without the lock, that comparison alone would stop one of two syncs that have no quarrel.
- **No password is written in clear.** The rule in `.sops.yaml`, or in the file itself, can leave a key unencrypted, and the `sops-encrypted` check follows that rule. So the command looks at the encrypted text before it puts a file in place, and refuses one that has the password in clear. A change of a file that exists is tried with a stand-in first, so that the password never reaches the disk.
- **A file is replaced whole or not at all.** It is made beside the old one and renamed, so a full disk leaves the old list.
- **A broken file is not a missing key.** sops ends with a code of its own when no key fits. Any other failure stops the command and points to git, since a list that is passed over in silence would keep every writer out.
- **A file of several YAML documents is refused,** as sops sets a value in the first alone.
- **A list that is missing is made whole or not at all.** One that lacks a writer whose file could not be opened would look finished. With no password yet it is not made: an empty list accepts nobody, and the `sops-encrypted` check asks for a value.
- **Before LGTM is there,** the writer still gets its password, and the sync that lists LGTM makes the list. The first host is set up before the cluster behind the ingest exists.
- **A user that is not the cluster's name is left alone,** with its line. To follow the user it finds, two clusters with one user would overwrite each other's line at every sync. Where such a user is also another writer's, the hosts' or a cluster's, a command that would replace its line stops and names both files. A user without a line yet gets one, as nobody loses access by it.
- **No cluster takes the name `hosts`,** which is [reserved](../the-project-model.md#names-of-clusters-hosts-and-vswitches). A command that would write the hosts' line in the list first refuses a cluster's file of that name, as that cluster sends with the line.
- **A host command makes the password after the yes.** The dry run gives Ansible a stand-in, as `host install` does for a new disk passphrase, so a no leaves the project as it was. Where the hosts have a password, no host command looks at the list.
- **`cluster sync --check` fails on a cluster without a password,** and can't see a list that is behind, because it runs without a key.
- **No command prints a password** or its hash.
- **An ingest outside the project keeps its passwords by hand:** they are issued there, and the project has no file of the receiver.
- **A cluster that is gone keeps its line** until a person takes it out: no file says that the line isn't a writer's from another project.
- **Rejected: one command that makes every password,** one more thing to run. **Rejected: every password derived from one project secret,** whose rotation would rotate every tenant.
- **Rotation has no command.** It has an order of its own between writer and ingest, and a cluster's Alloy reads its password when it starts.

### When the ingest doesn't answer

- **Logs are retried without a limit,** by a cluster's Alloy, the ingest's own cluster included, and by a host's. The audit log is among them, and an upgrade of the ingest's cluster can outlast Alloy's default of 10 attempts, about 6 minutes, after which it drops the batch.
- **The periods between retries are stated, not inherited:** from `500ms` up to `5m`. They are Alloy's defaults today, and a change of a default upstream doesn't change ours.
- **The files are the buffer.** Alloy's queue is small and in memory. Once it is full Alloy stops reading, and goes on from there afterwards. So a restart of Alloy loses the queue, and what the node or host itself discards meanwhile is lost, such as a file rotated twice ([measured](../research/alloy.md#a-writer-that-is-refused)).
- **The audit log has a writer of its own,** `loki.write.audit`, on a control plane and on a host. All other logs of a node or a host share one, and wait together. A second writer costs about 3 MiB of memory ([measured](../research/alloy.md#a-second-writer-beside-a-refused-one)).
- **A tenant over its limit of active streams stops a writer.** Loki answers 429, which Alloy retries, so all logs that share the writer wait until the tenant is under the limit ([measured](../research/alloy.md#a-writer-that-is-refused)). An audit log that Loki already has as a stream goes on. A new one is refused like any other, as its tenant is the same. Retrying without a limit is chosen over a limit on retries, which drops the refused batch and lets the rest go on: an outage is likelier than 5,000 streams. `LokiTenantNearStreamLimit` warns of a tenant that stays above 80% of the limit, and `AlloyLogsStopped` watches for logs that stop.
  - The alert tells of one writer that sends nothing and retries, or of a node or host whose writers all send nothing. Silence of one writer alone is no fault: a node without an API server has no audit log to send.
  - Rejected: `retry_on_http_429 = false`. It would drop logs whenever a backlog meets the rate limit after an outage.
- **A refusal is not retried:** Alloy drops a batch that gets another 4xx, such as the 401 of a wrong password.
- **Metrics and traces go on by themselves too,** seconds after the ingest answers and with no restart of Alloy ([measured](../research/alloy.md#an-ingest-that-is-down-for-metrics-and-traces)). The aim is that every signal reconnects, not that nothing is lost.
  - Metrics are retried without a limit, `30ms` to `5s` apart, with `retry_on_http_429 = true`, and wait on disk for up to 8 hours.
  - A trace batch is retried with `initial_interval = 5s` and `max_interval = 30s` for `5m` and then dropped, and the next one is tried. Up to 1,000 requests (`queue_size = 1000`, counted in requests by default) wait in memory; past that new ones are dropped. Hosts send no traces.
- **The values that decide retrying and queueing are stated for them as well,** at Alloy's defaults of today. Those that only set the throughput or the shape of the wait, such as shards, consumers and jitter, are inherited.
- **Rejected: a queue on disk for traces.** It would only save traces of an outage, which is not the aim.
- **Rejected: Alloy's write-ahead log for logs.** It is experimental, and lost the same lines in the measurement.

## 6. What runs in a cluster

- **Alloy runs on every node,** in the node's network namespace, at the priority of the cluster's own system pods, so a node short of memory evicts it last. A second, small Alloy syncs the cluster's alert rules ([alerting.md](alerting.md#2-where-alerts-are-defined)).
- **A cluster opts in to each signal** by listing its component: logs, metrics, traces and the audit log.
- **What it collects:**
  - pod and node logs;
  - node metrics, through its built-in node exporter;
  - each kubelet on its own node: the kubelet's metrics and cAdvisor's per-container usage;
  - etcd, on each control plane: its metrics port, 2381, in plain HTTP on the node's address, which Talos's firewall admits only from the node network. Only the series its alerts and a dashboard read are kept;
  - kube-state-metrics, for the state of Kubernetes objects. One Alloy scrapes it, the one on its node, so its series aren't duplicated;
  - whatever a `PodMonitor` or `ServiceMonitor` in the cluster names: cert-manager's certificates and every Postgres instance, among others. Each monitor keeps only the series something reads;
  - its own health: whether its config loaded, and what its writers sent, retried and dropped;
  - OpenTelemetry traces over OTLP, on its node's address, where the cluster opts in.
- **Each Alloy scrapes only its own node,** so scraping needs no network policy between nodes.
- **Series that churn without telling anyone anything are dropped** at the source, before they are sent. On every cluster: the node exporter's series for the CNI's per-pod interfaces, one per pod.
- **A cluster can drop more of its own.** The metrics and traces components each ship a file of drop rules that drops nothing: `metrics-drop.alloy` for per-pod series, `traces-drop.alloy` for spans. A cluster replaces either with its own file, in a component listed after the signal's.
  - The example: `ci` keeps only a few series of its runner pods, since each runs one job and goes (`examples/reference/kubernetes/ci/controllers/alloy-metrics-drop/`).

### The ingest's tenants

The ingest's cluster has to know its tenants: Mimir takes an Alertmanager config per tenant, and Grafana a list of them and a data source for each. `autark8s cluster sync` and every other command that writes a cluster's files derive all of it into `apps/lgtm/generated/` of the ingest's cluster, a Kustomize component that the cluster's own kustomization lists.

- **The tenants are** the ingest's cluster, each cluster that states signals, the hosts, and each name with a config of its own in `apps/lgtm/alertmanager/`. The last is how a writer from another project becomes one.
- **Any cluster's sync brings the whole folder in line,** so two branches can only conflict in derived files, which a sync settles.
- **A person's config wins,** and is copied as it is, so a tenant has one config and never a merge of two.
- **A tenant without a destination gets a config that sends nowhere.** Without any config Mimir tries to store its fallback config for the tenant, which our read-only config storage refuses. The tenant then has no Alertmanager, and every notification of its rules fails, which `MimirAlertsNotDelivered` reports as if something were broken.
- **A new tenant's config takes a minute or two to load** after Flux applies it. An alert sent before that is refused and sent again at the next evaluation, and `MimirAlertsNotDelivered` names the tenant for 30 minutes.
- **A Slack key counts once it has a value.** The config names the key's file, and one that names a missing file is not rendered at all. sops leaves an empty value in clear, so the command sees it without a key.
- **A tenant gets its Slack key by command.** `observability slack add` writes it with an empty value, `slack remove` takes it out, and `slack list` says who sends to Slack, so nobody types a tenant's name into the Secret.
  - **Between `add` and the filled webhook `autark8s check` fails,** as on any empty value in a secret. The alerts go nowhere until then, and a red check is what reminds someone. A tenant that wants no webhook has no key. Rejected: an exception for this file, where a forgotten webhook would reach the cluster with everything green.
  - **Both leave a tenant with a config of its own alone,** and name the file. The config is the person's, and it alone decides whether the key is read. Rejected: reading whether it uses the key, as the command would have to understand a file a person wrote; adding the key all the same, which may do nothing.
  - **`add` takes only a tenant,** and `remove` any name in the Secret, so the key of a cluster that has left can go. A typing mistake is found at once and not at the sync.
  - **They refuse all or change all.** They are refused where no webhook could do anything: no ingest in the project, a cluster that does not run LGTM yet, or one that takes the stack in without an `apps/lgtm/` of its own.
  - **`remove` needs its sync before the push.** The Secret is a file that Flux applies, so a push between the two leaves a config that reads a webhook that is gone. That tenant then has no Alertmanager until the sync is pushed. Nothing that is stored is lost, and `autark8s check` fails until the sync has run. The command says so in its last line, where the tenant's config reads the webhook. Rejected: writing the one config in the same run, the only generated file that no sync would write; marking the place as leaving, for the sync to take out, which is a state that nobody sees in the Secret.
  - **Filling a webhook in changes no route.** The config sends nowhere until the sync writes it anew, so a push before that is harmless.
  - **The last `remove` deletes the file and its entry,** so the project is as before the first `add`. Those two and `list` need no age key; any other change of the file needs an admin's.
  - **Rejected: a setting in `autark8s.yaml` for Slack,** a second place to keep in step with the Secret.
- **It is a component,** so the person's own patches apply after it and win.
- **The derived data sources are pruned:** Grafana deletes one when its tenant goes.
- **A tenant that goes is named, and nothing stored is deleted.** Its rules stay in Mimir and Loki until a person deletes them.
- **A project that still makes the configs' ConfigMap itself is refused,** before a command writes a second one of that name.
- **Rejected: the lists as starter files,** written once. Each new writer needed four edits, and one that was forgotten lost its alerts with no word.
- **Rejected: a sync that adds what is missing to the person's files.** It never corrects a list, and it edits files a person owns.
- **Rejected: a config that sends nowhere for a cluster that is gone,** until a person removes it. Something would have to remember a cluster the project no longer has.
- **Rejected: the ingest is whichever cluster runs LGTM.** A writer may come before LGTM, and an ingest outside the project has no such cluster.

### How LGTM comes to its cluster

The ingest that names a cluster of the project brings the stack to that cluster. No person adds it: `cluster component add` refuses `app:lgtm` and names `observability set`, and the name stays for what needs the stack, as Radar does. `autark8s cluster sync` adds it unasked, so the rule is about what it must not do: break the build of the cluster's apps, start a second stack, or change a project that runs one.

- **The folder first.** Where the cluster runs no stack, every command that derives its files writes the starter's files into `apps/lgtm/` and `configs/platform-monitoring/lgtm/`, in each that has no kustomization, and never over a file. A cluster that reaches the platform's stack through a folder of its own runs it already, and gets nothing.
- **It is listed once its folder can be built:** the cluster has the shared gateway, whose kinds the stack uses; every file the folders' kustomizations name is there; each Secret among them has a value for every key the stack reads; the object store is not the starter's example (endpoint and buckets in `object-storage.yaml`—`S3_REGION` is not judged, since the starter's may be a real region—and endpoint in `object-storage-egress.yaml`); and the ingest's list of users is there or made in the same run. A stack listed before its files exist breaks the build of every app of the cluster.
- **The person's list counts, not the starter's.** One who signs in to Grafana without OpenID Connect takes that Secret out of the kustomization, and it is not waited for.
- **Until then nothing is listed,** and each missing thing has its line, in the sync and in `autark8s check`. The check passes once the starter folders are written, since a sync has nothing to change; before that, `cluster-files` fails on the files sync would create.
- **Listing it turns on the rest in the same run:** the cluster's own Alloy, the tenants, the periods and the list of users.
- **One stack at a time.** While another cluster of the project lists one, none is listed, and the line to take out is named. Both would ask a certificate and a DNS record for the one ingest name.
- **Nothing removes a stack.** Its entry is the person's from then on, and what its volumes and buckets hold is theirs to move or leave. An entry they take out comes back while the ingest names the cluster.
- **What files can't show is not waited for:** the buckets, a default StorageClass, a data disk of the right size, a sign-in that works. The starter's sign-in provider and its host of the dead man's switch are named, and hold nothing back.
- **The stack's parts are plain HelmReleases,** which a person changes with Kustomize patches. A setting the project states is rendered into a values ConfigMap, as [the periods](#10-retention) are.
- **Rejected: listing it at once,** right for a command a person runs on purpose, wrong for a sync after an update. **Rejected: a check that fails while it waits.** [Waiting issuers](../dns.md) do not fail it either. **Rejected: a command of its own brings it.** A stated ingest without a stack would stay a state every command has to explain. **Rejected: looking for the buckets,** which needs the provider's key and the network at every sync.
- **Rejected: a second stack, named and listed,** a clash of our making. **Rejected: taking the old one out.**
- **Rejected: the whole app as a ResourceSet with every size as a setting.** A patch of a HelmRelease that a ResourceSet makes finds no target: without a `target` it fails the build, and with one it is dropped without a word (kustomize 5.8.3). That breaks each size a person set. Reopen when the same sizes are asked for often enough to be stated in the project.

### What decides a cluster's Alloy

One fact of the project, `observability.ingest`, says where telemetry goes. The cluster's `telemetry.signals` say what it sends. `autark8s cluster sync` derives the rest into `controllers/generated/`, as it does for storage and DNS:

| The cluster                                              | What is derived                                              |
| -------------------------------------------------------- | ------------------------------------------------------------ |
| is in a project with no ingest, or states no signals     | no Alloy                                                     |
| is the ingest's, and runs LGTM                           | Alloy, its signals and the local writer                      |
| is the ingest's, before it runs LGTM                     | no Alloy, and the command says what LGTM waits for           |
| is another, and the ingest is a cluster of the project   | Alloy, its signals, the remote writer and its password       |
| is another, the ingest is outside, and it has its file   | Alloy, its signals and the remote writer                     |
| is another, the ingest is outside, without that file     | no Alloy, and the command names the file                     |
| lists the platform's Alloy itself, in a project with one | nothing: it is the way out for a cluster with its own writer |

- **Why derived, not picked:** Alloy without a writer crash-loops and holds its Flux layer back. A person who picks the writer by hand can write such a cluster; a derived one always has somewhere to send.
- **The ingest's own Alloy waits for LGTM,** as it has nowhere to write before. The sync that lists LGTM gives it in the same run.
- **No ingest means no Alloy,** not an Alloy that collects and sends nothing, which would cost memory on every node for nothing anyone can look at.
- **A missing credential for an ingest outside the project means no Alloy** for the same reason: a pod without its Secret never starts, and the layer never becomes Ready.
- **The credential's entry is in the cluster's own kustomization,** since `generated/` can't list a file outside its folder. Sync adds the entry and takes it out; the file stays.
- **The named cluster need not exist yet,** as hosts and clusters are set up before the cluster behind the ingest.
- **The settings file keeps both its keys with no ingest,** empty: the Flux layers require the ConfigMap, and the `substitution` check a key for every variable.
- **`autark8s cluster signal` changes the list alone,** as [every command that declares](../cluster-plans.md#a-command-that-declares) does, and a sync derives the cluster's files. So an edit by hand with a sync gives the same files. It edits the topology file through `yamledit`: the other settings stay as they are, and its comments and layout may change.
- **`observability set` and `unset` change `observability.ingest` alone** in the same way, and end with what carries it out, in order: the sync of the ingest's cluster, that of each other cluster that states signals, the commit and the push, and `host configure` once Flux has applied it. Every sync writes the address that all clusters share, and each makes its own cluster's password, so nothing is pushed until all have run. Where no cluster states signals, one sync is still named, as the address is a file.
- **They still refuse what would break a cluster,** from the project alone: an ingest that goes while a cluster lists LGTM, or a move that strands an addition to Alloy. A fault in the DNS is found by the sync.
- **`traces` is not taken from a traces filter.** A cluster's own `traces-drop.alloy` that names a component only `signals/traces` defines stops Alloy from starting without it. Every command that derives the files refuses then, and so does `cluster signal`; an empty file, or a filter that names none, passes. A filter that a patch of the ConfigMap puts in is not seen: `autark8s check` fails `alloy-syntax` on it. A `metrics-drop.alloy` names only the writer, and stays without harm.
- **Alloy is not taken from what needs it.** A cluster's own addition to a derived Alloy, a patch or a `metrics-drop.alloy`, doesn't build without Alloy, an object for its namespace in `configs/` or `apps/` can't be applied without it, and LGTM's listener needs the ingest's name. A command that would remove either stops before it writes, and names what to take out first. It looks at every cluster, since the settings file is shared. A cluster that never had a derived Alloy loses nothing, so an agent of its own in a namespace called `alloy` is left alone.
- **A part of the platform's Alloy in the cluster's own kustomization counts as Alloy listed by hand,** so no second writer or signal is derived beside it. Where one is derived already, the sync stops and names the part.
- **An agent of a cluster's own keeps the credential it lists.** A sync takes the credential's entry out of a cluster that runs no Alloy, but not while the cluster has things of its own in the namespace `alloy`.
- **The update leaves a cluster whose own config would win over the platform's.** Kustomize runs a kustomization's generators before its components, so from `generated/` the platform's signals and writer come first, and a generator of the cluster's own on `alloy-node` or `alloy-rules` comes last. One that replaces the ConfigMap, or merges a signal's or the writer's file, could stop its telemetry. So could a patch for Alloy in a component of its own that is listed before the platform's last one. Drop rules of its own may start to apply.
- **The update also leaves a cluster that takes in a part of the platform's Alloy through a folder of its own,** beside the entries it lists itself: that part would count as listed by hand beside the derived Alloy, and the sync would refuse. One without a topology file is left too, as `observability set` skips it. The update names both.
- **A new address names every password the project has,** the hosts' too, before the command asks. `observability set` names them although the sync does too: a project with hosts and no cluster has no sync. It can't tell whether the new ingest takes them, nor one it made from one made by hand. A sync names them when the address in the settings file changes, also after an edit by hand. `host configure` straight after such an edit sends the hosts' password to the new address without a word; `autark8s check` fails until a sync has run. Rejected: to refuse a move to an ingest outside the project, which needs a flag to pass it and breaks the move that needs no edit. Reopen when a move is found where the line was read past.
- **Signals are opt-in.** `cluster add` writes `[metrics, logs, audit]`, and the update writes what each cluster it moves sends today. A topology file without `telemetry.signals` means no signals, so a cluster that ran no Alloy before the update stays without it. The commands name such a cluster while the project has an ingest; `signals: []` says it is meant. No absent key switches something on, as with the ingest, and a cluster's file shows what it sends.
  - Rejected: `metrics`, `logs` and `audit` when the key is missing. A cluster whose Alloy entries a person had taken out would get Alloy from the first sync after the update.
  - Rejected: a required key. A project that has not run the update would fail its schema in every cluster file, and could be stopped at a host command such as `host unlock`.
- **A project that states no ingest and still has v0.2's setup** (`base_remote_url`, or a cluster that lists Alloy) is refused by `check`, `cluster sync`, `cluster add` and the `observability` commands, and pointed to `autark8s update`. A sync would empty the address its clusters send to. The commands that run a playbook on a host refuse `base_remote_url` too. A cluster that lists Alloy doesn't stop them, as the hosts' address doesn't depend on it.
- **Rejected: `cluster add` writes the remote writer in a project with no ingest.** A new project would send to an ingest it doesn't have.
- **Rejected: a base Alloy whose writer has no endpoint,** or Alloy arriving with a writer component. Either stops the crash loop and leaves the choice of a writer to a hand edit on every cluster.
- **Rejected: the ingest follows from the cluster that has LGTM.** It would hide a setting of the whole project in one cluster's component, and an ingest outside the project has none.
- **Rejected: signals as components a person lists.** They break the build when the ingest goes, and stating one later would mean adding them on every cluster.

## 7. What runs on a host

Beside Alloy on a host are the pieces that give it something to send. Ansible installs them all, with the host playbook, in this order: the two exporters, then Alloy.

| Piece                       | What it is                                                               | Role                |
| --------------------------- | ------------------------------------------------------------------------ | ------------------- |
| Alloy                       | A systemd service, from Grafana's package repository at a pinned version | `alloy`             |
| The libvirt exporter        | Reads what libvirt knows of each VM and storage pool                     | `libvirt_exporter`  |
| The smartctl exporter       | Reads each drive's SMART and NVMe health                                 | `smartctl_exporter` |
| Self-test and report timers | Start the drives' self-tests and log their results                       | `smartctl_exporter` |
| Pressure stall information  | A kernel setting, on at boot                                             | `base`              |
| The API proxy's metrics     | HAProxy's own endpoint, on a host that runs a control plane              | `api_proxy`         |

- **Alloy follows from the project's ingest,** the same `observability.ingest` that decides a cluster's ([above](#what-decides-a-clusters-alloy)). The host inventory gives each host its address, empty for none.
  - **With an ingest** Alloy runs, whether the ingest answers or not, and retries until it does. It needs the hosts' password, which `host install` and `host configure` make where the ingest is the project's own ([above](#who-makes-a-password)). For one outside they stop without it before they do anything, so that no host is left half set up. The other host commands run, since an update or an unlock must not wait for a password.
  - **With none** Alloy is installed and off. Stating an ingest later is then one `host configure`, and `host update` has one path. Rejected: no package at all until there is an ingest.
  - **The address has one source.** The inventory sets it as each host's own variable, which wins over the project's `group_vars`. Rejected: an address of the hosts' own in their `group_vars`, a second place that says where telemetry goes. The update to v0.3.0 takes that old address out of the hosts' secrets file, and stops where another git-tracked non-Markdown file on a non-comment line (`#`/`;`) still has it.
  - **Only `host configure` turns Alloy on or off.** It stops a running one once the project states no ingest, so a host follows from the project and not from what ran there before. Rejected: to leave it running, and the project says "no ingest" while its hosts send.
  - **What was put on a host stays when Alloy is turned off:** its configuration, the password and the audit log's access. Nothing reads them while it is off. Rejected: to take them off, which needs a removal path of its own.
  - **`host update` restarts an Alloy that runs, and starts none.** The package restarts its service on an upgrade, running or not, so the role sets `RESTART_ON_UPGRADE=false` in `/etc/sysconfig/alloy` before it upgrades the package, and restarts Alloy itself.
  - **Without an ingest, the role stops Alloy before it installs the package,** because a dry run ends where the package would change, and has to show the stop.
  - **A stop that systemd had to force is cleared.** Alloy with unsent data and an ingest that does not answer outlasts its unit's 20 seconds, and the unit would stay failed on a host where Alloy is meant to be off.
  - **A password without an ingest is unused, and nothing refuses it.** A project without an ingest dropped it on purpose, as v0.2.4's update states one for every project.
- **What Alloy collects itself:**
  - host metrics, through its built-in node exporter, with each systemd unit's state;
  - each cgroup's CPU, memory, disk I/O and pressure, through its built-in cAdvisor. A service is one cgroup and so is a VM, so this is what each VM costs its host;
  - its own health;
  - the journal, labelled with the unit that wrote each line;
  - the SELinux audit log. Where Alloy sends, the role lets its group read that file and nothing else.
- **The two exporters and the API proxy's metrics listen on localhost only,** and Alloy scrapes them there.
  - **The libvirt exporter runs unprivileged:** libvirt's read-only socket is open to every user. It comes from the package `autark8s-libvirt-exporter`. [What its metrics mean](libvirt-exporter.md).
  - **The smartctl exporter runs as root,** which the kernel requires for SMART commands, and keeps only the two capabilities they use. It asks the drives every 5 minutes. It comes from the package `autark8s-smartctl-exporter`.
- **A VM's series carry its name** as `vm`, whichever of the three they come from, so a VM's cost, state and disks join on one label.
- **Drives test themselves on a schedule:** a long self-test at 03:00 on the first Sunday of the month, and a short one at 02:00 on every other Sunday.
  - Each drive's SMART data and self-test log is written to the journal daily at 12:00, as one line of JSON, so the history of a drive is in Loki when it fails.
- **Pressure stall information is on at boot.** The kernel ships it off, and without it neither the host's nor the cgroups' pressure figures exist. A host that was installed before the setting needs one reboot.
- **Why exporters at all, and not only Alloy:** Alloy has no reader for libvirt or SMART. Two small services that do one thing each, on localhost, are less than a second agent.
- **What reads all this:** the hosts' alerts ([alerting.md](alerting.md#2-where-alerts-are-defined)) and the host capacity dashboard, which shows real use per host and per VM against what `autark8s host capacity` says is allocated.

## 8. One sample a minute

- **Alloy scrapes every 60 seconds,** on the hosts and in the clusters. The interval is set in both Alloy configs, and Grafana's Mimir data sources repeat it. The three go together: change one, change all.
- **So a series has one sample a minute,** and a value on a dashboard is up to a minute old.
  - Why not faster: every halving of the interval doubles the samples the stores take in and keep.
- **`rate()` and `increase()` need two samples in their window,** so the window is at least 2 minutes. A shorter one returns nothing.
- **Dashboards use `$__rate_interval`,** which Grafana sizes from that interval: 4 minutes here. A hand-written `[1m]` is the usual cause of an empty panel.
- **A series that stops keeps its last value for 5 minutes** in an instant query. A query for a missing series asks for that with `absent()`, or with `up == 0` for a target that still exists but fails.
- **What it means for alerts** is in [alerting.md](alerting.md#5-how-fast-a-metric-alert-can-be).

## 9. The Kubernetes audit log

- **Every cluster keeps the API server's audit log,** under a policy of this repo's, in Talos's machine config. The policy:
  - leaves out health endpoints, events, and system components' reads and lease renewals;
  - logs Secrets, ConfigMaps and token reviews at `Metadata`, so their contents are never written;
  - logs RBAC changes at `RequestResponse`;
  - logs everything else at `Metadata`.
- **Alloy ships it to Loki,** from each control plane, as its own stream in the cluster's tenant.
  - A control plane's disk doesn't survive a rebuild, so what Alloy hasn't sent is lost with it.
- **The audit stream has its own retention** ([§10](#10-retention)).

## 10. Retention

How long telemetry is kept is a fact of the project, per tenant and per signal: `observability.retention` in `autark8s.yaml` for the clusters and for the hosts, `telemetry.retention` in a topology file for one cluster ([settings](../../docs/project/settings.md#observabilityretention)). Each store's compactor enforces it. What a project does not state is the platform's:

|               | Metrics | Logs    | Traces  | Audit stream |
| ------------- | ------- | ------- | ------- | ------------ |
| Every cluster | 30 days | 30 days | 14 days | 1 year       |
| `hosts`       | 1 year  | 1 year  | none    | 1 year       |

- **Audit is a signal of its own.** It is for investigations after the fact, so the period for logs never applies to it.
- **Choice: the platform names no cluster.** A CI cluster's shorter periods are in its topology file like any other's.
- **Choice: a period does not depend on what the cluster sends.** One that stops sending would otherwise fall to the default, and lose what it stored. Sync and `autark8s check` say so at most.
- **Rule: a period is a Prometheus duration of `24h` or more,** which `autark8s check` and every command that derives files hold. Loki does not start with a shorter rule for the audit stream. None means forever: zero does in Mimir and Loki, but in Tempo it deletes every finished block.
- **Choice: a period that becomes shorter gets a line, not a refusal.** The command names the tenant, the signal and both periods, and says that older data goes for good once the change reaches the cluster. To cut data is a valid thing to want, and a refusal would stop every script that syncs. Loki, too, applies a shorter period to what it already has.

### Stated by command

`autark8s observability retention set|unset <scope>` changes the setting, as [a command that declares](../cluster-plans.md#a-command-that-declares), and `list` shows each tenant's periods and who states them.

- **Choice: one command with a scope, not a second one under `cluster`.** `clusters` and `hosts` are `observability.retention` in `autark8s.yaml`, and any other scope is a cluster's own `telemetry.retention`. Both words are [reserved names](../the-project-model.md#names-of-clusters-hosts-and-vswitches), so no cluster has one.
- **It names one sync,** that of the ingest's cluster, or else of a cluster that runs LGTM. Any cluster's sync writes the periods of every LGTM, and names each that becomes shorter before it asks.
- **What a sync would refuse beside a person's patch is refused before the setting is written.** The project would otherwise hold a period that stops every later sync.
- **Choice: a cluster's period equal to the one it has anyway is still written.** It holds when the project's changes.
- **Where no cluster runs LGTM** the command says that the periods have no effect yet, and names no sync.
- **`unset` leaves no empty section behind.** A signal that states no period, or the one given already, is named and left.
- **`list` shows what the project states.** It looks at neither a person's own patch, which wins, nor the derived folders, which `autark8s check` compares. Its row `clusters` is every tenant without a period of its own, such as a writer from another project.

### From the project to the stores

```mermaid
flowchart LR
  stated["autark8s.yaml and<br>the topology files"] -- sync --> patch["generated/<br>retention-patch.yaml"]
  patch --> input["the platform's input,<br>with every default"]
  input --> set["ResourceSet"]
  set --> maps["a ConfigMap<br>for each store"]
  maps -- valuesFrom --> release["the store's HelmRelease,<br>whose own values win"]
```

- **Sync writes data only:** the periods the project states, as a patch of one input the platform ships, `kubernetes/apps/lgtm/retention/`. It does so for every cluster of the project that runs LGTM, whatever the ingest is, since an LGTM that was the ingest once still holds data.
- **Choice: the platform's input holds every default,** the hosts' year among them. A stack that sync has written nothing for keeps the same periods. Were a default in the CLI alone, a stack whose derived folder is behind would delete the hosts' data after 30 days.
- **A ResourceSet renders a values ConfigMap for each store,** so the platform owns the shape of the values, not a file in the project.
  - **Not taken: derived patches of the three HelmReleases.** The CLI would hold each store's shape, and they would compete with a person's own patch.
- **A HelmRelease waits for its ConfigMap.** The reference is not optional: a chart's own periods are a day for Tempo and forever for the others.
- **The ConfigMaps carry Flux's watch label,** so a store is upgraded as soon as a period changes, not at the HelmRelease's next interval.
- **A person's own patch of a HelmRelease wins,** since Flux lays a release's own values over those it reads from a ConfigMap. The platform keeps the maps of limits and overrides there, so that a JSON patch that adds to one still has its path. Each holds one entry, itself an empty map, because the API server stores `null` for a map that an update empties, and that `null` wipes the periods below it until Flux applies the release again. An empty map overrides no value from a ConfigMap. A patch that sets `valuesFrom` replaces the list, and would leave the store the chart's own period, so sync and the update refuse one without the platform's entry.

### What the template has to know of each store

- **Loki:** a tenant with a stream rule of its own does not read the default ones. So a tenant gets an audit rule only when its period differs from the clusters'. Sync stops when that would switch off a person's own default rules for a tenant, and names their patch.
- **Tempo:** a tenant's override replaces every default for it, Tempo's own included: with a period alone, its ingestion rate is 0 and Tempo refuses all its traces. So the template repeats the limits and the processors that make metrics from traces. The numbers are those of the pinned version, and the `full` stage compares them with what Tempo reports. Tempo reads its tenant `*` only for a tenant without an override too. So a person's own patch of the defaults or of `*` does not reach a cluster that states `traces`, and sync says so.
- **Tempo reads its default as a Go duration,** which has no days, and a tenant's as a Prometheus one. Sync writes the clusters' period for traces in hours when it has to. Every other period stays as it was written.
- **What restarts:** a changed default restarts that store's pods, and so does any tenant's period in Tempo. A tenant's period in Mimir or Loki restarts nothing. Another spelling of the same default is another text, and restarts them too.

## 11. What a lost host costs

The example runs the stack on one host, with nothing kept twice locally.

- **A dead drive takes the host down.** It loses what the ingesters hadn't uploaded: up to about two hours of logs and metrics and about a minute of traces, plus Grafana's saved queries and Alertmanager's silences. Everything else is in the buckets.
- **Ingest stops until the host is rebuilt.** Writers buffer for part of that time: metrics for hours, logs and traces for minutes. What they can't hold is a gap in the data.
- **Whether that is acceptable is the operator's call.** It suits monitoring whose loss for a few hours is an inconvenience. Where it doesn't, the options, cheapest first:
  - **Mirror the host's drives,** and use the mirrored storage class for the stores' volumes ([storage classes](../storage/storage-classes.md#2-a-class-per-type)). A dead drive then loses nothing; a dead host still does.
  - **Run the stores on several hosts, with their own replication.** Mimir, Loki and Tempo can each keep what they haven't uploaded on several ingesters, placed on different hosts. A lost host then loses nothing and ingest goes on. This is the stores doing it themselves, which is our advice for any data store ([why](../storage/ceph.md#1-when-a-cluster-needs-it)).
    - Loki and Tempo run as one process each here, so replicating them means another deployment mode, not one setting. Their own documentation says how: [Loki](https://grafana.com/docs/loki/latest/get-started/deployment-modes/), [Tempo](https://grafana.com/docs/tempo/latest/set-up-for-tracing/setup-tempo/plan/).
  - **Replicated volumes beneath them** ([ceph.md](../storage/ceph.md)), which costs the most and helps least here, since the stores already hold their lasting data in object storage.
