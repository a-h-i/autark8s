# Adding an app

- **The goal:** an app runs on a cluster from this repo, reachable by the people or machines that use it, and by nothing else.
- **Triggered by:** something new to run: a product of yours, or a third-party tool.

Run every command from the repo root. If a result is not what a step says, stop and ask for help in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions). Never attach a secret there.

Two kinds of statement are on this page. A **rule** is enforced, by a check or by the cluster, and the step names what enforces it. A **convention** is how this repo's own apps are laid out: nothing checks it, and following it keeps your app readable beside the others.

## 1. Settle what is hard to change

Decide these first. Each is cheap now and costly once the app has data or users.

- **Its name.** By convention it is also its namespace and its folder: one app, one namespace, named after the app.
- **The cluster or clusters** that run it.
- **Its hostname,** if people or machines outside the cluster reach it. An app's name is free: `foo.example.com`, or a domain of its own ([the naming convention](../../design/ingress.md#5-names)).
- **What it needs:** a database or a cache, disk, secrets, and which hosts outside the cluster it calls.

## 2. What it shares with other apps

An operator outlives every app that uses it, so it isn't part of an app.

- **A platform operator** (such as CloudNativePG for PostgreSQL) comes from the read-only platform artifact under `kubernetes/autark8s/`, with its own namespace and every policy that comes from using it: its webhook, its reach to the API server, and both sides of its reach to the instances it manages, in whatever namespace they are.
  Run `autark8s cluster component add --help` to list available components. For each cluster from step 1 that needs the operator, run `autark8s cluster component add <cluster> infra:<operator>` if it is missing. The command adds the component's entries to each relevant layer's `kustomization.yaml`. For example, `infra:cloudnative-pg` adds entries to both `controllers` and `configs`.
- **An operator you run yourself** (such as `valkey-operator`) lives in your project's own folder—`kubernetes/controllers/<operator>/` when several clusters share it, or `kubernetes/<cluster>/controllers/<operator>/` for one cluster—distinct from `kubernetes/autark8s/`, which is the read-only platform artifact Flux fetches.
- Flux applies the infrastructure layers before the apps, so an operator's resource kinds exist before your app uses them.
- **A service two apps share,** such as one database server for both, is an app of its own, with its own folder and namespace. It is not part of either.

## 3. The base

The base is your app's manifests, the same for every cluster, in a project-local folder such as `kubernetes/apps/<app>/` (distinct from the read-only platform artifact at `kubernetes/autark8s/apps/`). For an app that runs on one cluster only, its manifests can sit directly in `kubernetes/<cluster>/apps/<app>/` instead (as `valkey` does in `examples/reference/kubernetes/production/apps/valkey/` in the platform repository).

```text
kubernetes/apps/<app>/
  kustomization.yaml    lists everything below
  namespace.yaml
  <workload>/           one folder per workload you write: its Deployment or StatefulSet,
                        its Service, and the policies that let traffic into it
  db-postgres/          a service only this app uses: the instance, not its operator
  cache-valkey/
  listeners/ routes/    only for an app that is exposed (step 5)
```

- **Two examples** in the autark8s platform repository (mounted read-only at `kubernetes/autark8s/apps/` by Flux): `kubernetes/apps/radar/` is a small app in one flat folder, and `kubernetes/apps/forgejo/` is a chart whose database is in the project's own folder, as in the reference project's [`db-postgres/`](../../examples/reference/kubernetes/production/apps/forgejo/db-postgres/).
- **A service only this app uses** is a subfolder of the app, named after its role and then its technology (`db-postgres`, `cache-valkey`). It is created, upgraded and removed with the app.
  - **A database is backed up from the start.** Its volume is on one node's disk ([why](../../design/storage/topolvm.md#1-why-local-volumes-and-what-they-cost)), so the copy that survives a lost host is the one in an object store. In Forgejo's `db-postgres/`, the `ObjectStore` and the `ScheduledBackup` sit beside the `Cluster`, which archives its write-ahead log through the Barman Cloud plugin.
  - **In a base of your own that several clusters share, the base says how and the cluster says where.** In the cluster's folder: a patch with the bucket and its endpoint, the credential as a secret (step 7), and the policy that lets the database's pods reach the object store's host.
  - **A starter app's database is the project's,** not part of the base autark8s ships ([how we ship apps](../../design/apps.md)): `autark8s cluster component add` writes it into `kubernetes/<cluster>/apps/<app>/db-postgres/`, at the version the CLI carries, and it is yours from then on.
- **A third-party chart** is a `HelmRelease` with its source beside it. Pin the chart's version.
  - Render it before you write its values, to see the labels, ports and Services it makes: `helm template <name> <chart> --version <version> -f <your values>`. The policies and the route name them.
- **Rule: no encrypted file in a base.** No cluster's key applies there, and the `sops-placement` check fails on one. Secrets come in step 7.

### The namespace

`namespace.yaml` names the namespace after the app. Its labels switch on what the app needs, and each one is a rule the cluster enforces:

