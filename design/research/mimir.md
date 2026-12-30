# Grafana Mimir

Vendor facts about Grafana Mimir 3.2.4 and its `mimir-distributed` chart 6.2.2, gathered on 2026-11-10.

## Release, modes and chart

- **Release:** `mimir-3.2.4`, marked "Latest" on GitHub, published 2026-10-30. It is a security patch release on 3.2. V: https://github.com/grafana/mimir/releases/tag/mimir-3.2.4
- **Two architectures from 3.0:**
  - **Ingest storage**, the preferred one, uses Kafka as a central pipeline between the write and read paths.
  - **Classic** uses stateful ingesters with local write-ahead logs.
  - V: https://grafana.com/docs/mimir/v3.2.x/get-started/about-grafana-mimir-architecture/
- **Classic is still supported,** but "set to be deprecated in a future release". New deployments should use ingest storage. V: https://grafana.com/docs/mimir/v3.2.x/get-started/about-grafana-mimir-architecture/about-classic-architecture/
- **Ingest storage is off by default in the binary:** `-ingest-storage.enabled` defaults to `false`. V: https://grafana.com/docs/mimir/v3.2.x/configure/configuration-parameters/
- **Monolithic mode:** one process runs every component, with `-target=all`. The docs call it "ideal for getting started or running Grafana Mimir in a development environment". It can be scaled by running several `-target=all` binaries. V: https://grafana.com/docs/mimir/v3.2.x/references/architecture/deployment-modes/
- **Microservices mode** "is recommended for production environments", deployed on Kubernetes with the `mimir-distributed` chart. V: same page
- **Helm chart:** `mimir-distributed` 6.2.2, appVersion 3.2.3, published 2026-10-26, in `https://grafana.github.io/helm-charts`. No chart release has appVersion 3.2.4; weekly builds are `6.3.0-weekly.*`. V: https://grafana.github.io/helm-charts/index.yaml
- **What the chart renders** (6.2.2):
  - One workload per component, each with its own `-target` (distributor, ingester, querier, query-frontend, store-gateway, compactor, ruler and others). It has no monolithic option.
  - Kafka (`apache/kafka-native` 4.1.0) is enabled by default, and the generated config sets `ingest_storage.enabled: true`.
  - A bundled MinIO-compatible store is enabled by default, as a stand-in for object storage.
  - V (code): https://github.com/grafana/helm-charts/releases/download/mimir-distributed-6.2.2/mimir-distributed-6.2.2.tgz (`values.yaml`, `templates/*/`)

## Local disks

- **Ingesters, store-gateways and compactors need fast, persistent local disk** for the WAL, TSDB blocks and compaction scratch space, even when blocks are in object storage. SSDs are strongly recommended. V: https://grafana.com/docs/mimir/v3.2.x/set-up/hardware-requirements/
- **Unsupported filesystems:** NFS, EFS, FUSE network filesystems, and anything without full POSIX `mmap` consistency. V: same page
- **The store-gateway downloads each block's index-header** to its local disk, even though the blocks are in storage. V: https://grafana.com/docs/mimir/v3.2.x/references/architecture/components/store-gateway/

## Per-tenant retention

- **The compactor enforces retention.** It deletes blocks whose samples are older than the period. Retention is off by default: nothing is deleted. V: https://grafana.com/docs/mimir/v3.2.x/references/architecture/components/compactor/
- **Global:** `limits.compactor_blocks_retention_period` (flag `-compactor.blocks-retention-period`), default `0s`, which disables it. V: https://grafana.com/docs/mimir/v3.2.x/configure/configuration-parameters/
- **Per tenant:** set `compactor_blocks_retention_period` under `overrides.<tenant>` in the runtime configuration. `0` keeps a tenant's data forever. V: https://grafana.com/docs/mimir/v3.2.x/configure/configure-metrics-storage-retention/
- **What is in force for a tenant:** `GET /api/v1/user_limits` with its `X-Scope-OrgID` gives `compactor_blocks_retention_period_seconds`, the default included. The compactor answers it too. Ran with 3.2.7 on 2026-12-30.
- **No per-series retention,** and no Prometheus delete-series API. V: same page

## Multi-tenancy

