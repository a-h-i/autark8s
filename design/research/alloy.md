# Grafana Alloy

Vendor facts about Grafana Alloy v1.21.3 and its Helm chart 1.15.0: pipelines, buffering, the chart as a DaemonSet, validation, scraping, rule sync and host install. Gathered on 2026-11-10.

**V** = read in the cited source; **V (code)** = the source is code; **V: observed on** = seen on a host or cluster; **L** = tried on a workstation; **I** = inference.

Code links point at the `v1.21.3` tag, and at the OpenTelemetry Collector `v0.162.0` that it builds with. V (code): https://github.com/grafana/alloy/blob/v1.21.3/go.mod

## Release and chart

- **Current stable:** v1.21.3, marked "Latest" on GitHub, published 2026-10-28. v1.22.0-rc.0 (2026-11-05) is a pre-release. V: https://github.com/grafana/alloy/releases/tag/v1.21.3
- **Helm chart:** `alloy`, version `1.15.0` (published 2026-10-29), appVersion `v1.21.3`.
  - Helm repo: `https://grafana.github.io/helm-charts`.
  - V: https://github.com/grafana/helm-charts/releases/tag/alloy-1.15.0 and V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/Chart.yaml
- **Alloy v1.22.0** has breaking changes in `loki.enrich`, `prometheus.enrich` and `otelcol.connector`. V: https://github.com/grafana/alloy/releases/tag/v1.22.0
  - Its RPM is at `https://rpm.grafana.com/Packages/alloy-1.22.0-1.amd64.rpm` (HTTP 200 on 2026-11-15).
  - Chart `1.16.0` has appVersion `v1.22.0`. With one set of values, `helm template` of chart 1.15.0 and 1.16.0 differed only in the Alloy image. Rendered, 2026-11-15.
- **Stability levels:** an experimental feature needs `--stability.level=experimental`; a public preview one needs `public-preview` or below. V: https://grafana.com/docs/alloy/v1.21/reference/cli/run/
  - `loki.write`'s `wal` and `queue_config` blocks are experimental. Alloy refuses either without the flag. V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/component/loki/write/write.go#L260-L271

## Queues, retries and WALs

### `loki.write`

- **Each `endpoint` has its own in-memory queue,** split into shards (`min_shards`, default 1). V: https://grafana.com/docs/alloy/v1.21/reference/components/loki/loki.write/#queue_config
  - `capacity`, default `10MiB` per shard, so 10 batches of the default `batch_size` (`1MiB`).
  - `block_on_overflow`, default `true`: a full queue waits for room. `false` drops entries.
  - Changing either needs the experimental flag (see above).
- **Retries:** on 429, 5xx and connection errors. `min_backoff_period` `500ms`, `max_backoff_period` `5m`, `max_backoff_retries` `10`; `0` retries for ever. Other 4xx aren't retried. V: https://grafana.com/docs/alloy/v1.21/reference/components/loki/loki.write/#endpoint
- **After the last retry the batch is dropped** and counted in `loki_write_dropped_entries_total`. V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/component/common/loki/client/shards.go#L447-L497
- **With the defaults, a batch is dropped after about 4 to 9 minutes of retries,** plus up to 10 × `remote_timeout` (`10s`). I: from dskit's jittered doubling, from 0.5–1 s up to 128–256 s over 9 waits. V (code): https://github.com/grafana/dskit/blob/8b24b9af5808/backoff/backoff.go
- **The WAL** (`wal { enabled = true }`, experimental): entries are written to disk first, then read into each endpoint's queue. V: https://grafana.com/docs/alloy/v1.21/reference/components/loki/loki.write/#wal
  - Writing to it doesn't wait for the endpoints. V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/component/common/loki/client/consumer_wal.go#L165-L170
  - Each endpoint has its own WAL reader. V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/component/common/loki/client/consumer_wal.go#L41-L66
  - `max_segment_age`, default `1h`. A segment older than that is deleted whether or not it was sent; the newest segment is always kept. V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/component/common/loki/wal/writer.go#L134-L170
  - It doesn't stop the retry limit: a batch read from the WAL is still dropped after `max_backoff_retries`. I: the WAL feeds the same endpoint queue, V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/component/common/loki/client/consumer_wal.go#L252-L290

### `prometheus.remote_write`

