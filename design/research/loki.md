# Grafana Loki

Vendor facts about Grafana Loki v3.7.9 and its community Helm chart: deployment modes, retention, multi-tenancy, caches, the ingester WAL, sizing, a monolithic install on S3-compatible storage, and the ruler. Gathered on 2026-11-10.

**V** = read in the cited source; **V (code)** = the source is code; **I** = inference.

## Release, chart and deployment modes

- **Current stable:** v3.7.9, marked "Latest" on GitHub, published 2026-10-20. V: https://github.com/grafana/loki/releases/tag/v3.7.9
  - The 3.6 line still gets patches: v3.6.20 was published 2026-11-06. V: https://github.com/grafana/loki/releases/tag/v3.6.20
  - Loki 4.0 is in release candidates: v4.0.0-rc.3, a pre-release, published 2026-11-07. V: https://github.com/grafana/loki/releases/tag/v4.0.0-rc.3
- **The Helm chart moved.** From 2026-03-16 the OSS chart is `grafana-community/helm-charts`, forked at chart 6.55.0. The `grafana/loki` chart in `grafana/helm-charts` is now for Grafana Enterprise Logs only. V: https://github.com/grafana/helm-charts/blob/main/charts/loki/README.md
  - The community chart renumbered; a major version signals breaking changes. V: https://grafana.com/docs/loki/v3.7.x/setup/install/helm/install-monolithic/
- **Community chart:** `loki` version `21.1.1` (published 2026-11-10), appVersion `3.7.9`, `kubeVersion >=1.25.0-0`.
  - OCI: `oci://ghcr.io/grafana-community/helm-charts/loki`.
  - Helm repo: `https://grafana-community.github.io/helm-charts`.
  - Its only subchart is `rollout-operator`, when enabled. No MinIO.
  - V: https://github.com/grafana-community/helm-charts/releases/tag/loki-21.1.1 and V (code): https://github.com/grafana-community/helm-charts/blob/loki-21.1.1/charts/loki/Chart.yaml
- **Chart `21.2.3`** (appVersion `3.7.10`): its releases since `21.1.1` list no breaking change; `21.2.0` adds an opt-in `dataobj-builder` for Loki 4.0. With one set of values, `helm template` of the two versions differed only in the Loki image and a `revisionHistoryLimit` on the memcached StatefulSets. Links in this file stay at `loki-21.1.1` and `v3.7.9`, where they were read. V: https://github.com/grafana-community/helm-charts/releases/tag/loki-21.2.3 and the five releases before it; rendered, for the comparison.
- **Deployment modes in the chart** (`deploymentMode`, default `Monolithic`):
  - `Monolithic`: one binary, "for small installs typically without HA, up to a few tens of GB/day". The old name `SingleBinary` is deprecated but accepted.
  - `SimpleScalable`: read, write and backend targets. Deprecated, removed in Loki 4.
  - `Distributed`: every component on its own.
  - `SimpleScalable` and `Distributed` require object storage.
  - V (code): https://github.com/grafana-community/helm-charts/blob/loki-21.1.1/charts/loki/values.yaml#L66-L75
- **Loki's own docs:**
  - Monolithic (`-target=all`) suits "small read/write volumes of up to approximately 20GB per day".
  - Monolithic scales out to more instances only with a shared object store and a shared ring. For HA, run several instances with memberlist, a shared object store and `replication_factor: 3`.
  - Simple Scalable "is being deprecated and will be removed with the Loki 4.0 release". Migrate to microservices or HA monolithic.
  - Microservices mode is "only recommended for very large Loki clusters".
  - V: https://grafana.com/docs/loki/v3.7.x/get-started/deployment-modes/
- **Monolithic with one replica** needs `commonConfig.replication_factor: 1`, "otherwise requests will fail". V: https://grafana.com/docs/loki/v3.7.x/setup/install/helm/install-monolithic/
- **Monolithic with 2 or more replicas** runs HA and must use object storage. The docs recommend at least three. V: same page

## Retention

