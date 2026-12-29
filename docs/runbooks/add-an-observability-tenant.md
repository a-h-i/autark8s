# Adding an observability tenant

- **The goal:** a writer (a cluster, or the hosts) sends its metrics and logs to its own tenant in the observability cluster.
- **Triggered by:** a new cluster that should be observed, or a new kind of writer.

Run every command from the repo root. If a result is not what a step says, stop. Before the push, don't push. After it, [step 5](#5-check-on-the-clusters) names the logs that say what is wrong.

Choose the tenant name once: usually the cluster's name (`ci`), `hosts` (shared by every host), or `observability` (the observability cluster itself). It is the username on the ingest hostname (not a secret; the password is), its key in every list below, and its `X-Scope-OrgID` in Mimir, Loki and Tempo.

## 1. The password

- **The ingest is a cluster of this project:** nothing to make. The command of step 3 makes the password, and adds the tenant to the users the ingest accepts.
- **The ingest is outside the project:** whoever runs it makes one long random password for the tenant (`openssl rand -hex 32`), adds the tenant to its users (step 2.1), and gives you the password for step 3.

## 2. In the observability cluster

A tenant needs all of these. Without its Alertmanager config, a tenant falls back to the chart's receiver, which sends nothing, so its alerts are lost.

1. **Its line in the ingest's password file,** only for a writer from another project: the file holds one `<tenant>:{SHA}…` line per tenant, and Envoy Gateway reads only `{SHA}` hashes. `sops edit kubernetes/<observability-cluster>/apps/lgtm/ingest-htpasswd.sops.yaml` opens it (`observability` in `examples/reference/`); add the line that `htpasswd -s -n <tenant>` prints under `.htpasswd` (entering the password when prompted keeps it out of process arguments). The whole file is encrypted, usernames included.
2. **Its Slack webhook:** create an incoming webhook of its own, in the channel its alerts go to. Then `sops edit kubernetes/<observability-cluster>/apps/lgtm/alertmanager-slack.sops.yaml`, and add the URL under the key `<tenant>`.
3. **Its Alertmanager config:** `kubernetes/<observability-cluster>/apps/lgtm/alertmanager/<tenant>.yaml`, copied from an existing cluster tenant (such as `ci.yaml` in `examples/reference/`) with the tenant's name in the comment, in `api_url_file` and in `title`. Add the file to `alertmanager-configs` in `kubernetes/<observability-cluster>/apps/lgtm/kustomization.yaml`.
4. **Grafana's tenant list:** add the tenant to `OBSERVABILITY_CLUSTER_TENANTS` in `kubernetes/<observability-cluster>/apps/lgtm/grafana-patch.yaml`, separated by `|`. The `(clusters)` data sources and Tempo's query only the tenants listed there. In the same file, copy the tenant's entries under `alertmanagers.yaml` and `mimir-rules.yaml` from an existing cluster tenant (such as `ci`), with the tenant's name in `name`, `uid` and `httpHeaderValue1`.
5. **Its retention,** only where it differs from 30 days of logs and metrics and 14 days of traces (Loki retains `{log_type="audit"}` streams for `8760h`, 1 year, across tenants): patch the `mimir`, `loki`, or `tempo` `HelmRelease` in `kubernetes/<observability-cluster>/apps/lgtm/kustomization.yaml` (as [Observability](../capabilities/observability.md#how-it-works) shows for `max_global_series_per_user`).
   - **Mimir:** `spec.values.runtimeConfig.overrides.<tenant>.compactor_blocks_retention_period` (default `30d`).
   - **Loki:** `spec.values.loki.runtimeConfig.overrides.<tenant>.retention_period` (default `720h`, 30 days).
   - **Tempo:** `spec.values.tempo.per_tenant_overrides.<tenant>.compaction.block_retention` (default `336h`, 14 days via `spec.values.tempo.retention`). A Tempo per-tenant block replaces `overrides.defaults` wholesale for that tenant, so also include `metrics_generator.processors: [service-graphs, span-metrics]` in the tenant's entry.

## 3. In the writer

**A cluster:**

The project states its [ingest](../project/settings.md#observabilityingest). The cluster needs its age key and its creation rule in `.sops.yaml` first ([secrets.md](../../design/secrets.md)). Without them, `sops encrypt` fails with "no matching creation rules".

1. **What it sends:** see the [signals](../project/topology.md#telemetrysignals-what-a-cluster-sends) it lists. `autark8s cluster add` writes `metrics`, `logs` and `audit`; a cluster that lists none runs no Alloy.

   ```sh
   autark8s cluster signal list <cluster>
   ```

   For a cluster that accepts OpenTelemetry traces, add `traces`:

   ```sh
   autark8s cluster signal add <cluster> traces
   ```

2. **Its credential,** only for an ingest outside the project: create `kubernetes/<cluster>/controllers/alloy/alloy-ingest.sops.yaml` for the Secret `alloy/alloy-ingest`, encrypted to the cluster:

   ```sh
   autark8s secret new --k8s-secret alloy/alloy-ingest kubernetes/<cluster>/controllers/alloy/alloy-ingest.sops.yaml username password
   ```

   Fill it in with the `sops edit` command it prints, setting `username` to `<tenant>` and `password` to the password from step 1.

3. **Its Alloy,** and its password where the ingest is a cluster of this project:

   ```sh
   autark8s cluster sync <cluster> --files-only
   ```

   It writes Alloy and its writer to `kubernetes/<cluster>/controllers/generated/`. A cluster it still names as one without Alloy lists no signals (step 1), or lacks the file of step 2; the sync says which. When it says that an admin brings the password in, an admin runs `autark8s cluster sync <observability-cluster>`.

**A host:** hosts share the tenant `hosts`, so there is nothing to add here. `autark8s host configure <host>...` sets up Alloy on the hosts you name (it dry-runs first; pass `--apply` outside a terminal) ([install-a-host.md](../procedures/install-a-host.md)). It makes the hosts' password when there is none. For an ingest outside the project it stops instead, and says how to put yours in.

## 4. Check, commit and push

```sh
autark8s check --only kustomize
autark8s check --only alertmanager-config
autark8s check --only alloy-syntax
autark8s check --only sops-encrypted
```

Commit and push: Flux reads the secrets and the configs from git.

Two branches that each add a writer conflict in the ingest's password file, as it is encrypted whole. For an ingest of this project, take either side, then run `autark8s cluster sync <observability-cluster>`: it brings every writer's line back.

## 5. Check on the clusters

In the observability cluster:

- `kubectl -n lgtm logs` of `mimir-alertmanager` has no `error applying config` line for the tenant. A line there names the setting Mimir rejected; the alert `MimirTenantWithoutAlertmanager` fires for it after 5 minutes.
- `kubectl -n lgtm logs mimir-alertmanager-0 -c render-configs` has no `render failed:` line. A tenant that failed to render, because a secret its config reads is missing, has no Alertmanager and no `cortex_alertmanager_config_last_reload_successful` series, so `MimirTenantWithoutAlertmanager` can't fire for it: this log is the signal.
- In Grafana, a query in Explore returns the tenant's series, for example `up{cluster="<tenant>"}`.

In the writer cluster:

- `kubectl -n alloy get pods`: every pod `Running`.
- `kubectl -n alloy logs` of an Alloy pod shows no `401` from the ingest. A `401` means the password and its hash don't match: `autark8s cluster sync <observability-cluster>` brings the hash in line, for an ingest of this project.
