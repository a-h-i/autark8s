# Cluster folders

Each folder here is one cluster's Flux entry point: the FluxInstance syncs `kubernetes/clusters/<cluster>` and applies what `kustomize build` makes of it. No secrets belong here.

```
base/                  what every cluster shares, as a Kustomize component
  kustomization.yaml   the files below, helm-defaults, and the replacements
  infrastructure.yaml  Flux Kustomizations infra-controllers and infra-configs
  apps.yaml            Flux Kustomization apps
  *-vars.yaml          settings every cluster shares, which Flux substitutes: dns-vars (domain, zone, ACME email),
                       operator-oidc-vars (the sign-in of Grafana and Radar), repo-vars (this repo's URL)
  flux-system/         the FluxInstance and the Flux Operator's own ResourceSet
  helm-defaults/       a component: the HelmReleases' defaults, patched into the three layers
<cluster>/
  kustomization.yaml   the same in every cluster: the two files below, and ../base
  cluster-vars.yaml    generated: the cluster's name and node network
  lb-pools.yaml        generated: one input per public address block of the cluster
```

## How the cluster's name gets into the paths

The base names no cluster: its paths end in `CLUSTER`, such as `./kubernetes/apps/CLUSTER`. `base/kustomization.yaml` has one `replacements` block that copies `data.CLUSTER_NAME` of the cluster's `cluster-vars` ConfigMap into four fields:

| Object                            | Field            | Result                                              |
| --------------------------------- | ---------------- | --------------------------------------------------- |
| Kustomization `infra-controllers` | `spec.path`      | `./kubernetes/infrastructure/controllers/<cluster>` |
| Kustomization `infra-configs`     | `spec.path`      | `./kubernetes/infrastructure/configs/<cluster>`     |
| Kustomization `apps`              | `spec.path`      | `./kubernetes/apps/<cluster>`                       |
| FluxInstance                      | `spec.sync.path` | `kubernetes/clusters/<cluster>`                     |

Each replacement splits the path at `/` and replaces one segment. The infrastructure paths and the apps path have the cluster at different positions, so each has its own entry. The `kustomize` check fails if a build still holds `CLUSTER`.

## See the result

```
kustomize build kubernetes/clusters/<cluster>
```

It is what Flux applies. `mise run check` builds every cluster folder, validates the output against its schemas and checks that the generated files are current.

## Add a cluster

1. Write `topology/clusters/<cluster>.yaml`.
2. Run `scripts/render-cluster-vars <cluster>`: it writes `cluster-vars.yaml` and `lb-pools.yaml` into `kubernetes/clusters/<cluster>/`.
3. Copy `kustomization.yaml` from another cluster folder.
4. Add the three overlays the paths name: `kubernetes/infrastructure/controllers/<cluster>/`, `kubernetes/infrastructure/configs/<cluster>/` and `kubernetes/apps/<cluster>/`, each with a `kustomization.yaml`. When a VM has a data disk, run `scripts/render-storage <cluster>` and list `topolvm` in the controllers overlay ([design/layout.md](../../design/layout.md) §3.3).

## Make one cluster differ

Add a patch to that cluster's `kustomization.yaml`. For example, to give the `apps` layer a longer timeout in one cluster:

```yaml
patches:
  - target: { kind: Kustomization, name: apps }
    patch: |
      - {op: replace, path: /spec/timeout, value: 90m}
```

A change every cluster should have goes into `base/` instead.

## The repository Flux syncs from

`base/flux-system/flux-instance.yaml` holds the Git URL Flux syncs from, in `spec.sync.url`. A fork changes it there, once.

`scripts/cluster-bootstrap` takes the FluxInstance, and the Flux Operator's version, from the same build, so the script holds neither. The Git host is GitHub.
