# Grafana

Vendor facts about the Grafana community chart, SQLite, sign-in settings, plugins, Git Sync, provisioning and multi-tenant data sources, gathered on 2026-11-13.

## The chart

- **The chart moved.** The `grafana` chart in `grafana/helm-charts` is deprecated: after 2026-01-30 updates and support are in `grafana-community/helm-charts`. V: https://github.com/grafana/helm-charts/blob/main/charts/grafana/README.md
- **Where:** Helm repo `https://grafana-community.github.io/helm-charts`, OCI `oci://ghcr.io/grafana-community/helm-charts/grafana`. The same repo holds the Loki and Tempo charts ([loki.md](loki.md), [tempo.md](tempo.md)). V: https://grafana-community.github.io/helm-charts/index.yaml
- **Version checked:** chart `grafana` `14.2.0`, appVersion `13.3.0`, `kubeVersion ^1.25.0-0`, published 2026-10-27. V: https://github.com/grafana-community/helm-charts/releases/tag/grafana-14.2.0 and V (code): https://github.com/grafana-community/helm-charts/blob/grafana-14.2.0/charts/grafana/Chart.yaml
- All values below are from `values.yaml` at the `grafana-14.2.0` tag. V (code): https://github.com/grafana-community/helm-charts/blob/grafana-14.2.0/charts/grafana/values.yaml

## SQLite and persistence

- **Grafana's default database is SQLite** (`[database] type`, `path`). V: https://grafana.com/docs/grafana/latest/setup-grafana/configure-grafana/
  - WAL is off by default (`[database] wal`, default `false`). V: same page
- **The chart's data path** is `paths.data: /var/lib/grafana/`, set in `grafana.ini`. V (code): values.yaml `grafana.ini.paths`
- **Persistence is off by default** (`persistence.enabled: false`): the data is lost with the pod. V (code): values.yaml `persistence`
  - On: `type: pvc`, `accessModes: [ReadWriteOnce]`, `size: 10Gi`, `storageClassName` unset (the cluster default class). `existingClaim` and `volumeName` bind an existing claim or volume.
  - `persistence.inMemory` is an in-memory `emptyDir` used only when persistence is off.
- **One replica:** `replicas: 1` and `deploymentStrategy.type: RollingUpdate` by default. With a `ReadWriteOnce` PVC and SQLite, a rolling update starts a second pod against the same file. `useStatefulSet` switches the chart to a StatefulSet. V (code) for the defaults and the switch; I for the consequence.
- **Grafana's search index** goes to `unified_storage.index_path: /var/lib/grafana-search/bleve`, set in the chart's default `grafana.ini`. V (code): values.yaml `grafana.ini.unified_storage`

## Configuration and secrets

- **`grafana.ini`** in values is rendered into `grafana.ini` as sections and keys, so auth config goes there, such as `grafana.ini.server.root_url`. The chart's own comments show `auth.github` and `auth.ldap` blocks. V (code): values.yaml `grafana.ini`
- **Environment overrides:** `GF_<SECTION>_<KEY>`, upper case, `.` and `-` replaced by `_`. They override existing options and don't add new ones. V: https://grafana.com/docs/grafana/latest/setup-grafana/configure-grafana/
- **In-file expansion:** `$__env{NAME}` reads an environment variable, `$__file{/path}` reads a file. V: same page
- **Passing a secret to the pod:**
  - `envFromSecret`: name of a Secret whose keys all become environment variables.
  - `envFromSecrets`: a list of such Secrets, each with an optional `prefix` and `optional`.
  - `envValueFrom`: one variable from a `secretKeyRef` or `configMapKeyRef`.
  - `envRenderSecret`: the chart makes the Secret from values; its values are in the release.
  - V (code): values.yaml `envValueFrom`, `envFromSecret`, `envFromSecrets`, `envRenderSecret`
- **A client secret** can reach `grafana.ini` as `$__env{NAME}` with `envValueFrom` or `envFromSecret` supplying the variable, or as a `GF_...` variable. I: from the two entries above.
- **Sign-in without passwords** (checked 2026-11-21):
  - `[auth] disable_login_form`: "Set to `true` to disable (hide) the login form, useful if you use OAuth 2.0. Default is `false`." V: https://grafana.com/docs/grafana/latest/setup-grafana/configure-grafana/
  - `[security] disable_initial_admin_creation`: "Disable creation of a Grafana Admin user on first start of Grafana. Default is `false`." It doesn't remove an admin an existing database already has. V: same page; I for the second sentence.
  - `[auth.basic] enabled = false` turns basic authentication off. I (memory): the page above only links to https://grafana.com/docs/grafana/latest/setup-grafana/configure-access/configure-authentication/#basic-authentication, which wasn't read.
  - The chart still creates the Secret `grafana` with `admin-user` and `admin-password`. V: observed on a cluster, 2026-11-21
