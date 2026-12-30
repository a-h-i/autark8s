# Grafana Tempo

Vendor facts about Grafana Tempo 3.1.1 and its Helm charts, gathered on 2026-11-10.

## Release, modes and charts

- **Release:** v3.1.1, marked "Latest" on GitHub, published 2026-10-21. V: https://github.com/grafana/tempo/releases/tag/v3.1.1
- **Two deployment modes** from 3.0; the scalable single-binary mode was removed in 3.0. V: https://grafana.com/docs/tempo/v3.1.x/reference-tempo-architecture/deployment-modes/
- **Monolithic mode** (`-target=all`, the default):
  - Needs no Kafka. The distributor pushes in-process to the live-store and metrics-generator, and the live-store flushes blocks to the storage backend.
  - Meant for getting started, development, and volumes under 25–35 MB/s or 55k–80k spans/s.
  - Scales only vertically. More than one `-target=all` instance isn't supported, because the backend scheduler is a singleton.
  - "Object storage is recommended for production deployments."
  - V: https://grafana.com/docs/tempo/v3.1.x/set-up-for-tracing/setup-tempo/plan/deployment-modes/
- **Microservices mode** "is the recommended mode for production". It needs a Kafka-compatible system (Kafka, Redpanda, WarpStream) between the distributor and the block-builders, live-stores and metrics-generators. V: https://grafana.com/docs/tempo/v3.1.x/reference-tempo-architecture/deployment-modes/
- **The Helm charts moved** to `grafana-community/helm-charts`; the copies in `grafana/helm-charts` are deprecated after 2026-01-30 and stop at Tempo 2.9.0. V: https://github.com/grafana/helm-charts/blob/main/charts/tempo/README.md
- **Charts** in `https://grafana-community.github.io/helm-charts`:
  - `tempo` 3.2.1 (appVersion 3.1.1, published 2026-10-21): monolithic ("single binary") mode.
  - `tempo-distributed` 3.27.0 (appVersion 3.1.1, published 2026-11-06): microservices mode.
  - V: https://grafana-community.github.io/helm-charts/index.yaml and https://grafana.com/docs/tempo/v3.1.x/set-up-for-tracing/setup-tempo/deploy/kubernetes/helm-chart/
- **What `tempo` 3.2.1 renders:**
  - A StatefulSet with one replica.
  - Storage `backend: local` at `/var/tempo/traces`, WAL at `/var/tempo/wal`.
  - `persistence.enabled: false` by default; when on, a 10Gi `ReadWriteOnce` claim.
  - `tempo.retention: 24h`, written into `block_retention`. `multitenancyEnabled: false`.
  - No memcached.
  - V (code): https://github.com/grafana-community/helm-charts/releases/download/tempo-3.2.1/tempo-3.2.1.tgz (`values.yaml`)
- **`tempo-distributed` 3.27.0** needs an external Kafka: it fails to render without `ingest.kafka.address` while the block-builder or live-store is on. It bundles no Kafka. V (code): https://github.com/grafana-community/helm-charts/releases/download/tempo-distributed-3.27.0/tempo-distributed-3.27.0.tgz (`templates/validate.yaml`, `Chart.yaml`)

## Compaction and retention jobs

- **Compaction and retention** are jobs: the backend scheduler creates them, backend workers run them. Both run in-process in monolithic mode. V: https://grafana.com/docs/tempo/v3.1.x/reference-tempo-architecture/components/compaction/ and https://grafana.com/docs/tempo/v3.1.x/reference-tempo-architecture/deployment-modes/

## Per-tenant retention

- **Global:** `block_retention` in the compaction block, default `336h` (14 days). `compacted_block_retention` (default `1h`) keeps blocks already compacted elsewhere. V: https://grafana.com/docs/tempo/v3.1.x/configuration/
- **The retention job** runs every `backend_scheduler.provider.retention.interval`, default `1h`. V: same page
- **Per tenant:** `compaction.block_retention` under the tenant in the runtime overrides file (`overrides.per_tenant_override_config`), which Tempo reloads without a restart. `0` falls back to the global value. V: same page
- **No value keeps forever:** a tenant's `0` gives it the default, and a default of `0` marks every finished block for deletion. V (code): https://github.com/grafana/tempo/blob/v3.1.1/tempodb/retention.go (`retainTenant`)
- **The two periods are of different types:** a tenant's `block_retention` is a Prometheus duration, which takes `2d`; the default is a Go one, which has no `d`, `w` or `y`. V (code): https://github.com/grafana/tempo/blob/v3.1.1/modules/overrides/config.go#L202 and https://github.com/grafana/tempo/blob/v3.1.1/tempodb/config.go#L131
- **What is in force:** `GET /status/runtime_config` lists the tenants with an override as YAML, and `/status/config` has the default under `backend_worker.compaction`. `/status/overrides/<tenant>` shows one tenant as HTML. Ran with 3.1.2 on 2026-12-30.
- **`compaction.compaction_disabled`** turns compaction and retention off for one tenant. V: same page
- **A tenant's override block isn't merged with `defaults`** field by field: most fields must be set in full in the tenant's block. V: same page
  - **That includes the defaults built into Tempo.** A tenant whose block sets only `block_retention` has a `rate_limit_bytes` of 0, and every push is refused with `RATE_LIMITED ... (local: 0 bytes/s)`. Ran with 3.1.2 on 2026-12-30.
  - The others with a default that isn't 0 and no fallback are `burst_size_bytes`, `max_traces_per_user`, `max_bytes_per_trace`, `max_bytes_per_tag_values_query` and `generate_native_histograms`. V (code): https://github.com/grafana/tempo/blob/v3.1.2/modules/overrides/config.go#L389-L423 and the getters in https://github.com/grafana/tempo/blob/v3.1.2/modules/overrides/runtime_config_overrides.go

