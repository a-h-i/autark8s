# Observability

See every cluster's and every host's metrics, logs and traces in one Grafana, with alerts sent where your team looks. One cluster holds the stack; every other cluster, and every host, sends to it.

**Built from:**

- [Mimir](https://grafana.com/oss/mimir/), [Loki](https://grafana.com/oss/loki/) and [Tempo](https://grafana.com/oss/tempo/). They store the metrics, logs and traces, in an object store.
- [Grafana](https://grafana.com/oss/grafana/). It shows them, with the platform's dashboards.
- [Alertmanager](https://prometheus.io/docs/alerting/latest/alertmanager/). It sends the alerts where you say, with Slack built in.
- [Alloy](https://grafana.com/docs/alloy/latest/). It collects on every cluster and every host, and sends to the stack.

**Optional:** [Radar](https://radarhq.io), a web view of a cluster: what is broken, why, and what changed. It reads the stack's metrics, so it runs on the cluster that holds the stack.

**Use it when** you want to know that a cluster or a host is in trouble before the people who use it tell you, and to have one place to look when they do.

**Skip it when** you already run an observability stack you would rather keep. This one has its own storage and its own upkeep.

**You need:**

- [DNS and certificates](dns-and-certificates.md), with the shared Gateway, and volumes, from a [data disk](../project/topology.md) on a node of the cluster that holds the stack (step 1);
- an S3-compatible object store, with three buckets (step 2);
- an OpenID Connect provider, for signing in to Grafana, and Radar if you add it (step 3);
- a dead man's switch service that notices when the alerts stop, and, to be sent them, somewhere they can go: Slack is built in and optional (step 4).

## How it works

- **The ingest** is the one address everything sends to. The project states it in `observability.ingest` of `autark8s.yaml` ([Project settings](../project/settings.md#observabilityingest)), and each cluster's Alloy follows from it. The observability cluster's listener and certificate take its host, which has to be a name the cluster writes ([DNS and certificates](dns-and-certificates.md)).
- **Tenants:** each cluster is a tenant, named after it, and the hosts share the tenant `hosts`. A tenant has its own alerts, sent to its own receiver once you give it one, such as a Slack channel.
- **While the ingest is down, logs wait.** The Alloy of a cluster or a host holds the lines it has read, tries again until the ingest answers, however long that takes, and then reads on. It can be about five minutes between two tries, and a backlog takes time to send. Some lines are still lost:
  - those Alloy holds when it restarts, with its node or host for example;
  - those that are gone from the node or host before Alloy gets to them, such as a busy pod's when its log file is rotated twice in the outage;
  - those the ingest refuses, for a wrong password for example. They are not sent again.
- **A writer the ingest does not know yet loses what it sends.** The ingest refuses a password it does not have, and Alloy does not send refused telemetry again: the logs, the audit log among them, the metrics and the traces of that time are gone. It happens to a new cluster, and to a cluster's first signal, when its Alloy starts before Flux in the observability cluster has applied the password. So for a new cluster, sync, commit and push first, and start it once the observability cluster has the change ([Adding an observability tenant](../runbooks/add-an-observability-tenant.md#4-check-commit-and-push)).
- **A tenant over its limit of active log streams stops the logs of whole nodes.** Loki takes 5,000 streams per tenant by default, and refuses new ones past it. A node or host that sends one waits, with all its logs but the audit log, until the tenant is under the limit. The first lines of a new stream can be lost, as Loki sometimes accepts them and then discards them.
  - **What counts:** a stream is one set of labels, such as those of a pod's container or of a host's systemd unit. A container that restarts writes a new log file, which is a new stream. A stream counts until it has had no line for about 30 minutes. A cluster whose pods come and go, such as CI runners, adds some with each pod, and all hosts share one tenant.
  - **The alerts:** `LokiTenantNearStreamLimit` warns after 15 minutes above 80%, and names the tenant. A tenant that fills up faster reaches the limit first. `AlloyLogsStopped` tells of a writer that has stopped.
  - **To raise one tenant's limit,** add a patch of Loki's `HelmRelease` to `patches` in the observability cluster's `apps/lgtm/kustomization.yaml`:

    ```yaml
    apiVersion: helm.toolkit.fluxcd.io/v2
    kind: HelmRelease
    metadata:
      name: loki
      namespace: lgtm
    spec:
      values:
        loki:
          runtimeConfig:
            overrides:
              <tenant>:
                max_global_streams_per_user: 10000
    ```

- **The audit log has a queue of its own,** the API server's on a control plane and SELinux's on a host, so it goes on while other logs wait. It still stops in two cases, and what is rotated away meanwhile is lost:
  - while the ingest is down, as all logs do;
  - while the tenant is over its limit, if the audit log is itself a new stream to Loki: that of a new control plane or host, or one that sent nothing for about half an hour.
- **How long each signal is kept** is stated in the project, for the clusters, for the hosts and for one cluster: [`observability.retention`](../project/settings.md#observabilityretention). `autark8s observability retention set` changes it, the sync it names writes it for the stores, and `autark8s observability retention list` shows it for every tenant.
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

## 1. Name the cluster that holds the stack

The cluster needs the shared Gateway, `infra:envoy-gateway`, with DNS and certificates first ([DNS and certificates](dns-and-certificates.md)), and volumes, from a data disk on its nodes. The ingest's sign-in runs on the shared Gateway, so a gateway of your own doesn't take its place.

Name the cluster as the project's ingest:

```sh
autark8s observability set --cluster <cluster>
```

It changes `autark8s.yaml` alone, and ends with the syncs to run, in their order. Start with this cluster's:

```sh
autark8s cluster sync <cluster>
```

It writes the stack's folders, `kubernetes/<cluster>/apps/lgtm/` and `kubernetes/<cluster>/configs/platform-monitoring/lgtm/`, makes the password of the hosts, and names each thing the stack still waits for. Steps 2 to 4 go through them. Then sync again, and the stack is listed, with the cluster's own Alloy, which writes to the stores beside it.

Sync each other cluster that `observability set` named. Each gets an Alloy that sends here, with a password the sync makes (step 6). Only then commit and push, and Flux brings it all up. Configure the hosts last.

**The stack waits for:**

- the shared Gateway;
- every file that `apps/lgtm/kustomization.yaml` and `configs/platform-monitoring/lgtm/kustomization.yaml` name. A line you take out is not waited for, such as the dead man's switch's or Grafana's client secret;
- a value for every key of the Secrets among them;
- your object store in place of the starter's example: the endpoint and buckets in `object-storage.yaml`, and the endpoint in `object-storage-egress.yaml`. `S3_REGION` is not checked: set it yourself;
- the list of the ingest's users, which sync makes (step 5);
- another cluster of the project to stop listing an LGTM. A project runs one at a time, and nothing takes the old one out for you.

While it waits, the cluster's other apps are untouched, and `autark8s check` prints the same lines and does not fail for waiting once the starter folders exist, also after you edit them. Before the first sync (such as after updating from an older release or hand-editing `autark8s.yaml`), `cluster-files` fails on the files sync would create. `autark8s check` fails on an empty value in a Secret, as always. A file you wrote is never written over. A line `lgtm` you take out comes back at the next sync: to run no stack there, state another ingest or none.

**What the project's files can't show is not waited for,** and the stack's pods then wait or fail in the cluster: that the buckets exist, that the cluster has a default StorageClass and room on its data disk, and that sign-in works.

**A stack that is not the platform's,** also one on a cluster of the project, is stated by its address: `autark8s observability set --url <address>`. You then put in each writer's password by hand (step 6).

Radar is optional, and needs the stack listed. To add it:

```sh
autark8s cluster component add <cluster> app:radar
```

The tenants are derived in `apps/lgtm/generated/`: the cluster itself, each cluster that sends signals, and the hosts, each with an Alertmanager config and its place in Grafana. Every command that writes a cluster's files keeps that folder in line, so a cluster that comes later needs no edit here. [Adding an observability tenant](../runbooks/add-an-observability-tenant.md) has the rest of its setup, a writer from another project, and what to do when a tenant goes.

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
2. In `kubernetes/settings/operator-oidc-vars.yaml`, set the issuer (`OIDC_ISSUER_URL`), its host name (`OIDC_HOST`) and its port (`OIDC_HOST_PORT`, `443` when absent), the client IDs, and the provider's three endpoints for Grafana. The issuer, the claims and the prefix must equal `talos/oidc.yaml` ([Talos](../project/talos.md#oidcyaml-sign-in-to-the-api-servers)); the `operator-oidc-vars` check holds them equal, and holds `OIDC_HOST` and `OIDC_HOST_PORT` equal to the host and port of `OIDC_ISSUER_URL`.
3. Write each client's secret, with the key `client-secret`: the Secret `lgtm/grafana-oidc` in `apps/lgtm/grafana-oidc.sops.yaml`, and for Radar `radar/radar-oidc` in `apps/radar/radar-oidc.sops.yaml`.

Flux's variables don't reach a patch of Grafana's values: its `HelmRelease` opts out of substitution, because Grafana expands the `${...}` in its provisioning files itself. A `${GRAFANA_OIDC_CLIENT_ID}` written in a patch of your own stays as it is, and sign-in then fails on an empty client ID. Write the value out in the patch, or set it as an environment variable in the ConfigMap `grafana-settings`, which is substituted.

The group `admin` is Admin in Grafana and `developer` is Viewer; no one else signs in. In the clusters the same two groups are cluster-admin and read-only, and Radar acts as the person ([design/sign-in-and-roles.md](../../design/sign-in-and-roles.md)).

To turn on Grafana's own admin login, for example before the provider works or when it is down, list `grafana-local-admin.yaml` under `patches` in `apps/lgtm/kustomization.yaml`, with the target `kind: ConfigMap` and `name: grafana-settings`. The admin's password is then in the Secret `grafana` of `lgtm`.

## 4. Alert delivery

- **With no destination, alerts show in Grafana and are sent nowhere.** That is how each tenant starts.
- **Slack:** each tenant posts to its own incoming webhook. Once the cluster runs LGTM, give the tenants you want to hear from a place for theirs, fill each in with the `sops edit` the command prints, and sync:

  ```sh
  autark8s observability slack add <tenant>...
  sops edit kubernetes/<cluster>/apps/lgtm/alertmanager-slack.sops.yaml
  autark8s cluster sync <cluster>
  ```

  The webhooks are in the Secret `lgtm/alertmanager-slack`, a key per tenant. A tenant's alerts go to Slack once its key has a value and a sync has followed; while the key is there and empty, `autark8s check` fails and names it. A tenant with no key fails nothing. `autark8s observability slack list` shows who sends to Slack, and `autark8s observability slack remove <tenant>...` stops it. After `slack remove`, sync before you push: a tenant whose webhook is gone has no Alertmanager until the sync is pushed. Listing, making the file and taking out its last webhook need no age key; any other change needs an admin's.

- **Anything else:** a file `apps/lgtm/alertmanager/<tenant>.yaml` is that tenant's own config, and takes the place of the derived one. Alertmanager's other receivers, such as email, PagerDuty or a webhook, go there, with the receiver's host in `alertmanager-egress.yaml`. Copy `generated/alertmanager/<tenant>.yaml` to start from, and sync after a change. The ingest cluster's own config must keep the route of `Watchdog`.
- **The dead man's switch:** the Watchdog alert pings a URL at a service that notifies you when the pings stop, so a silent Alertmanager is noticed. The Secret `lgtm/alertmanager-dead-mans-switch` has the key `url`. Write that URL's host into `alertmanager-egress.yaml`, which lets Alertmanager reach it.

## 5. The ingest's users

The ingest accepts one user per tenant, with the password that tenant's Alloy sends. The commands that set a writer up make its password and its user, so there is nothing to do here for this project's clusters and hosts:

- **The list** is the Secret `lgtm/ingest-htpasswd`, in `ingest-htpasswd.sops.yaml`: one `<user>:{SHA}…` line per user. Envoy Gateway reads no other hash. The sync that lists the stack makes it from the passwords there are; with none yet, the stack waits for the first.
- **Changing it needs an admin's key.** A command without one that made a password says so, and `autark8s cluster sync <cluster>` of the ingest's cluster brings in every writer.
- **The list follows the writer's file.** To change a password, put a random one there with `sops edit`, such as `openssl rand -hex 32` prints, and sync the ingest's cluster. Never one you thought up: the list holds a fast, unsalted hash, which gives such a password away to whoever reads the list.
- **A line a person added stays,** such as one for a writer from another project. Make it with `htpasswd -s -n <tenant>`, which asks for the password, a random one too, and prints the line.
- **A cluster that is gone keeps its line,** and its password is accepted until you take the line out ([Remove a tenant](../runbooks/add-an-observability-tenant.md#remove-a-tenant)).

## 6. What sends to the ingest

### The clusters

Every other cluster sends with a credential, `controllers/alloy/alloy-ingest.sops.yaml` in its folder. `autark8s cluster add` and `cluster sync` make it when it is missing or empty:

```sh
autark8s cluster sync <cluster>
```

- **The user** is the cluster's name, which the ingest takes as its tenant, and the password is random. A password that is there is kept.
- **A credential with another user** is left alone, and so is that user's line in the list. Its alerts are the tenant's of that user. When that is no tenant yet, neither a cluster that sends signals nor `hosts`, it needs a config of its own, `apps/lgtm/alertmanager/<user>.yaml`, and the sync says so. When another writer has the same user, a command that would replace the line stops, changes nothing and names both files: give each its own user.
- **For an ingest outside the project** the password comes from whoever runs it, and the cluster runs no Alloy until you put it in. Make the file, fill it in with the `sops edit` command it prints, and sync:

  ```sh
  autark8s secret new --k8s-secret alloy/alloy-ingest kubernetes/<cluster>/controllers/alloy/alloy-ingest.sops.yaml username password
  autark8s cluster sync <cluster>
  ```

- **`autark8s check` fails** on a cluster that sends to the project's own ingest and has no password.
- **No cluster is named `hosts` or `clusters`,** two of the [reserved names](../project/topology.md): the one is the user of all hosts, the other every cluster in `autark8s observability retention`.
- **What it sends** is what its topology file lists in [`telemetry.signals`](../project/topology.md#telemetrysignals-what-a-cluster-sends). `autark8s cluster add` writes `metrics`, `logs` and `audit`; add `traces` for a cluster whose apps send them, with `autark8s cluster signal add <cluster> traces`. `autark8s cluster signal remove` takes a signal out. Both change the topology file alone: run `autark8s cluster sync <cluster> --files-only` after them, then commit and push. `autark8s cluster signal list` shows what each cluster sends, or why it sends nothing.
- **Without its last signal** a cluster runs no Alloy, its alert rules are no longer synced, and it is no tenant any more. On the ingest's own cluster that goes for the hosts' alert rules too.
- **An addition of the cluster's own,** such as a `metrics-drop.alloy`, goes in its `controllers/kustomization.yaml` and applies over what sync writes. Take it out before you take the cluster's Alloy away, and a `traces-drop.alloy` before you remove `traces`: the commands stop and name it. They see a traces filter in a file of the cluster's own; `autark8s check` finds the rest, such as one in a patch.
- **A cluster with a writer of its own** lists the platform's Alloy itself, `../../autark8s/controllers/alloy` and its components, in `controllers/kustomization.yaml`. Sync then writes none for it, and says so.

### The hosts

A host runs Alloy once the project states an ingest. Configure each host:

```sh
autark8s host configure <host>...
```

- **`alloy_ingest_password`,** in `ansible/inventory/group_vars/hosts.sops.yaml`, is the one password all hosts share, for the user `hosts`. The sync of the ingest's cluster makes it when there is none, and so do `host install` and `host configure`. Commit and push it with the ingest's list before you configure the hosts: the ingest refuses them until Flux has applied the list.
- **For an ingest outside the project** you put in the password you were given: `autark8s secret new ansible/inventory/group_vars/hosts.sops.yaml alloy_ingest_password`, then the `sops edit` command it prints. `host install` and `host configure` stop until it is there.
- **The address** is the ingest's.
- Change the file with `sops edit`, never in an editor.
- **An ingest whose certificate a private CA signed:** name the CA's root in `trust.roots` of `autark8s.yaml` ([Project settings](../project/settings.md#trustroots)); the host run puts it in each host's trust store, which Alloy reads.

### Another ingest, or none

- **Move it:** `autark8s observability set --cluster <other>` or `--url <url>` shows the old and the new address, and changes `autark8s.yaml` alone. Before it asks, it names every password the new address will be sent. Whoever runs that address can read them: replace one it is not to have before you push.
- **Stop sending:** `autark8s observability unset`, which changes `autark8s.yaml` alone too. Take LGTM out first: its listener needs the ingest's name. The credentials' files and the hosts' password stay in the project. A host goes on sending until `autark8s host configure` runs on it, which stops its Alloy.

Each command ends with the steps that carry it out: run every `autark8s cluster sync` it names, commit and push once, and then configure the hosts. Until you have pushed, each cluster sends as before.

## Where to go next

- [Dashboards](../project/dashboards.md): how dashboards in a repository's `dashboards/` folder follow the project's release and how Grafana syncs them from your project repository.