- **On by default:** `multitenancy_enabled` (`-auth.multitenancy-enabled`) defaults to `true`. V: https://grafana.com/docs/mimir/v3.2.x/configure/configuration-parameters/
- **Tenant header:** every request carries `X-Scope-OrgID: <tenant>`. Mimir doesn't authenticate; a reverse proxy must authenticate and set the header. V: https://grafana.com/docs/mimir/v3.2.x/manage/secure/authentication-and-authorization/
- **Disabled,** every request uses the tenant `anonymous` (`-auth.no-auth-tenant`). V: same page
- **Query federation:** `tenant_federation.enabled` (`-tenant-federation.enabled`), default `false`, must be on in all services. Tenants are joined with `|` in the header, for example `X-Scope-OrgID: tenant-1|tenant-2`. V: same page, and https://grafana.com/docs/mimir/v3.2.x/configure/configuration-parameters/
- **Limits:** `tenant_federation.max_tenants` (default `0`, no limit) and `max_concurrent` (experimental, default 16). V: https://grafana.com/docs/mimir/v3.2.x/configure/configuration-parameters/
- **Federated results carry a `__tenant_id__` label.** V: https://grafana.com/docs/mimir/v3.2.x/references/architecture/components/ruler/
- **For Grafana,** a Prometheus data source with `X-Scope-OrgID: a|b|c` as a custom header queries those tenants together. I: from the header format above.

## Caches

- **Four caches:** results (query-frontend), chunks, index and metadata (store-gateway and querier). All are optional. V: https://grafana.com/docs/mimir/v3.2.x/manage/run-production-environment/planning-capacity/
- **Backends:**
  - Index cache: `inmemory` (the default, 1 GiB, `index-cache.inmemory.max-size-bytes`) or `memcached`.
  - Chunks, metadata and results caches: `memcached` only; empty by default, which disables them.
  - No Redis.
  - V: https://grafana.com/docs/mimir/v3.2.x/configure/configuration-parameters/ and https://grafana.com/docs/mimir/v3.2.x/references/architecture/components/store-gateway/
- **The metadata cache** holds tenant and block lists, `meta.json` and deletion marks, and the bucket index. V: https://grafana.com/docs/mimir/v3.2.x/references/architecture/components/store-gateway/
- **Chart defaults** (6.2.2): all four memcached caches are disabled, one replica each when enabled. `allocatedMemory` (MB) is 8192 for chunks, 2048 for index, 512 for metadata and 512 for results. V (code): https://github.com/grafana/helm-charts/releases/download/mimir-distributed-6.2.2/mimir-distributed-6.2.2.tgz (`values.yaml`)
- **Sizing rule:** scale memcached until its eviction rate is 0 under steady load. V: https://grafana.com/docs/mimir/v3.2.x/manage/run-production-environment/planning-capacity/

## Ingester durability

- **Classic write path:** ingesters keep samples in memory and in a WAL on local disk. Every two hours by default they cut a block, upload it to storage and truncate the WAL. V: https://grafana.com/docs/mimir/v3.2.x/get-started/about-grafana-mimir-architecture/about-classic-architecture/
- **Uploaded blocks stay on the ingester** for `-blocks-storage.tsdb.retention-period`, default 13h. V: same page, and https://grafana.com/docs/mimir/v3.2.x/configure/configuration-parameters/
- **The WAL and the local blocks share one directory;** they can't be split. V: https://grafana.com/docs/mimir/v3.2.x/get-started/about-grafana-mimir-architecture/about-classic-architecture/
- **The WAL survives a process restart, not a disk failure,** and doesn't improve availability. "Replication is still required for high availability." V: https://grafana.com/docs/mimir/v3.2.x/references/architecture/components/ingester/
- **Replication factor:** 3 by default in classic. The getting-started monolithic config sets 1. V: same page, and https://grafana.com/docs/mimir/v3.2.x/get-started/
- **So with one ingester and RF 1, losing its disk loses the samples not yet uploaded:** up to about two hours, plus any block still uploading. A process crash loses nothing the WAL holds. I: from the pages above.

## Sizing guidance

From Grafana's capacity page. It assumes one tenant, default settings, and adds 50% extra memory and disk for peaks. V: https://grafana.com/docs/mimir/v3.2.x/manage/run-production-environment/planning-capacity/

