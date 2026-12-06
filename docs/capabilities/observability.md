# Observability

See every cluster's and every host's metrics, logs and traces in one Grafana, with alerts in Slack. One cluster holds the stack; every other cluster, and every host, sends to it.

**Built from:**

- [Mimir](https://grafana.com/oss/mimir/), [Loki](https://grafana.com/oss/loki/) and [Tempo](https://grafana.com/oss/tempo/). They store the metrics, logs and traces, in an object store.
- [Grafana](https://grafana.com/oss/grafana/). It shows them, with the platform's dashboards.
- [Alertmanager](https://prometheus.io/docs/alerting/latest/alertmanager/). It sends the alerts.
- [Alloy](https://grafana.com/docs/alloy/latest/). It collects on every cluster and every host, and sends to the stack.
- [Radar](https://radarhq.io), a web view of a cluster: what is broken, why, and what changed.

**Use it when** you want to know that a cluster or a host is in trouble before the people who use it tell you, and to have one place to look when they do.

**Skip it when** you already run an observability stack you would rather keep. This one has its own storage and its own upkeep.

**You need:**

- [DNS and certificates](dns-and-certificates.md) and volumes (`infra:topolvm`) on the cluster that holds the stack (step 1);
- an S3-compatible object store, with three buckets (step 2);
- an OpenID Connect provider, for signing in to Grafana and Radar (step 3);
- a Slack workspace for the alerts, and a dead man's switch service that notices when they stop (step 4).

## How it works

- **The ingest's name** is `observability.<DNS_DOMAIN>`, with `DNS_DOMAIN` from `kubernetes/settings/dns-vars.yaml` ([DNS and certificates](dns-and-certificates.md)).
- **Tenants:** each cluster is a tenant, named after it, and the hosts share the tenant `hosts`. A tenant has its own alerts and its own Slack channel.
- **Grafana and Radar** answer on `grafana.<cluster>.<DNS_DOMAIN>` and `radar.<cluster>.<DNS_DOMAIN>`, and sign people in through your OpenID Connect provider.

## 1. Add the stack to its cluster

The cluster needs a Gateway with DNS and certificates first ([DNS and certificates](dns-and-certificates.md)), and volumes (`infra:topolvm`).

```sh
autark8s add component <cluster> infra:alloy:write-local
autark8s add component <cluster> app:lgtm
autark8s add component <cluster> app:radar
```

`app:lgtm` writes the stack's folder, `kubernetes/<cluster>/apps/lgtm/`, with a tenant for each cluster the project has at that moment and one for the hosts. It prints every file to add and every value to change; the steps below go through them. [Adding an observability tenant](../runbooks/add-an-observability-tenant.md) covers a cluster that comes later.

Every Secret below is made the same way: `autark8s-secret-skeleton --secret <namespace>/<name> <file> <key>...` writes the file with empty values, and the `sops edit` command it prints fills them in.

## 2. The object store

Any S3-compatible store works. Create one bucket each for Mimir, Loki and Tempo, then:

- **`object-storage.yaml`:** the endpoint (a host name without the scheme, with the buckets at `<bucket>.<endpoint>`), the region and the three buckets.
- **`object-storage-egress.yaml`:** the same endpoint. It is the network policy that lets the three reach the store.
- **The Secret `lgtm/observability-s3`,** in `observability-s3.sops.yaml`, with the keys `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`.

## 3. Sign-in

Grafana and Radar have no password login. Until the settings hold your provider's values, nobody signs in, and Radar does not start without a reachable issuer.

1. In your provider, register two clients, `grafana` and `radar`, with the redirect URIs `https://grafana.<cluster>.<DNS_DOMAIN>/login/generic_oauth` and `https://radar.<cluster>.<DNS_DOMAIN>/auth/callback`. Make every token carry the person's groups in the claim `roles`.
2. In `kubernetes/settings/operator-oidc-vars.yaml`, set the issuer and its host, the two client IDs, and the provider's three endpoints for Grafana. The issuer, the claims and the prefix must equal `talos/oidc.yaml` ([Talos](../project/talos.md#oidcyaml-sign-in-to-the-api-servers)); the `operator-oidc-vars` check holds them equal.
3. Write each client's secret, with the key `client-secret`: the Secret `lgtm/grafana-oidc` in `apps/lgtm/grafana-oidc.sops.yaml`, and `radar/radar-oidc` in `apps/radar/radar-oidc.sops.yaml`.

The group `admin` is Admin in Grafana and `developer` is Viewer; no one else signs in. In the clusters the same two groups are cluster-admin and read-only, and Radar acts as the person ([design/sign-in-and-roles.md](../../design/sign-in-and-roles.md)).

To turn on Grafana's own admin, for example before the provider works, list `grafana-local-admin.yaml` under `patches` in `apps/lgtm/kustomization.yaml`, with the target `kind: ConfigMap` and `name: grafana-settings`. The admin's password is then in the Secret `grafana` of `lgtm`.

## 4. Alert delivery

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

Every other cluster adds the writer and a credential:

```sh
autark8s add component <cluster> infra:alloy:write-remote
autark8s-secret-skeleton --secret alloy/alloy-ingest kubernetes/<cluster>/controllers/alloy/alloy-ingest.sops.yaml username password
```

- `username` is the cluster's name, which the ingest takes as its tenant. `password` is a random one, such as `openssl rand -hex 32`, and its hash goes into `ingest-htpasswd` (above).
- The address needs no setting: Alloy sends to `observability.<DNS_DOMAIN>`.

### The hosts

Ansible reads the address and the password from `ansible/inventory/group_vars/hosts.sops.yaml`, once for every host:

```sh
autark8s-secret-skeleton ansible/inventory/group_vars/hosts.sops.yaml alloy_ingest_url_unencrypted alloy_ingest_password
```

- **`alloy_ingest_url_unencrypted`** is the ingest's address, `https://observability.<DNS_DOMAIN>`. SOPS leaves a key that ends in `_unencrypted` readable, so the address shows in a diff.
- **`alloy_ingest_password`** is the one password all hosts share, for the user `hosts`.
- Change the file with `sops edit`, never in an editor: its integrity check covers the readable value too.

## 7. Dashboards

Grafana shows the dashboards of a repository's `dashboards/` folder. [Connecting Grafana to the dashboards](../runbooks/connect-grafana-to-the-dashboards.md) connects it with a GitHub App.
