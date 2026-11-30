# Image automation

How to have a cluster deploy your own images as they are built, without a person changing a tag.

## What it is

Flux can watch an image's tags in a registry, pick the newest by a rule you give it, and commit that tag to this repo. The cluster then applies the commit like any other. The repo stays the record of what runs: a deploy is a commit by Flux, and a rollback is a revert.

No cluster in this repo runs it. It is for images you build yourself, such as your own apps. Versions of the charts and images this repo pins are found by `scripts/outdated`, which opens a pull request for a person to review.

Four objects do the work:

- **ImageRepository:** lists an image's tags.
- **ImagePolicy:** picks one tag from that list.
- **ImageUpdateAutomation:** writes each policy's tag into the files that carry its marker, commits and pushes.
- **A second GitRepository,** through which Flux may push. The cluster's own source, `flux-system`, uses a read-only deploy key.

## Add it to a cluster

The steps use `<cluster>` for the cluster's name and assume the repo is on GitHub.

### 1. Run the two image controllers

Every cluster shares one FluxInstance, in `kubernetes/clusters/base/`. Add the controllers to this cluster only, with a patch in `kubernetes/clusters/<cluster>/kustomization.yaml`:

```yaml
patches:
  - target:
      kind: FluxInstance
      name: flux
    patch: |
      - op: add
        path: /spec/components/-
        value: image-reflector-controller
      - op: add
        path: /spec/components/-
        value: image-automation-controller
```

`kustomize build kubernetes/clusters/<cluster>` shows the result.

### 2. Give Flux a way to push

Create a GitHub App that may write the repo's contents, install it on the repo, and note its App ID, its installation ID and its private key. Put them in a Secret named `flux-image-automation` in `flux-system`, with the keys `githubAppID`, `githubAppInstallationID` and `githubAppPrivateKey`, as `kubernetes/infrastructure/configs/<cluster>/flux-image-automation.sops.yaml`, encrypted with `sops`.

If `main` is protected, allow the App to push to it.

### 3. Add the source and the automation

In a new folder `kubernetes/infrastructure/configs/base/image-automation/`, listed in the cluster's `kubernetes/infrastructure/configs/<cluster>/kustomization.yaml` together with the Secret:

```yaml
apiVersion: source.toolkit.fluxcd.io/v1
kind: GitRepository
metadata:
  name: repo-write
  namespace: flux-system
spec:
  url: https://github.com/<owner>/<repo>.git
  provider: github
  secretRef:
    name: flux-image-automation
  ref:
    branch: main
  interval: 1h
---
apiVersion: image.toolkit.fluxcd.io/v1
kind: ImageUpdateAutomation
metadata:
  name: apps
  namespace: flux-system
spec:
  sourceRef:
    kind: GitRepository
    name: repo-write
  interval: 15m
  git:
    checkout:
      ref:
        branch: main
    commit:
      author:
        name: Flux image automation
        email: flux@example.com
      messageTemplate: |
        ${CLUSTER_NAME}: update images [skip ci]

        {{ range .Changed.Changes }}{{ .OldValue }} -> {{ .NewValue }}
        {{ end }}
    push:
      branch: main
  update:
    path: ./kubernetes/apps/${CLUSTER_NAME}
    strategy: Setters
```

`${CLUSTER_NAME}` comes from the cluster's `cluster-vars`, so each cluster writes only under its own apps. `[skip ci]` keeps these commits from starting a CI run.

### 4. Follow an image

Per image, beside the app that runs it:

```yaml
apiVersion: image.toolkit.fluxcd.io/v1
kind: ImageRepository
metadata:
  name: my-app
  namespace: my-app
spec:
  image: registry.example.com/my-app
  interval: 15m
  secretRef:
    name: registry-pull
  accessFrom:
    namespaceSelectors:
      - matchLabels:
          kubernetes.io/metadata.name: flux-system
---
apiVersion: image.toolkit.fluxcd.io/v1
kind: ImagePolicy
metadata:
  name: my-app
  namespace: flux-system
spec:
  imageRepositoryRef:
    name: my-app
    namespace: my-app
  filterTags:
    pattern: '^main-[a-f0-9]{7}-(?P<ts>[0-9]+)$'
    extract: '$ts'
  policy:
    numerical:
      order: asc
```

- `secretRef` is the pull Secret of a private registry; leave it out for a public image.
- The policy lives in `flux-system`, where the automation reads it, so the ImageRepository lets that namespace use it with `accessFrom`.
- This policy takes tags like `main-1a2b3c4-1790000000`, a branch, a commit and a build time, and picks the highest time. Build your tags so that a rule can order them: a commit hash alone can't be ordered.

Then mark the line the automation may change, in the app's `kustomization.yaml`:

```yaml
images:
  - name: registry.example.com/my-app
    newTag: main-1a2b3c4-1790000000 # {"$imagepolicy": "flux-system:my-app:tag"}
```

### 5. Check it

```
kubectl get imagerepository,imagepolicy -A
flux get sources git repo-write
flux get image update apps
```

Every object is Ready, and after a new build a commit by "Flux image automation" changes the marked line.

## What to know

- **Two clusters, one branch:** each automation pushes to `main`. When two push at once, one is rejected and lands at its next run.
- **`infra-configs` waits for it:** the automation is in that layer, which the `apps` layer depends on. A wrong App key or a missing Secret holds `apps` back until it is fixed.
- **Network policy:** the image controllers must be able to reach the registry and GitHub.
- **The checks:** an image tag changed by Flux is a commit like any other, and `mise run check` runs on it in CI unless the message skips it.