- **Every sample goes to a WAL on disk first.** Each `endpoint` has its own queue that reads from it. V: https://grafana.com/docs/alloy/v1.21/reference/components/prometheus/prometheus.remote_write/#endpoint
- **Retries:** on 5xx, and on 429 by default (`Retry-After` honoured). `min_backoff` `30ms`, `max_backoff` `5s`. Other 4xx aren't retried. V: https://grafana.com/docs/alloy/v1.21/reference/components/prometheus/prometheus.remote_write/#queue_config
- **A recoverable error is retried with no limit.** V (code): https://github.com/grafana/prometheus/blob/6ac45be9754c/storage/remote/queue_manager.go#L2030-L2093
- **`sample_age_limit`,** default `0s` (off), drops samples older than the limit. V: https://grafana.com/docs/alloy/v1.21/reference/components/prometheus/prometheus.remote_write/#queue_config
- **WAL defaults:** `truncate_frequency` `2h`, `min_keepalive_time` `5m`, `max_keepalive_time` `8h`. V: https://grafana.com/docs/alloy/v1.21/reference/components/prometheus/prometheus.remote_write/#wal
- **Truncation** keeps data newer than the lowest successfully sent timestamp, less `min_keepalive_time`. Data older than `max_keepalive_time` is removed anyway. V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/component/prometheus/remotewrite/remote_write.go#L146-L188
- **An outage longer than `max_keepalive_time` loses the oldest data.** It works on 128 MB segments, so retention doesn't map exactly to sample age. V: https://grafana.com/docs/alloy/v1.21/reference/components/prometheus/prometheus.remote_write/#extended-remote_write-outages

### OTLP exporters

- **`sending_queue`,** on by default. V: https://grafana.com/docs/alloy/v1.21/reference/components/otelcol/otelcol.exporter.otlp/#sending_queue
  - `queue_size` `1000`, counted in requests by default; "about 10 seconds of outage tolerance" at 100 requests a second.
  - `block_on_overflow` `false`: a full queue returns a retryable error at once.
  - `num_consumers` `10`. `wait_for_result` `false`.
  - In memory, unless `storage` names an `otelcol.storage.*` component. Persisted data is sent after a restart.
- **`retry_on_failure`,** on by default: `initial_interval` `5s`, `max_interval` `30s`, `max_elapsed_time` `5m`, after which the batch is dropped; `0s` retries for ever. V: https://github.com/grafana/alloy/blob/v1.23.0/docs/sources/shared/reference/components/otelcol-retry-block.md
- **`otlphttp` retries 429, 502, 503 and 504** and connection errors. Any other status, a 500 among them, drops the batch at once. V (code): https://github.com/open-telemetry/opentelemetry-collector/blob/v0.166.0/exporter/otlphttpexporter/otlp.go#L302-L315

## Buffering on a writer

- **Metrics:** `prometheus.remote_write` buffers in its WAL and retries with no limit. An outage up to `max_keepalive_time` (default `8h`) loses nothing. Longer ones lose the oldest data. V: https://grafana.com/docs/alloy/v1.21/reference/components/prometheus/prometheus.remote_write/#data-retention
- **Logs without the WAL:**
  - A batch is dropped after `max_backoff_retries`, about 4 to 9 minutes with the defaults. I: see `loki.write` above.
  - `max_backoff_retries = 0` retries for ever. V: https://grafana.com/docs/alloy/v1.21/reference/components/loki/loki.write/#endpoint
  - The queue is in memory, so a restart loses it. I: the WAL is what gives durability, V: https://grafana.com/docs/alloy/v1.21/reference/components/loki/loki.write/#wal
  - A full queue blocks the sources. Sources that tail files then stop reading, and resume from their saved position. Logs rotated away meanwhile are lost. I.
- **Logs with the WAL** (experimental): buffered on disk up to `max_segment_age` (default `1h`), then deleted unsent. V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/component/common/loki/wal/writer.go#L134-L170
- **Traces:** the in-memory `sending_queue` (1000 requests by default) and `retry_on_failure` (`5m`). A persistent queue needs `otelcol.storage.file`. V: https://grafana.com/docs/alloy/v1.21/reference/components/otelcol/otelcol.exporter.otlp/

## The chart as a DaemonSet (checked 2026-11-13)

Chart links point at `helm-chart/1.15.0`: https://github.com/grafana/alloy/tree/helm-chart/1.15.0/operations/helm/charts/alloy

