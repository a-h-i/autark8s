# Adding an observability tenant

- **The goal:** a writer (a cluster, or the hosts) sends its metrics and logs to its own tenant in the observability cluster.
- **Triggered by:** a new cluster that should be observed, or a new kind of writer. For a writer that is gone, go to [Remove a tenant](#remove-a-tenant).

Run every command from the repo root. If a result is not what a step says, or a check fails, stop. If you have not pushed yet (step 4), don't. After the push, [step 5](#5-check-on-the-clusters) names the logs that say what is wrong.

Choose the tenant name once: the cluster's name (`ci`), also for the observability cluster itself, or `hosts` (shared by every host). It is the username on the ingest hostname (not a secret; the password is), its key in every list below, and its `X-Scope-OrgID` in Mimir, Loki and Tempo.

## 1. The password

- **The ingest is a cluster of this project:** nothing to make. The command of step 3 makes the password, and adds the tenant to the users the ingest accepts.
- **The ingest is outside the project:** whoever runs it makes one long random password for the tenant (`openssl rand -hex 32`), adds the tenant to their own ingest's users (step 2.1, in their project, when they run autark8s), and gives you the password for step 3.

## 2. In the observability cluster

For a cluster of this project and for the hosts, nothing has to be edited here. For a cluster, `autark8s cluster sync` (step 3) writes the tenant's Alertmanager config and its place in Grafana in `kubernetes/<observability-cluster>/apps/lgtm/generated/`. The `hosts` tenant is derived there by any command that writes a cluster's derived files, such as `cluster sync`, not by `autark8s host configure`. Until a tenant's alerts have somewhere to go, they show in Grafana and are sent nowhere.

1. **Only for a writer from another project:**
   - **Its line in the ingest's password file:** the file holds one `<tenant>:{SHA}…` line per tenant, and Envoy Gateway reads only `{SHA}` hashes. `sops edit kubernetes/<observability-cluster>/apps/lgtm/ingest-htpasswd.sops.yaml` opens it (`observability` in `examples/reference/`); add the line that `htpasswd -s -n <tenant>` prints under `.htpasswd` (entering the password when prompted keeps it out of process arguments). The whole file is encrypted, usernames included.
   - **Its Alertmanager config,** `kubernetes/<observability-cluster>/apps/lgtm/alertmanager/<tenant>.yaml`, as in 3: the file is what makes it a tenant, in Grafana too.
2. **Its alerts to Slack,** for a tenant without a config of its own: create an incoming webhook of its own, in the channel its alerts go to. Once the tenant is there, for a new cluster after step 3, give it a place, and put the webhook's URL in with the `sops edit` the command prints:

   ```sh
   autark8s observability slack add <tenant>
   ```

   `autark8s check` fails until the webhook is filled in. Then bring the derived files in line (4).

3. **Or to anything else:** write a config of its own, `kubernetes/<observability-cluster>/apps/lgtm/alertmanager/<tenant>.yaml`. It takes the place of the derived one, and is used as it is. The derived one is a good start: copy `generated/alertmanager/<tenant>.yaml`. A receiver's host goes in `alertmanager-egress.yaml`.
   - **A writer from another project** has none yet. Copy the one of a tenant that already sends to Slack, other than the observability cluster's own, which also feeds the dead man's switch. Put the new tenant's name where it says the other's.
   - **Its Slack receiver** reads the webhook from the tenant's key file: `api_url_file: /etc/mimir/alertmanager-slack/<tenant>`. `slack add` refuses a tenant with a config of its own, so add the key `<tenant>` with the URL yourself, before you push: a config that names a missing key file is not loaded. In a project without `kubernetes/<observability-cluster>/apps/lgtm/alertmanager-slack.sops.yaml`, make it first:

     ```sh
     autark8s secret new --k8s-secret lgtm/alertmanager-slack kubernetes/<observability-cluster>/apps/lgtm/alertmanager-slack.sops.yaml <tenant>
     ```

     Then `sops edit kubernetes/<observability-cluster>/apps/lgtm/alertmanager-slack.sops.yaml`, and add the URL under the key `<tenant>`.

4. **Bring the derived files in line** after 1, 2 or 3:

   ```sh
   autark8s cluster sync <observability-cluster> --files-only
   ```

5. **How long it is kept,** only where that differs from [the project's periods](../project/settings.md#observabilityretention):
   - **A cluster of this project, or the hosts:** state it with the cluster's name or `hosts`, and sync. The sync names each period that becomes shorter: what is older is deleted once you push.

     ```sh
     autark8s observability retention set <tenant> logs=14d
     autark8s cluster sync <observability-cluster> --files-only
     ```

   - **A writer from another project** has the periods of `clusters`, as every tenant without its own.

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

   It changes the cluster's topology file alone. The sync of step 3 writes the files that follow.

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
autark8s check --only cluster-files
autark8s check --only kustomize
autark8s check --only alertmanager-config
autark8s check --only alloy-syntax
autark8s check --only sops-encrypted
```

Commit and push: Flux reads the secrets and the configs from git.

**The ingest has to know the writer before the writer starts.** What a writer sends before the observability cluster has applied its password is refused and not sent again: its first logs, the audit log among them, are lost.

- **A new cluster:** push before you bootstrap it, and wait until Flux in the observability cluster has applied the commit: `flux get kustomizations` there shows the commit as the applied revision.
- **A cluster that already runs,** with its first signal: both clusters take the change from the same push, each at its own time. What its Alloy sends before the observability cluster has caught up is lost, usually a few minutes.

Two branches that each add a writer conflict in the ingest's password file, as it is encrypted whole. For an ingest of this project, take either side, then run `autark8s cluster sync <observability-cluster>`: it brings every writer's line back. The files under `generated/` are derived anew by the same command.

## 5. Check on the clusters

In the observability cluster:

- `kubectl -n lgtm logs` of `mimir-alertmanager` has no `error applying config` line for the tenant. A line there names the setting Mimir rejected; the alert `MimirTenantWithoutAlertmanager` fires for it after 5 minutes.
- `kubectl -n lgtm logs mimir-alertmanager-0 -c render-configs` has no `render failed:` line. A tenant that failed to render, because a secret its config reads is missing, has no Alertmanager and no `cortex_alertmanager_config_last_reload_successful` series, so `MimirTenantWithoutAlertmanager` can't fire for it: this log is the signal.
- `MimirAlertsNotDelivered` can name a new tenant once, and clears after about 30 minutes. Mimir loads a new config a minute or two after Flux applies it, and refuses an alert that comes before; the next evaluation sends it again. If it stays longer, look for the two log lines above.
- In Grafana, a query in Explore returns the tenant's series, for example `up{cluster="<tenant>"}`.

In the writer cluster:

- `kubectl -n alloy get pods`: every pod `Running`.
- `kubectl -n alloy logs` of an Alloy pod shows no `401` from the ingest. A `401` means the password and its hash don't match: `autark8s cluster sync <observability-cluster>` brings the hash in line, for an ingest of this project.

## Remove a tenant

For a cluster that is gone, or a writer from another project that no longer sends. autark8s deletes nothing that is stored: the tenant's data stays until its retention ends, and its alert rules stay until you delete them. A rule that still fires after its tenant's config is gone reaches nobody, and `MimirAlertsNotDelivered` or `MimirRulesFailing` can fire for it.

1. **Delete its rules,** while its alerts still have a config. In two other terminals, open the two stores:

   ```sh
   kubectl -n lgtm port-forward svc/mimir-gateway 8080:80
   kubectl -n lgtm port-forward svc/loki 3100:3100
   ```

   List the tenant's rule namespaces, the first keys of each answer:

   ```sh
   curl -s -H 'X-Scope-OrgID: <tenant>' http://localhost:8080/prometheus/config/v1/rules
   curl -s -H 'X-Scope-OrgID: <tenant>' http://localhost:3100/loki/api/v1/rules
   ```

   Delete each, with every `/` of its name written as `%2F`:

   ```sh
   curl -X DELETE -H 'X-Scope-OrgID: <tenant>' http://localhost:8080/prometheus/config/v1/rules/<rule namespace>
   curl -X DELETE -H 'X-Scope-OrgID: <tenant>' http://localhost:3100/loki/api/v1/rules/<rule namespace>
   ```

   A cluster that still runs Alloy writes its rules again, so stop it first.

2. **Its config of its own,** when it has one: delete `kubernetes/<observability-cluster>/apps/lgtm/alertmanager/<tenant>.yaml`. While the file is there, the tenant stays.
3. **Its derived files:** once the cluster's files are out of the project, its `telemetry.signals` is `[]`, or an outside writer's config is deleted (2), `autark8s cluster sync <observability-cluster> --files-only` takes the tenant out of the derived files, and says that it leaves. The observability cluster itself always stays a tenant.
4. **Its line in the ingest's password file:** `sops edit kubernetes/<observability-cluster>/apps/lgtm/ingest-htpasswd.sops.yaml`, and take out the line that starts with `<tenant>:`. Until then its password is accepted.
5. **Its Slack webhook:** `autark8s observability slack remove <tenant>` takes it out. Run the sync it names before you push. The sync names a webhook that is no tenant's.

Check as in [step 4](#4-check-commit-and-push), commit and push. Within a few minutes Grafana no longer lists the tenant.
