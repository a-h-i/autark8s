# Observability

See every cluster's and every host's metrics, logs and traces in one Grafana, with alerts sent where your team looks. One cluster holds the stack; every other cluster, and every host, sends to it.

**Built from:**

- [Mimir](https://grafana.com/oss/mimir/), [Loki](https://grafana.com/oss/loki/) and [Tempo](https://grafana.com/oss/tempo/). They store the metrics, logs and traces, in an object store.
- [Grafana](https://grafana.com/oss/grafana/). It shows them, with the platform's dashboards.
- [Alertmanager](https://prometheus.io/docs/alerting/latest/alertmanager/). It sends the alerts, to Slack by default.
- [Alloy](https://grafana.com/docs/alloy/latest/). It collects on every cluster and every host, and sends to the stack.

**Optional:** [Radar](https://radarhq.io), a web view of a cluster: what is broken, why, and what changed. It reads the stack's metrics, so it runs on the cluster that holds the stack.

**Use it when** you want to know that a cluster or a host is in trouble before the people who use it tell you, and to have one place to look when they do.

**Skip it when** you already run an observability stack you would rather keep. This one has its own storage and its own upkeep.

**You need:**

- [DNS and certificates](dns-and-certificates.md), with the shared Gateway, and volumes, from a [data disk](../project/topology.md) on a node of the cluster that holds the stack (step 1);
- an S3-compatible object store, with three buckets (step 2);
- an OpenID Connect provider, for signing in to Grafana, and Radar if you add it (step 3);
- somewhere to send the alerts, a Slack workspace by default, and a dead man's switch service that notices when they stop (step 4).

## How it works

- **The ingest** is the one address everything sends to. The project states it in `observability.ingest` of `autark8s.yaml` ([Project settings](../project/settings.md#observabilityingest)), and each cluster's Alloy follows from it. The observability cluster's listener and certificate take its host, which has to be a name the cluster writes ([DNS and certificates](dns-and-certificates.md)).
- **Tenants:** each cluster is a tenant, named after it, and the hosts share the tenant `hosts`. A tenant has its own alerts, sent to its own receiver: a Slack channel by default.
- **A tenant may hold 150,000 series,** Mimir's default. Past it, Mimir drops the tenant's new series and the writer sees no error. `MimirTenantNearSeriesLimit` warns at 80% for 15 minutes. A cluster whose pods come and go, such as CI runners, makes new series with each pod. To raise one tenant's limit, add a patch of Mimir's `HelmRelease` to `patches` in the observability cluster's `apps/lgtm/kustomization.yaml`:

  ```yaml
  apiVersion: helm.toolkit.fluxcd.io/v2
  kind: HelmRelease
  metadata:
    name: mimir
    namespace: lgtm
  spec:
    values:
      runtimeConfig:
        overrides:
          <tenant>:
            max_global_series_per_user: 250000
  ```

  Each ingester holds every tenant's series, and Mimir sizes an ingester at about 2.5 GB of memory per 300,000 series. Its request is 2 GiB, with no limit.

- **Grafana**, and Radar if you add it, answer on `grafana.<cluster>.<dns.infra.zone>` and `radar.<cluster>.<dns.infra.zone>`, and sign people in through your OpenID Connect provider. Without `dns.infra.provider`, sync makes no record or certificate for them, so state it ([DNS](../project/dns.md)).

## 1. Add the stack to its cluster

The cluster needs the shared Gateway, `infra:envoy-gateway`, with DNS and certificates first ([DNS and certificates](dns-and-certificates.md)), and volumes, from a data disk on its nodes. The ingest's sign-in runs on the shared Gateway, so a gateway of your own doesn't take its place.

Name the cluster as the project's ingest, then add the stack to it:

```sh
autark8s observability set --cluster <cluster>
autark8s cluster component add <cluster> app:lgtm
```

`observability set` gives the cluster an Alloy that writes to the stores beside it, and gives each other cluster one that sends here as soon as it has its credential (step 6).

Radar is optional. To add it:

```sh
autark8s cluster component add <cluster> app:radar
```

`app:lgtm` writes the stack's folder, `kubernetes/<cluster>/apps/lgtm/`, with a tenant for each cluster the project has at that moment and one for the hosts. It prints every file to add and every value to change; the steps below go through them. [Adding an observability tenant](../runbooks/add-an-observability-tenant.md) covers a cluster that comes later.

Every Secret below is made the same way: `autark8s secret new --k8s-secret <namespace>/<name> <file> <key>...` writes the file with empty values, and the `sops edit` command it prints fills them in.

## 2. The object store

Any S3-compatible store works. Create one bucket each for Mimir, Loki and Tempo, then:

- **`object-storage.yaml`:** the endpoint (a host name without the scheme, with the buckets at `<bucket>.<endpoint>`), the region and the three buckets.
- **`object-storage-egress.yaml`:** the same endpoint. It is the network policy that lets the three reach the store.
- **The Secret `lgtm/observability-s3`,** in `observability-s3.sops.yaml`, with the keys `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`.
- **An object store whose certificate a private CA signed:** name the CA's root in `trust.roots` of `autark8s.yaml` ([Trusted roots](trusted-roots.md)); Mimir, Loki and Tempo read the bundle.

## 3. Sign-in

By default, Grafana and Radar sign people in only through your OpenID Connect provider: until the settings hold its values, nobody signs in, and Radar does not start without a reachable issuer. Grafana's own admin login is there for when the provider isn't, below.

1. In your provider, register a client `grafana`, and `radar` if you added Radar, with the redirect URIs `https://grafana.<cluster>.<dns.infra.zone>/login/generic_oauth` and `https://radar.<cluster>.<dns.infra.zone>/auth/callback`. Make every token carry the person's groups in the claim `roles`.
2. In `kubernetes/settings/operator-oidc-vars.yaml`, set the issuer and its host, the client IDs, and the provider's three endpoints for Grafana. The issuer, the claims and the prefix must equal `talos/oidc.yaml` ([Talos](../project/talos.md#oidcyaml-sign-in-to-the-api-servers)); the `operator-oidc-vars` check holds them equal.
3. Write each client's secret, with the key `client-secret`: the Secret `lgtm/grafana-oidc` in `apps/lgtm/grafana-oidc.sops.yaml`, and for Radar `radar/radar-oidc` in `apps/radar/radar-oidc.sops.yaml`.

Flux's variables don't reach a patch of Grafana's values: its `HelmRelease` opts out of substitution, because Grafana expands the `${...}` in its provisioning files itself. A `${GRAFANA_OIDC_CLIENT_ID}` written in `grafana-patch.yaml` stays as it is, and sign-in then fails on an empty client ID. Write the value out in the patch, or set it as an environment variable in the ConfigMap `grafana-settings`, which is substituted.

The group `admin` is Admin in Grafana and `developer` is Viewer; no one else signs in. In the clusters the same two groups are cluster-admin and read-only, and Radar acts as the person ([design/sign-in-and-roles.md](../../design/sign-in-and-roles.md)).

To turn on Grafana's own admin login, for example before the provider works or when it is down, list `grafana-local-admin.yaml` under `patches` in `apps/lgtm/kustomization.yaml`, with the target `kind: ConfigMap` and `name: grafana-settings`. The admin's password is then in the Secret `grafana` of `lgtm`.

## 4. Alert delivery

- **Where alerts go:** each tenant's routing is a starter file, `apps/lgtm/alertmanager/<tenant>.yaml`, yours to change. It sends to Slack by default; Alertmanager's other receivers, such as email, PagerDuty or a webhook, can take its place there, with the receiver's host in `alertmanager-egress.yaml`.
- **Slack:** each tenant posts to its own incoming webhook. The Secret `lgtm/alertmanager-slack`, in `alertmanager-slack.sops.yaml`, has one key per tenant, with the webhook's URL.
- **The dead man's switch:** the Watchdog alert pings a URL at a service that notifies you when the pings stop, so a silent Alertmanager is noticed. The Secret `lgtm/alertmanager-dead-mans-switch` has the key `url`. Write that URL's host into `alertmanager-egress.yaml`, which lets Alertmanager reach it.

## 5. The ingest's users

The ingest accepts one user per tenant, with the password that tenant's Alloy sends. The Secret `lgtm/ingest-htpasswd` has one key, `.htpasswd`, with one `<user>:{SHA}…` line per user. Envoy Gateway reads no other hash. Make each line without the password touching a file:

```sh
htpasswd -s -n <tenant>
```

It asks for the password and prints the line.

## 6. What sends to the ingest

### The clusters

Every other cluster needs a credential, and runs no Alloy until it has one. Make the file, fill it in with the `sops edit` command it prints, and sync:

```sh
autark8s secret new --k8s-secret alloy/alloy-ingest kubernetes/<cluster>/controllers/alloy/alloy-ingest.sops.yaml username password
autark8s cluster sync <cluster>
```

- `username` is the cluster's name, which the ingest takes as its tenant. `password` is a random one, such as `openssl rand -hex 32`, and its hash goes into `ingest-htpasswd` (above).
- **What it sends** is what its topology file lists in [`telemetry.signals`](../project/topology.md#telemetrysignals-what-a-cluster-sends). `autark8s cluster add` writes `metrics`, `logs` and `audit`; add `traces` for a cluster whose apps send them, with `autark8s cluster signal add <cluster> traces`. `autark8s cluster signal remove` takes a signal out, and `autark8s cluster signal list` shows what each cluster sends, or why it sends nothing.
- **Without its last signal** a cluster runs no Alloy, and its alert rules are no longer synced. On the ingest's own cluster that goes for the hosts' alert rules too.
- **An addition of the cluster's own,** such as a `metrics-drop.alloy`, goes in its `controllers/kustomization.yaml` and applies over what sync writes. Take it out before you take the cluster's Alloy away, and a `traces-drop.alloy` before you remove `traces`: the commands stop and name it. They see a traces filter in a file of the cluster's own; `autark8s check` finds the rest, such as one in a patch.
- **A cluster with a writer of its own** lists the platform's Alloy itself, `../../autark8s/controllers/alloy` and its components, in `controllers/kustomization.yaml`. Sync then writes none for it, and says so.

### The hosts

A host runs Alloy once the project states an ingest. Make the hosts' password, once for all of them, fill it in with the `sops edit` command it prints, and configure each host:

```sh
autark8s secret new ansible/inventory/group_vars/hosts.sops.yaml alloy_ingest_password
autark8s host configure <host>...
```

- **`alloy_ingest_password`** is the one password all hosts share, for the user `hosts`: a random one, such as `openssl rand -hex 32` prints. Its hash goes into `ingest-htpasswd` (above).
- **The address** is the ingest's, and no file of the hosts changes it.
- Change the file with `sops edit`, never in an editor.
- **An ingest whose certificate a private CA signed:** name the CA's root in `trust.roots` of `autark8s.yaml` ([Project settings](../project/settings.md#trustroots)); the host run puts it in each host's trust store, which Alloy reads.

### Another ingest, or none

- **Move it:** `autark8s observability set --cluster <other>` or `--url <url>` shows the old and the new address and writes every cluster's files.
- **Stop sending:** `autark8s observability unset`. Take LGTM out first: its listener needs the ingest's name. The credentials' files and the hosts' password stay in the project. A host goes on sending until `autark8s host configure` runs on it, which stops its Alloy.

Each command ends with what is left for you, such as the hosts to configure.

## 7. Dashboards

Grafana shows the dashboards of a repository's `dashboards/` folder. [The Project dashboards page](../project/dashboards.md) explains how dashboards follow the project's release and how Grafana syncs them from your project repository.
