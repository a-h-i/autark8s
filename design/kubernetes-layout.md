# How a cluster's manifests are organised

Everything Flux applies is under `kubernetes/`. This page says how it is laid out so that several clusters share one set of manifests, and how one cluster differs from another. Examples use `observability`, `ci` and `<cluster>` for any cluster.

**The tree below is an example.** It shows the conventions with sample entries. It isn't a listing of every cluster, controller or app, so adding one doesn't change it.

## 1. Principles

- **A shared base and a per-cluster overlay, everywhere.** Each component has one base. Each cluster lists the components it runs and customises them in its own folder. Adding a cluster means adding folders, never editing another cluster's.
- **Three Flux layers per cluster, applied in order:**
  1. controllers: CRDs and operators;
  2. configs: custom resources that need those CRDs;
  3. apps: workloads.
- **Secrets live only in cluster folders**, never in a base. Each cluster's secrets are encrypted to that cluster's key ([secrets.md](secrets.md#2-who-can-decrypt-what)).
- **No application code.** A change to an app is built into an image in a repo of its own, and this repo deploys that image.

## 2. The tree

```
kubernetes/
├── clusters/                           Flux entry points; hold no secrets (kubernetes/clusters/README.md)
│   ├── base/                           what every cluster shares, applied by each cluster's autark8s
│   │   ├── kustomization.yaml          lists the files below and the helm-defaults
│   │   ├── infrastructure.yaml         Flux Kustomizations infra-controllers and infra-configs
│   │   ├── apps.yaml                   Flux Kustomization apps
│   │   ├── flux-system/
│   │   │   ├── flux-instance.yaml      FluxInstance: Flux version, controllers, sync
│   │   │   ├── flux-operator.yaml      ResourceSet that keeps the operator itself up to date
│   │   │   └── image-automation/       a component: the two controllers of image automation
│   │   └── helm-defaults/              the HelmReleases' defaults, as patches on the layers
│   ├── settings/                       the adopter's settings, which Flux substitutes (§4)
│   │   ├── kustomization.yaml          lists the four files below
│   │   ├── azure-dns-vars.yaml         ConfigMap: the settings of the Azure DNS provider Components
│   │   ├── dns-vars.yaml               ConfigMap of the DNS settings every cluster shares
│   │   ├── operator-oidc-vars.yaml     ConfigMap: the provider operators sign in with, for Grafana and Radar
│   │   └── repo-vars.yaml              ConfigMap: this repo's HTTPS URL and the URL Flux syncs from
│   └── <cluster>/                      the same four files in every cluster
│       ├── kustomization.yaml          the files below, and ../settings
│       ├── <cluster>.autark8s.yaml     the Flux Kustomization that applies ../base with the cluster's variables
│       ├── cluster-vars.yaml           ConfigMap of facts about this cluster (§6), from scripts/render-cluster-vars
│       └── lb-pools.yaml               one input per public address block of the cluster, same script
├── infrastructure/
│   ├── controllers/
│   │   ├── base/                       one folder per controller: namespace, chart source, HelmRelease
│   │   │   ├── gateway-api-crds/       the Gateway API's standard CRDs, vendored
│   │   │   ├── cilium/
│   │   │   ├── cert-manager/
│   │   │   ├── envoy-gateway/          Envoy Gateway, with its own CRDs vendored
│   │   │   ├── external-dns/           records for the Gateway's routes; provider/route53 and provider/azure-dns are Components
│   │   │   ├── prometheus-operator-crds/
│   │   │   ├── kubelet-csr-approver/
│   │   │   ├── kube-state-metrics/
│   │   │   ├── metrics-server/
│   │   │   ├── alloy/                  Alloy on every node and one for rule sync; signals/ and write/ are components
│   │   │   ├── topolvm/                the chart and its defaults; no storage classes
│   │   │   └── <controller>/
│   │   └── <cluster>/
│   │       ├── kustomization.yaml      the controllers this cluster runs, and the Alloy signals and writer it opts into
│   │       ├── cilium/                 this cluster's Cilium values
│   │       ├── alloy/                  a cluster that writes to the ingest: its credential, alloy-ingest.sops.yaml
│   │       └── topolvm/                storage-classes.yaml and topolvm-nodes-patch.yaml,
│   │                                   rendered by scripts/render-storage ([TopoLVM](storage/topolvm.md)); the
│   │                                   default class and replica count are patches here
│   └── configs/
│       ├── base/                       one folder per config, such as issuers, the Gateway, IP pools
│       │   ├── security/               cluster-wide Cilium policies, applied by the bootstrap before Flux
│       │   ├── selfsigned-issuer/      the cert-manager ClusterIssuer `selfsigned`
│       │   ├── letsencrypt-dns01/      the ClusterIssuer `letsencrypt-dns01`: Let's Encrypt through DNS-01; provider/route53 and provider/azure-dns add the solver
│       │   ├── lb-ipam/                the load-balancer address pools and the policy that announces them
│       │   ├── gateway/                the GatewayClass, the Gateway `public`, and its policies
│       │   ├── platform-monitoring/    the alerts every cluster gets: Alloy, the cluster, Flux, pods, volumes
│       │   └── oidc-rbac/              role bindings for people who sign in through OpenID Connect
│       └── <cluster>/
│           ├── kustomization.yaml      the configs this cluster runs
│           └── platform-monitoring/    the base's alerts, changed or extended for this cluster
└── apps/
    ├── base/
    │   └── <app>/                      one folder per app: manifests or HelmRelease, alerts
    └── <cluster>/
        ├── kustomization.yaml          the apps this cluster runs
        └── <app>/                      this cluster's hostname, sizes and secrets for the app
                                        (ci: zot, buildkit and arc-runners, sized for its two nodes)
```

`scripts/cluster-bootstrap` installs Cilium, the core network policies and Flux from these same manifests, before Flux manages them ([bootstrap.md](bootstrap.md)).

## 3. The layers

| Layer (Flux Kustomization)                 | Path                                              | Depends on          | Holds                                                                                                                                                       |
| ------------------------------------------ | ------------------------------------------------- | ------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `flux-system`, created by the FluxInstance | `kubernetes/clusters/<cluster>`                   | —                   | `cluster-vars`, the settings, the load-balancer pool inputs and the Kustomization `autark8s`. No secrets, so it needs no decryption.                        |
| `autark8s`, in the cluster folder          | `kubernetes/clusters/base`                        | —                   | Flux itself, the Flux Operator's ResourceSet and the three layers below. No secrets, so it needs no decryption.                                             |
| `infra-controllers`                        | `kubernetes/infrastructure/controllers/<cluster>` | —                   | CRDs, operators and controllers. `wait: true`, so CRDs and webhooks are up before the next layer starts.                                                    |
| `infra-configs`                            | `kubernetes/infrastructure/configs/<cluster>`     | `infra-controllers` | Cluster-wide custom resources: issuers, the Gateway, the IP pool, platform alerts, RBAC.                                                                    |
| `apps`                                     | `kubernetes/apps/<cluster>`                       | `infra-configs`     | Workloads, including observability, and the custom resources each app owns. `wait: false`: an app that is slow to become ready doesn't hold the layer back. |

All layers except `flux-system` set `prune: true`, `decryption` with the provider `sops` and the key in the Secret `sops-age`, and `postBuild.substituteFrom` the `cluster-vars` ConfigMap. The two infrastructure layers also substitute from `dns-vars` (§4) and `repo-vars`, and `apps` from every settings ConfigMap beside it. They are written once, in `kubernetes/clusters/base/`; Flux fills in each cluster's name from `cluster-vars`, through the cluster's Kustomization `autark8s`.

**What goes where:**

- **An operator and the things it manages are split.** The operator is a controller. Each instance it manages goes with whoever uses it.
  - For example, the CloudNativePG operator goes in `controllers`, and an app's Postgres `Cluster` goes with the app, in `apps/base/<app>/`.
- **A data service only one app uses is a part of that app:** its own folder under the app's, such as `apps/base/<app>/cache-valkey/`, not a base of its own.
- **Alerts live next to what they watch.** Dashboards live in `dashboards/`, outside the layers.
  - Platform ones go in `configs/base/platform-monitoring/`.
  - An operator's go in a configs base named after it, such as `configs/base/cloudnative-pg/`, listed by the clusters that list the operator.
  - The hosts' alerts and `Watchdog` go in the observability cluster's overlay of it, `configs/observability/platform-monitoring/`.
  - An app's own alerts go with the app, in `apps/base/<app>/`.
- **Observability is an app.** That works only if the Prometheus Operator's CRDs come first: the controllers' charts create ServiceMonitors, and `configs` holds PrometheusRules.
  - So `prometheus-operator-crds` is a controller. It installs the CRDs only: no Prometheus or kube-prometheus-stack runs.

## 4. The settings

The settings every cluster shares are ConfigMaps in `kubernetes/clusters/settings/`, which Flux substitutes into the layers as it does `cluster-vars`:

| File                      | Holds                                                                                                                |
| ------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| `dns-vars.yaml`           | the domain, the region and the ACME email ([ingress.md](ingress.md))                                                 |
| `operator-oidc-vars.yaml` | the sign-in of Grafana and Radar, and the prefix of the role bindings ([sign-in-and-roles.md](sign-in-and-roles.md)) |
| `repo-vars.yaml`          | the repo's HTTPS URL and the URL Flux syncs from                                                                     |
| `azure-dns-vars.yaml`     | the settings of the Azure DNS provider Components                                                                    |

- **Who reads them:** Flux, `scripts/cluster-bootstrap`, the `kustomize` check and the `substitution` check read every `kubernetes/clusters/settings/*-vars.yaml`.
- **Why substitution and not Kustomize `replacements`:** the issuer is in `infra-configs` and external-dns and Alloy are in `infra-controllers`, two builds that cannot see each other's files. `cluster-vars` is generated from the topology, which holds no DNS domain.
- **The `kustomize` check substitutes the ConfigMaps before it validates,** because a field such as a FQDN rule's `matchName` has a pattern a `${...}` does not match.

## 5. How a cluster picks and customises

A cluster folder lists what it runs. Each entry either:

- points at the base directly, when the cluster changes nothing; or
- is a subfolder of its own that extends the base.

Every patch lives in the subfolder of the component it changes, never in the cluster folder's own `kustomization.yaml`, so a component's subfolder renders exactly what Flux applies for it. The cluster folder's `kustomization.yaml` lists resources, secrets and Kustomize components only. The one exception is `kubernetes/clusters/<cluster>/kustomization.yaml`, where a patch changes that cluster's Flux objects ([kubernetes/clusters/README.md](../kubernetes/clusters/README.md)). A Kustomize component never touches the security policies (`configs/base/security`).

```yaml
# kubernetes/infrastructure/controllers/ci/kustomization.yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../base/gateway-api-crds # the base, unchanged
  - cilium # subfolder: this cluster's values
```

Apps nearly always get a subfolder, because their secrets and hostnames are per cluster. The base holds what every cluster shares, and the overlay adds this cluster's secrets, hostname and sizes:

```yaml
# kubernetes/apps/observability/<app>/kustomization.yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../../base/<app>
  - secrets.sops.yaml # encrypted to admins + the observability key
patches:
  - path: helmrelease-patch.yaml # hostname, sizes, retention
```

```yaml
# kubernetes/clusters/base/apps.yaml
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata: { name: apps, namespace: flux-system }
spec:
  interval: 10m
  sourceRef: { kind: GitRepository, name: flux-system }
  path: ./kubernetes/apps/${CLUSTER_NAME}
  prune: true
  timeout: 45m
  wait: false
  dependsOn: [{ name: infra-configs }]
  decryption: { provider: sops, secretRef: { name: sops-age } }
  postBuild:
    substituteFrom: [{ kind: ConfigMap, name: cluster-vars }]
```

## 6. Which tool for which difference

| Kind of difference                                  | Tool                                                                                       | Example                                                                                                     |
| --------------------------------------------------- | ------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------- |
| A fact about the cluster that many components share | `cluster-vars`, substituted by Flux                                                        | cluster name, domain, bucket names                                                                          |
| A choice about one component                        | a Kustomize patch in the component's subfolder of the overlay                              | an app's sizes, Loki's retention                                                                            |
| Config files or environment for an app              | `configMapGenerator` in the base, with `behavior: merge` in the overlay                    | an app's settings file                                                                                      |
| An optional part that also changes other parts      | a Kustomize **component** that the overlay opts into, never touching the security policies | Tempo, for a cluster that needs tracing: adds Tempo and patches Grafana's data sources and Alloy's pipeline |
| Many near-identical objects from a list             | a Flux Operator **ResourceSet**                                                            | objects that differ only in name and size                                                                   |

Optional parts are opted into rather than deleted from a base. Deleting with patches is brittle, and the base stays a true common core.

## 7. Gotchas

- **Generated ConfigMaps and HelmReleases.**
  - `configMapGenerator` appends a hash to the ConfigMap's name. Kustomize rewrites references to it in Deployments, but not in a HelmRelease's `valuesFrom`.
  - The fix is a `kustomizeconfig.yaml` with a `nameReference` for `spec/valuesFrom/name` on `HelmRelease`. Without it, the HelmRelease points at a name that doesn't exist.
- **Substitution eats `${…}`.**
  - Flux replaces `${var}` in everything a layer applies, and unknown variables become empty strings. Grafana's provisioning files use `${…}` themselves.
  - Mark such objects with the annotation `kustomize.toolkit.fluxcd.io/substitute: disabled`.
- **A component's ConfigMap merge runs after the overlay's own generators.**
  - So an overlay can't replace a file a component adds by merging in its own `configMapGenerator`: the component's file wins, and the build still passes.
  - Replace it from a second component, listed after the first. Components apply in list order.
- **One bad manifest holds up its whole layer.**
  - Flux validates a layer before applying it, so an invalid object in one app blocks updates to every app in that cluster.
  - If it starts to hurt, a ResourceSet can generate one Flux Kustomization per app from the same folders, without moving anything.

## 8. Adding an app or a controller

- **An app:** `kubernetes/apps/base/<app>/`, then an entry (usually a subfolder) in each cluster that runs it. [Adding an app](../docs/runbooks/add-an-app.md) has the steps.
  - A service only that app uses, such as its database, is a subfolder of the app, named after its role and its technology (`db-postgres`).
  - A service two apps share is an app of its own.
- **A controller or an operator:** the same, under `kubernetes/infrastructure/controllers/`, with the policies only it needs. It is never part of an app: it outlives every app that uses it.
