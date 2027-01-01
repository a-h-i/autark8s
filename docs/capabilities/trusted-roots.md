# Trusted roots

Let your clusters reach services whose certificates come from your own CA: a company CA, or a setup with no public names. You name the CA's root once, and the hosts, the nodes and the platform's apps trust it beside the public roots they already trust.

**Built from:**

- [Talos Linux](https://www.talos.dev)'s trusted roots, which a node's image pulls and its API server read.
- [trust-manager](https://cert-manager.io/docs/trust/trust-manager/), from the cert-manager project. It writes one bundle, the public roots and yours, into every namespace, as a ConfigMap and as a Secret.

**Use it when** an object store, a registry or a sign-in issuer that your clusters reach has a certificate your own CA signed.

**Skip it when** everything your clusters reach has a certificate from a public CA. A project that sets no `trust.roots` runs no trust-manager, and its apps keep their own roots. For a private ACME server, `cert-manager` takes its CA roots directly on the issuer via [`certificates.issuers.<name>.acme.ca_roots`](../project/settings.md#certificatesissuers), without deploying trust-manager.

**You need:** the root certificate of your CA, as a PEM file, in the project. Never its key.

## What trusts the root

| What                                                      | How                                                                                                                          |
| --------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| Every host: Alloy's sending included                      | its trust store, from the next `autark8s host configure` ([hosts](../project/hosts.md#host-configure))                       |
| Every node: its image pulls, and the API server's sign-in | Talos adds the root to the node's own ([Talos](../project/talos.md#trusted-roots))                                           |
| Loki, Mimir and Tempo, writing to their object store      | They read the bundle                                                                                                         |
| OpenBao's daily snapshot, uploading to its object store   | The upload reads the bundle                                                                                                  |
| The etcd snapshot job, uploading to its object store      | The upload reads the bundle                                                                                                  |
| Postgres backups: WAL and base backups                    | An object store with the trusted roots' label names the bundle's Secret as its endpoint CA (not yet tried on a live cluster) |
| Your own apps, if you point them at the bundle            | [Your own apps](#your-own-apps)                                                                                              |

Not yet: Grafana's and Radar's sign-in, Alloy on a cluster, Flux's artifact and image controllers (`source-controller`, and `image-reflector-controller` and `image-automation-controller` when enabled), and Zot's pull-through registry sync. Each keeps its own roots, so it cannot reach a party behind your root. (Node image pulls themselves trust the root through Talos.)

## How it works

When `autark8s.yaml` sets `trust.roots`, `autark8s cluster sync` writes it into the cluster's `controllers/generated/` folder, lists trust-manager there, and lists the patches that point the platform's apps and labelled Postgres stores at the bundle in the cluster's `controllers/kustomization.yaml` and `apps/kustomization.yaml`. Taking `trust.roots` away takes all of that out again. Roots named only in `certificates.issuers.<name>.acme.ca_roots` go into `ClusterIssuer.spec.acme.caBundle` instead and do not deploy trust-manager. How and why: [design/trusted-roots.md](../../design/trusted-roots.md).

- **The bundle holds the public roots too,** because an app given a CA file trusts that file alone. They come with trust-manager's chart, so a public CA removed upstream leaves the bundle only when a release updates the chart.
- **Loki, Mimir, Tempo, both snapshot jobs and Postgres wait for the bundle.** Their pods mount it (every Mimir pod does, Kafka and the rollout operator excepted), so a pod that starts before trust-manager has written the bundle into its namespace stays in `ContainerCreating` or `Init`, and starts once it is there.
- **A pod that already fails against your store needs one delete.** If Loki, Mimir or Tempo was crash-looping with `x509: certificate signed by unknown authority`, its rollout waits on the broken pod. Once Flux has applied the change, delete those pods, and the new ones start with the bundle:

  ```sh
  kubectl -n lgtm get pods --no-headers | awk '$3 == "CrashLoopBackOff" || $3 == "Error" {print $1}' | xargs -r kubectl -n lgtm delete pod
  ```

- **A Postgres cluster that already runs needs a rolling restart.** The backup plugin mounts the bundle into an instance's pod only when it makes the pod, so until then WAL archiving and backups keep failing with `CERTIFICATE_VERIFY_FAILED`. Once Flux has applied the change, restart each database whose store takes the bundle, one instance at a time. For Forgejo's:

  ```sh
  kubectl -n forgejo annotate clusters.postgresql.cnpg.io db-postgres kubectl.kubernetes.io/restartedAt="$(date -u +%FT%TZ)" --overwrite
  ```

  `kubectl -n forgejo get clusters.postgresql.cnpg.io` then shows `Cluster in healthy state`. Another database takes the same restart, with its namespace and name.

- **The label gives a Postgres object store the bundle** (not yet tried on a live cluster). While the project names a root, an `ObjectStore` with the label `autark8s.org/trust-roots: "true"` names the bundle's Secret as its `endpointCA`, and trusts the bundle alone. That replaces an `endpointCA` written on it.
  - **The label works only in the cluster's `apps` or `controllers` layer,** where `cluster sync` lists the patches. A store deployed by another Flux Kustomization sets `endpointCA` itself.
  - **Forgejo's store has the label,** in your `db-postgres/objectstore.yaml`. To set an `endpointCA` of your own, remove the label; to have both, name your CA in `trust.roots`.

- **trust-manager can read every Secret.** Writing the bundle as a Secret needs it: on a cluster whose project names a root, trust-manager reads every Secret, and may create, change or delete only Secrets named `autark8s-trust-roots`. A cluster that names no root runs no trust-manager.
- **trust-manager's webhook checks a Bundle only when it can be reached.** Its failure policy is `Ignore`, so a Bundle goes through while trust-manager is down or its network policy is missing, and Flux keeps applying the controllers layer, the fix included. That is safe because the one Bundle is the platform's, which the checks build before a release. A Bundle that trust-manager cannot use shows why in `kubectl get bundle autark8s-trust-roots`.

## Steps

1. Put the root in the project, such as `trust/company-root.pem`, and name it in `autark8s.yaml`, as [Project settings](../project/settings.md#trustroots) says:

   ```yaml
   trust:
     roots:
       - trust/company-root.pem
   ```

2. Write each cluster's files, then commit and push them:

   ```sh
   autark8s cluster sync <cluster> --files-only
   ```

   It says `this adds trust-manager to <cluster>`, and changes `controllers/generated/`, `controllers/kustomization.yaml` and `apps/kustomization.yaml`.

3. Once Flux has applied them, check that the bundle is there, with your root in it:

   ```sh
   kubectl -n lgtm get configmap autark8s-trust-roots -o jsonpath='{.data.bundle\.pem}' | grep -c 'BEGIN CERTIFICATE'
   ```

   It counts the public roots and yours, well over a hundred. If the ConfigMap is missing, `kubectl get bundle autark8s-trust-roots` shows why, and `kubectl -n trust-manager logs deploy/trust-manager` more.

4. If the cluster already ran a database whose store has the label, such as Forgejo's, restart it, as [How it works](#how-it-works) shows, so its backups read the bundle.

## Your own apps

The bundle is in every namespace under one name, `autark8s-trust-roots`, key `bundle.pem`, in two forms. Point your app at the one its CA setting takes:

- **An app that reads a CA file** mounts the ConfigMap, and its CA setting names `bundle.pem` in the mount:

  ```yaml
  volumes:
    - name: trust-roots
      configMap:
        name: autark8s-trust-roots
        optional: true
  ```

- **An app or an operator that takes a Secret reference** names the Secret `autark8s-trust-roots` and the key `bundle.pem`. A Postgres `ObjectStore` in the cluster's `apps` or `controllers` layer needs only the label, and the platform writes the reference ([Postgres](postgres.md#3-back-it-up)):

  ```yaml
  metadata:
    labels:
      autark8s.org/trust-roots: "true"
  ```

  A store in a separate Flux Kustomization must set `endpointCA` itself.

  A pod that mounts the Secret as a file marks it optional too:

  ```yaml
  volumes:
    - name: trust-roots
      secret:
        secretName: autark8s-trust-roots
        optional: true
  ```

Mark a mount optional, so the pod starts when the bundle is not there. The file appears in a running pod once trust-manager writes it. The app trusts this file alone, and it holds the public roots too.

The name is the platform's: trust-manager takes over a ConfigMap or a Secret of that name in any namespace, and deletes it with the root.

## Taking a root away

A labelled object store drops the bundle with the root. If a store of yours names the Secret as its `endpointCA` itself, take that out first, push it, and once Flux has applied it restart that database as [How it works](#how-it-works) shows. Its pods otherwise wait for the Secret the next time they start, and its backups stop.

Then remove the root from `trust.roots` and run `autark8s cluster sync <cluster> --files-only`. With the last root gone it says `this removes trust-manager and its bundle from <cluster>`: the ConfigMap and the Secret `autark8s-trust-roots` then leave every namespace. A pod of yours that mounts either without `optional: true` keeps running, and won't start again until the mount is made optional or removed.

A Postgres pod made while Flux applies the change, between the Secret going and its object store dropping it, waits in `Init` with `secret "autark8s-trust-roots" not found`. Once Flux has applied the apps layer, delete any Postgres pod still in `Init`, and the operator makes it again without the bundle.

These steps were run on a Talos cluster in Docker, by hand, with Loki, Mimir and Tempo, OpenBao's snapshot job and a Postgres cluster's backups, writing to the dev platform's S3 store behind its CA; not yet on a VM (the bundle itself is proven on a VM by a probe pod reaching S3). The label on a Postgres store has not been tried on a live cluster yet.
