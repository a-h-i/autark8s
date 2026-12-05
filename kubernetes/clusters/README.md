# Cluster folders

Each folder here is one cluster's Flux entry point: the FluxInstance syncs `kubernetes/clusters/<cluster>` and applies what `kustomize build` makes of it. No secrets belong here.

```
base/                  what every cluster shares, applied by each cluster's Kustomization autark8s
  kustomization.yaml   the files below, and helm-defaults
  infrastructure.yaml  Flux Kustomizations infra-controllers and infra-configs
  apps.yaml            Flux Kustomization apps
  flux-system/         the FluxInstance and the Flux Operator's own ResourceSet
    image-automation/  a component: adds the two controllers of image automation to the FluxInstance
  helm-defaults/       a component: the HelmReleases' defaults, patched into the three layers
settings/              the adopter's settings, which Flux substitutes
  kustomization.yaml   the files below
  dns-vars.yaml        domain, region, ACME email
  azure-dns-vars.yaml  the Azure DNS provider's tenant, subscription, resource group and client
  operator-oidc-vars.yaml  the sign-in of Grafana and Radar
  repo-vars.yaml       this repo's two URLs: REPO_URL (HTTPS) and REPO_SYNC_URL (what Flux syncs from)
<cluster>/
  kustomization.yaml   the same in every cluster: the files below, and ../settings
  <cluster>.autark8s.yaml  the Flux Kustomization that applies ../base with this cluster's variables
  cluster-vars.yaml    generated: the cluster's name and node network
  lb-pools.yaml        generated: one input per public address block of the cluster
```

## How the cluster's name gets into the paths

The base names no cluster: its paths hold `${CLUSTER_NAME}`, such as `./kubernetes/apps/${CLUSTER_NAME}`. The cluster's Kustomization `autark8s` applies `base/` with `postBuild.substituteFrom` the ConfigMaps `cluster-vars` and `repo-vars`, so Flux fills in these fields:

| Object                            | Field            | Result                                              |
| --------------------------------- | ---------------- | --------------------------------------------------- |
| Kustomization `infra-controllers` | `spec.path`      | `./kubernetes/infrastructure/controllers/<cluster>` |
| Kustomization `infra-configs`     | `spec.path`      | `./kubernetes/infrastructure/configs/<cluster>`     |
| Kustomization `apps`              | `spec.path`      | `./kubernetes/apps/<cluster>`                       |
| FluxInstance                      | `spec.sync.path` | `kubernetes/clusters/<cluster>`                     |
| FluxInstance                      | `spec.sync.url`  | `REPO_SYNC_URL` of `settings/repo-vars.yaml`        |

The `kustomize` check builds the base for each cluster, substitutes it strictly and fails if a `${...}` is left.

## See the result

```
kustomize build kubernetes/clusters/<cluster>
```

It is what Flux applies. It holds the cluster's variables, the settings and the Kustomization `autark8s`, which applies the base. `mise run check` builds every cluster folder and its base with the cluster's variables, validates the output against its schemas and checks that the generated files are current.

## Add a cluster

1. Write `topology/clusters/<cluster>.yaml`.
2. Run `autark8s-render-cluster-vars <cluster>`: it writes `cluster-vars.yaml` and `lb-pools.yaml` into `kubernetes/clusters/<cluster>/`.
3. Copy `kustomization.yaml` and `<cluster>.autark8s.yaml` from another cluster folder, and rename the second to this cluster's name.
4. Add the three overlays the paths name: `kubernetes/infrastructure/controllers/<cluster>/`, `kubernetes/infrastructure/configs/<cluster>/` and `kubernetes/apps/<cluster>/`, each with a `kustomization.yaml`. When a VM has a data disk, run `autark8s-render-storage <cluster>` and list `topolvm` in the controllers overlay ([design/storage/topolvm.md](../../design/storage/topolvm.md)).

## Make one cluster differ

List a component of the base in that cluster's `<cluster>.autark8s.yaml`, under `spec.components`. Its paths are relative to `spec.path`. For example, `example-forgejo` adds the two controllers of image automation:

```yaml
spec:
  components:
    - flux-system/image-automation
```

A change every cluster should have goes into `base/` instead.

## The repository Flux syncs from

`settings/repo-vars.yaml` holds the Git URL Flux syncs from, `REPO_SYNC_URL`, and this repo's HTTPS URL, `REPO_URL`. A fork changes both there, once.

`autark8s-cluster-bootstrap` takes the FluxInstance, and the Flux Operator's version, from the base's build with the same variables, so the script holds neither. The Git host is GitHub.