- **`controller.type`** is `daemonset` by default; the other values are `deployment` and `statefulset`. `replicas` is ignored for a DaemonSet. V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/values.yaml#L297
- **`controller.hostNetwork`** defaults to `false`. When `true`, the chart sets `hostNetwork` on the pod. "The ports that will be used must be specified." V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/values.yaml#L316 and https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/controllers/_pod.yaml#L46-L48
- **`controller.dnsPolicy`** defaults to `ClusterFirst`, and the chart always renders it. V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/controllers/_pod.yaml#L52
  - With `hostNetwork`, set `ClusterFirstWithHostNet`. A pod in the node's network namespace with `ClusterFirst` falls back to the node's DNS and can't resolve cluster names. V: https://kubernetes.io/docs/concepts/services-networking/dns-pod-service/#pod-s-dns-policy
  - Also `controller.hostPID` (default `false`).
- **`controller.tolerations`** and `controller.nodeSelector` default to empty. V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/values.yaml#L338-L341
- **Node paths:**
  - `alloy.mounts.varlog: true` mounts the node's `/var/log` at `/var/log`, read-only. `alloy.mounts.dockercontainers` does the same for `/var/lib/docker/containers`.
  - `alloy.mounts.extra` is a list of `volumeMounts` for the Alloy container only. `controller.volumes.extra` is a list of pod `volumes`, so a custom mount needs both.
  - V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/containers/_agent.yaml#L107-L126 and https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/controllers/_pod.yaml#L87-L103
- **Alloy runs as root by default.**
  - `alloy.securityContext` defaults to `{}`, and the chart sets no `runAsUser`. V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/values.yaml#L134
  - The image has an `alloy` user (uid 473 by default) but "do not set it as default". The `ENTRYPOINT` runs as the image's default user, root. V (code): https://github.com/grafana/alloy/blob/v1.21.3/Dockerfile#L72-L84
  - The pod's `securityContext` comes from `global.podSecurityContext`, default `{}`. There is no `controller.podSecurityContext`. V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/values.yaml#L25 and https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/controllers/_pod.yaml#L17-L21
  - Only the `config-reloader` sidecar has a non-root default (`runAsUser: 65534`, read-only root filesystem). V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/values.yaml#L282-L293
  - I: a root container with the runtime's default capabilities can read a `0600` file owned by uid 65534, because `CAP_DAC_OVERRIDE` is in the default set. Not tested here.
- **`alloy.stabilityLevel`** defaults to `generally-available` and renders `--stability.level=...`. So `loki.write`'s `wal` and `queue_config` need `experimental`. V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/containers/_agent.yaml#L26-L28
- **`alloy.extraArgs`** is a list of strings appended to `alloy run`. V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/containers/_agent.yaml#L29-L31
- **`alloy.extraEnv`** is a list of env entries; `alloy.envFrom` is a list of `envFrom` sources (a ConfigMap or Secret). V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/containers/_agent.yaml#L33-L47
- **Env the chart always sets:** `HOSTNAME` and `K8S_NODE_NAME`, both from `spec.nodeName`, and `ALLOY_DEPLOY_MODE=helm`. So `sys.env("HOSTNAME")` is the node name, also with `hostNetwork`. V (code): same file
- **`alloy.clustering.enabled`** defaults to `false`. When `true`, the chart adds `--cluster.enabled=true` and `--cluster.join-addresses=<fullname>-cluster`, and renders a headless cluster Service. `clustering.name` adds `--cluster.name`. V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/containers/_agent.yaml#L18-L25
- **Config ConfigMap:**
  - `alloy.configMap.create` (default `true`) makes a ConfigMap named `<fullname>` with one key, `config.alloy`, holding `alloy.configMap.content`. `content` goes through `tpl`.
  - `name` and `key` pick an existing ConfigMap and key when `create` is `false`. The key defaults to `config.alloy`.
  - V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/configmap.yaml and https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/_helpers.tpl
- **The container always runs `alloy run /etc/alloy/<key>`.** The whole ConfigMap is mounted at `/etc/alloy`, and the `config-reloader` sidecar watches that directory and calls `/-/reload`. V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/containers/_agent.yaml#L9-L10 and https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/templates/containers/_watch.yaml#L7-L10
- **`alloy run` takes a directory.** "If path is a directory, all `*.alloy` files in that directory will be combined into a single unit. Subdirectories are not recursively searched." V: https://grafana.com/docs/alloy/v1.21/reference/cli/run/ and V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/alloycli/cmd_run.go#L673-L700
  - The walk skips directories and reads each top-level entry ending in `.alloy`. A symlink to a file is read through. V (code): same lines
