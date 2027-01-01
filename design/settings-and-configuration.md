# Settings and configuration

Where a value is set, and how one cluster is made to differ from another.

## 1. Where a setting lives

A value is set once, in the file for its scope. Nothing else repeats it.

| Scope                        | File                                                    | Holds                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| ---------------------------- | ------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The project                  | `autark8s.yaml`                                         | the default DNS resolvers of hosts and of clusters, the DNS domain (`dns.infra.zone`), the ACME certificate issuer settings (`certificates.issuers`), the private CA roots every cluster's nodes and pods and every host trust (`trust.roots`), the observability ingest (`observability.ingest`) and retention (`observability.retention`), and the repository Flux syncs from ([docs/project/settings.md](../docs/project/settings.md)) |
| A host, a cluster, a vSwitch | `topology/{hosts,clusters,vswitches}/<name>.yaml`       | what a host offers, a cluster's nodes, versions, telemetry signals and retention, and selected certificate issuers (`certificates.issuers`), and the addresses a cluster may hand out                                                                                                                                                                                                                                                     |
| Every API server             | `talos/oidc.yaml`                                       | the provider people sign in to `kubectl` with ([sign-in-and-roles.md](sign-in-and-roles.md))                                                                                                                                                                                                                                                                                                                                              |
| Every cluster, in Kubernetes | `kubernetes/settings/operator-oidc-vars.yaml`           | the provider Grafana, Radar and OpenBao sign in with, each one's client ID, and the prefix of the role bindings' groups                                                                                                                                                                                                                                                                                                                   |
|                              | `kubernetes/settings/repo-vars.yaml`                    | `REPO_URL` and `REPO_SYNC_URL`: the repo's HTTPS URL and the URL Flux syncs from, written from `repo.url` by `autark8s repo set` and `cluster sync`; never edited by hand                                                                                                                                                                                                                                                                 |
|                              | `kubernetes/settings/image-automation-vars.yaml`        | optional: where image automation pushes and as whom ([image automation](../docs/capabilities/image-automation.md))                                                                                                                                                                                                                                                                                                                        |
|                              | `kubernetes/settings/generated/observability-vars.yaml` | `OBSERVABILITY_REMOTE_URL` and `OBSERVABILITY_REMOTE_HOST`, the ingest, written by `autark8s observability set` / `unset` and every command that derives a cluster's files, such as `cluster sync`; never edited by hand                                                                                                                                                                                                                  |
| One cluster, in Kubernetes   | `kubernetes/<cluster>/cluster-vars.yaml`                | `CLUSTER_NAME`, `NODE_CIDR` and optional `CLUSTER_ISSUER` from the topology, `DNS_DOMAIN` from `dns.infra.zone`, and (when set) `ACME_EMAIL` from `certificates.issuers.letsencrypt-dns01.acme.email` of `autark8s.yaml` ([ingress.md](ingress.md)), written by `autark8s cluster sync`; never edited by hand                                                                                                                             |
| One component in one cluster | the component's subfolder in the cluster's overlay      | its patches, values and secrets (§2)                                                                                                                                                                                                                                                                                                                                                                                                      |

- **Flux substitutes the Kubernetes settings.** Each layer names the ConfigMaps it reads in `postBuild.substituteFrom`, and a manifest uses a value as `${NAME}`. The layers are written once, in `kubernetes/cluster/`.
- **A variable that neither a cluster's own `cluster-vars.yaml` nor a shared settings file defines fails the `substitution` check,** because Flux would replace it with an empty string.
- **Who else reads them:** the `kustomize`, `substitution` and `certificate-issuers` checks and `autark8s cluster bootstrap` read each cluster's `cluster-vars.yaml` and every `kubernetes/settings/*-vars.yaml`; only the checks also read `kubernetes/settings/generated/*-vars.yaml`.
- **Why substitution and not Kustomize `replacements`:** the issuer is in `infra-configs` and external-dns and Alloy are in `infra-controllers`, two builds that cannot see each other's files. `cluster-vars` is generated for each cluster, so every layer reads the same values from it.
- **The `kustomize` check substitutes before it validates,** because a field such as a FQDN rule's `matchName` has a pattern a `${...}` does not match.
- **`operator-oidc-vars.yaml` and `talos/oidc.yaml` name the same provider,** and the `operator-oidc-vars` check holds them equal.

## 2. Which tool for which difference

| Kind of difference                                  | Tool                                                                                       | Example                                                                                                     |
| --------------------------------------------------- | ------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------- |
| A fact about the cluster that many components share | `cluster-vars`, substituted by Flux                                                        | cluster name, domain, bucket names                                                                          |
| A choice about one component                        | a Kustomize patch in the component's subfolder of the overlay                              | an app's sizes, Mimir's limit on a tenant's series                                                          |
| Config files or environment for an app              | `configMapGenerator` in the base, with `behavior: merge` in the overlay                    | an app's settings file                                                                                      |
| An optional part that also changes other parts      | a Kustomize **component** that the overlay opts into, never touching the security policies | Tempo, for a cluster that needs tracing: adds Tempo and patches Grafana's data sources and Alloy's pipeline |
| Many near-identical objects from a list             | a Flux Operator **ResourceSet**                                                            | objects that differ only in name and size                                                                   |

Optional parts are opted into rather than deleted from a base. Deleting with patches is brittle, and the base stays a true common core.

- **A patch lives in the subfolder of the component it changes,** never in the cluster folder's own `kustomization.yaml`. So a component's subfolder renders exactly what Flux applies for it. The one exception is the trusted roots' callers, whose patches come and go with the roots ([trusted-roots.md](trusted-roots.md#callers-in-other-layers)).
- **The cluster folder's `kustomization.yaml` lists resources, secrets and Kustomize components only.** The one exception is `kubernetes/<cluster>/kustomization.yaml`, where a patch changes that cluster's Flux objects ([docs/project/kubernetes.md](../docs/project/kubernetes.md)).
- **A secret is always per cluster,** in the cluster's overlay, encrypted to that cluster's key ([secrets.md](secrets.md)).

## 3. Gotchas

- **Generated ConfigMaps and HelmReleases.**
  - `configMapGenerator` appends a hash to the ConfigMap's name. Kustomize rewrites references to it in Deployments, but not in a HelmRelease's `valuesFrom`.
  - The fix is a `kustomizeconfig.yaml` with a `nameReference` for `spec/valuesFrom/name` on `HelmRelease`. Without it, the HelmRelease points at a name that doesn't exist.
  - A name inside `spec.values` needs its own path, as external-dns's `provider/adi` has for `spec/values/extraVolumes/configMap/name`. A Component's `kustomizeconfig.yaml` counts in the build that lists the Component, so the cluster needs none.
  - The hash is taken before Flux substitutes. A file with `${…}` keeps its name when only the setting changes, and nothing rolls.
- **Substitution eats `${…}`.**
  - Flux replaces `${var}` in everything a layer applies, and unknown variables become empty strings. Grafana's provisioning files use `${…}` themselves.
  - Mark such objects with the annotation `kustomize.toolkit.fluxcd.io/substitute: disabled`.
- **A component's ConfigMap merge runs after the overlay's own generators.**
  - So an overlay can't replace a file a component adds by merging in its own `configMapGenerator`: the component's file wins, and the build still passes.
  - Replace it from a second component, listed after the first. Components apply in list order.
- **One bad manifest holds up its whole layer.**
  - Flux validates a layer before applying it, so an invalid object in one app blocks updates to every app in that cluster.
  - If it starts to hurt, a ResourceSet can generate one Flux Kustomization per app from the same folders, without moving anything.