- **Off by default:** without `compactor.retention_enabled`, logs live forever. V: https://grafana.com/docs/loki/v3.7.x/operations/storage/retention/
- **The compactor:**
  - Applies retention. Run it as a singleton.
  - Retention needs a 24h index period.
  - Its docs say retention changes aren't retroactive: "they are not applied to logs that have already been ingested". The source says otherwise: the period in force applies to every stored chunk, so a shorter one deletes logs already there. V (code): https://github.com/grafana/loki/blob/v3.7.0/pkg/compactor/retention/expiration.go (`Expired`)
  - It removes chunk references from the index first, then a sweeper deletes the chunks after `retention_delete_delay` (default 2h).
  - Marker files for pending deletes are on local disk under the working directory by default; keep them on a persistent volume, or set `deletion_marker_object_store_prefix` to keep them in the bucket.
  - V: same page
- **Compactor settings:**
  - `retention_enabled: true`. Without it the compactor only compacts.
  - `delete_request_store`: required when retention is on. Default `""`.
  - `working_directory`, `compaction_interval` (default 10m), `apply_retention_interval` (default `0s`, same as compaction, offset so they don't overlap), `retention_delete_worker_count` (default 150).
  - V: same page, and https://grafana.com/docs/loki/v3.7.x/configure/
- **Retention periods,** in `limits_config`:
  - `retention_period`: for all streams. Default `0s`, which keeps logs forever.
  - `retention_stream`: a list of `selector` (label matchers only), `priority` and `period`. Each `period` must be at least 24h: Loki does not start with a shorter one. V (code): https://github.com/grafana/loki/blob/v3.7.0/pkg/validation/limits.go#L604-L606
  - V: https://grafana.com/docs/loki/v3.7.x/operations/storage/retention/
- **Per tenant:** set `retention_period` and `retention_stream` per tenant under `overrides` in the runtime configuration file. V: same page
  - The runtime config is `runtime_config.file`, reloaded every `runtime_config.period` (default 10s). `limits_config.per_tenant_override_config` is the deprecated name for it. V: https://grafana.com/docs/loki/v3.7.x/configure/
- **Which period wins,** first match:
  1. A per-tenant `retention_stream`, highest priority.
  2. A global `retention_stream`, highest priority. Ignored when the tenant has its own `retention_stream`.
  3. The tenant's `retention_period`.
  4. The global `retention_period`.
  5. Otherwise `0s`: kept forever.
  - Equal priorities pick the shorter period.
  - V: https://grafana.com/docs/loki/v3.7.x/operations/storage/retention/
- **What is in force for a tenant:** `GET /loki/api/v1/drilldown-limits` with its `X-Scope-OrgID` gives `limits.retention_period` and `limits.retention_stream` as JSON, defaults included. Ran with 3.7.11 on 2026-12-30.
- **Object store lifecycle rules** are index-unaware. Never apply one to the whole bucket: only to per-tenant chunk prefixes, and longer than retention plus the delete delay. V: same page
- **Log deletion API:**
  - Needs `retention_enabled` and `delete_request_store`. `deletion_mode` defaults to `filter-and-delete`, globally and per tenant.
  - The docs strongly recommend object versioning when retention is on, to recover from a wrong retention setting.
  - BoltDB Shipper is removed in Loki 4.0.
  - V: https://grafana.com/docs/loki/v3.7.x/operations/storage/logs-deletion/

## Multi-tenancy

- **Mode:** `auth_enabled: true` (default `true`) makes Loki multi-tenant. Each request names its tenant in `X-Scope-OrgID`. Without the header, it fails with `401` and `no org id`. V: https://grafana.com/docs/loki/v3.7.x/operations/multi-tenancy/
- **Single tenant:** `auth_enabled: false` uses the tenant `fake`. V: same page
- **Setting the header:** the docs point to a reverse proxy that adds it. V: same page
- **Querying several tenants:**
  - Set `querier.multi_tenant_queries_enabled: true` (default `false`).
  - Send `X-Scope-OrgID: A|B`.
  - Only query endpoints accept several tenants. Tail, push and OTLP return `400`.
  - Results carry a `__tenant_id__` label, usable in stream selectors, only when the query spans more than one tenant.
  - V: same page, and https://grafana.com/docs/loki/v3.7.x/configure/
- **Tenant IDs:** at most 150 bytes; letters, digits and `! - _ . * ' ( )`. No colon. V: https://grafana.com/docs/loki/v3.7.x/operations/multi-tenancy/

## Caches

- **Backends:** every cache can be Memcached, Redis, or embedded (in the Loki process). Memcached is recommended for multi-replica deployments; embedded suits single binaries and small deployments. V: https://grafana.com/docs/loki/v3.7.x/operations/caching/
- **Embedded fallback:** with no Memcached or Redis configured, Loki turns on the embedded cache for the chunks cache and the results caches. Not for the index queries cache or the write dedupe cache. V: same page
  - Embedded cache defaults: `max_size_mb: 100`, `ttl: 1h`. V: https://grafana.com/docs/loki/v3.7.x/configure/
- **Results cache:** used by the query frontend. Six caches under `query_range`, one per query type; those left empty fall back to `results_cache`. V: https://grafana.com/docs/loki/v3.7.x/operations/caching/
- **Chunks cache:** keyed by chunk reference, read by queriers before the store. It grows with ingest volume, unlike the results cache. V: same page
- **Index cache:** TSDB uses no index cache. Its local disk works as the cache. V: same page and https://grafana.com/docs/loki/v3.7.x/operations/storage/tsdb/
- **Disk-backed options:**
  - Memcached extstore: memcached with SSD storage attached. V: https://grafana.com/docs/loki/v3.7.x/operations/caching/
  - An L2 chunks cache (`chunk_cache_config_l2`, `l2_chunk_cache_handoff`): chunks older than the handoff age go to a second cache, such as a disk-backed Memcached. Entries aren't moved between tiers. V: same page
- **Sizing guidance:**
  - Below 30 TB/day, Grafana doesn't recommend extstore: "The additional operational complexity does not justify the savings." V: https://grafana.com/docs/loki/v3.7.x/setup/size/
  - Memcached flags: chunks cache `--memory-limit=4096 --max-item-size=2m`, results cache `--memory-limit=1024 --max-item-size=5m`, at least three replicas each. V: https://grafana.com/docs/loki/v3.7.x/operations/caching/
- **What the chart deploys by default,** in every mode:
  - `memcached.enabled: true`, image `memcached:1.6.45-alpine`.
  - `resultsCache`: on, 1 replica, 1024 MB, validity 12h.
  - `chunksCache`: on, 1 replica, 8192 MB.
  - `chunksCache.persistence.enabled: false`. When true, the chart passes memcached `ext_path` on a PVC (default 10G), which is extstore.
  - `chunksCache.l2.enabled: false`, handoff 4 days.
  - V (code): https://github.com/grafana-community/helm-charts/blob/loki-21.1.1/charts/loki/values.yaml#L7295-L7304, https://github.com/grafana-community/helm-charts/blob/loki-21.1.1/charts/loki/values.yaml#L7441-L7455, https://github.com/grafana-community/helm-charts/blob/loki-21.1.1/charts/loki/values.yaml#L7597-L7617, https://github.com/grafana-community/helm-charts/blob/loki-21.1.1/charts/loki/values.yaml#L7737-L7766 and https://github.com/grafana-community/helm-charts/blob/loki-21.1.1/charts/loki/templates/memcached/_memcached-statefulset.tpl#L113-L117

## Ingester WAL and durability

- **The WAL** is on by default (`ingester.wal.enabled: true`). It records acknowledged writes on local disk and replays them on restart before the ingester takes writes. V: https://grafana.com/docs/loki/v3.7.x/operations/storage/wal/
- **Settings:**
  - `wal.dir` (default `wal`): put it on a persistent volume.
  - `checkpoint_duration` (default 5m).
  - `replay_memory_ceiling` (default 4GB): past 90% of it, replay flushes to storage. Suggested: about 75% of memory.
  - `flush_on_shutdown` (default `false`): with the WAL on, rollouts don't flush; the WAL is replayed instead.
  - `disk_full_threshold` (default 0.9): above it the ingester rejects writes. It measures the whole filesystem, so don't share the WAL volume.
  - V: same page, and https://grafana.com/docs/loki/v3.7.x/configure/
- **Limits of the guarantee:** a corrupt or partly deleted WAL recovers what it can and doesn't stop Loki starting. V: https://grafana.com/docs/loki/v3.7.x/operations/storage/wal/
- **Deployment:** ingesters run as a StatefulSet with fixed volumes; a restart must reattach the same volume. V: same page
- **Disk:** in Grafana's test, 5000 series at about 5 MB/s held a WAL disk steady at 10 to 15 GB. V: same page
- **Data held only in the ingester** is flushed when a chunk reaches `chunk_target_size` (default 1.5 MB), `max_chunk_age` (default 2h) or `chunk_idle_period` (default 30m). V: https://grafana.com/docs/loki/v3.7.x/configure/
- **With replication factor 1 on one node:**
  - A crash or restart with the disk intact loses nothing acknowledged: the WAL replays. I: from the WAL page.
  - Losing the WAL's disk loses what wasn't flushed, up to about `max_chunk_age` of every stream. I: from the defaults above.

## Sizing

- **Grafana's sizing page covers microservices mode only.** Its smallest tier is under 3 TB/day: ingesters 2 CPU and 4 GiB each, compactor 2 CPU and 10 GiB, querier 1 CPU and 1 GiB. Unoptimised queries can need ten times the querier figures. V: https://grafana.com/docs/loki/v3.7.x/setup/size/
- **No CPU or memory figures are published for monolithic mode,** beyond its volume of about 20 GB/day. V: https://grafana.com/docs/loki/v3.7.x/get-started/deployment-modes/ and https://grafana.com/docs/loki/v3.7.x/setup/size/
- **The chart's monolithic example** sets requests of 2 CPU and 2Gi, limits of 3 CPU and 4Gi, `GOMEMLIMIT=3750MiB`, `querier.max_concurrent: 2`, and a 10MB chunks-cache write-back. V (code): https://github.com/grafana-community/helm-charts/blob/loki-21.1.1/charts/loki/monolithic-values.yaml
- **TSDB querier concurrency:** Grafana runs `querier.max_concurrent` at about 16 with TSDB. V: https://grafana.com/docs/loki/v3.7.x/operations/storage/tsdb/

## Chart 21.1.1 monolithic on S3-compatible storage (checked 2026-11-13)

Facts marked "rendered" come from `helm template` on the chart 21.1.1 tarball with the values named in the bullet. Chart: https://github.com/grafana-community/helm-charts/releases/download/loki-21.1.1/loki-21.1.1.tgz (`values.yaml`, `templates/`). Binary: tag `v3.7.9`.

### Workload shape

- **Monolithic needs `singleBinary.replicas: 1` and the scalable targets at zero.** `singleBinary.replicas` defaults to `0`, and `write`, `read` and `backend` default to `3` replicas. With both set the chart fails with "more than zero replicas configured for both the monolithic and simple scalable targets". Set `write.replicas`, `read.replicas` and `backend.replicas` to `0`. V (code): chart `values.yaml#L2095-L2110`, `#L2358`, `#L2638`, `#L2879`, `templates/validate.yaml#L9-L40`; rendered.
- **Rendered with those values,** the chart produces one StatefulSet `<release>-loki` (`-target=all`), its Services and a runtime-config ConfigMap. Rendered.
- **Monolithic with `replication_factor: 1`:** `loki.commonConfig.replication_factor` defaults to `3` in the chart, so it must be set to `1` for one replica. V (code): chart `values.yaml#L643-L648`
- **The data volume** is a PVC by default: `singleBinary.persistence.enabled: true`, 10Gi, `ReadWriteOnce`, `whenScaled` and `whenDeleted` both `Delete`. V (code): chart `values.yaml#L2311-L2335`
- **A sidecar container** `k8s-sidecar` (kiwigrid) runs in the Pod for rule discovery. Rendered.

### Object storage

- **Values:** `loki.storage.type: s3`, `loki.storage.bucketNames.chunks` and `.ruler`, and under `loki.storage.s3`: `endpoint`, `region`, `accessKeyId`, `secretAccessKey`, `s3ForcePathStyle` (default `false`), `insecure` (default `false`). V (code): chart `values.yaml#L652-L690`
- **`bucketNames.admin` isn't used:** the templates read `bucketNames.chunks` and `bucketNames.ruler` only; `admin` is for Enterprise. V (code): chart `templates/_helpers.tpl#L228-L251` (grep of `bucketNames` over `templates/`)
- **Rendered** with `endpoint: https://s3.example.com`, `region: region1`, `s3ForcePathStyle: true`, the buckets above and `${AWS_ACCESS_KEY_ID}` / `${AWS_SECRET_ACCESS_KEY}`: `common.storage.s3` carries `bucketnames: loki-chunks`, the endpoint, region, path style and both keys; `ruler.storage` is `type: s3` with `bucketnames: loki-ruler` and the same connection keys. Rendered.
- **The endpoint may carry a scheme or not:** without `://`, Loki prefixes `https://`, or `http://` when `insecure: true`. `s3ForcePathStyle` sets path-style addressing. V (code): https://github.com/grafana/loki/blob/v3.7.9/pkg/storage/chunk/client/aws/s3_storage_client.go#L328-L347
- **`schemaConfig` is required** and the chart ships none: set `loki.schemaConfig.configs` with `store: tsdb`, `object_store: s3`, `schema: v13` and `index.period: 24h`. Retention needs the 24h index period. V (code): chart `values.yaml#L793`; V: https://grafana.com/docs/loki/v3.7.x/operations/storage/retention/
- **Credentials from a Secret:**
  - `singleBinary.extraEnvFrom: [{secretRef: {name: <secret>}}]`, or `defaults.extraEnvFrom` for every component.
  - The chart already passes `-config.expand-env=true` to the Pod (rendered, once); no `extraArgs` needed.
  - The `${VAR}` text stays literal in the `loki` ConfigMap, and the Pod expands it.
  - V (code): chart `values.yaml#L85-L125`; rendered.
- **A thanos-style object-store block** exists (`loki.storage.use_thanos_objstore`, `loki.storage.object_store`); the chart calls it the future default. It isn't needed for S3. V (code): chart `values.yaml#L742-L778`

### Multi-tenancy, retention and caches

- **`loki.auth_enabled`** defaults to `true` in the chart: every request needs `X-Scope-OrgID`, else 401 "no org id". V (code): chart `values.yaml#L566`; V: https://grafana.com/docs/loki/v3.7.x/operations/multi-tenancy/
- **Multi-tenant queries:** `loki.querier.multi_tenant_queries_enabled: true`. `loki.querier` is passed through (rendered into `querier:`). Header `X-Scope-OrgID: a|b`. Only query endpoints; push, tail and OTLP return 400 with more than one tenant. A `__tenant_id__` label appears in results. V: https://grafana.com/docs/loki/v3.7.x/operations/multi-tenancy/; the key default is `false`: V (code): https://github.com/grafana/loki/blob/v3.7.9/docs/sources/shared/configuration.md (`multi_tenant_queries_enabled`)
- **Retention on:** `loki.compactor.retention_enabled: true` and `loki.compactor.delete_request_store: s3`. `delete_request_store` is required when retention is on; without `retention_enabled` the compactor only compacts. Both rendered under `compactor:`. V: https://grafana.com/docs/loki/v3.7.x/operations/storage/retention/; rendered.
- **Marker files** for chunks pending deletion are written under the compactor's `working_directory`; keep it on persistent disk. V: same page
- **Default retention:** `loki.limits_config.retention_period`; the binary default is `0s`, which keeps everything. The chart's own `limits_config` has no retention, so the key is added beside `reject_old_samples` and the others (rendered with `744h`). V (code): chart `values.yaml#L632-L639`, binary `configuration.md#L4710`
- **Per-tenant:** `loki.runtimeConfig.overrides.<tenant>` with `retention_period` and `retention_stream: [{selector, priority, period}]`. The chart writes it to the ConfigMap `<release>-loki-runtime`, mounted at `/etc/loki/runtime-config/runtime-config.yaml` and set as `runtime_config.file`. Rendered; V (code): chart `values.yaml#L640`
- **Precedence for a stream:**
  - A matching per-tenant `retention_stream`, highest `priority` first.
  - Then global `retention_stream` (ignored when the tenant has its own list).
  - Then per-tenant `retention_period`.
  - Then the global `retention_period`; `0s` keeps forever.
  - Equal priorities: the shorter period wins. Each `retention_stream` `period` must be at least 24h; the minimum doesn't apply to `retention_period`. Selectors take label matchers only.
  - V: https://grafana.com/docs/loki/v3.7.x/operations/storage/retention/
- **Caches:** `chunksCache.enabled` and `resultsCache.enabled`, both `true` in the chart (defaults listed above). Set `false` to drop the memcached StatefulSets; the config then has no `chunk_store_config.chunk_cache_config` and Loki falls back to its embedded caches. Rendered with both `false`: one StatefulSet only (`<release>-loki`). V (code): chart `values.yaml#L7441`, `#L7597`; the embedded fallback is in "Caches" above.

### Gateway and push URL

- **The `gateway` is on by default** (`gateway.enabled: true`, `gateway.type: nginx`, Service port 80, `gateway.basicAuth.enabled: false`). `loki.tenants` maps gateway users to `X-Scope-OrgID` and is the only auth the gateway offers. V (code): chart `values.yaml#L1255-L1275`, `#L1458-L1461`, `#L1534-L1546`
- **It can be disabled in monolithic mode:** `gateway.enabled: false`. The chart's address helper then returns `<release>-loki.<ns>.svc.<clusterDomain>.:3100`, so the chart itself treats that as the endpoint. V (code): chart `templates/_helpers.tpl#L557-L564`
- **Service names:**
  - Gateway on: `<release>-loki-gateway`, port 80.
  - Gateway off: `<release>-loki`, port 3100 (`http-metrics`), also 9095 (gRPC); a headless `<release>-loki-headless` and `<release>-loki-memberlist` exist.
  - Rendered with release `r` and the gateway off: `r-loki`, `r-loki-headless`, `r-loki-memberlist`.
- **Push:** `POST http://<release>-loki.<ns>.svc:3100/loki/api/v1/push` with `X-Scope-OrgID: <tenant>`; one tenant per push. V: https://grafana.com/docs/loki/v3.7.x/operations/multi-tenancy/ for the header and the one-tenant rule; the path is Loki's push API: https://grafana.com/docs/loki/v3.7.x/reference/loki-http-api/

## Ruler (checked 2026-11-24, Loki 3.7.10, Alloy 1.22.0)

- **Rules are Prometheus rule groups with LogQL in `expr`:** `record` or `alert`, and the expression must be a LogQL metric query. V: https://grafana.com/docs/loki/v3.7.x/alert/
- **Recorded series leave by remote write:** `ruler.remote_write.enabled` and `ruler.remote_write.clients`, a map of Prometheus remote write configs. Loki has no store of its own for them. V (code): https://github.com/grafana/loki/blob/v3.7.10/pkg/ruler/config.go#L55-L61
- **Remote write carries the rule's tenant:** `add_org_id_header`, on by default, sets `X-Scope-OrgID` to the tenant the rule belongs to, and a configured `X-Scope-OrgID` header is dropped. V (code): https://github.com/grafana/loki/blob/v3.7.10/pkg/ruler/config.go#L123 and https://github.com/grafana/loki/blob/v3.7.10/pkg/ruler/registry.go#L210-L224
- **Alerts carry the rule's tenant too:** the notifier injects the tenant into every request to `ruler.alertmanager_url`, so a multi-tenant Alertmanager files them per tenant. V (code): https://github.com/grafana/loki/blob/v3.7.10/pkg/ruler/base/manager.go#L224-L242
- **The rules API is on by default** (`ruler.enable_api: true`), at `/loki/api/v1/rules`. Checked on a running Loki's `/config`, 2026-11-24.
- **The chart merges `loki.rulerConfig` into the `ruler` block,** over the storage it derives from `loki.storage` and its default WAL directory `/var/loki/ruler-wal`. V (code): https://github.com/grafana-community/helm-charts/blob/loki-21.2.3/charts/loki/templates/_helpers.tpl#L411-L423
- **Alloy's `loki.rules.kubernetes` writes to `<address>/loki/api/v1/rules`,** and sends `X-Scope-OrgID` only when `tenant_id` is set; its failures count in `loki_rules_events_failed_total`. V (code): https://github.com/grafana/alloy/blob/v1.22.0/internal/loki/client/client.go#L25 and #L91; V: https://github.com/grafana/alloy/blob/v1.22.0/docs/sources/reference/components/loki/loki.rules.kubernetes.md