- **Plugins** (checked 2026-11-21):
  - `[plugins] preinstall` is a "comma-separated list of plugin identifiers to install on startup, using the Grafana catalog as the source", installed "asynchronously, as a background process". A version is pinned as `plugin_id@version`. `preinstall_sync` is the "same as `preinstall`, but installs plugins synchronously", "before starting Grafana"; the page doesn't say what a failed download does to the start. V: https://grafana.com/docs/grafana/latest/setup-grafana/configure-grafana/
  - "By default, Grafana installs some suggested plugins on startup." `preinstall_disabled` turns all of them off, `disable_plugins` one of them. V: same page
  - `preinstall_auto_update`, on by default, updates preinstalled plugins that have no pinned version at each start. V: same page
  - The chart's `plugins:` value becomes `GF_PLUGINS_PREINSTALL_SYNC`. V (code): chart 14.4.1, `templates/_pod.tpl`
  - A configured `preinstall` list is added to the default list, not a replacement. The data source plugins on that list (Prometheus 13.2.5, Loki 13.2.5, Tempo 13.4.2 and others) ship in the 13.3.1 image and are registered from it; only the listed apps were downloaded (`grafana cli plugins ls`). V: observed on a cluster, 2026-11-21
  - Grafana 13.3.1's default list tried the Advisor, Traces Drilldown, Metrics Drilldown, Logs Drilldown and Pyroscope apps, and each download went to `storage.googleapis.com/grafana-plugins-catalog/`, which the egress policy blocked ("dial tcp … i/o timeout"). V: observed on a cluster, 2026-11-21 (Grafana's log)

## Pod Security

- **The main pod's defaults suit `restricted`:**
  - Pod: `runAsNonRoot: true`, `runAsUser: 472`, `runAsGroup: 472`, `fsGroup: 472`.
  - Container: `allowPrivilegeEscalation: false`, `privileged: false`, `capabilities.drop: [ALL]`, `seccompProfile.type: RuntimeDefault`, `readOnlyRootFilesystem: true`.
  - The sidecar containers get the same container settings.
  - V (code): values.yaml `securityContext`, `containerSecurityContext`, `sidecar.securityContext`
- **`initChownData` is on by default and breaks `restricted`:** a busybox init container with `runAsUser: 0`, `runAsNonRoot: false` and added capabilities `CHOWN` and `DAC_OVERRIDE`. Set `initChownData.enabled: false`; `fsGroup: 472` already sets ownership of the volume. V (code): values.yaml `initChownData`; I for `fsGroup` doing the job.
- **`restricted`** requires non-root, no privilege escalation, dropped capabilities and a seccomp profile; the main container sets all of them. V: https://kubernetes.io/docs/concepts/security/pod-security-standards/ for the profile; I that the chart passes it with `initChownData` off.

## Git Sync

Read 2026-11-23, for Grafana 13.3.1.

- **On by default from v13:** the `provisioning` feature toggle "is enabled by default in Grafana Cloud and, starting in Grafana v13, for OSS and Enterprise as well." V: https://grafana.com/docs/grafana/latest/as-code/git-sync/git-sync-setup/set-up-before/
  - The same page sets `[provisioning] repository_types` to list the Git providers allowed. V: same page
  - The docs don't give a release status for self-hosted Git Sync. Full-instance sync is experimental. V: https://grafana.com/docs/grafana/latest/as-code/git-sync/usage-limits/
- **What it syncs:** dashboards and folders, as JSON files. "Alerts, data sources, panels and other resources are not supported yet." Folders nest up to four deep; about 1,000 resources per connection is the recommended ceiling. V: same usage-limits page
  - Sync target `folder` puts everything in a folder named after the connection; `folderless` puts the repo's folders at the top level. Dashboards outside the synced folders stay as they are. A dashboard can't be taken over while an unmanaged one has its uid. V: same usage-limits page, and https://grafana.com/docs/grafana/latest/as-code/git-sync/
- **Two resources, both `provisioning.grafana.app/v0alpha1`:** V: https://grafana.com/docs/grafana/latest/as-code/git-sync/git-sync-setup/set-up-code/
  - `Connection`, `type: github`: `github.appID`, `github.installationID`, and the private key in `secure.privateKey.create`, base64-encoded. Secure values "are stored encrypted and can't be read back after you create them." One connection can serve several repositories. V: same page, and https://grafana.com/docs/grafana/latest/as-code/git-sync/key-concepts/
  - `Repository`, `type: github`: `github.url`, `github.branch`, `github.path`, `connection.name`, `sync.enabled`, `sync.intervalSeconds`, `sync.target`, `workflows`, `webhook.disabled`, `branch.nameTemplate`, `pullRequest.titleTemplate`. V: same set-up-code page
  - `workflows`: empty is read only, `write` pushes to the branch, `branch` saves through a pull request; their order picks which comes first. V: same page