- **Monolithic mode:** the sum of every component's requirement. V: same page
- **Distributor:** 1 core and 1 GB per 25,000 samples/s. V: same page
- **Ingester:** per 300,000 in-memory series (active series × replication factor), 1 core, 2.5 GB RAM and 5 GB disk. V: same page
- **Querier:** 1 core and 1 GB per 10 queries/s. **Query-frontend:** 1 core and 1 GB per 250 queries/s. V: same page
- **Store-gateway:** 1 core and 1 GB per 10 queries/s; disk 13 GB per million active series (one year, store-gateway RF 3, 15 s scrape). V: same page
- **Compactor:** one instance per 20 million active series, with 1 core, 4 GB and 300 GB disk. V: same page
- **Hardware:** at least 4 GB of RAM per core. V: https://grafana.com/docs/mimir/v3.2.x/set-up/hardware-requirements/

## Chart 6.2.2 on S3-compatible storage (checked 2026-11-13)

Facts below marked "rendered" come from `helm template` on the chart 6.2.2 tarball with the values named in the bullet. Chart: https://github.com/grafana/helm-charts/releases/download/mimir-distributed-6.2.2/mimir-distributed-6.2.2.tgz (`values.yaml`, `templates/`). Binary: tag `mimir-3.2.4`.

### Object storage

- **One `common.storage` block feeds blocks, ruler and Alertmanager storage.** A specific section (`blocks_storage`, `ruler_storage`, `alertmanager_storage`) overrides the common value, YAML specific over YAML common over CLI. V: https://grafana.com/docs/mimir/v3.2.x/configure/about-configurations/
- **S3 keys under `common.storage.s3`:** `endpoint` (hostname or `host:port`, no scheme), `region`, `bucket_name`, `access_key_id`, `secret_access_key`, `bucket_lookup_type` (`auto`, `path` or `virtual-hosted`; default `auto`) and `insecure` (use http). If `region` is unset the client calls GetBucketLocation. V (code): https://github.com/grafana/mimir/blob/mimir-3.2.4/cmd/mimir/help-all.txt.tmpl#L1000-L1048
- **Set it in the chart** with `mimir.structuredConfig.common.storage`: `backend: s3` and the `s3` block. The values.yaml example for it uses `${BUCKET_NAME}`-style variables. V (code): chart `values.yaml#L344-L357`
- **Disable the bundled store** with `minio.enabled: false`; it is `true` by default (bucket names `mimir-tsdb` and `mimir-ruler`, root password in values). V (code): chart `values.yaml#L3099-L3127`
- **What the chart writes:**
  - `blocks_storage.backend: s3` is hard-coded in `mimir.config`.
  - The MinIO-specific `s3` blocks and `ruler_storage`/`alertmanager_storage` backends are emitted only when `minio.enabled` is true.
  - With MinIO off, ruler and Alertmanager storage inherit `common.storage`.
  - Rendered with `minio.enabled: false` and `common.storage` set: `common` appears unchanged, `blocks_storage.backend: s3`, no `s3` under any specific section.
- **Blocks can't share a bucket and prefix with the ruler or Alertmanager store.** Use a different bucket, or `storage_prefix`; Mimir fails to start if the bucket and prefix collide. The prefix defaults to `""` for all three. V: https://github.com/grafana/mimir/blob/mimir-3.2.4/docs/sources/mimir/configure/configure-object-storage-backend.md and V (code): `cmd/mimir/config-descriptor.json` at `mimir-3.2.4`
- **One bucket, three prefixes:** `blocks_storage.storage_prefix: blocks`, `ruler_storage.storage_prefix: ruler`, `alertmanager_storage.storage_prefix: alertmanager` render as given. Separate buckets instead: set `bucket_name` under each section's `s3`. Rendered, I for the choice.
- **Credentials from a Secret:**
  - `global.extraEnvFrom: [{secretRef: {name: <secret>}}]` adds the Secret to every component Pod the chart manages (alertmanager, compactor, distributor, gateway, ingester, memcached, querier, query-frontend, query-scheduler, ruler, store-gateway and others).
  - The chart already passes `-config.expand-env=true` to the components (14 occurrences in the render), so `${AWS_ACCESS_KEY_ID}` in `structuredConfig` reaches the ConfigMap unexpanded and is expanded in the Pod.
  - V (code): chart `values.yaml#L44-L61`, `templates/*/` (`-config.expand-env=true`)
  - `${VAR}` expansion needs the flag; an undefined variable becomes an empty string unless written `${VAR:default}`. V: https://grafana.com/docs/mimir/v3.2.x/configure/configuration-parameters/
  - `global.podAnnotations` is the chart's suggested way to restart pods when the Secret changes. V (code): chart `values.yaml#L70-L73`

