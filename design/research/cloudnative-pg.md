# CloudNativePG (chart 0.29.1, operator 1.30.1) and the Barman Cloud plugin (chart 0.9.0, plugin v0.16.0)

What the CloudNativePG operator chart and the Barman Cloud plugin ship and need, and how Postgres clusters are monitored and initialised. Gathered on 2026-11-16. **V** is read in the cited source, **I** is inference.

## The operator chart

- **Chart:** `cloudnative-pg` 0.29.1 ships operator 1.30.1, published 2026-09-23. V: https://cloudnative-pg.github.io/charts/index.yaml
- **Repository:** `https://cloudnative-pg.github.io/charts`. The chart is also published as OCI, `oci://ghcr.io/cloudnative-pg/charts/cloudnative-pg`. V: same index, and https://ghcr.io/v2/cloudnative-pg/charts/cloudnative-pg/tags/list
- **Kubernetes:** the chart needs `>=1.29.0-0`. V (code): https://github.com/cloudnative-pg/charts/blob/main/charts/cloudnative-pg/Chart.yaml
- **CRDs:** `crds.create: true` by default. They sit in `templates/crds`, so Helm upgrades them. V (code): https://raw.githubusercontent.com/cloudnative-pg/charts/main/charts/cloudnative-pg/values.yaml
- **Webhooks:** mutating and validating, both `failurePolicy: Fail`, on port 9443. V (code): same values.yaml
- **Pod security:** the defaults are non-root, seccomp `RuntimeDefault`, a read-only root filesystem and all capabilities dropped. V (code): same values.yaml. **I:** that fits `restricted`, so Talos's `baseline` needs no label.
- **`emptyDir`:** the operator's Deployment has one, `scratch-data`, mounted at `/controller`. V: `helm template` of 0.29.1.

## Metrics

- **Operator:** `monitoring.podMonitorEnabled` renders a PodMonitor on port `metrics`. It's off by default, and the install fails without the Prometheus Operator's CRDs. V (code): same values.yaml and https://github.com/cloudnative-pg/charts/blob/main/charts/cloudnative-pg/templates/podmonitor.yaml
- **No ServiceMonitor:** the chart offers only a PodMonitor. **I:** none in its values or templates.
- **Postgres clusters:** `spec.monitoring.enablePodMonitor` is deprecated and "will be removed in a future version of the operator". The docs recommend a PodMonitor per cluster, selecting `cnpg.io/cluster: <name>`, on port `metrics`. V: https://raw.githubusercontent.com/cloudnative-pg/cloudnative-pg/main/docs/src/monitoring.md

## The Barman Cloud plugin

- **Chart:** `plugin-barman-cloud` 0.9.0 ships plugin v0.16.0, published 2026-11-09, in the same repository. The chart supports only the plugin's latest point release. V: the index above, and https://raw.githubusercontent.com/cloudnative-pg/charts/main/charts/plugin-barman-cloud/README.md
- **Where:** it must run in the operator's namespace, and v0.16 needs CloudNativePG 1.30 or newer. V: https://raw.githubusercontent.com/cloudnative-pg/plugin-barman-cloud/main/web/docs/installation.mdx
- **cert-manager:** required; "otherwise the install fails because the certificates cannot be issued". V: the chart README above
- **CRD:** `objectstores.barmancloud.cnpg.io` (`ObjectStore`), through `crds.create: true`. V: installation.mdx above
- **The in-tree object store is going:** "As of CloudNativePG 1.26, native Barman Cloud support is deprecated ... 1.31 is the last minor release that ships with native Barman Cloud support, which is removed starting from 1.32.0." V: https://raw.githubusercontent.com/cloudnative-pg/cloudnative-pg/main/docs/src/appendixes/backup_barmanobjectstore.md

## The locale (read on 2026-11-30)

- **`initdb` defaults to `C`:** `localeCollate` and `localeCType` are passed to initdb as `--lc-collate` and `--lc-ctype`, "default: `C`". V (code): https://github.com/cloudnative-pg/cloudnative-pg/blob/v1.30.1/api/v1/cluster_types.go
- **The `standard` images carry every locale:** their stage installs `locales-all`. V (code): https://github.com/cloudnative-pg/postgres-containers/blob/main/Dockerfile
- **A change to `bootstrap` on a running Cluster is accepted and ignored:** the update webhook checks the image, configuration, storage, WAL storage, tablespaces, the Unix identity, replication slots, `wal_level` and replica mode, not `bootstrap`. V (code): `validateClusterChanges` in https://github.com/cloudnative-pg/cloudnative-pg/blob/v1.30.1/internal/webhook/v1/cluster_webhook.go. **I:** initdb runs only when a Cluster is created, so the change acts on the next one.