- **Applied through Grafana's API only:** `gcx resources push --path <dir>`, or the Terraform resources `grafana_apps_provisioning_connection_v0alpha1` and `grafana_apps_provisioning_repository_v0alpha1`, with a token that has Admin or the `Provisioning:Repositories` writer permission. No file Grafana reads at start is documented, nor a way to read the key from a file or an environment variable. V: set-up-code page, and https://grafana.com/docs/grafana/latest/as-code/git-sync/git-sync-setup/set-up-terraform/
- **The GitHub App's repository permissions:** Administration read, Contents read and write, Metadata read, Pull requests read and write, Webhooks read and write. With `webhook.disabled: true` "the GitHub App doesn't need the webhooks:write permission." V: set-up-before page, and the set-up-code page
- **Without webhooks it polls,** every 60 seconds by default outside Cloud; that suits an instance GitHub can't reach. V: https://grafana.com/docs/grafana/latest/as-code/git-sync/git-sync-setup/
- **The wizard can't make a repository on a connection with webhooks off,** in 13.3.1: it sends the repository with `webhook.disabled: false` at its first step, and Grafana refuses: "must be true because the referenced connection has webhook.disabled set to true". The repository made through the API, `POST /apis/provisioning.grafana.app/v0alpha1/namespaces/default/repositories` with a service account token, with `webhook.disabled: true`, syncs. V: observed 2026-11-23.
- **Pure Git, read 2026-12-19 from Grafana's `latest` docs:**
  - Any Git host works through the Pure Git repository type; GitHub, GitLab and Bitbucket have enhanced integrations. Pure Git is in OSS, Enterprise and Cloud, from Grafana 12.4, with a personal access token or an OAuth App; the GitLab and Bitbucket integrations are Enterprise and Cloud only. V: https://grafana.com/docs/grafana/latest/as-code/git-sync/usage-limits/
  - Pure Git speaks only Smart HTTP protocol v2, Git over HTTPS: protocol v1 and v0 and SSH are not supported, and Azure DevOps, which uses only v1, is not compatible. V: same page
  - Pure Git "doesn't include any features that require provider APIs, such as webhook-driven instant sync, automated PR comments, or deep links to source files." V: same page
  - Its `Repository` is `type: git`, with `git.url`, `git.branch`, `git.path`, `git.tokenUser` and the token in `secure.token.create`. `workflows: [branch]` is described as "PRs". V: https://grafana.com/docs/grafana/latest/as-code/git-sync/git-sync-setup/set-up-code/
  - With Pure Git, the `branch` workflow pushes a branch and the pull or merge request is opened on the host: opening one needs the host's API, which Pure Git doesn't use. I
- **Not stated:** whether a UI save opens the pull request itself, what Grafana shows until it merges, and whether Git Sync needs anything beyond SQLite and one replica.

## Data source provisioning

- **Chart `datasources`:** a map of file name to a provisioning document, mounted under Grafana's `provisioning/datasources`. The chart's example is `datasources.yaml` with `apiVersion: 1` and a `datasources` list. V (code): values.yaml `datasources`; V: https://grafana.com/docs/grafana/latest/administration/provisioning/
- **`editable`** controls whether the UI can edit a provisioned data source. V: same provisioning page
- **A custom header** is `jsonData.httpHeaderName1: X-Scope-OrgID` and `secureJsonData.httpHeaderValue1: <value>`. The page shows the pair with a placeholder header; the second header is `httpHeaderName2` and `httpHeaderValue2`. V: same page
  - The value sits in `secureJsonData`, so Grafana stores it encrypted and never returns it. I: the field is Grafana's secure store.
  - Provisioning files are templated by the chart; a header value from a Secret goes in as an environment reference. I: not read.