## Multi-tenancy

- **Off by default:** `multitenancy_enabled`, default `false`. V: https://grafana.com/docs/tempo/v3.1.x/configuration/
- **Tenant header:** `X-Scope-OrgID`, on writes (OTLP over gRPC and HTTP) and reads. V: https://grafana.com/docs/tempo/v3.1.x/operations/manage-advanced-systems/multitenancy/
- **Cross-tenant queries:**
  - Tenants are joined with `|` in `X-Scope-OrgID`, for example `foo|bar`.
  - They work for search, search tags, trace by ID, and TraceQL metrics.
  - `query_frontend.multi_tenant_queries_enabled` is on by default, and does nothing unless `multitenancy_enabled` is on.
  - A query comparing several spansets misses traces whose spans sit in different tenants.
  - The header must be set by a trusted reverse proxy.
  - V: https://grafana.com/docs/tempo/v3.1.x/operations/manage-advanced-systems/cross_tenant_query/
- **For Grafana,** a Tempo data source with `X-Scope-OrgID: a|b|c` as a custom header queries those tenants. V: same page ("Queries performed using the cross-tenant configured data source")
- **Isolation:** each tenant's blocks are under their own prefix; no block holds two tenants. V: https://grafana.com/docs/tempo/v3.1.x/reference-tempo-architecture/object-storage/

## Ingester durability

Tempo 3 has no ingesters; the live-store holds recent data.

- **Live-store:** traces stay in memory until idle (`max_trace_idle`, 5s) or at most `max_trace_live` (30s). Then they go to a local WAL in Parquet. The WAL is cut into blocks every `max_block_duration` (30s) or `max_block_bytes` (50 MB). V: https://grafana.com/docs/tempo/v3.1.x/configuration/ and https://grafana.com/docs/tempo/v3.1.x/reference-tempo-architecture/components/live-store/
- **In monolithic mode the live-store flushes completed blocks to the backend itself.** On startup it reloads the WAL blocks left on disk and completes them. V (code): https://github.com/grafana/tempo/blob/v3.1.1/modules/livestore/complete_block_lifecycle.go#L113 and https://github.com/grafana/tempo/blob/v3.1.1/modules/livestore/live_store_background.go#L305-L323
- **Microservices mode:** Kafka gives durability on acknowledgement, until block-builders flush to object storage. V: https://grafana.com/docs/tempo/v3.1.x/reference-tempo-architecture/object-storage/
- **Replication:** monolithic is one instance, so no replicas. Live-store high availability is zone-aware live-stores in microservices mode. V: https://grafana.com/docs/tempo/v3.1.x/reference-tempo-architecture/components/live-store/
- **So in monolithic mode, a crash loses the traces still in memory** (up to about 30 seconds). Losing the disk also loses the WAL and blocks not yet flushed, roughly the last minute. I: from the defaults above.

## Sizing guidance

From Grafana's sizing page, for microservices mode. V: https://grafana.com/docs/tempo/v3.1.x/set-up-for-tracing/setup-tempo/plan/size/

- **Distributor:** one per 10 MB/s; 2 cores, 2 GB. V: same page
- **Live-store:** one per 6–10 MB/s; 1 core, 4–20 GB. V: same page
- **Querier:** one per 1–2 MB/s; 4–20 GB. **Query-frontend:** two replicas, 4–20 GB. V: same page
- **Backend scheduler:** one replica, 0.5 core, 1–2 GB. **Backend worker:** 0.5 core, 1–2 GB. V: same page
- **Monolithic memory** must cover the live-store's trace buffer, the querier's concurrent jobs, and the worker's block merging. V: https://grafana.com/docs/tempo/v3.1.x/reference-tempo-architecture/deployment-modes/
- **Storage:** ingested bytes per day × retention days. V: https://grafana.com/docs/tempo/v3.1.x/configuration/
- **Metrics-generator:** no memory or CPU guidance in the v3.1.x docs (searched the sizing page and the metrics-generator pages). It has a per-instance `max_active_series` limit, default unlimited. V: https://grafana.com/docs/tempo/v3.1.x/reference-tempo-architecture/components/metrics-generator/