### Ingest storage and Kafka

- **The chart renders `ingest_storage.enabled: true`** and the topic `mimir-ingest` with `auto_create_topic_enabled: true` and 100 default partitions ("for demo purposes"). V (code): chart `values.yaml#L234-L248`
- **`kafka.enabled` defaults to `true`:** one `apache/kafka-native:4.1.0` StatefulSet, service port 9092 (controller 9093), `persistence.enabled: true` with 5Gi, request 1 CPU and 1Gi, `logRetentionHours: 24`. V (code): chart `values.yaml#L3129-L3205`
- **With Kafka enabled the broker address is filled in** (rendered: `<release>-mimir-kafka.<ns>.svc.cluster.local.:9092`). With `kafka.enabled: false` the chart emits no `address`, so an external broker needs `mimir.structuredConfig.ingest_storage.kafka.address`. V (code): chart `values.yaml#L234-L248`; the second half is I.
- **Default workload shape,** rendered with the values above: ingesters and store-gateways in three zones (one replica each, so three StatefulSets each), queriers 2, query-schedulers 2, plus distributor, query-frontend, ruler, compactor, Alertmanager, gateway, overrides-exporter, Kafka and the rollout-operator. Rendered.

### Caches

- **Keys** are hyphenated, so quote them on the command line: `chunks-cache.enabled`, `index-cache.enabled`, `metadata-cache.enabled`, `results-cache.enabled`. All default `false`; each has `replicas`, `port` (11211), `allocatedMemory` and `maxItemMemory`. V (code): chart `values.yaml#L2640`, `#L2748`, `#L2856`, `#L2964`
- **Enabling one adds the memcached backend** to `blocks_storage.bucket_store.chunks_cache` / `index_cache` / `metadata_cache` or `frontend.results_cache`. `metadata-cache` also sets `ruler_storage.cache`. V (code): chart `values.yaml#L155-L179`, `#L218-L224`, `#L300-L318`

### Gateway and in-cluster URLs

- **The `gateway` component** is an nginx Deployment, `gateway.enabled: true` by default, one replica. Its Service is `<release>-mimir-gateway` (rendered with release `r`: `r-mimir-gateway`) on port `gateway.service.port: 80`, with `legacyPort: 8080` also open. V (code): chart `values.yaml#L3247-L3435`, `templates/gateway/_helpers.tpl#L11-L13`
- **Routes** (nginx config in `values.yaml`):
  - `/api/v1/push` and `/otlp/v1/metrics`: distributor headless Service, port 8080.
  - `/prometheus/config/v1/rules`, `/prometheus/api/v1/rules` and `/prometheus/api/v1/alerts`: ruler.
  - the rest of `/prometheus`: query-frontend.
  - `/alertmanager`, `/api/v1/alerts`, `/multitenant_alertmanager/configs` and `/multitenant_alertmanager/status`: Alertmanager.
  - `/api/v1/upload/block/`: compactor.
  - V (code): chart `values.yaml#L3518-L3630`
- **Tenant header:** nginx forwards `X-Scope-OrgID` as sent, substitutes the no-auth tenant (`anonymous`) when it is empty, and answers 400 to several `X-Scope-OrgID` headers. `gateway.nginx.basicAuth.enabled` is `false` by default; the gateway authenticates nobody. V (code): chart `values.yaml#L3437-L3441`, `#L3518-L3545`
- **Push URL inside the cluster:**
  - Through the gateway: `http://<release>-mimir-gateway.<ns>.svc:80/api/v1/push`.
  - Direct, as the chart builds it when the gateway is off: `http://<release>-mimir-distributor-headless.<ns>.svc:8080/api/v1/push`.
  - A non-headless `<release>-mimir-distributor` Service also exists (rendered).
  - V (code): chart `templates/_helpers.tpl#L501-L509`
- **Query URL:** the same gateway Service with `/prometheus`; a Grafana data source uses `http://<release>-mimir-gateway.<ns>.svc/prometheus`. I: from the routes above.

### Retention and federation

