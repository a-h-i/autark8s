# Adding an observability tenant

- **The goal:** a writer (a cluster, or the hosts) sends its metrics and logs to its own tenant in the observability cluster.
- **Triggered by:** a new cluster that should be observed, or a new kind of writer.

Gives one writer its own tenant in the observability cluster, and sets the writer up to send to it. A tenant is usually a cluster, named after it (`ci`). Every host shares the tenant `hosts`, and the observability cluster writes to its own tenant, `observability`.

Run every command from the repo root. Steps marked **(person)** create or encrypt secrets, so a person runs them.

The tenant's name is always its username on the ingest hostname. It is also its key in every list below, and its `X-Scope-OrgID` in Mimir, Loki and Tempo. Choose it once. The username is not a secret; the password is.

## 1. The password (person)

One long random password per tenant. It is stored twice: hashed in the observability cluster, and in plain form in the writer's Secret. Generate it once into a shell variable for the session:

```sh
read -r pw < <(openssl rand -hex 32)
```

## 2. In the observability cluster

A tenant needs all of these. Without its Alertmanager config, a tenant falls back to the chart's receiver, which sends nothing, so its alerts are lost.

1. **Its line in the ingest's password file (person):** the file holds one `<tenant>:{SHA}…` line per tenant, and Envoy Gateway reads only `{SHA}` hashes. `sops edit kubernetes/<observability-cluster>/apps/lgtm/ingest-htpasswd.sops.yaml` opens it (`observability` in `examples/reference/`); add the line that `htpasswd -s -n <tenant>` prints under `.htpasswd` (entering the password when prompted keeps it out of process arguments). The whole file is encrypted, usernames included.
2. **Its Slack webhook (person):** create an incoming webhook of its own, in the channel its alerts go to. Then `sops edit kubernetes/<observability-cluster>/apps/lgtm/alertmanager-slack.sops.yaml`, and add the URL under the key `<tenant>`.
3. **Its Alertmanager config:** `kubernetes/<observability-cluster>/apps/lgtm/alertmanager/<tenant>.yaml`, copied from an existing cluster tenant (such as `ci.yaml` in `examples/reference/`) with the tenant's name in the comment, in `api_url_file` and in `title`. Add the file to `alertmanager-configs` in `kubernetes/<observability-cluster>/apps/lgtm/kustomization.yaml`.
4. **Grafana's tenant list:** add the tenant to `OBSERVABILITY_CLUSTER_TENANTS` in `kubernetes/<observability-cluster>/apps/lgtm/grafana-patch.yaml`, separated by `|`. The `(clusters)` data sources and Tempo's query only the tenants listed there. In the same file, copy the tenant's entries under `alertmanagers.yaml` and `mimir-rules.yaml` from an existing cluster tenant (such as `ci`), with the tenant's name in `name`, `uid` and `httpHeaderValue1`.
5. **Its retention,** only where it differs from 30 days of logs and metrics and 14 days of traces (Loki retains `{log_type="audit"}` streams for `8760h`, 1 year, across tenants): patch the `mimir`, `loki`, or `tempo` `HelmRelease` in `kubernetes/<observability-cluster>/apps/lgtm/kustomization.yaml` (as [Observability](../capabilities/observability.md#how-it-works) shows for `max_global_series_per_user`).
   - **Mimir:** `spec.values.runtimeConfig.overrides.<tenant>.compactor_blocks_retention_period` (default `30d`).
   - **Loki:** `spec.values.loki.runtimeConfig.overrides.<tenant>.retention_period` (default `720h`, 30 days).
   - **Tempo:** `spec.values.tempo.per_tenant_overrides.<tenant>.compaction.block_retention` (default `336h`, 14 days via `spec.values.tempo.retention`). A Tempo per-tenant block replaces `overrides.defaults` wholesale for that tenant, so also include `metrics_generator.processors: [service-graphs, span-metrics]` in the tenant's entry.

## 3. In the writer

**A cluster:**

The cluster needs its age key and its creation rule in `.sops.yaml` first ([secrets.md](../../design/secrets.md)). Without them, `sops encrypt` fails with "no matching creation rules".

1. **Add Alloy's remote writer:**

   ```sh
   autark8s cluster component add <cluster> infra:alloy:write-remote
   ```

   Every cluster created by `autark8s cluster add` already includes Alloy and its metrics, logs and audit signals. Add `infra:alloy:traces` too if the cluster accepts OpenTelemetry traces.

2. **Its credential (person):** create `kubernetes/<cluster>/controllers/alloy/alloy-ingest.sops.yaml` for the Secret `alloy/alloy-ingest`, encrypted to the cluster:

   ```sh
   autark8s secret new --k8s-secret alloy/alloy-ingest kubernetes/<cluster>/controllers/alloy/alloy-ingest.sops.yaml username password
   ```

   Fill it in with the `sops edit` command it prints, setting `username` to `<tenant>` and `password` to the password from step 1.

**A host:** hosts share the tenant `hosts`, so there is nothing to add here. `autark8s host configure <host>...` installs Alloy on the hosts you name (it dry-runs first; pass `--apply` outside a terminal) ([install-a-host.md](../procedures/install-a-host.md)).

## 4. Check, commit and push

```sh
autark8s check --only kustomize
autark8s check --only alertmanager-config
autark8s check --only alloy-syntax
autark8s check --only sops-encrypted
```

Commit and push: Flux reads the secrets and the configs from git.

## 5. Check on the clusters

In the observability cluster:

- `kubectl -n lgtm logs` of `mimir-alertmanager` has no `error applying config` line for the tenant. A line there names the setting Mimir rejected; the alert `MimirTenantWithoutAlertmanager` fires for it after 5 minutes.
- `kubectl -n lgtm logs mimir-alertmanager-0 -c render-configs` has no `render failed:` line. A tenant that failed to render, because a secret its config reads is missing, has no Alertmanager and no `cortex_alertmanager_config_last_reload_successful` series, so `MimirTenantWithoutAlertmanager` can't fire for it: this log is the signal.
- In Grafana, a query in Explore returns the tenant's series, for example `up{cluster="<tenant>"}`.

In the writer cluster:

- `kubectl -n alloy get pods`: every pod `Running`.
- `kubectl -n alloy logs` of an Alloy pod shows no `401` from the ingest. A `401` means the password and its hash don't match.