- **Several keys in one ConfigMap:** the chart only ever writes one key, so:
  - Set `alloy.configMap.create: false`, `alloy.configMap.name: <name>` and `alloy.configMap.key: "."`, so the argument becomes `/etc/alloy/.`, the mounted directory. I: from the template and the code above.
  - Create the ConfigMap with one key per `*.alloy` file outside the chart, or through `extraObjects`. A key `.` can't be in a ConfigMap, so `create: true` can't be used. I.
  - Keys in a ConfigMap volume are symlinks into `..data`, which the walk doesn't descend into. I: from the code above and how Kubernetes projects ConfigMaps. Not run here.
- **RBAC the chart grants** (ClusterRole by default):
  - `endpoints`, `endpointslices`, `ingresses`, `pods`, `services`, `pods/log`, `namespaces`, `events`, `configmaps`, `secrets`: get, list, watch.
  - `monitoring.coreos.com` `prometheusrules`, `alertmanagerconfigs`, `podmonitors`, `servicemonitors`, `probes`, `scrapeconfigs`: get, list, watch.
  - Cluster rules: `nodes`, `nodes/pods`, `nodes/metrics`: get, list, watch; non-resource URL `/metrics`: get.
  - V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/values.yaml#L170-L243
  - It sets `rbac.namespaces` to turn these into Roles; then Alloy can't see Nodes. V (code): same file
- **`crds.create`** defaults to `true`: the chart installs its CRDs for monitoring (the values comment says only that). V (code): https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/values.yaml#L28-L30

## Alloy's CLI and validation (checked 2026-11-13)

- **Subcommands in v1.21.3:** `convert`, `fmt`, `gql`, `run`, `tools`, `validate`. V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/alloycli/alloycli.go#L26-L33
- **`alloy fmt <file>` checks syntax.**
  - "The command fails if the file being formatted has syntactically incorrect Alloy configuration." It doesn't check that components are configured correctly. V: https://grafana.com/docs/alloy/v1.21/reference/cli/fmt/
  - A parse error prints each diagnostic to stderr, then returns "encountered errors during formatting", which is a non-zero exit. V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/alloycli/cmd_fmt.go#L47-L53
  - `-t`/`--test` also exits non-zero when the file isn't formatted. `-w` writes back. They can't be used together. V: same page
  - It takes one file or stdin (`-`), not a directory: "cannot format a directory". V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/alloycli/cmd_fmt.go#L86-L90
- **`alloy validate <path>` exists in v1.21.** It checks "syntax errors, missing components, component name conflicts, required and unknown properties, and problems in `foreach` and `declare` blocks". Exit 0 when valid; otherwise non-zero, with diagnostics on stderr. V: https://grafana.com/docs/alloy/v1.21/reference/cli/validate/
  - It takes a file or a directory, with the same rule as `run`: the top-level `*.alloy` files, combined. V: same page
  - `--stability.level` defaults to `generally-available`. A config with an experimental feature fails unless validate gets the same level as `run`. V: same page
- **It needs neither env vars nor network.** The command loads the files and checks them against the component registry. It evaluates no expressions and starts no components. I: from the code, V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/alloycli/cmd_validate.go#L61-L88 and https://github.com/grafana/alloy/blob/v1.21.3/internal/validator/validate.go. The docs don't say.
- **Release assets** for v1.21.3: `alloy-linux-amd64.zip`, `alloy-linux-arm64.zip`, `alloy-darwin-arm64.zip` and others, plus `SHA256SUMS`. Each zip holds one binary named like the zip without `.zip`. V: https://github.com/grafana/alloy/releases/tag/v1.21.3
- **Install with mise:**
  - The aqua registry has `grafana/alloy`: a GitHub release, asset `alloy-{{.OS}}-{{.Arch}}.zip`, checksums from `SHA256SUMS`. V (code): https://github.com/aquaproj/aqua-registry/blob/main/pkgs/grafana/alloy/registry.yaml
  - I: mise's aqua backend reads that registry, so `"aqua:grafana/alloy" = "1.21.3"` in `mise.toml`. Not run here.

## Scraping the kubelet from a DaemonSet (checked 2026-11-13)

