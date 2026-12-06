# Image automation

Have a cluster deploy new versions of an image as they are published, without a person changing a tag. Flux commits each new tag to your repository, so the repository stays the record of what runs: a deploy is a commit by Flux, and a rollback is a revert.

**Built from:** [Flux's image automation](https://fluxcd.io/flux/guides/image-update/), two Flux controllers that watch an image's tags in a registry, pick the newest by a rule you give, and commit it.

**Use it when** a new version should deploy without a person:

- **images you build yourself,** such as your own apps: each build deploys as it lands in the registry;
- **a third-party image whose patch releases you trust,** within a version range you chose. The reference project's `production` cluster follows Forgejo's patch releases this way.

**Skip it when** an upgrade can need a change beside the version, such as a chart or a new major version. Keep those for a person to review.

**You need:**

- the repository on GitHub, and a GitHub App that may push to it (step 2);
- a registry Flux can list the image's tags in.

## How it works

Four objects do the work:

- **ImageRepository:** lists an image's tags.
- **ImagePolicy:** picks one tag from that list.
- **ImageUpdateAutomation:** writes each policy's tag into the files that carry its marker, commits and pushes.
- **A second GitRepository,** through which Flux may push. The cluster's own source, `flux-system`, uses a read-only deploy key.

## Add it to a cluster

The steps use `<cluster>` for the cluster's name and assume the repo is on GitHub.

### 1. Run the two image controllers

Every cluster shares one FluxInstance, in `kubernetes/cluster/`. `autark8s add component <cluster> infra:image-automation` adds the controllers to this cluster only: it lists the base's Component in `kubernetes/<cluster>/<cluster>.autark8s.yaml`, with a path relative to `spec.path`, and lists the objects of step 3 in the cluster's configs:

```yaml
spec:
  components:
    - flux-system/image-automation
```

The `kustomize` check builds the base with the Components each cluster lists.

### 2. Give Flux a way to push

Create a GitHub App that may write the repo's contents, install it on the repo, and note its App ID, its installation ID and its private key. Put them in a Secret named `flux-image-automation` in `flux-system`, with the keys `githubAppID`, `githubAppInstallationID` and `githubAppPrivateKey`, as `kubernetes/<cluster>/configs/flux-image-automation.sops.yaml`, encrypted with `sops`.

If `main` is protected, allow the App to push to it.

### 3. Add the source and the automation

`kubernetes/configs/image-automation/` holds the two objects below. List it in the cluster's `kubernetes/<cluster>/configs/kustomization.yaml`, together with the Secret. The source's URL is `REPO_URL` from `kubernetes/settings/repo-vars.yaml`: this repo's, which a fork changes there next to `REPO_SYNC_URL`.

```yaml
apiVersion: source.toolkit.fluxcd.io/v1
kind: GitRepository
metadata:
  name: autark8s-img-update-automation
  namespace: flux-system
spec:
  url: ${IMAGE_AUTOMATION_REPO_URL:=${REPO_URL}}
  provider: github
  secretRef:
    name: flux-image-automation
  ref:
    branch: ${IMAGE_AUTOMATION_BRANCH:=main}
  interval: 1h
---
apiVersion: image.toolkit.fluxcd.io/v1
kind: ImageUpdateAutomation
metadata:
  name: autark8s-img-update-automation
  namespace: flux-system
spec:
  sourceRef:
    kind: GitRepository
    name: autark8s-img-update-automation
  interval: 15m
  git:
    checkout:
      ref:
        branch: ${IMAGE_AUTOMATION_BRANCH:=main}
    commit:
      author:
        name: ${IMAGE_AUTOMATION_AUTHOR_NAME:=Flux image automation}
        email: ${IMAGE_AUTOMATION_AUTHOR_EMAIL:=flux@example.com}
      messageTemplate: |
        ${CLUSTER_NAME}: update images [skip ci]

        {{ range .Changed.Changes }}{{ .Setter }}: {{ .OldValue }} -> {{ .NewValue }}
        {{ end }}
    push:
      branch: ${IMAGE_AUTOMATION_BRANCH:=main}
  update:
    path: ./kubernetes/${CLUSTER_NAME}/apps
    strategy: Setters
```

`${CLUSTER_NAME}` comes from the cluster's `cluster-vars`, so each cluster writes only under its own apps. The message names each policy with its old and new tag. A cluster sets an `IMAGE_AUTOMATION_*` variable only to differ from the default after `:=`: another repo, branch, or commit author. `[skip ci]` keeps these commits from starting a CI run.

### 4. Follow an image

Per image, beside the app that runs it, in the cluster's folder: only a cluster that runs the image controllers knows these kinds. `kubernetes/production/apps/forgejo/image-automation.yaml` is a public image followed by version; this one is a private image followed by build time:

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
    pattern: "^main-[a-f0-9]{7}-(?P<ts>[0-9]+)$"
    extract: "$ts"
  policy:
    numerical:
      order: asc
```

- `secretRef` is the pull Secret of a private registry; leave it out for a public image.
- The policy lives in `flux-system`, where the automation reads it, so the ImageRepository lets that namespace use it with `accessFrom`.
- This policy takes tags like `main-1a2b3c4-1790000000`, a branch, a commit and a build time, and picks the highest time. Build your tags so that a rule can order them: a commit hash alone can't be ordered. Alternatively, use semantic version tags (`1.4.2`) and a `semver` policy with a range, as the Forgejo example does.

Then mark the line the automation may change. It must be in a file under `kubernetes/<cluster>/apps/`. For plain manifests, in the app's `kustomization.yaml`:

```yaml
images:
  - name: registry.example.com/my-app
    newTag: main-1a2b3c4-1790000000 # {"$imagepolicy": "flux-system:my-app:tag"}
```

For a chart, in a patch of its `HelmRelease` that sets the value holding the tag, as `kubernetes/production/apps/forgejo/image-patch.yaml` does.

### 5. Check it

```
kubectl get imagerepository,imagepolicy -A
flux get sources git autark8s-img-update-automation
flux get image update autark8s-img-update-automation
```

Every object is Ready, and after a new build a commit by "Flux image automation" changes the marked line.

## What to know

- **Two clusters, one branch:** each automation pushes to `main`. When two push at once, one is rejected and lands at its next run.
- **`infra-configs` waits for it:** the automation is in that layer, which the `apps` layer depends on. A wrong App key or a missing Secret holds `apps` back until it is fixed.
- **When it doesn't deploy:** [troubleshooting/image-automation.md](../troubleshooting/image-automation.md).
- **Network policy:** nothing to add. Flux's own policies for `flux-system` let its controllers reach the registry and GitHub ([network-policies.md](../../design/networking/network-policies.md)).
- **The checks:** an image tag changed by Flux is a commit like any other, and `mise run check` runs on it in CI unless the message skips it.