## Chart 3.2.1 on S3-compatible storage (checked 2026-11-13)

Facts marked "rendered" come from `helm template` on the chart 3.2.1 tarball with the values named in the bullet. Chart: https://github.com/grafana-community/helm-charts/releases/download/tempo-3.2.1/tempo-3.2.1.tgz (`values.yaml`, `templates/`). Binary: tag `v3.1.1`.

### Object storage

- **Values:** `tempo.storage.trace` is passed into the config as it is. Set `backend: s3` and the `s3` block; the chart's default `local.path` stays in the config and does nothing with `backend: s3`. V (code): chart `values.yaml` (`tempo.storage`, `config`); rendered.
- **S3 keys:** `bucket`, `endpoint` (hostname, no scheme), `region`, `access_key`, `secret_key`, `insecure` (default `false`), `forcepathstyle`, `bucket_lookup_type`, `prefix`. V (code): https://github.com/grafana/tempo/blob/v3.1.1/tempodb/backend/s3/config.go#L50-L71; V: https://grafana.com/docs/tempo/v3.1.x/configuration/
- **Rendered** with `bucket: tempo`, `endpoint: s3.example.com`, `region: example`, `forcepathstyle: true` and `${AWS_ACCESS_KEY_ID}` / `${AWS_SECRET_ACCESS_KEY}`: the keys appear under `storage.trace.s3` as written. Rendered.
- **The chart does not enable env expansion.** Rendered without `tempo.extraArgs`, the container args are only `-config.file=/conf/tempo.yaml`. `tempo.extraArgs` is a map written as `-<key>[=<value>]`, so `{"config.expand-env": "true"}` gives `-config.expand-env=true`. V (code): chart `templates/statefulset.yaml#L64-L68`; rendered.
- **Credentials from a Secret:** `tempo.extraEnvFrom: [{secretRef: {name: <secret>}}]` renders as `envFrom` on the Tempo container. With expansion on, `${VAR}` in the ConfigMap is replaced in the Pod. Rendered.
- **Single bucket:** Tempo needs one bucket and can nest objects with `prefix`. V: https://grafana.com/docs/tempo/v3.1.x/configuration/

### Multi-tenancy and queries

- **`tempo.multitenancyEnabled: true`** writes `multitenancy_enabled: true`; the chart default is `false`. With it on, every request needs `X-Scope-OrgID`, for OTLP over gRPC and HTTP. V (code): chart `values.yaml#L48`, `config`; V: https://grafana.com/docs/tempo/v3.1.x/operations/manage-advanced-systems/multitenancy/
- **Federated queries** are supported in 3.1: `query_frontend.multi_tenant_queries_enabled` defaults to `true` and does nothing unless `multitenancy_enabled` is on. Header `X-Scope-OrgID: a|b`; tenants are sorted and de-duplicated. Search, search-tags, trace-by-ID and TraceQL metrics queries federate. V: https://grafana.com/docs/tempo/v3.1.x/operations/manage-advanced-systems/cross_tenant_query/ and V (code): https://github.com/grafana/tempo/blob/v3.1.1/modules/frontend/config.go#L150-L151
- **Limit:** a TraceQL query that needs two conditions on one trace can miss traces whose parts sit in different tenants (`{a} && {b}`). V: same cross-tenant page
- **No chart value** for it: `tempo.queryFrontend` is passed through into `query_frontend:`. V (code): chart `config`

### Retention and per-tenant overrides

- **Default retention:** `tempo.retention` (chart default `24h`) is written to `backend_scheduler.provider.compaction.compaction.block_retention` and copied to `backend_worker.compaction.block_retention`. Rendered with `336h`. The binary's own default is 14 days (`336h`). V (code): chart `config`; https://github.com/grafana/tempo/blob/v3.1.1/tempodb/config.go#L145
- **Per tenant:** `compaction.block_retention` in a tenant's override; when it is non-zero it replaces the default. V (code): https://github.com/grafana/tempo/blob/v3.1.1/tempodb/retention.go#L76-L77; V: https://grafana.com/docs/tempo/v3.1.x/configuration/
- **Where to put them:** `tempo.per_tenant_overrides` is the content under `overrides:` in the file `overrides.yaml`, a ConfigMap key mounted at `/conf/overrides.yaml`; `tempo.overrides.per_tenant_override_config` already points at it. Writing `overrides:` again inside the value nests it twice and the tenants are not read. Rendered: `per_tenant_overrides: {t1: {...}}` gives `overrides: {t1: {...}}`. V (code): chart `templates/configmap-tempo.yaml#L9-L11`
  - Example rendered: `per_tenant_overrides.t1.compaction.block_retention: 720h`.
  - The file reloads without a restart; the period is `per_tenant_override_period`, default 10s. V: https://grafana.com/docs/tempo/v3.1.x/configuration/