- **Default retention** goes through `mimir.structuredConfig.limits.compactor_blocks_retention_period`; the chart's own `limits` keys stay. Rendered with `90d`: `limits` shows it beside `max_query_parallelism` and the others.
- **Per tenant:** the top-level `runtimeConfig` value becomes the ConfigMap `<release>-mimir-runtime`, mounted at `/var/mimir/runtime.yaml` and set as `runtime_config.file`. Put `overrides.<tenant>.compactor_blocks_retention_period` in it, for example `30d`. The chart calls it reloadable: no restart. Rendered; V (code): chart `values.yaml#L359-L379`
- **Keeping a tenant forever:** `compactor_blocks_retention_period: 0` disables the compactor's deletion ("0 to disable"). V: https://grafana.com/docs/mimir/latest/configure/configuration-parameters/
- **Federation:** the chart has no value for it. `mimir.structuredConfig.tenant_federation.enabled: true` renders as `tenant_federation: {enabled: true}`. Rendered. Details: see "Multi-tenancy" above.

### Rules and Alertmanager configuration

- **The ruler API is on in the chart** (`ruler.enable_api: true`; `-ruler.enable-api` defaults to `true`). It needs an object-storage backend for rules. V: https://grafana.com/docs/mimir/v3.2.x/references/http-api/ and V (code): chart `values.yaml#L290-L293`
- **Rule sync:** `POST /prometheus/config/v1/rules/{namespace}` with `Content-Type: application/yaml`, one rule group per call, returns 202; `DELETE` on the same path removes a namespace; `GET /prometheus/config/v1/rules` lists. V: https://grafana.com/docs/mimir/v3.2.x/references/http-api/
- **Alertmanager per-tenant config through the API:** `POST /api/v1/alerts` with the Alertmanager YAML (201), `GET` and `DELETE` on the same path. With multi-tenancy the request needs the tenant header. The config is stored in `alertmanager_storage`. V: https://grafana.com/docs/mimir/v3.2.x/references/http-api/
- **Local Alertmanager storage** (`alertmanager_storage.backend: local`, `local.path`): every `*.yaml` or `*.yml` file in the directory tree is one tenant's config, the file name (without extension) is the tenant ID, each file is validated with Alertmanager's `config.LoadFile`. The store is read-only, and its state methods return "local alertmanager storage does not support state persistency". V (code): https://github.com/grafana/mimir/blob/mimir-3.2.4/pkg/alertmanager/alertstore/local/store.go#L25-L30 and `#L129-L160`
  - It's a backend choice: the config is then declared in the repo and mounted, with no API call. What happens to notification state with this store at runtime wasn't checked. I
- **Slack `api_url_file`:**
  - Alertmanager v0.33.1, the version Mimir 3.2.4 vendors, supports `api_url_file` and `app_token_file` on Slack receivers. V (code): https://github.com/prometheus/alertmanager/blob/v0.33.1/config/notifiers.go#L438 and https://github.com/grafana/mimir/blob/mimir-3.2.4/go.mod
  - Mimir's config API rejects any string field whose YAML key ends in `_file` with "settings that load files are not allowed" (also `http_headers.*.files`). The check runs in the upload handler. V (code): https://github.com/grafana/mimir/blob/mimir-3.2.4/pkg/alertmanager/api.go#L48-L49, `#L141` and `#L399-L416`
  - Until Mimir 3.2.4 the local store went through `config.LoadFile` and didn't call that check. V (code): https://github.com/grafana/mimir/blob/mimir-3.2.4/pkg/alertmanager/multitenant.go#L370-L398 and the local store above
  - From Mimir 3.2.5 it does: `setConfig` runs `validateUserSuppliedAlertmanagerConfig` on every config it loads, the local store's included, so a tenant file with a `_file` key fails with "settings that load files are not allowed", `cortex_alertmanager_config_last_reload_successful{user}` is set to 0 and no Alertmanager starts for the tenant. V (code): https://github.com/grafana/mimir/blob/mimir-3.2.7/pkg/alertmanager/multitenant.go#L865-L875 and `#L702-L711`
  - **So `api_url_file` can't be uploaded through the API or read from the local store,** and an inline `api_url` goes into the stored config in the bucket. The lgtm starter keeps `api_url_file` in git and renders each tenant's file into an emptyDir with the secrets inline (a sidecar of the Alertmanager Pod); Mimir's local store reads the emptyDir. The rendered files hold the secrets, so they never leave the Pod. V (code): the starter's `alertmanager-patch.yaml`; the sidecar's output was checked with `amtool check-config`, not on a cluster. I