- **`discovery.kubernetes` with `role = "node"`** gives one target per node. The address is the node's first InternalIP (then InternalDNS, ExternalIP, and so on) plus the kubelet port from the Node's status, 10250 normally. V (code): https://github.com/grafana/prometheus/blob/6ac45be9754c/discovery/kubernetes/node.go#L192-L246
  - Labels include `__meta_kubernetes_node_name`, `__meta_kubernetes_node_label_<name>` and `__meta_kubernetes_node_address_<type>`. V: https://grafana.com/docs/alloy/v1.21/reference/components/discovery/discovery.kubernetes/
- **Local node only, two ways:**
  - A `selectors { role = "node" field = "metadata.name=" + sys.env("HOSTNAME") }` block, so the watch holds one Node. I: the docs say a role takes selectors of its own role; `metadata.name` is a Kubernetes field selector common to all resources.
  - Or `discovery.relabel` with `keep` on `__meta_kubernetes_node_name` matching `sys.env("HOSTNAME")`. Every pod still watches every Node. I
  - `HOSTNAME` is the node name only because the chart sets it from `spec.nodeName`. The docs' pod example: `field = "spec.nodeName=" + coalesce(sys.env("HOSTNAME"), constants.hostname)`. V: https://grafana.com/docs/alloy/v1.21/reference/components/discovery/discovery.kubernetes/
- **Why not default discovery on a DaemonSet:** "By default, each Alloy Pod in a DaemonSet discovers and watches resources across the whole cluster", which can raise API server load and memory. V: same page
- **`discovery.kubelet`** is the docs' other option for node-local pods. V: same page
- **`prometheus.scrape`:** `scheme = "https"`, `bearer_token_file = "/var/run/secrets/kubernetes.io/serviceaccount/token"`, and `tls_config { ca_file = "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt" }`. `metrics_path` defaults to `/metrics`. V: https://grafana.com/docs/alloy/v1.21/reference/components/prometheus/prometheus.scrape/
  - The docs' kubelet example uses `server_name = "kubernetes"`, the service account CA and `insecure_skip_verify = false`. V: same page
  - `bearer_token` and `bearer_token_file` can't both be set. V: same page
  - I: the kubelet's serving certificate must be signed by that CA and name the address, or `server_name` or `insecure_skip_verify` is needed. Talos' setup isn't checked here.
- **cAdvisor** is at `/metrics/cadvisor` on the same port, with `/metrics/resource` and `/metrics/probes`. Set `metrics_path` per scrape, so it's a second `prometheus.scrape`. V: https://kubernetes.io/docs/concepts/cluster-administration/system-metrics/
- **Kubelet authorization:** the kubelet maps `/metrics/*` to resource `nodes`, subresource `metrics`. V: https://kubernetes.io/docs/reference/access-authn-authz/kubelet-authn-authz/
  - The chart's ClusterRole already has `nodes/metrics`, so the token works. V (code): see the RBAC bullet above
- **A scrape sets no node label.** I: add `node` from `__meta_kubernetes_node_name` in `discovery.relabel`.

## Operator monitors and pod discovery on one node (checked 2026-11-13)

- **`prometheus.operator.servicemonitors` and `podmonitors`** take `namespaces` and a `selector` (`match_labels`, `match_expression`) on the monitor objects. They have no field selector and no node argument. V: https://grafana.com/docs/alloy/v1.21/reference/components/prometheus/prometheus.operator.servicemonitors/ and https://grafana.com/docs/alloy/v1.21/reference/components/prometheus/prometheus.operator.podmonitors/
- **Node-local through `rule` blocks.** A `rule` with `action = "keep"`, `source_labels = ["__meta_kubernetes_pod_node_name"]` and `regex = sys.env("HOSTNAME")` keeps targets on this node. The docs say this "may be useful if running Alloy as a DaemonSet". V: same pages
  - `keep` and `drop` there filter targets, not series. V: https://grafana.com/docs/alloy/v1.21/reference/components/prometheus/prometheus.operator.podmonitors/
  - I: each pod still watches every PodMonitor, ServiceMonitor and the endpoints behind them, then drops the targets of other nodes.
- **`clustering { enabled = true }`** is the other way to split the load: "Each peer only scrapes the subset of targets that it's responsible for", by consistent hashing. Ownership is "eventually consistent". Without clustered Alloy, the block does nothing. V: same pages
  - It splits by hash, not by node, so a target can land on a pod on another node. I
  - It needs the chart's `alloy.clustering.enabled`. V (code): see the chart section