- **Global defaults** go in `tempo.overrides.defaults` (rendered under `overrides.defaults` in `tempo.yaml`), for example `metrics_generator.processors`. V (code): chart `values.yaml` (`tempo.overrides`)
- **A tenant entry doesn't merge with `defaults`.** Most fields, including `processors` and `remote_write_headers`, must be set again inside each tenant's block. V: https://grafana.com/docs/tempo/v3.1.x/configuration/ (Runtime overrides)

### Metrics generator

- **Chart values:** `tempo.metricsGenerator.enabled` (default `false`), `remoteWriteUrl` (default `http://prometheus.monitoring:9090/api/v1/write`), `storage.path` (default `/tmp/tempo`), `storage.remote_write` (list; when set it replaces `remoteWriteUrl`), `processor` and `registry` (passed through). V (code): chart `values.yaml` (`tempo.metricsGenerator`), `config`; rendered with `enabled: true` and a Mimir push URL: `metrics_generator.storage.remote_write: [{url: ...}]`, path `/tmp/tempo`.
- **Processors are per tenant:** the generator produces nothing for a tenant until `metrics_generator.processors` (`service-graphs`, `span-metrics`, `host-info`) is set in `overrides.defaults` or the tenant's override. V: https://grafana.com/docs/tempo/v3.1.x/metrics-from-traces/metrics-generator/ and the configuration page above
- **The tenant ID is sent by default:** `storage.remote_write_add_org_id_header` defaults to `true`; the generator adds `X-Scope-OrgID: <tenant>` to remote writes when multi-tenancy is on, unless the `remote_write` entry already sets that header. V (code): https://github.com/grafana/tempo/blob/v3.1.1/modules/generator/storage/config.go#L24, `#L49` and https://github.com/grafana/tempo/blob/v3.1.1/modules/generator/storage/config_util.go#L35-L50; V: https://grafana.com/docs/tempo/v3.1.x/metrics-from-traces/metrics-generator/
- **A tenant can also get its own headers** with `metrics_generator.remote_write_headers` in its override. V: https://grafana.com/docs/tempo/v3.1.x/metrics-from-traces/metrics-generator/multitenancy/
- **Exemplars are always sent:** the generator sets `SendExemplars = true` on every remote write it builds, whatever the `send_exemplars` value in `remote_write`. The docs' examples still set `send_exemplars: true` on the entry. V (code): https://github.com/grafana/tempo/blob/v3.1.1/modules/generator/storage/config_util.go#L53; V: https://github.com/grafana/tempo/blob/v3.1.1/docs/sources/tempo/metrics-from-traces/metrics-generator/configuration-examples.md
- **The exemplar label** for the trace ID is `traceID` by default, per tenant `trace_id_label_name`. V: https://grafana.com/docs/tempo/v3.1.x/configuration/
- **Mimir needs exemplar ingestion on** to keep them: that is a Mimir limit, not checked here. I
- **The generator WAL path** (`/tmp/tempo` by default) sits on an `emptyDir` volume the chart mounts at `/tmp`, so it is lost when the Pod is rescheduled. Rendered; V (code): https://github.com/grafana/tempo/blob/v3.1.1/modules/generator/storage/config.go#L15-L16

### Receivers and Services

- **OTLP receivers** are on by default in the chart: gRPC `0.0.0.0:4317` and HTTP `0.0.0.0:4318`, plus Jaeger gRPC and thrift ports. V (code): chart `values.yaml` (`tempo.receivers`); rendered
- **Service `<release>-tempo`** (rendered with release `r`: `r-tempo`, plus `r-tempo-headless`) exposes `3200` (named `tempo-prom-metrics`, the HTTP API and queries), `4317`, `4318` and the Jaeger, Zipkin and legacy OTLP ports. Rendered.
- **In-cluster URLs:** OTLP HTTP `http://<release>-tempo.<ns>.svc:4318/v1/traces`; queries `http://<release>-tempo.<ns>.svc:3200`, for example `/api/search`. Both need `X-Scope-OrgID` with multi-tenancy on. I: from the ports; the OTLP path is the OTLP/HTTP standard.
- **The chart has no gateway.** Auth is whatever sits in front of the Service. I
