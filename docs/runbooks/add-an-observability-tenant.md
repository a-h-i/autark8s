# Adding an observability tenant

- **The goal:** a writer (a cluster, or the hosts) sends its metrics and logs to its own tenant in the observability cluster.
- **Triggered by:** a new cluster that should be observed, or a new kind of writer.

Gives one writer its own tenant in the observability cluster, and sets the writer up to send to it. A tenant is usually a cluster, named after it (`ci`). Every host shares the tenant `hosts`, and the observability cluster writes to its own tenant, `observability`.

Run every command from the repo root. Steps marked **(person)** create or encrypt secrets, so a person runs them.

The tenant's name is always its username on the ingest hostname. It is also its key in every list below, and its `X-Scope-OrgID` in Mimir, Loki and Tempo. Choose it once. The username is not a secret; the password is.

## 1. The password (person)

One long random password per tenant. It is stored twice: hashed in the observability cluster, and in plain form in the writer's Secret. Generate it once and hand it to both commands in step 2.1 and step 3 without printing it: keep it in a shell variable for the session.

```
read -r pw < <(openssl rand -hex 32)
```

## 2. In the observability cluster

A tenant needs all of these. Without its Alertmanager config, a tenant falls back to the chart's receiver, which sends nothing, so its alerts are lost.

1. **Its line in the ingest's password file (person):** the file holds one `<tenant>:{SHA}…` line per tenant, and Envoy Gateway reads only `{SHA}` hashes. `sops edit kubernetes/observability/apps/lgtm/ingest-htpasswd.sops.yaml` opens it; add the line that `htpasswd -sbn <tenant> "$pw"` prints under `.htpasswd`. The whole file is encrypted, usernames included.
2. **Its Slack webhook (person):** create an incoming webhook of its own, in the channel its alerts go to. Then `sops edit kubernetes/observability/apps/lgtm/alertmanager-slack.sops.yaml`, and add the URL under the key `<tenant>`.
3. **Its Alertmanager config:** `kubernetes/observability/apps/lgtm/alertmanager/<tenant>.yaml`, copied from `ci.yaml` with the tenant's name in the comment, in `api_url_file` and in `title`. Add the file to `alertmanager-configs` in `kubernetes/observability/apps/lgtm/kustomization.yaml`.
4. **Grafana's tenant list:** add the tenant to `OBSERVABILITY_CLUSTER_TENANTS` in `kubernetes/observability/apps/lgtm/grafana-patch.yaml`, separated by `|`. The `(clusters)` data sources and Tempo's query only the tenants listed there. In the same file, copy the tenant's entries under `alertmanagers.yaml` and `mimir-rules.yaml` from `ci`'s, with the tenant's name in `name`, `uid` and `httpHeaderValue1`.
5. **Its retention,** only where it differs from 30 days of logs and metrics and 14 days of traces: its entry in the per-tenant overrides of each backend that differs (`kubernetes/apps/lgtm/<backend>/helmrelease.yaml`).

## 3. In the writer

**A cluster:**

The cluster needs its age key and its creation rule in `.sops.yaml` first ([secrets.md](../../design/secrets.md)). Without them, `sops encrypt` fails with "no matching creation rules".

1. **Its credential (person):** write the Secret `alloy-ingest` with `username` the tenant and `password` the password from step 1, and encrypt it, from the shell variable:

   ```
   printf 'apiVersion: v1\nkind: Secret\nmetadata:\n  name: alloy-ingest\n  namespace: alloy\nstringData:\n  username: <tenant>\n  password: %s\n' "$pw" |
     sops encrypt --filename-override kubernetes/<cluster>/controllers/alloy/alloy-ingest.sops.yaml /dev/stdin > kubernetes/<cluster>/controllers/alloy/alloy-ingest.sops.yaml
   ```

   List it in `kubernetes/<cluster>/controllers/alloy/kustomization.yaml`:

   ```yaml
   apiVersion: kustomize.config.k8s.io/v1beta1
   kind: Kustomization
   resources:
     - alloy-ingest.sops.yaml
   ```

2. **Alloy:** in `kubernetes/<cluster>/controllers/kustomization.yaml`, add the resources `../../autark8s/controllers/prometheus-operator-crds`, `../../autark8s/controllers/alloy` and `alloy`, and the components for what the cluster sends: `../../autark8s/controllers/alloy/signals/metrics`, `signals/logs`, `signals/audit`, `signals/traces` where it opts in, and `../../autark8s/controllers/alloy/write/remote`. `production`'s file shows them all in place; `ci`'s leaves out traces.

**A host:** hosts share the tenant `hosts`, so there is nothing to add here. `ansible/ansible_collections/autark8s/host/playbooks/host.yml` installs Alloy on every host ([install-a-host.md](../procedures/install-a-host.md)).

## 4. Check, commit and push

```
autark8s-check --only kustomize
autark8s-check --only alertmanager-config
autark8s-check --only alloy-syntax
autark8s-check --only sops-encrypted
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