- **`__meta_kubernetes_pod_node_name`** is set for the targets of the pod role. Whether the ServiceMonitor targets (endpoints) carry it isn't in the Alloy docs, though the docs' ServiceMonitor example keeps on it. Not tested here. I
- **`discovery.kubernetes` `role = "pod"`** with `selectors { role = "pod" field = "spec.nodeName=" + sys.env("HOSTNAME") }` limits the watch to the node's pods. V: https://grafana.com/docs/alloy/v1.21/reference/components/discovery/discovery.kubernetes/
  - `__meta_kubernetes_pod_node_name` is set by the pod role. V: same page

## `mimir.rules.kubernetes` (checked 2026-11-13)

- **Arguments:** `address` (required, the ruler URL); `tenant_id`; `sync_interval` (`5m`); `mimir_namespace_prefix` (`alloy`); `external_labels` (`{}`); blocks `basic_auth` (`username`, `password` or `password_file`), `rule_selector` and `rule_namespace_selector` (each `match_labels`, empty matches all, plus `match_expression`). V: https://grafana.com/docs/alloy/v1.21/reference/components/mimir/mimir.rules.kubernetes/
  - It reads `PrometheusRule` objects. The chart's RBAC covers `prometheusrules`. V (code): see the chart section
- **It only touches namespaces it made.** A Mimir rule namespace is `<prefix><sep><k8s namespace><sep><rule name><sep><UID>`. A namespace is "managed" if it starts with the prefix and ends in a UUID. The sync drops every other namespace from its view, "left as is". V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/component/mimir/rules/kubernetes/events.go#L130-L145 and https://github.com/grafana/alloy/blob/v1.21.3/internal/component/mimir/rules/kubernetes/events.go#L385-L405
  - Rule groups it manages that have no matching CRD are deleted. V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/component/mimir/rules/kubernetes/events.go#L320-L336
  - The docs don't say this; they say only to set the prefix "to a unique value for each deployment". V: same page
  - I: two deployments with the same prefix and tenant would delete each other's rules.
- **Clustering:** "Alloy version 1.1 and higher supports clustered mode in this component." "Only a single instance from the cluster updates rules using the Mimir API." V: same page
  - The component hashes its own ID in the cluster and the owner is the leader. A non-leader skips the sync. V (code): https://github.com/grafana/alloy/blob/v1.21.3/internal/component/mimir/rules/kubernetes/rules.go#L309 and https://github.com/grafana/alloy/blob/v1.21.3/internal/component/mimir/rules/kubernetes/rules.go#L529-L543
  - So several replicas are fine if they form a cluster (`alloy.clustering.enabled`). Without clustering, every instance syncs. I: the leadership check is a lookup in the cluster service, which with clustering off has only this instance.
  - It has no `clustering` block: a clustered Alloy takes part automatically. V: same page
  - Several `mimir.rules.kubernetes` components with different labels are allowed. V: same page

## Logs from files and from pods (checked 2026-11-13)

- **A single file:** `loki.source.file` takes `targets`, each map holding `__path__`, an absolute path. "The special label `__path__` must always be present." A single file is a one-item list. It starts a reader per target. V: https://grafana.com/docs/alloy/v1.21/reference/components/loki/loki.source.file/
  - Extra target labels become log labels. V: same page
  - `tail_from_end` defaults to `false`. V: same page
  - Positions are saved under `--storage.path`, so on Kubernetes that path needs a volume to survive a restart. The chart's default is `/tmp/alloy`. V: same page and https://github.com/grafana/alloy/blob/helm-chart/1.15.0/operations/helm/charts/alloy/values.yaml#L53-L56
  - `loki.source.file` has a `file_match` block (off by default) for globs, which the docs prefer to `local.file_match`. V: same page
- **`local.file_match`:** `path_targets` with `__path__` (doublestar globs, `__path_exclude__`), `sync_period` (`10s`), `ignore_older_than` (`0s`). It exports `targets`. V: https://grafana.com/docs/alloy/v1.21/reference/components/local/local.file_match/
  - The docs don't say how a path with no wildcard behaves. I: it matches that file.
- **`loki.source.kubernetes`** tails through the Kubernetes API. It "works without a privileged container or a root user", needs no node filesystem, and doesn't need a DaemonSet. The cost: "more network traffic and CPU consumption of Kubelets than `loki.source.file`". V: https://grafana.com/docs/alloy/v1.21/reference/components/loki/loki.source.kubernetes/
  - It has a `clustering` block to spread targets. V: same page
  - The Alloy docs recommend it for pod logs. A DaemonSet that uses it should still filter discovery to its node. V: https://grafana.com/docs/alloy/v1.21/collect/logs-in-kubernetes/
