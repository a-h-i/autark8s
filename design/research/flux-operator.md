# Flux Operator and ResourceSets

What the Flux Operator's ResourceSets and FluxInstance, Flux's SOPS support and Flux's image automation do, as far as this repo depends on them. Gathered on 2026-10-25 unless a section says otherwise.

- **ResourceSet** (`fluxcd.controlplane.io/v1`) generates a group of objects from templates and a list of `inputs`, for example one Flux Kustomization per app. It supports `dependsOn` on other ResourceSets, and inputs from external sources through `ResourceSetInputProvider`, for example GitHub pull requests. V: https://fluxoperator.dev/docs/crd/resourceset/
- **FluxInstance** (`fluxcd.controlplane.io/v1`) declares the Flux version, its components and the sync (`kind: GitRepository`, `url`, `ref`, `path`, `pullSecret`). A cluster installed with `flux bootstrap` can be migrated with zero downtime. The operator's own Helm chart can be kept current by a ResourceSet with an `OCIRepository` and a `HelmRelease`. V: https://fluxoperator.dev/docs/guides/migration/
- **0.63** changes no API and no chart value: dependency updates, namespace management for ArtifactGenerators, a selector for the operator's watch configs from an environment variable, and paginated listing of Flux objects. V: https://github.com/controlplaneio-fluxcd/flux-operator/releases/tag/v0.63.0 and https://github.com/controlplaneio-fluxcd/flux-operator/releases/tag/v0.63.1

## ResourceSetInputProvider and offline builds (checked on 2026-11-20, 0.62.1)

- **`spec.inputsFrom`** takes `ResourceSetInputProvider` references by `name` or `selector`, in the ResourceSet's namespace. The providers' inputs are concatenated with the inline `inputs`. V (code): https://github.com/controlplaneio-fluxcd/flux-operator/blob/v0.62.1/api/v1/resourceset_types.go
- **A `Static` provider** exports exactly one input: its `defaultValues` plus an `id`. V (code): https://github.com/controlplaneio-fluxcd/flux-operator/blob/v0.62.1/internal/controller/resourcesetinputprovider_controller.go#L265-L278
- **No inputs:** the controller logs "reconciling an empty set" and garbage-collects what the ResourceSet made. It doesn't fail. V (code): https://github.com/controlplaneio-fluxcd/flux-operator/blob/v0.62.1/internal/controller/resourceset_controller.go#L177-L179
- **A change to a provider's exported inputs** re-queues its ResourceSets. V (code): https://github.com/controlplaneio-fluxcd/flux-operator/blob/v0.62.1/internal/controller/resourceset_manager.go#L64-L67
- **Templates** use `<<` and `>>`, slim-sprig's hermetic functions (`replace` among them) and `missingkey=error`, so a misspelt input fails the build. V (code): https://github.com/controlplaneio-fluxcd/flux-operator/blob/v0.62.1/internal/builder/resourceset.go#L275-L280
- **`flux-operator build resourceset -f <file> --inputs-from-provider <file>`** renders offline and takes only Static providers. With no provider it renders the template once with an empty input and fails (`map has no entry for key "ip"` for a template that reads `inputs.ip`). L (0.62.1 CLI). V (code): https://github.com/controlplaneio-fluxcd/flux-operator/blob/v0.62.1/cmd/cli/build_resourceset.go
- **`flux-operator version`** contacts a cluster; `version --client` doesn't. L (0.62.1 CLI)
- **Release binaries:** the release ships `flux-operator_0.62.1_{linux,darwin}_{amd64,arm64}.tar.gz`, which mise's aqua registry entry picks without an `asset_pattern`. V: https://github.com/controlplaneio-fluxcd/flux-operator/releases/tag/v0.62.1

## Flux and SOPS (checked on 2026-11-01)

- **Encrypt only `data` and `stringData`.** Flux's SOPS guide encrypts Secrets with `--encrypted-regex '^(data|stringData)$'`, or `encrypted_regex: ^(data|stringData)$` in `.sops.yaml`. It says: "Encrypting the Kubernetes secret metadata, kind or apiVersion is not supported by kustomize-controller." V: https://fluxcd.io/flux/guides/mozilla-sops/

## Flux image automation (checked on 2026-11-16)

Flux 2.10.0 ships image-reflector-controller 1.3.0, image-automation-controller 1.3.0 and source-controller 1.10.1. V: https://github.com/fluxcd/flux2/releases/tag/v2.10.0