| Label                                            | Add it when                                                                                                                                                                                                                                                                  |
| ------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `pod-security.kubernetes.io/enforce: restricted` | Always, unless a pod truly needs more. Kubernetes then refuses a pod that runs as root or asks for privileges. Most charts need their security context set in values to pass: `kubernetes/apps/forgejo/helmrelease.yaml` in the platform repository shows the four settings. |
| `autark8s.org/gateway-attach: "true"`            | The app is exposed through the Gateway (step 5).                                                                                                                                                                                                                             |
| `autark8s.org/api-server-access: "true"`         | A pod calls the Kubernetes API. Most apps don't.                                                                                                                                                                                                                             |

### Labels on what you write

A convention, from Kubernetes' recommended labels: `app.kubernetes.io/name`, `component` and `part-of`, on the workloads you write and not on what a chart or an operator creates. Select on them in the app's Services and policies. [The labelling convention](../../design/labelling-convention.md#apps) gives each one's value.

## 4. Network policy

**Rule:** a pod sends and receives nothing that a policy doesn't allow. The cluster enforces it, so an app with no policies starts and then reaches nothing.

Every pod already has, from the platform:

- DNS;
- the node's health checks;
- the API server, only in a namespace with the label from step 3.

Everything else is yours to allow, beside the workload it concerns:

- **Between two pods, both sides.** The caller needs an egress allow and the receiver an ingress allow, each selecting the other. This also holds inside one namespace: the backend's egress to the database, and the database's ingress from the backend.
- **A pod an operator manages** also needs the operator, and often the API server. Those allows come with the operator (step 2), for every instance in any namespace. The app writes only who may reach its instance.
- **A host outside the cluster,** by name and port, as a `CiliumNetworkPolicy` with `toFQDNs`. `examples/reference/kubernetes/observability/apps/lgtm/object-storage-egress.yaml` in the platform repository is an example.
- **Or open a whole namespace to itself,** when an app's pods all talk to each other and listing every pair adds nothing. One policy covers both sides of every connection inside it:

  ```yaml
  apiVersion: networking.k8s.io/v1
  kind: NetworkPolicy
  metadata:
    name: <app>-internal
    namespace: <app>
  spec:
    podSelector: {}
    policyTypes: [Ingress, Egress]
    ingress:
      - from:
          - podSelector: {}
    egress:
      - to:
          - podSelector: {}
  ```

  - **Between two namespaces** the same works with a `namespaceSelector` on `kubernetes.io/metadata.name`. Each namespace still needs its own policy naming the other: one for the egress, one for the ingress.
  - The cost: any pod that lands in the namespace can reach every other one, on any port. Per-pair allows are worth their length where one pod is more exposed than the rest, such as the backend the Gateway reaches.

- Use a Kubernetes `NetworkPolicy` unless you need a host name or a cluster-wide rule ([which kind, and why](../../design/networking/network-policies.md)).

## 5. Exposing it

Skip this for an app nothing outside the cluster calls. The cluster must run the Gateway: its `kubernetes/<cluster>/configs/` lists `gateway`.

The app brings all of these, in its own namespace. `kubernetes/apps/radar/` in the platform repository (mounted at `kubernetes/autark8s/apps/radar/` by Flux) has each one as a file to copy from.

1. **A `Certificate`** for the hostname, from the issuer `letsencrypt-dns01`.
2. **A `ListenerSet`** with an HTTPS listener for the hostname, using that certificate, attached to the Gateway `public`.
3. **An `HTTPRoute`** from that listener to the app's Service.
4. **The label `autark8s.org/gateway-backend: "true"`** on the backend's pods and in its Service's selector.
   - A chart takes the pod label through its values, under whatever key it has for pod labels. Its Service's selector is fixed by the chart, so add the label there with a post-renderer patch in the `HelmRelease`, as Radar's and Forgejo's do.
5. **A `NetworkPolicy`** that lets the Gateway's proxies into those pods, on the Service's target port only.

The cluster enforces the namespace label, the backend label and the policy ([the rules](../../design/ingress.md#1-the-rules)). Two ListenerSets must not claim one hostname: the older one is served, and the other says so only in its status.

**Where the hostname is written.** A name the platform's settings can build, such as `<app>.${CLUSTER_NAME}.${DNS_DOMAIN}`, goes in the base. A name of the app's own differs per cluster, so the base leaves it out and each cluster's folder sets it (step 7).

**A hostname outside the cluster's own domain:** as shipped, the cluster writes only the names in its own zone, `<cluster>.<dns.infra.zone>`, and in the app zones it names. For another name, state its zone, and `autark8s cluster sync` renders the rest. The `production` cluster does, for `git.apps.example.com`:

- **The zone** in `dns.zones` of `autark8s.yaml`, with its provider, and the cluster's `dns.app_zones` in `topology/clusters/<cluster>.yaml` naming it. external-dns's domain filter, the bridge's zones and the issuer's solver all come from that one statement, so no patch is written ([DNS](../project/dns.md)).
- **The writer's credential** for the zone's provider, in `kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml`, made with `autark8s secret new`. Where the provider takes a writer identity (an object ID, an ARN, an email), name it in the cluster's `dns.writers.<provider>`; sync grants it the zone. `rfc2136` takes none.
- **When the zone sits at another DNS provider,** add that provider under `dns.providers` with its own credentials and name it in the zone's `provider`. Sync renders a second external-dns and a second solver for it, with an owner ID of its own, so the two don't claim each other's records.

## 6. Disk

A workload that keeps data claims a volume from one of the cluster's StorageClasses. List them from the file `autark8s cluster sync` writes (or run `kubectl get storageclass` against the cluster):

```sh
yq -N 'select(.kind == "StorageClass") | .metadata.name' kubernetes/<cluster>/controllers/generated/storage-classes.yaml
```

- Name the class in the claim. A class's name says what it is: `nvme-encrypted`, `ssd-raid1`.
- A volume lives on one node's disk, so its pod always runs on that node. Data that must survive a host is replicated by the app or the operator, not by the volume.
- Clusters can have different classes. Set the class in each cluster's folder (step 7) when they differ.

## 7. In each cluster

What differs per cluster, in `kubernetes/<cluster>/apps/<app>/`:

```yaml
# kubernetes/<cluster>/apps/<app>/kustomization.yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../../../apps/<app>
  - <secret>.sops.yaml
patches:
  - path: <workload>-patch.yaml
```

Use `../../../apps/<app>` for your project-local base from step 3; for a single-cluster app, list its own manifests directly in this folder instead. `../../../autark8s/apps/<app>` is only for an app shipped in the read-only platform artifact.

1. **Patches** for what this cluster chooses: sizes, replicas, a storage class. [Which tool for which difference](../../design/settings-and-configuration.md#2-which-tool-for-which-difference) covers the other cases.
   - **The app's own hostname** is such a patch: on its `Certificate`, its `ListenerSet` and whatever setting tells the app its own address. `examples/reference/kubernetes/production/apps/forgejo/` in the platform repository shows all three.
   - **A list in a custom resource is replaced whole by a merge patch.** A patch file that sets only a listener's `hostname` drops its port and protocol. Name the one field instead:

     ```yaml
     patches:
       - target: { kind: ListenerSet, name: <app>-listeners }
         patch: |
           - { op: add, path: /spec/listeners/0/hostname, value: <hostname> }
     ```
2. **Settings every cluster has:** a manifest may use `${CLUSTER_NAME}` and `${DNS_DOMAIN}` (`dns.infra.zone`), which Flux fills in from the cluster's `cluster-vars.yaml`, in your own layer too. **Rule:** the `substitution` check fails on a `${NAME}` that no settings file defines.
3. **Secrets.** Create each file empty and encrypted, then ask for every value in one message:

   ```sh
   autark8s secret new --k8s-secret <app>/<name> kubernetes/<cluster>/apps/<app>/<name>.sops.yaml <key>...
   ```

   Fill each one in with the `sops edit <file>` command the script prints. **Rule:** the `sops-encrypted` check fails while a key has no value, so an unfilled secret can't be pushed.

4. **Switch it on:** add `<app>` to `resources` in `kubernetes/<cluster>/apps/kustomization.yaml`.

## 8. Check, merge, verify

1. **Build it and run the checks:**

   ```sh
   autark8s check --only kustomize
   ```

   This builds every cluster's layers in the merged tree with the pinned platform artifact (`kubernetes/autark8s/`) and validates the rendered manifests. `mise run check` runs every check. Run it before you push.

2. **Preview a project-local app against the cluster.** Reading is fine; this applies nothing:

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   kubectl kustomize kubernetes/<cluster>/apps/<app> | kubectl diff -f -
   ```

   This works when the folder references no `autark8s/` path; the whole `kubernetes/<cluster>/apps` layer needs the merged tree Flux builds (and `autark8s check --only kustomize` validates it statically). Secrets show as encrypted, and `${NAME}` settings as unfilled: Flux decrypts and fills them in when it applies.

3. **Merge to `main`.** That is the deploy: Flux applies it within minutes. One invalid manifest holds up every app in the cluster's `apps` layer, so step 1 matters.
4. **Verify what a user would see.** A green build proves nothing live.
   - `flux get kustomization apps` is ready at the new revision.
   - The app's pods run: `kubectl -n <app> get pods`.
   - Its certificate is ready: `kubectl -n <app> get certificate`.
   - From outside the cluster, its hostname answers, for every kind of user: one who should get in, one who shouldn't, and no sign-in at all.
   - When a pod can't reach something it should: `kubectl -n <app> get events`, then the dropped flows in Hubble, which name the pod and the port a policy is missing for.

## Removing it

Take `<app>` out of `kubernetes/<cluster>/apps/kustomization.yaml` and merge. Flux deletes what it applied, the namespace and its volumes with it: the data is gone unless you copied it first.