- **Pod log files from a DaemonSet:** node files "require system privileges". The docs' recipe: `discovery.kubernetes` role `pod`, node-local, then `discovery.relabel` to build `__path__ = /var/log/pods/*<pod uid>/<container>/*.log`, then `local.file_match` and `loki.source.file`. It needs `/var/log/pods` mounted, for example `alloy.mounts.varlog`. V: https://grafana.com/docs/alloy/v1.21/collect/logs-in-kubernetes/ and https://grafana.com/docs/alloy/v1.21/reference/components/loki/loki.source.file/
  - I: `/var/log/pods` entries are symlinks into the container runtime's directory on some nodes; check the mount covers the targets.

## `prometheus.exporter.unix` (checked 2026-11-13)

- **Path arguments:** `rootfs_path` (`/`), `procfs_path` (`/proc`), `sysfs_path` (`/sys`), `udev_data_path` (`/run/udev/data`). V: https://grafana.com/docs/alloy/v1.21/reference/components/prometheus/prometheus.exporter.unix/
- **The job label:** the exporter's targets carry `job="integrations/unix"`, and a `prometheus.scrape`'s `job_name` doesn't replace a target's own job: both hosts and cluster nodes arrived with it. A `prometheus.relabel` rule sets the job you want. V: observed on a cluster and its hosts, Alloy 1.22.0, 2026-11-21
- **On a host,** the defaults are right and Alloy needs no mounts. I: the defaults are the host's own paths.
- **In a container:** "you need to bind mount the filesystem, procfs, and sysfs from the host machine, as well as set the corresponding arguments." Some collectors need elevated privileges, and `SYS_TIME` for the time ones. V: same page
  - I: so on Kubernetes, hostPath mounts of `/`, `/proc` and `/sys` (for example under `/host/root`, `/host/proc`, `/host/sys`) with `rootfs_path`, `procfs_path` and `sysfs_path` set to match. Add `hostPID` for the process list of the host. The docs don't give a Kubernetes example, and don't mention `hostPID`, `hostNetwork` or mount propagation.
  - `mount_points_exclude` default: `^/(dev|proc|run/credentials/.+|sys|var/lib/docker/.+)($|/)`. V: same page
  - Off by default: `systemd`, `processes`, `interrupts`, `tcpstat`, `meminfo_numa` and others. V: same page

## Host install on EL (checked 2026-11-13)

- **Repo:** `rpm.grafana.com`. The docs' steps:
  - `wget -q -O gpg.key https://rpm.grafana.com/gpg.key` and `sudo rpm --import gpg.key`.
  - `/etc/yum.repos.d/grafana.repo` with a `[grafana]` section: `baseurl=https://rpm.grafana.com`, `gpgcheck=1`, `repo_gpgcheck=1`, `gpgkey=https://rpm.grafana.com/gpg.key`.
  - `sudo dnf install alloy`.
  - V: https://grafana.com/docs/alloy/v1.21/set-up/install/linux/
- **Package:** `alloy`. The repo's index lists `alloy-1.21.3-1` for amd64, arm64, ppc64le and s390x, at `Packages/alloy-1.21.3-1.amd64.rpm`. V: https://rpm.grafana.com/repodata/repomd.xml (primary index, read 2026-11-13). The same files are release assets. V: https://github.com/grafana/alloy/releases/tag/v1.21.3
- **Pinning:** the docs don't say. I: `dnf install alloy-1.21.3` and `dnf versionlock`, or the release RPM by URL; plain dnf behaviour, not run here.
- **Unit:** runs as `User=alloy`, `Restart=always`, `EnvironmentFile=/etc/sysconfig/alloy`, `WorkingDirectory=/var/lib/alloy`, `ExecStart=/usr/lib/alloy/alloy-wrapper`, with `HOSTNAME=%H`. V (code): https://github.com/grafana/alloy/blob/v1.21.3/packaging/rpm/alloy.service
- **Wrapper:** runs `alloy run $CUSTOM_ARGS --storage.path=/var/lib/alloy/data "$CONFIG_FILE"`, with `CONFIG_FILE` from `/etc/sysconfig/alloy`, default `/etc/alloy/config.alloy`. A directory works there too. V (code): https://github.com/grafana/alloy/blob/v1.21.3/packaging/systemd/alloy-wrapper and https://github.com/grafana/alloy/blob/v1.21.3/packaging/environment-file
  - Reload with `sudo systemctl reload alloy`; restart after an env-file change. Start at boot: `sudo systemctl enable alloy.service`. V: https://grafana.com/docs/alloy/v1.21/configure/linux/ and https://grafana.com/docs/alloy/v1.21/set-up/run/linux/