- **APIs:** ImageRepository, ImagePolicy and ImageUpdateAutomation are `image.toolkit.fluxcd.io/v1`, GA since Flux 2.7.0, which removed v1beta1. V: https://github.com/fluxcd/flux2/releases/tag/v2.7.0
- **FluxInstance components:** `image-reflector-controller` and `image-automation-controller`. V: https://github.com/controlplaneio-fluxcd/flux-operator/blob/main/docs/api/v1/fluxinstance.md
- **ImageRepository:**
  - `spec.interval` is how often it lists the registry's tags. `spec.secretRef` names a `kubernetes.io/dockerconfigjson` Secret in its own namespace. `spec.provider` defaults to `generic`, which uses that Secret. V: https://github.com/fluxcd/image-reflector-controller/blob/v1.3.0/docs/spec/v1/imagerepositories.md
  - An ImagePolicy in another namespace may use it only if `spec.accessFrom.namespaceSelectors` admits that namespace. V: same page
- **ImagePolicy:** `spec.imageRepositoryRef` (`name`, `namespace`), `spec.filterTags` (`pattern`, `extract`, with named groups such as `(?P<ts>…)` and `$ts`), and `spec.policy.numerical.order` (`asc` picks the highest). The chosen image is `status.latestRef`; `status.latestImage` is gone in v1. V: https://github.com/fluxcd/image-reflector-controller/blob/v1.3.0/docs/spec/v1/imagepolicies.md
- **ImageUpdateAutomation:**
  - `spec.sourceRef` (a GitRepository), `spec.git.checkout.ref.branch`, `spec.git.commit.author`, `spec.git.commit.messageTemplate`, `spec.git.push.branch`, `spec.update.path` and `spec.update.strategy` (only `Setters`). V: https://github.com/fluxcd/image-automation-controller/blob/v1.3.0/docs/spec/v1/imageupdateautomations.md
  - It reads only the ImagePolicies in its own namespace, narrowed by `spec.policySelector`. V: same page
  - Markers are comments: `# {"$imagepolicy": "<namespace>:<policy>"}`, or with `:tag`, `:name` or `:digest`. They work on a Kustomization's `images:` entries, such as `newTag:`. V: https://fluxcd.io/flux/guides/image-update/
- **GitHub App credentials:** a GitRepository with `spec.provider: github` reads `githubAppID`, `githubAppInstallationID` and `githubAppPrivateKey` from its `secretRef`. Added in Flux 2.5.0, for GitRepository and ImageUpdateAutomation alike, which pushes through it. V: https://github.com/fluxcd/source-controller/blob/v1.10.1/docs/spec/v1/gitrepositories.md, https://github.com/fluxcd/flux2/releases/tag/v2.5.0
- **Schemas:** the datreeio CRDs-catalog that the `kustomize` check reads has `imagerepository_v1`, `imagepolicy_v1`, `imageupdateautomation_v1` and `gitrepository_v1`. V: https://github.com/datreeio/CRDs-catalog/tree/main/image.toolkit.fluxcd.io

## The web UI (checked on 2026-11-23, 0.62.1)

- **Where it runs:** the operator serves it on port 9080, named `http-web`, through the `flux-operator` ClusterIP Service. V: https://fluxoperator.dev/docs/web-ui/ingress/
- **Chart value:** `web.enabled` defaults to `true`, so the chart's NetworkPolicy `<fullname>-web` admits port 9080 from every namespace unless it is set to `false`. V (code): the chart's `values.yaml` and `networkpolicy.yaml`, `oci://ghcr.io/controlplaneio-fluxcd/charts/flux-operator` 0.62.1

## Values of a HelmRelease from a ConfigMap (checked on 2026-12-29, helm-controller 1.7.3 of Flux 2.10.2)

- **Values from `valuesFrom` are merged first, and the release's own `spec.values` over them.** Maps merge and lists are replaced. Ran its merge function.
- **A missing ConfigMap** holds the release back, unless its entry is `optional`: then the chart's own values apply. V (code): the same package.
- **A change to the ConfigMap reconciles the release at once** when the ConfigMap carries `reconcile.fluxcd.io/watch: Enabled`, and otherwise at the release's interval. V (code): helm-controller's manager.

## Flux's objects in Kubernetes' own roles (checked on 2027-01-01, operator 0.65.0, Flux 2.10.2)

- **A FluxInstance makes `flux-edit-flux-system` and `flux-view-flux-system`.** The first adds writing every Flux kind to `edit` and `admin`, the second reading them to `view`, `edit` and `admin`. `spec.cluster` has no setting for it but `multitenant`. L (`flux-operator build instance`, and a kind cluster)
- **The chart's `rbac.createAggregation`** makes both `flux-operator-edit` and `flux-operator-view`, for ResourceSets and their input providers. `false` takes the reading from `view` too. L (`helm template`)
- **helm-controller ignores a release's storage Secret that was changed by hand:** it upgrades the release from its chart and values, and applies nothing from the Secret. L (a kind cluster)