- **The Prometheus data source's `jsonData`** (checked 2026-11-21, on the library's `main`, not the build in Grafana 13.3.1):
  - `timeInterval` is the scrape interval Grafana assumes, 15 s when unset; it sizes `$__interval` and `$__rate_interval`. V (code) for the key: https://github.com/grafana/grafana-prometheus-datasource/blob/main/packages/grafana-prometheus/src/types.ts; I (memory) for the default and its use.
  - `cacheLevel` is `Low`, `Medium`, `High` or `None`. V (code): same file. I (memory): it caches the editor's metric and label lookups, not query results.
  - `prometheusType` and `prometheusVersion` gate one thing, label values with matchers, and only together: with either unset the data source assumes the API is there ("default behavior is to support labels match api support"). Every Mimir version passes. So the type alone changes no behaviour. V (code): https://github.com/grafana/grafana-prometheus-datasource/blob/main/packages/grafana-prometheus/src/datasource.ts (`hasLabelsMatchAPISupport`, `_isDatasourceVersionGreaterOrEqualTo`)
  - A provisioned data source's settings are read-only in the UI, dropdowns included. V: observed on a cluster, Grafana 13.3.1, 2026-11-21

## Multi-tenant queries from one data source

- **A value like `ci|hosts|observability`** is the header Loki, Mimir and Tempo accept for a query across tenants. Each backend needs its own switch:
  - **Mimir:** `tenant_federation.enabled: true`, on every service. See [mimir.md](mimir.md). V: https://grafana.com/docs/mimir/v3.2.x/configure/configuration-parameters/
  - **Loki:** `querier.multi_tenant_queries_enabled: true`; query endpoints only. See [loki.md](loki.md). V: https://grafana.com/docs/loki/v3.7.x/operations/multi-tenancy/
  - **Tempo:** `multitenancy_enabled: true`; `query_frontend.multi_tenant_queries_enabled` is on by default. See [tempo.md](tempo.md). V: https://grafana.com/docs/tempo/v3.1.x/operations/manage-advanced-systems/multitenancy/
- **So one data source can carry several tenants** in its header. One scope per data source is a choice: the clusters' tenants in one, `hosts` in another. I: from the three entries above and the header section.
- **`__tenant_id__` is a poor filter in Loki.** A selector with it as the only matcher is rejected (`log selector is invalid after matcher update`), a metric query filtering on it returns nothing, and Grafana's label picker hides it. Grouping by it works. Mimir accepts it as a matcher. V: observed on a cluster, 2026-11-21.
- **Grafana adds no check:** it sends the header as set. I: from the provisioning page; nothing there describes validation.

## Tempo data source links

- **Provisioning keys** (under `jsonData`): `tracesToLogsV2`, `tracesToMetrics`, `serviceMap`. V: https://grafana.com/docs/grafana/latest/datasources/tempo/configure-tempo-data-source/provision/
  - `tracesToLogsV2.datasourceUid`: the Loki data source's UID, with `spanStartTimeShift`, `spanEndTimeShift`, a `tags` list (such as `job`, `instance`, `pod`, `namespace`) and a `query`.
  - `tracesToMetrics.datasourceUid`: the metrics data source's UID, the same time shifts, and a `queries` list of named queries.
  - `serviceMap.datasourceUid`: the metrics data source's UID.
  - V: same page
- **`datasourceUid` is a UID,** so each linked data source needs a fixed `uid` in its own provisioning entry. I: the example sets one.
- **Field details** of both links are on their own pages. V (not read): https://grafana.com/docs/grafana/latest/datasources/tempo/configure-tempo-data-source/configure-trace-to-metrics/
- **Trace to logs without tags** uses default tags: `cluster`, `hostname`, `namespace`, `pod`, `service.name` (as `service_name`) and `service.namespace` (as `service_namespace`). Filter by trace ID and filter by span ID are separate switches. V: https://grafana.com/docs/grafana/latest/datasources/tempo/configure-tempo-data-source/configure-trace-to-logs/
- **A custom query** replaces the generated one and switches both filters off. It takes `${__tags}` (a label matcher built from the mapped tags the span has), `${__trace.traceId}`, `${__span.spanId}` and `${__span.tags.<key>}`. V: same page, and the custom query variables table at https://grafana.com/docs/grafana/latest/datasources/tempo/configure-tempo-data-source/
- **Tags match resource attributes too:** the span's tags are its process (resource) tags followed by its own. V: https://github.com/grafana/grafana/blob/main/public/app/features/explore/TraceView/crossSignalConfig.ts (`getSpanTags`)
- **With a custom query the link is always offered;** without one, Loki gets no link unless one of the tags is on the span. V: https://github.com/grafana/grafana/blob/main/public/app/features/explore/TraceView/components/logsLink.ts
- **Provisioning files expand `$VAR` and `${VAR}`** from the environment; a literal `$` is written `$$`. So a custom query's `${__tags}` is written `$${__tags}` in a provisioned data source. V: https://grafana.com/docs/grafana/latest/administration/provisioning/ ("Use environment variables")
- **A linked data source with several tenants:** the link runs the query on the linked data source, so it uses that data source's header. I: not in any page I read.