- **User and groups:** on first install the package's `postinst` creates the system user and group `alloy` (home `/var/lib/alloy`, shell `/sbin/nologin`). It adds `alloy` to `adm` and `systemd-journal` if those groups exist. V (code): https://github.com/grafana/alloy/blob/v1.21.3/packaging/rpm/control/postinst
  - `/etc/alloy` becomes `root:alloy`, mode `770`. V (code): same file
  - I: `systemd-journal` gives the journal. `/var/log/audit/audit.log` is `root:root`, mode `0600` by default on EL, so neither group reads it. Grant it with a group set in `auditd.conf` (`log_group`) and a directory mode, or an ACL, or by running the unit as root. Not checked here, and the Alloy docs say nothing on it.

## A writer that is refused

Run on Alloy v1.23.0 in rootless podman on 2026-12-30, against a real Loki behind a proxy that refuses on demand, 500 lines a second, one run per case.

- **A 401 is never retried:** everything sent while it lasts is lost, with any retry setting.
- **A 503 is retried.** With the default limits `loki.write` drops a batch after 10 attempts, 340 to 424 seconds, and counts it in `loki_write_dropped_entries_total{reason="ingester_error"}`. The reader waits meanwhile.
- **With `max_backoff_retries = 0`** nothing was lost in 14 minutes of 503, memory rose by about 100 MB, and sending went on 24 to 170 seconds after the end.
- **Without a limit lines are still lost** when Alloy restarts during the refusal, and when the tailed file is rotated twice.
- **A 429 for too many streams is retried like a 503.** Run on 2026-12-31 with Loki 3.7.11, a tenant limited to 3 active streams and a writer with 6. With the default limits the refused batch was dropped after 10 tries (`reason="rate_limited"`) and the accepted streams went on, in bursts. With `max_backoff_retries = 0` the writer counted no line as sent in 13 minutes: everything waits behind the refused batch.
- **The write-ahead log (experimental) changed none of this** in the runs.
- **A refused TLS handshake is retried** like a connection error. Alloy does not start when a client certificate it names is missing or not readable.
- **Alloy reads a bearer token file and a renewed client certificate again with no restart;** the trace exporter needs `reload_interval` for a certificate.

## A second writer beside a refused one

Run on 2026-12-31 in rootless podman, with Alloy v1.23.0 and v1.22.1 and Loki 3.7.11. The tenant was limited to 3 active streams, and the audit log and two pods held them when three more pods began.

- **A second `loki.write` to the same endpoint and tenant goes on** while the first one's batch gets a 429: all 12,961 lines of the audit log arrived with no retry. Through one shared writer the audit log stopped with the pods'.
- **It costs about 3 MiB of memory:** 258 to 261 MiB resident with two writers, 255 to 257 MiB with one, three copies each.
- **A new stream is refused in either writer.** So is one that Loki let go of after `chunk_idle_period` (30 minutes by default) while others took its place. Both were sent in full once the limit was lifted.
- **Loki can answer 204 to the first batch over the limit and still discard its new streams,** in 6 of 15 runs, 94 to 116 lines per stream. It counts them in `loki_discarded_samples_total{reason="stream_limit"}`; Alloy counts them as sent. The next batch gets the 429.

## An ingest that is down, for metrics and traces

Run in rootless podman on 2026-12-31 with the platform's configs, against a real Mimir 3.2.7 and Tempo 3.1.2: 8 minutes of 503 for a cluster's remote writer (Alloy v1.23.0) and a host's (v1.22.1), and of refused connections for the ingest cluster's own writer (v1.23.0). One run, one trace a second.

- **Every writer went on with no restart:** the first metrics and traces were accepted 2 to 5 seconds after the end.
- **Metrics lost nothing:** the scrapes made during the outage arrived afterwards, with no gap.
- **Traces lost 10 of 480 per cluster:** the 10 batches in flight when it began (`num_consumers` `10`), dropped after 5 minutes. The rest waited in the queue. More traces a second, or a longer outage, fill its 1,000 batches, and new ones are then dropped; not run.
