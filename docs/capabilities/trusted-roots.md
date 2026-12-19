# Trusted roots

Let your clusters reach services whose certificates come from your own CA: a company CA, or a setup with no public names. You name the CA's root once, and the hosts, the nodes and the platform's apps trust it beside the public roots they already trust.

**Built from:**

- [Talos Linux](https://www.talos.dev)'s trusted roots, which a node's image pulls and its API server read.
- [trust-manager](https://cert-manager.io/docs/trust/trust-manager/), from the cert-manager project. It writes one bundle, the public roots and yours, into every namespace.

**Use it when** an object store, a registry or a sign-in issuer that your clusters reach has a certificate your own CA signed.

**Skip it when** everything your clusters reach has a certificate from a public CA. A project that names no root runs no trust-manager, and its apps keep their own roots.

**You need:** the root certificate of your CA, as a PEM file, in the project. Never its key.

## What trusts the root

| What                                                      | How                                                                                                    |
| --------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| Every host: Alloy's sending included                      | its trust store, from the next `autark8s host configure` ([hosts](../project/hosts.md#host-configure)) |
| Every node: its image pulls, and the API server's sign-in | Talos adds the root to the node's own ([Talos](../project/talos.md#trusted-roots))                     |
| Loki, Mimir and Tempo, writing to their object store      | They read the bundle                                                                                   |
| OpenBao's daily snapshot, uploading to its object store   | The upload reads the bundle                                                                            |
| Your own apps, if you mount the bundle                    | The ConfigMap `autark8s-trust-roots`, key `bundle.pem`, in every namespace                             |

Not yet: the Postgres backups, Grafana's and Radar's sign-in, Alloy on a cluster, Flux and the registry. Each keeps its own roots, so it cannot reach a party behind your root.

## How it works

When `autark8s.yaml` names a root, `autark8s cluster sync` writes it into the cluster's `controllers/generated/` folder, lists trust-manager there, and lists the patches that point the platform's apps at the bundle in the cluster's `controllers/kustomization.yaml` and `apps/kustomization.yaml`. Taking the root away takes all of that out again. How and why: [design/trusted-roots.md](../../design/trusted-roots.md).

- **The bundle holds the public roots too,** because an app given a CA file trusts that file alone. They come with trust-manager's chart, so a public CA removed upstream leaves the bundle only when a release updates the chart.
- **Loki, Mimir, Tempo and the snapshot job wait for the bundle.** Their pods mount it (every Mimir pod does, Kafka and the rollout operator excepted), so a pod that starts before trust-manager has written the bundle into its namespace stays in `ContainerCreating`, and starts once it is there.
- **A pod that already fails against your store needs one delete.** If Loki, Mimir or Tempo was crash-looping with `x509: certificate signed by unknown authority`, its rollout waits on the broken pod. Once Flux has applied the change, delete those pods, and the new ones start with the bundle:

  ```sh
  kubectl -n lgtm get pods --no-headers | awk '$3 == "CrashLoopBackOff" || $3 == "Error" {print $1}' | xargs -r kubectl -n lgtm delete pod
  ```

- **trust-manager's webhook checks a Bundle only when it can be reached.** Its failure policy is `Ignore`, so a Bundle goes through while trust-manager is down or its network policy is missing, and Flux keeps applying the controllers layer, the fix included. That is safe because the one Bundle is the platform's, which the checks build before a release. A Bundle that trust-manager cannot use shows why in `kubectl get bundle autark8s-trust-roots`.

## Steps

1. Put the root in the project, such as `trust/company-root.pem`, and name it in `autark8s.yaml`, as [the setting](../project/topology.md#autark8syaml-the-projects-settings) says:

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

4. For your own app, mount the ConfigMap `autark8s-trust-roots` with `optional: true`, and point the app's CA setting at `bundle.pem`. An optional mount lets the pod start when the bundle is not there, such as once the root is taken away; the file appears in a running pod once trust-manager writes it. The name is the platform's in every namespace: trust-manager takes over a ConfigMap of that name, and deletes it with the root.

## Taking a root away

Remove it from `trust.roots` and run `autark8s cluster sync <cluster> --files-only`. With the last root gone it says `this removes trust-manager and its bundle from <cluster>`: the ConfigMap `autark8s-trust-roots` then leaves every namespace. A pod of yours that mounts it without `optional: true` keeps running, and won't start again until the mount is made optional or removed.

These steps were run on a Talos cluster in Docker, by hand, with Loki, and in a second run Mimir and Tempo, writing to the dev platform's S3 store behind its CA; not yet on a VM.
